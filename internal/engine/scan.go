package engine

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"beeruva/internal/classify"
	"beeruva/internal/sys"
)

const partSize = 64 << 10

var skipDirs = map[string]bool{"node_modules": true, "appdata": true, "$recycle.bin": true, "system volume information": true, "windows": true,
	"program files": true, "program files (x86)": true, "programdata": true, "__pycache__": true, "venv": true, "vendor": true, "target": true}

var projectMarks = map[string]bool{".git": true, "package.json": true, "pom.xml": true, "build.gradle": true, "go.mod": true, "cargo.toml": true,
	"pyproject.toml": true, "requirements.txt": true, "composer.json": true, "wp-config.php": true, "manage.py": true, "index.html": true}

// renames lists the file types Namakaran may rename. Text such as .md and .csv is left out, because programs often look for those by name.
func renames(ext string) bool {
	switch ext {
	case "md", "csv", "eml", "msg":
		return false
	}
	switch classify.Kind(ext) {
	case "doc", "sheet", "slides", "image", "video":
		return true
	}
	return false
}

func extOf(name string) string {
	return strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
}

type seenFile struct {
	path string
	info fs.FileInfo
	root int64
}

// walk lists files in a folder. Inner folders that hold code projects, websites or installed programs are left alone.
func (e *Engine) walk(root Folder, fn func(seenFile)) {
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
				if root.Deep && !skipDirs[strings.ToLower(d.Name())] && !sys.Inside(p, e.Dir) {
					step(p, depth+1)
				}
			} else if renames(extOf(d.Name())) && info.Size() > 0 {
				fn(seenFile{p, info, root.ID})
			}
		}
	}
	step(root.Path, 0)
}

// scan brings the index up to date with the watched folders.
func (e *Engine) scan() {
	stamp := time.Now().UnixNano()
	var chunk []seenFile
	flush := func() { e.saveSeen(chunk, stamp); chunk = chunk[:0] }
	var away []string
	for _, f := range e.Folders() {
		if _, err := os.Stat(f.Path); err != nil {
			away = append(away, f.Path) // an unplugged drive; keep what we know
			continue
		}
		e.walk(f, func(s seenFile) {
			if chunk = append(chunk, s); len(chunk) >= 400 {
				flush()
			}
		})
	}
	flush()
	if !e.stopped() {
		e.forget(stamp, away)
	}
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
	seen, _ := tx.Prepare(`UPDATE files SET seen=?,root=?,cloud=? WHERE id=?`)
	// New contents are read again, but a file that was already renamed, or that the person wants left alone, stays that way.
	fresh, _ := tx.Prepare(`UPDATE files SET size=?,mtime=?,seen=?,root=?,cloud=?,part='',full='',twin=0,note='',text='',state=CASE WHEN state IN ('plan','stuck','wait') THEN 'new' ELSE state END WHERE id=?`)
	add, _ := tx.Prepare(`INSERT INTO files(path,key,root,dir,name,ext,kind,size,mtime,cloud,seen,state) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`)
	for _, st := range []*sql.Stmt{find, seen, fresh, add} {
		if st == nil {
			return
		}
		defer st.Close()
	}
	for _, f := range list {
		key, size, mt, cloud := sys.PathKey(f.path), f.info.Size(), f.info.ModTime().UnixNano(), sys.CloudOnly(f.info)
		var id, s, m int64
		if find.QueryRow(key).Scan(&id, &s, &m) == nil {
			if s == size && m == mt {
				seen.Exec(stamp, f.root, cloud, id)
			} else {
				fresh.Exec(size, mt, stamp, f.root, cloud, id)
			}
			continue
		}
		name, ext := f.info.Name(), extOf(f.info.Name())
		state := "new"
		if classify.Check(stem(name)) == classify.Good {
			state = "ok"
		}
		add.Exec(f.path, key, f.root, filepath.Dir(f.path), name, ext, classify.Kind(ext), size, mt, cloud, stamp, state)
	}
	tx.Commit()
}

// forget drops files that are gone, but keeps them while their drive is unplugged.
func (e *Engine) forget(stamp int64, away []string) {
	rows, err := e.DB.Query(`SELECT id,path FROM files WHERE seen<?`, stamp)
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
	}
	tx.Commit()
}

// hashFile fingerprints a file. With a limit it reads only the start and the end.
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
func (e *Engine) findCopies() {
	for _, s := range []struct {
		q, col string
		limit  int64
	}{
		{`SELECT id,path,name FROM files WHERE cloud=0 AND part='' AND size IN (SELECT size FROM files WHERE cloud=0 GROUP BY size HAVING COUNT(*)>1)`, "part", partSize},
		{`SELECT id,path,name FROM files f WHERE cloud=0 AND full='' AND part<>'' AND EXISTS(SELECT 1 FROM files g WHERE g.size=f.size AND g.part=f.part AND g.id<>f.id)`, "full", 0},
	} {
		type job struct {
			id         int64
			path, name string
		}
		var jobs []job
		r, err := e.DB.Query(s.q)
		if err != nil {
			return
		}
		for r.Next() {
			var j job
			r.Scan(&j.id, &j.path, &j.name)
			jobs = append(jobs, j)
		}
		r.Close()
		for _, j := range jobs {
			if e.halt() {
				return
			}
			e.show("Checking for copies", j.id, j.name)
			if h, err := hashFile(j.path, s.limit); err == nil {
				e.exec(`UPDATE files SET `+s.col+`=? WHERE id=?`, h, j.id)
			}
		}
	}

	// In each group of equal files one is the original, and the others point to it.
	groups := map[string][]row{}
	for _, f := range e.rows(`full<>'' AND full IN (SELECT full FROM files WHERE full<>'' GROUP BY full HAVING COUNT(*)>1)`) {
		h := ""
		e.DB.QueryRow(`SELECT full FROM files WHERE id=?`, f.id).Scan(&h)
		groups[h] = append(groups[h], f)
	}
	e.exec(`UPDATE files SET twin=0 WHERE twin<>0 AND (full='' OR full NOT IN (SELECT full FROM files GROUP BY full HAVING COUNT(*)>1))`)
	for _, g := range groups {
		sort.Slice(g, func(i, j int) bool { return better(g[i], g[j]) })
		for i, f := range g {
			twin := g[0].id
			if i == 0 {
				twin = 0
			}
			if f.twin != twin {
				e.exec(`UPDATE files SET twin=? WHERE id=?`, twin, f.id)
			}
		}
	}
}

// better decides which copy counts as the original: a good name first, then the older file, then the shorter path.
func better(a, b row) bool {
	rank := func(f row) int {
		s := stem(f.name)
		if f.state == "done" && classify.CopyStem(s) == s { // it already has its final name
			return int(classify.Good)
		}
		return int(classify.Check(s))
	}
	if x, y := rank(a), rank(b); x != y {
		return x < y
	}
	if a.twin != b.twin && (a.twin == 0 || b.twin == 0) { // stay with the earlier choice
		return a.twin == 0
	}
	if a.mtime != b.mtime {
		return a.mtime < b.mtime
	}
	if len(a.path) != len(b.path) {
		return len(a.path) < len(b.path)
	}
	return a.path < b.path
}
