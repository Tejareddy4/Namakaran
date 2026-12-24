package engine

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"math/bits"
	"os"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strings"
	"time"

	"beeruva/internal/classify"
	"beeruva/internal/extract"
	"beeruva/internal/sys"
)

const (
	bodyMax  = 60 << 10 // text kept per file for searching
	headMax  = 6000     // text kept for naming
	partSize = 64 << 10
)

var skipDirs = map[string]bool{"node_modules": true, "appdata": true, "$recycle.bin": true, "system volume information": true, "windows": true,
	"program files": true, "program files (x86)": true, "programdata": true, "__pycache__": true, "venv": true, "vendor": true, "target": true}

var projectMarks = map[string]bool{".git": true, "package.json": true, "pom.xml": true, "build.gradle": true, "go.mod": true, "cargo.toml": true,
	"pyproject.toml": true, "requirements.txt": true, "composer.json": true, "wp-config.php": true, "manage.py": true}

var halfDone = map[string]bool{"crdownload": true, "part": true, "partial": true, "tmp": true, "download": true, "opdownload": true, "beeruva-part": true, "sardu-part": true}
var neverMove = map[string]bool{"lnk": true, "url": true, "ini": true, "sys": true, "dll": true, "db": true, "pst": true, "ost": true}

// Scan asks for a scan. A scan the person asked for runs at full speed.
func (e *Engine) Scan(asked bool) {
	if asked {
		select { // an asked-for scan replaces a waiting background one
		case <-e.wake:
		default:
		}
	}
	select {
	case e.wake <- asked:
	default:
	}
}

type seenFile struct {
	path  string
	info  fs.FileInfo
	loose bool
}

// walk lists files under root. Folders that hold code projects or installed programs are left alone.
func (e *Engine) walk(root string, deep bool, fn func(seenFile)) {
	lib := e.Library()
	var step func(dir string, depth int)
	step = func(dir string, depth int) {
		if depth > 12 || e.stopped() {
			return
		}
		ents, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		if depth > 0 {
			exe, dll := false, false
			for _, d := range ents {
				n := strings.ToLower(d.Name())
				if projectMarks[n] || strings.HasSuffix(n, ".sln") {
					return
				}
				exe = exe || strings.HasSuffix(n, ".exe")
				dll = dll || strings.HasSuffix(n, ".dll")
			}
			if exe && dll {
				return
			}
		}
		for _, d := range ents {
			p := filepath.Join(dir, d.Name())
			info, err := d.Info()
			if err != nil || sys.Skippable(d.Name(), info) || info.Mode()&(fs.ModeSymlink|fs.ModeIrregular|fs.ModeDevice|fs.ModeNamedPipe|fs.ModeSocket) != 0 {
				continue
			}
			if d.IsDir() {
				if !skipDirs[strings.ToLower(d.Name())] && sys.PathKey(p) != sys.PathKey(lib) && !sys.Inside(p, e.Dir) {
					step(p, depth+1)
				}
				continue
			}
			ext := extOf(d.Name())
			if halfDone[ext] || neverMove[ext] || info.Size() == 0 {
				continue
			}
			fn(seenFile{p, info, depth == 0 || deep})
		}
	}
	step(root, 0)
}

func extOf(name string) string {
	return strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
}

func (e *Engine) stopped() bool {
	select {
	case <-e.stop:
		return true
	default:
		return false
	}
}

// rest keeps background work gentle: it sleeps as long as the last step took.
func (e *Engine) rest(asked bool, began time.Time) {
	for e.pause.Load() && !e.stopped() {
		time.Sleep(50 * time.Millisecond)
	}
	if !asked {
		d := time.Since(began)
		if sys.OnBattery() {
			d *= 3
		}
		time.Sleep(min(d, 2*time.Second))
	}
}

func (e *Engine) exec(q string, a ...any) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	_, err := e.DB.Exec(q, a...)
	return err
}

func (e *Engine) runScan(asked bool) {
	e.busy.Store(true)
	defer func() {
		e.prog.set("", 0, 0)
		e.prog.Lock()
		e.prog.Last = time.Now().Unix()
		e.prog.Unlock()
		e.busy.Store(false)
		debug.FreeOSMemory()
	}()
	stamp := time.Now().UnixNano()
	e.prog.set("Looking for files", 0, 0)
	lib := e.Library()
	count := 0
	var chunk []seenFile
	flush := func() {
		began := time.Now()
		e.saveSeen(chunk, stamp)
		count += len(chunk)
		chunk = chunk[:0]
		e.prog.set("Looking for files", count, 0)
		e.rest(asked, began)
	}
	take := func(f seenFile) {
		if chunk = append(chunk, f); len(chunk) >= 400 {
			flush()
		}
	}
	roots := e.Folders()
	for _, f := range roots {
		e.walk(f.Path, f.Deep, take)
	}
	if _, err := os.Stat(lib); err == nil {
		e.walk(lib, false, func(f seenFile) { f.loose = false; take(f) })
	}
	flush()
	if e.stopped() {
		return
	}
	e.forget(stamp, roots, lib)
	e.readAll(asked)
	e.findCopies(asked)
	e.suggest()
}

func (e *Engine) saveSeen(list []seenFile, stamp int64) {
	if len(list) == 0 {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	tx, err := e.DB.Begin()
	if err != nil {
		return
	}
	defer tx.Rollback()
	find, _ := tx.Prepare(`SELECT id,size,mtime FROM files WHERE key=?`)
	seen, _ := tx.Prepare(`UPDATE files SET seen=?, loose=?, cloud=? WHERE id=?`)
	fresh, _ := tx.Prepare(`UPDATE files SET size=?,mtime=?,seen=?,loose=?,cloud=?,part='',full='',look=0,readst=0,note='',head='',type='',aist=0,aititle='' WHERE id=?`)
	add, _ := tx.Prepare(`INSERT INTO files(path,key,dir,name,ext,kind,size,mtime,loose,cloud,seen) VALUES(?,?,?,?,?,?,?,?,?,?,?)`)
	fts, _ := tx.Prepare(`INSERT INTO fts(rowid,name,body) VALUES(?,?,'')`)
	for _, st := range []*sql.Stmt{find, seen, fresh, add, fts} {
		if st == nil {
			return
		}
		defer st.Close()
	}
	for _, f := range list {
		key, size, mt := sys.PathKey(f.path), f.info.Size(), f.info.ModTime().UnixNano()
		cloud := sys.CloudOnly(f.info)
		var id, s, m int64
		if find.QueryRow(key).Scan(&id, &s, &m) == nil {
			if s == size && m == mt {
				seen.Exec(stamp, f.loose, cloud, id)
			} else {
				fresh.Exec(size, mt, stamp, f.loose, cloud, id)
				tx.Exec(`DELETE FROM plans WHERE file=?`, id)
			}
			continue
		}
		name, ext := f.info.Name(), extOf(f.info.Name())
		r, err := add.Exec(f.path, key, filepath.Dir(f.path), name, ext, classify.Kind(ext), size, mt, f.loose, cloud, stamp)
		if err != nil {
			continue
		}
		id, _ = r.LastInsertId()
		fts.Exec(id, searchName(f.path, e.Library()))
	}
	tx.Commit()
}

// forget drops files that are gone, but keeps them while their drive is unplugged.
func (e *Engine) forget(stamp int64, roots []Folder, lib string) {
	var away []string
	for _, f := range roots {
		if _, err := os.Stat(f.Path); err != nil {
			away = append(away, f.Path)
		}
	}
	if _, err := os.Stat(lib); err != nil {
		away = append(away, lib)
	}
	rows, err := e.DB.Query(`SELECT id,path FROM files WHERE seen<>?`, stamp)
	if err != nil {
		return
	}
	var gone []int64
next:
	for rows.Next() {
		var id int64
		var p string
		rows.Scan(&id, &p)
		for _, a := range away {
			if sys.Inside(p, a) {
				continue next
			}
		}
		gone = append(gone, id)
	}
	rows.Close()
	if len(gone) == 0 {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	tx, err := e.DB.Begin()
	if err != nil {
		return
	}
	defer tx.Rollback()
	for _, id := range gone {
		tx.Exec(`DELETE FROM files WHERE id=?`, id)
		tx.Exec(`DELETE FROM fts WHERE rowid=?`, id)
		tx.Exec(`DELETE FROM plans WHERE file=?`, id)
	}
	tx.Commit()
}

// readAll reads text and picture details for files that are new or changed.
func (e *Engine) readAll(asked bool) {
	type job struct {
		id              int64
		path, ext, kind string
	}
	rows, err := e.DB.Query(`SELECT id,path,ext,kind FROM files WHERE readst=0 AND cloud=0 AND kind IN ('doc','sheet','slides','image') ORDER BY loose DESC, mtime DESC`)
	if err != nil {
		return
	}
	var jobs []job
	for rows.Next() {
		var j job
		rows.Scan(&j.id, &j.path, &j.ext, &j.kind)
		jobs = append(jobs, j)
	}
	rows.Close()
	for i, j := range jobs {
		if e.stopped() {
			return
		}
		e.prog.set("Reading files", i, len(jobs))
		began := time.Now()
		if j.kind == "image" {
			p, err := e.read.Picture(j.path)
			note := ""
			if err != nil {
				note = "This picture could not be opened"
			}
			e.exec(`UPDATE files SET readst=1,w=?,h=?,taken=?,camera=?,look=?,note=? WHERE id=?`, p.W, p.H, p.Taken, p.Camera, int64(p.Hash), note, j.id)
		} else if !extract.Readable[j.ext] {
			e.exec(`UPDATE files SET readst=1,note='Old or unusual format, so only the name was used' WHERE id=?`, j.id)
		} else {
			text, err := e.read.Text(j.path, j.ext, bodyMax)
			note := ""
			switch {
			case err != nil && err.Error() == "password":
				note = "Locked with a password"
			case err != nil:
				note = "This file could not be read"
			case len(strings.TrimSpace(text)) < 12 && j.ext == "pdf":
				note = "Scanned pages with no text"
			}
			head := text
			if len(head) > headMax {
				head = strings.ToValidUTF8(head[:headMax], "")
			}
			e.mu.Lock()
			if tx, err := e.DB.Begin(); err == nil {
				tx.Exec(`UPDATE files SET readst=1,head=?,note=? WHERE id=?`, head, note, j.id)
				tx.Exec(`UPDATE fts SET body=? WHERE rowid=?`, text, j.id)
				tx.Commit()
			}
			e.mu.Unlock()
		}
		e.rest(asked, began)
	}
}

func hashFile(p string, limit int64) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	buf := make([]byte, 256<<10)
	if limit > 0 {
		if _, err := io.CopyBuffer(h, io.LimitReader(f, limit), buf); err != nil {
			return "", err
		}
		if st, err := f.Stat(); err == nil && st.Size() > 2*limit {
			f.Seek(-limit, io.SeekEnd)
			if _, err := io.CopyBuffer(h, f, buf); err != nil {
				return "", err
			}
		}
	} else if _, err := io.CopyBuffer(h, struct{ io.Reader }{f}, buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)[:16]), nil
}

// findCopies compares sizes first, then the start and end, then everything. Most files are never fully read.
func (e *Engine) findCopies(asked bool) {
	steps := []struct {
		q, col, phase string
		limit         int64
	}{
		{`SELECT id,path FROM files WHERE cloud=0 AND part='' AND size IN (SELECT size FROM files WHERE cloud=0 GROUP BY size HAVING COUNT(*)>1)`, "part", "Checking for copies", partSize},
		{`SELECT id,path FROM files f WHERE cloud=0 AND full='' AND part<>'' AND EXISTS(SELECT 1 FROM files g WHERE g.size=f.size AND g.part=f.part AND g.id<>f.id)`, "full", "Confirming copies", 0},
	}
	for _, s := range steps {
		rows, err := e.DB.Query(s.q)
		if err != nil {
			return
		}
		type job struct {
			id   int64
			path string
		}
		var jobs []job
		for rows.Next() {
			var j job
			rows.Scan(&j.id, &j.path)
			jobs = append(jobs, j)
		}
		rows.Close()
		for i, j := range jobs {
			if e.stopped() {
				return
			}
			e.prog.set(s.phase, i, len(jobs))
			began := time.Now()
			if h, err := hashFile(j.path, s.limit); err == nil {
				e.exec(`UPDATE files SET `+s.col+`=? WHERE id=?`, h, j.id)
			}
			e.rest(asked, began)
		}
	}
}

type row struct {
	id, size, mtime                                         int64
	path, dir, name, ext, kind, full, taken, head, note, ti string
	loose, camera                                           bool
	w, h, aist                                              int
	look                                                    uint64
}

func (e *Engine) rows(where string, a ...any) []row {
	r, err := e.DB.Query(`SELECT id,size,mtime,path,dir,name,ext,kind,full,taken,head,note,aititle,loose,camera,w,h,aist,look FROM files WHERE `+where, a...)
	if err != nil {
		return nil
	}
	defer r.Close()
	var out []row
	for r.Next() {
		var f row
		var look int64
		if r.Scan(&f.id, &f.size, &f.mtime, &f.path, &f.dir, &f.name, &f.ext, &f.kind, &f.full, &f.taken, &f.head, &f.note, &f.ti, &f.loose, &f.camera, &f.w, &f.h, &f.aist, &look) == nil {
			f.look = uint64(look)
			out = append(out, f)
		}
	}
	return out
}

type plan struct {
	file                          int64
	kind, folder, name, why, from string
	score                         int
	twin                          int64
}

// suggest rebuilds the list of suggestions. Edits and skips made by the person are kept.
func (e *Engine) suggest() {
	e.prog.set("Making suggestions", 0, 0)
	lib := e.Library()
	plans := map[int64]plan{}

	// Exact copies: keep the best one and set the others aside.
	groups := map[string][]row{}
	for _, f := range e.rows(`full<>'' AND full IN (SELECT full FROM files WHERE full<>'' GROUP BY full HAVING COUNT(*)>1)`) {
		if !sys.Inside(f.path, filepath.Join(lib, DupFolder)) {
			k := f.full
			groups[k] = append(groups[k], f)
		}
	}
	for _, g := range groups {
		if len(g) < 2 {
			continue
		}
		sort.Slice(g, func(i, j int) bool { return better(g[i], g[j], lib) })
		for _, f := range g[1:] {
			score := 95
			if !f.loose {
				score = 50 // you may have put both copies there on purpose
			}
			plans[f.id] = plan{f.id, "copy", DupFolder, f.name, "Same as " + short(g[0].path), "rules", score, g[0].id}
		}
	}

	rules := e.Rules()
	rename := e.Get("rename", "unclear")
	for _, f := range e.rows(`loose=1`) {
		if _, ok := plans[f.id]; ok {
			continue
		}
		plans[f.id] = e.planFor(f, rules, rename)
	}

	// Look-alike photos: only pointed out, never ticked.
	pics := e.rows(`look<>0 AND kind='image'`)
	sort.Slice(pics, func(i, j int) bool { return better(pics[i], pics[j], lib) })
	if len(pics) <= 6000 {
		for i := range pics {
			p, ok := plans[pics[i].id]
			if !ok || p.kind == "copy" {
				continue
			}
			for j := 0; j < i; j++ {
				if bits.OnesCount64(pics[i].look^pics[j].look) <= 3 && sameShape(pics[i], pics[j]) {
					if q, ok := plans[pics[j].id]; ok && (q.kind == "copy" || q.kind == "alike") {
						continue
					}
					p.kind, p.twin, p.score, p.folder = "alike", pics[j].id, 30, DupFolder
					p.why = "Looks like " + short(pics[j].path)
					plans[pics[i].id] = p
					break
				}
			}
		}
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	tx, err := e.DB.Begin()
	if err != nil {
		return
	}
	defer tx.Rollback()
	tx.Exec(`CREATE TEMP TABLE IF NOT EXISTS keep(id INTEGER PRIMARY KEY)`)
	tx.Exec(`DELETE FROM keep`)
	put, err := tx.Prepare(`INSERT INTO plans(file,kind,folder,name,why,score,source,twin) VALUES(?,?,?,?,?,?,?,?)
		ON CONFLICT(file) DO UPDATE SET skipped=CASE WHEN kind<>excluded.kind THEN 0 ELSE skipped END, kind=excluded.kind, why=excluded.why, score=excluded.score, source=excluded.source, twin=excluded.twin,
		folder=CASE WHEN edited=1 THEN folder ELSE excluded.folder END, name=CASE WHEN edited=1 THEN name ELSE excluded.name END`)
	if err != nil {
		return
	}
	defer put.Close()
	for id, p := range plans {
		put.Exec(p.file, p.kind, p.folder, p.name, p.why, p.score, p.from, p.twin)
		tx.Exec(`INSERT INTO keep VALUES(?)`, id)
	}
	tx.Exec(`DELETE FROM plans WHERE file NOT IN (SELECT id FROM keep)`)
	tx.Commit()
}

func sameShape(a, b row) bool {
	if a.w == 0 || b.w == 0 {
		return false
	}
	x, y := float64(a.w)/float64(a.h), float64(b.w)/float64(b.h)
	return x/y < 1.03 && y/x < 1.03
}

// better decides which copy to keep: in the library, then larger, then the cleaner name, then the older file.
func better(a, b row, lib string) bool {
	if x, y := sys.Inside(a.path, lib), sys.Inside(b.path, lib); x != y {
		return x
	}
	if a.loose != b.loose {
		return !a.loose
	}
	if x, y := a.w*a.h, b.w*b.h; x != y {
		return x > y
	}
	sa, sb := stem(a.name), stem(b.name)
	if x, y := classify.CopyStem(sa) == sa, classify.CopyStem(sb) == sb; x != y {
		return x
	}
	if x, y := classify.Unclear(sa), classify.Unclear(sb); x != y {
		return !x
	}
	if a.mtime != b.mtime {
		return a.mtime < b.mtime
	}
	return a.path < b.path
}

func stem(name string) string { return strings.TrimSuffix(name, filepath.Ext(name)) }

func short(p string) string { return filepath.Join(filepath.Base(filepath.Dir(p)), filepath.Base(p)) }

func (e *Engine) planFor(f row, rules []classify.Rule, rename string) plan {
	p := plan{file: f.id, kind: "sort", name: f.name, from: "rules"}
	s := stem(f.name)
	when := time.Unix(0, f.mtime)
	if t, err := time.ParseInLocation("2006:01:02 15:04:05", f.taken, time.Local); err == nil && t.Year() > 1990 {
		when = t
	}
	yr := when.Format("2006")
	low := strings.ToLower(s)
	switch f.kind {
	case "doc", "sheet", "slides":
		text := f.head
		r := classify.Document(s, text, rules, rename)
		p.folder, p.score, p.why, p.name = r.Folder, r.Score, r.Why, f.name
		if r.Name != "" {
			p.name = classify.SafeName(r.Name) + "." + f.ext
		}
		if f.ti != "" && classify.NeedsTitle(r.Type) && (rename == "all" || rename != "never" && classify.Unclear(s)) {
			p.name, p.from = classify.SafeName(classify.TitleWithDate(f.ti, classify.BestDate(text, s, false)))+"."+f.ext, "ai"
		}
		if p.folder == "" {
			p.score = 35
			switch f.kind {
			case "sheet":
				p.folder, p.score, p.why = "Spreadsheets/"+yr, 72, "Spreadsheet"
			case "slides":
				p.folder, p.score, p.why = "Presentations/"+yr, 78, "Presentation"
			default:
				p.folder, p.why = "Unsorted", "Could not tell what this is"
				if f.note != "" {
					p.why = f.note
				}
			}
		}
	case "image":
		r := classify.Document(s, "", rules, "never")
		switch {
		case r.Folder != "" && r.Score >= 60:
			p.folder, p.score, p.why = r.Folder, 72, "The name mentions it"
		case strings.Contains(low, "screenshot") || strings.HasPrefix(low, "screen shot") || strings.HasPrefix(low, "snip"):
			p.folder, p.score, p.why = "Pictures/Screenshots/"+yr, 90, "Screenshot"
		case strings.Contains(low, "whatsapp") || strings.HasPrefix(low, "img-") && strings.Contains(low, "-wa"):
			p.folder, p.score, p.why = "Pictures/WhatsApp/"+yr, 88, "WhatsApp picture"
		case f.camera:
			p.folder, p.score, p.why = "Pictures/Photos/"+when.Format("2006/2006-01"), 90, "Camera photo from "+when.Format("2 Jan 2006")
		default:
			p.folder, p.score, p.why = "Pictures/Other/"+yr, 70, "Picture"
		}
	case "video":
		p.folder, p.score, p.why = "Videos/"+yr, 85, "Video"
	case "audio":
		p.folder, p.score, p.why = "Audio", 85, "Audio"
	case "archive":
		p.folder, p.score, p.why = "Archives", 80, "Compressed file"
	case "app":
		p.folder, p.score, p.why = "Installers", 85, "Program installer"
	case "ebook":
		p.folder, p.score, p.why = "Books", 85, "E-book"
	case "design":
		p.folder, p.score, p.why = "Design files", 78, "Design file"
	case "font":
		p.folder, p.score, p.why = "Fonts", 85, "Font"
	case "code":
		p.folder, p.score, p.why = "Code", 72, "Code or data file"
	default:
		p.folder, p.score, p.why = "Unsorted", 30, "Unknown file type"
	}
	return p
}

// Rules returns the person's own word rules.
func (e *Engine) Rules() []classify.Rule {
	var out []classify.Rule
	for _, l := range strings.Split(e.Get("rules", ""), "\n") {
		if w, f, ok := strings.Cut(l, "="); ok {
			if w, f = strings.TrimSpace(w), classify.SafeFolder(f); w != "" && f != "" {
				out = append(out, classify.Rule{Word: w, Folder: f})
			}
		}
	}
	return out
}

var errChanged = errors.New("the file changed after the scan")
