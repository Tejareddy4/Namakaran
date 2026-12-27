package engine

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode"

	"beeruva/internal/ai"
	"beeruva/internal/classify"
	"beeruva/internal/extract"
	"beeruva/internal/sys"
)

// A file moves through these states. They are saved, so a pause, a shutdown or a crash never loses the place.
//
//	new   not looked at yet
//	wait  needs the AI
//	plan  has a suggested name; renamed at once if its folder is on automatic and Namakaran is sure
//	stuck no name could be found; the person can type one
//	ok    the name was fine already
//	done  renamed
//	keep  the person wants the old name, so it is never touched again
const pending = `('new','wait')`

// Run is the background loop. It sleeps until a watched folder changes, someone asks, or half an hour passes.
func (e *Engine) Run() {
	go e.watch()
	full := time.NewTicker(30 * time.Minute)
	defer full.Stop()
	soon := time.NewTicker(time.Minute)
	defer soon.Stop()
	e.round(true)
	for {
		select {
		case <-e.stop:
			return
		case <-e.wake:
			e.round(true)
		case <-full.C:
			e.round(true)
		case <-soon.C: // power or memory may be back
			if h, w := e.held(); h == "battery" || h == "memory" || w != "" {
				e.round(false)
			}
		}
	}
}

// watch asks for a new round a few seconds after files arrive or change.
func (e *Engine) watch() {
	news := make(chan struct{}, 1)
	var stop chan struct{}
	set := func() {
		if stop != nil {
			close(stop)
		}
		stop = make(chan struct{})
		for _, f := range e.Folders() {
			go sys.WatchTree(f.Path, f.Deep, stop, func(name string, added bool) {
				if name == "" || worthALook(name, added) {
					select {
					case news <- struct{}{}:
					default:
					}
				}
			})
		}
	}
	set()
	settle := time.NewTimer(time.Hour)
	settle.Stop()
	for {
		select {
		case <-e.stop:
			close(stop)
			return
		case <-e.rewatch:
			set()
		case <-news:
			settle.Reset(6 * time.Second) // wait for downloads and copies to finish
		case <-settle.C:
			e.Wake()
		}
	}
}

// worthALook leaves out changes in files and folders that the scan would skip anyway. A folder that is moved in is
// reported by its own name only, without the files in it.
func worthALook(name string, added bool) bool {
	dir, base := filepath.Split(name)
	for _, d := range strings.Split(filepath.ToSlash(strings.ToLower(dir)), "/") {
		if skipDirs[d] {
			return false
		}
	}
	return (renames(extOf(base)) || added && extOf(base) == "") && !strings.HasPrefix(base, "~$")
}

// Wake asks for a new round.
func (e *Engine) Wake() {
	select {
	case e.wake <- struct{}{}:
	default:
	}
}

// Look goes through the folders again because the person asked for it. Files without a name, and renames that Windows
// refused, get another try. It returns how many files that are, and the number Status.Looks has once this look is done.
func (e *Engine) Look() (again int64, looks int) {
	e.mu.Lock()
	if r, err := e.DB.Exec(`UPDATE files SET state='new',note='' WHERE state='stuck'`); err == nil {
		again, _ = r.RowsAffected()
	}
	e.DB.Exec(`UPDATE files SET note='' WHERE state='plan' AND note<>''`)
	e.mu.Unlock()
	e.prog.Lock()
	looks = e.prog.Looks + 1
	if e.prog.Phase == lookPhase { // that look began before the click
		looks++
	}
	e.prog.Unlock()
	e.Wake()
	return
}

const lookPhase = "Looking for files" // the screen knows this text

// Pause stops the background work after the current file, or carries on.
func (e *Engine) Pause(on bool) {
	v := ""
	if on {
		v = "1"
	}
	e.Set("paused", v)
	e.paused.Store(on)
	if !on {
		e.Wake()
	}
}

// Force names files now, even on battery or with little free memory.
func (e *Engine) Force() { e.force.Store(true); e.Pause(false) }

// held says why naming waits, and why learning does.
func (e *Engine) held() (naming, learning string) {
	e.prog.Lock()
	defer e.prog.Unlock()
	return e.prog.Hold, e.prog.Wait
}

func (e *Engine) hold(why string) { e.prog.Lock(); e.prog.Hold = why; e.prog.Unlock() }

// round does everything there is to do once: look for files, find copies, read, name.
func (e *Engine) round(look bool) {
	e.busy.Store(true)
	e.batch = 0
	defer func() {
		e.show("", 0, "")
		e.force.Store(false)
		e.busy.Store(false)
	}()
	e.hold("")
	e.nameAsked()
	if look {
		e.show(lookPhase, 0, "")
		n := e.scan()
		e.findCopies()
		e.prog.Lock()
		e.prog.New = n
		e.prog.Looks++
		e.prog.Unlock()
	}
	e.prog.Lock()
	e.prog.Done = 0
	e.prog.Unlock()
	e.renameSure() // left over from earlier, or from a folder just set to automatic
	e.readNew()
	e.nameCopies()
	e.askAI()
	e.nameCopies()
	e.learnAll()
	if e.askAgain.Load() {
		e.Questions()
	}
	e.setLast()
}

// halt reports whether the loop must stop between two files.
func (e *Engine) halt() bool {
	if e.paused.Load() {
		e.hold("paused")
		return true
	}
	return e.stopped() || e.rush.Load()
}

type row struct {
	id, size, mtime, twin                         int64
	path, dir, name, ext, kind, state, text, note string
	thumb                                         []byte
	asked                                         bool
}

const cols = `id,size,mtime,twin,path,dir,name,ext,kind,state,text,note,thumb,asked`

func (e *Engine) rows(where string, a ...any) []row {
	r, err := e.DB.Query(`SELECT `+cols+` FROM files WHERE `+where, a...)
	if err != nil {
		return nil
	}
	defer r.Close()
	var out []row
	for r.Next() {
		var f row
		if r.Scan(&f.id, &f.size, &f.mtime, &f.twin, &f.path, &f.dir, &f.name, &f.ext, &f.kind, &f.state, &f.text, &f.note, &f.thumb, &f.asked) == nil {
			out = append(out, f)
		}
	}
	return out
}

// next returns one waiting file, newest first, so a huge folder never sits in memory.
func (e *Engine) next(where string) (row, bool) {
	l := e.rows(where + ` ORDER BY mtime DESC,id LIMIT 1`)
	if len(l) == 0 {
		return row{}, false
	}
	return l[0], true
}

func stem(name string) string { return strings.TrimSuffix(name, filepath.Ext(name)) }

// readNew looks inside every new file and names the ones the rules recognise. No AI, so it is quick.
// Two files at a time when the laptop has room for it, because waiting for Windows to read a picture is most of the work.
func (e *Engine) readNew() {
	e.each(`state='new' AND twin=0 AND cloud=0`, func() bool { return !e.halt() }, func(f row) bool {
		e.show("Reading", f.id, f.name)
		e.readOne(f)
		e.renameSure()
		return true
	})
}

// each does something with every file that matches, newest first. do reports whether that worked, which must also take
// the file off the list; may is asked before each file.
func (e *Engine) each(where string, may func() bool, do func(row) bool) {
	lanes := 1
	if free := sys.FreeRAMMB(); runtime.NumCPU() >= 4 && free > 1200 && !sys.OnBattery() {
		lanes = extract.Lanes
	}
	var mu sync.Mutex
	taken := map[int64]bool{}
	take := func() (row, bool) {
		mu.Lock()
		defer mu.Unlock()
		for _, f := range e.rows(where+` ORDER BY mtime DESC,id LIMIT ?`, len(taken)+1) {
			if !taken[f.id] {
				taken[f.id] = true
				return f, true
			}
		}
		return row{}, false
	}
	var wg sync.WaitGroup
	for range lanes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for may() {
				f, ok := take()
				if !ok {
					return
				}
				if do(f) {
					mu.Lock()
					delete(taken, f.id)
					mu.Unlock()
				}
			}
		}()
	}
	wg.Wait()
}

func (e *Engine) readOne(f row) {
	s := stem(f.name)
	if classify.Check(s) == classify.Clean {
		e.plan(f, classify.CopyStem(s), "Took off the “copy” ending", "rules", true)
		return
	}
	v, note := e.open(&f)
	e.learn(f, v)
	r := e.identify(s, f.text)
	switch {
	case r.Score >= 72 && !classify.NeedsTitle(r.Type):
		e.plan(f, classify.DocName(r), "It "+lowerFirst(r.Why), "rules", true)
	case note != "":
		e.stuck(f, note)
	case letters(f.text) < 12 && len(f.thumb) == 0:
		e.stuck(f, "There is nothing in it to read")
	default:
		e.exec(`UPDATE files SET state='wait',text=?,thumb=? WHERE id=? AND state='new'`, f.text, extract.Shrink(f.thumb, aiSide), f.id)
	}
}

// open reads what is in a file into its row: the words and a picture. note says what went wrong.
func (e *Engine) open(f *row) (v extract.View, note string) {
	var err error
	switch {
	case f.kind == "image" || f.kind == "video":
		if v, err = e.look(f.path, f.kind); err != nil {
			note = "Windows could not open this " + map[string]string{"image": "picture", "video": "video"}[f.kind]
		}
		f.text, f.thumb = v.Text, v.Pic
	case extract.Readable[f.ext]:
		text, err := e.read.Text(f.path, f.ext, 6000)
		locked := err != nil && err.Error() == "password"
		if f.ext == "pdf" && !locked { // the picture is for the list; its words matter when the PDF is a scan
			var lookErr error
			v, lookErr = e.look(f.path, "pdf")
			if f.thumb = v.Pic; letters(text) < 12 {
				text = v.Text
			}
			if lookErr == nil {
				err = nil
			}
		}
		if f.text = text; locked {
			note = "Locked with a password"
		} else if err != nil {
			note = "This file could not be read"
		}
	default:
		note = "Old format that Namakaran cannot read"
	}
	return v, note
}

func lowerFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToLower(s[:1]) + s[1:]
}

func letters(s string) (n int) {
	for _, r := range s {
		if unicode.IsLetter(r) {
			n++
		}
	}
	return
}

const (
	needMB   = 900 // free memory wanted before the model is loaded; it uses about 1.2 GB, part of which Windows can take back
	listSide = 240 // pixels kept for the list on screen
	aiSide   = 384 // and for the AI that names a photo
)

// askAI names the files that the rules did not recognise, one at a time.
func (e *Engine) askAI() {
	e.prog.Lock()
	e.prog.Base, e.prog.Began = e.prog.Done, time.Now()
	e.prog.Unlock()
	bad := 0
	for !e.halt() && len(e.wake) == 0 { // a wake-up means newer files came in: start a fresh round
		f, ok := e.next(`state='wait' AND twin=0`)
		if !ok {
			return
		}
		if !e.ready() {
			e.hold("ai")
			return
		}
		if !e.force.Load() {
			if sys.OnBattery() {
				e.hold("battery")
				return
			}
			if free := sys.FreeRAMMB(); free > 0 && free < needMB && !e.AI.Running() {
				e.read.Rest()
			}
			if free := sys.FreeRAMMB(); free > 0 && free < needMB && !e.AI.Running() {
				e.hold("memory")
				return
			}
		}
		e.show("Naming", f.id, f.name)
		if err := e.askOne(f); err != nil {
			if e.stopped() {
				return
			}
			e.prog.Lock()
			e.prog.AIError = err.Error()
			e.prog.Unlock()
			if bad++; bad == 3 || errors.Is(err, ai.ErrStart) {
				e.hold("error")
				return
			}
			e.stuck(f, "The AI had trouble with this file")
			continue
		}
		bad = 0
		e.prog.Lock()
		e.prog.AIError = ""
		e.prog.Unlock()
		e.renameSure()
	}
}

// label finds a line such as "Name: Arjun Rao", which is on papers and hardly ever on signs.
var label = regexp.MustCompile(`(?m)^[ \t]*\p{L}[\p{L} ./]{1,30}:[ \t]*[\p{L}\d]`)

func (e *Engine) askOne(f row) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-e.stop:
			cancel()
		case <-ctx.Done():
		}
	}()
	s := stem(f.name)
	r := e.identify(s, f.text)
	enough := 40
	if (f.kind == "image" || f.kind == "video") && !label.MatchString(f.text) { // a few words on a shop sign do not make a photo a document
		enough = 120
	}
	if letters(f.text) >= enough {
		t, err := e.title(ctx, f.name, f.text)
		if err != nil {
			return err
		}
		if t != "" {
			e.plan(f, classify.TitleWithDate(t, classify.BestDate(f.text, s, false)), "Named from the words inside it", "ai", true)
			return nil
		}
	}
	if r.Score >= 60 {
		e.plan(f, classify.DocName(r), "It "+lowerFirst(r.Why), "rules", r.Score >= 72)
		return nil
	}
	if len(f.thumb) > 0 {
		t, err := e.see(ctx, f.thumb)
		if err != nil {
			return err
		}
		who := e.namesIn(f.id)
		if t = classify.CaptionName(t); t != "" && !classify.Unclear(t) || len(who) > 0 {
			t = classify.WithPeople(t, who)
			var day, town string
			e.DB.QueryRow(`SELECT day,place FROM files WHERE id=?`, f.id).Scan(&day, &town)
			if w := strings.Split(town, ", "); len(w) > 1 { // "Calangute, Goa, India"
				t += " in " + strings.Join(w[:len(w)-1], " ")
			}
			e.plan(f, classify.TitleWithDate(t, day), "Named from what it shows", "ai", true)
			return nil
		}
	}
	e.stuck(f, "Namakaran could not tell what this is")
	return nil
}

// plan saves a suggested name. The file itself is not touched here.
func (e *Engine) plan(f row, name, why, source string, sure bool) {
	name = classify.SafeName(name)
	if name == "" {
		e.stuck(f, "Namakaran could not tell what this is")
		return
	}
	if f.ext != "" {
		name += filepath.Ext(f.name)
	}
	if f.asked && classify.Check(stem(f.name)) == classify.Good { // it had a proper name, so the person decides
		sure = false
	}
	if freeName(filepath.Join(f.dir, name), f.path) == f.path { // already as good as it gets
		if f.asked {
			e.stuck(f, "Namakaran would give it the same name")
			return
		}
		e.finish(f, `state='ok'`)
		return
	}
	e.finish(f, `state='plan',newname=?,why=?,source=?,sure=?`, name, why, source, sure)
}

func (e *Engine) stuck(f row, note string) { e.finish(f, `state='stuck',note=?`, note) }

// finish ends the work on a file, unless the person was faster and already chose something.
func (e *Engine) finish(f row, set string, a ...any) {
	a = append(a, f.text, extract.Shrink(f.thumb, listSide), f.id)
	e.exec(`UPDATE files SET `+set+`,text=?,thumb=? WHERE id=? AND state IN `+pending, a...)
	e.prog.Lock()
	e.prog.Done++
	e.prog.Unlock()
}

// nameCopies gives exact copies the same name as the file they copy. The number at the end is added while renaming.
func (e *Engine) nameCopies() {
	for _, f := range e.rows(`state='new' AND twin<>0 AND cloud=0`) {
		if e.halt() {
			return
		}
		var name, state, newname string
		var thumb []byte
		if e.DB.QueryRow(`SELECT name,state,newname,thumb FROM files WHERE id=?`, f.twin).Scan(&name, &state, &newname, &thumb) != nil {
			e.exec(`UPDATE files SET twin=0 WHERE id=?`, f.id)
			continue
		}
		f.thumb = thumb
		switch state {
		case "ok", "done":
			e.plan(f, stem(name), "Exact copy of "+name, "copy", true)
		case "plan":
			e.plan(f, stem(newname), "Exact copy of "+name, "copy", false)
		case "keep":
			e.finish(f, `state='ok'`)
		case "stuck":
			e.stuck(f, "Exact copy of "+name)
		}
	}
	// A copy that waited for its original to be approved can go ahead now.
	e.exec(`UPDATE files SET sure=1,newname=(SELECT substr(o.name,1,length(o.name)-length(o.ext)-1)||'.'||files.ext FROM files o WHERE o.id=files.twin)
		WHERE state='plan' AND source='copy' AND sure=0 AND twin IN (SELECT id FROM files WHERE state='done')`)
	e.renameSure()
}

// renameSure renames what Namakaran is sure about, in folders where the person asked for that.
func (e *Engine) renameSure() {
	r, err := e.DB.Query(`SELECT f.id FROM files f LEFT JOIN folders d ON d.id=f.root WHERE f.state='plan' AND f.sure=1 AND f.note='' AND (d.auto=1 OR f.asked=1) ORDER BY f.twin<>0,f.id`)
	if err != nil {
		return
	}
	var list []Want
	for r.Next() {
		var w Want
		r.Scan(&w.ID)
		list = append(list, w)
	}
	r.Close()
	if len(list) > 0 {
		e.rename(list, &e.batch)
	}
}

// Setup downloads the model in the background.
func (e *Engine) Setup() {
	ctx, cancel := context.WithCancel(context.Background())
	e.prog.Lock()
	if e.prog.Cancel != nil {
		e.prog.Unlock()
		cancel()
		return
	}
	e.prog.Cancel, e.prog.Got, e.prog.Size, e.prog.AIError = cancel, 0, e.AI.Need(), ""
	e.prog.Unlock()
	go func() {
		err := e.AI.Setup(ctx, func(n int64) { e.prog.Lock(); e.prog.Got = n; e.prog.Unlock() })
		e.prog.Lock()
		if err != nil && ctx.Err() == nil {
			e.prog.AIError = err.Error()
		}
		e.prog.Cancel = nil
		e.prog.Unlock()
		cancel()
		if err == nil {
			e.Wake()
		}
	}()
}

// CancelSetup stops the download. What has arrived is kept for the next try.
func (e *Engine) CancelSetup() {
	e.prog.Lock()
	defer e.prog.Unlock()
	if e.prog.Cancel != nil {
		e.prog.Cancel()
	}
}

// Status is the state shown at the top of the screen.
type Status struct {
	Busy    bool   `json:"busy"`
	Phase   string `json:"phase"`
	ID      int64  `json:"id"`   // the file being worked on
	File    string `json:"file"` // its name
	Hold    string `json:"hold"` // why work is waiting: paused, ai, battery, memory or error
	Done    int    `json:"done"` // files finished in this round
	Left    int    `json:"left"` // files still to look at
	Seconds int    `json:"seconds"`
	Looks   int    `json:"looks"` // how often the folders were looked through since the start
	New     int    `json:"new"`   // files that the last look found new or changed
	Last    int64  `json:"last"`
	Files   int    `json:"files"`
	Renamed int    `json:"renamed"`
	Check   int    `json:"check"`
	Copies  int    `json:"copies"`
	Folders int    `json:"folders"`
	Same    int64  `json:"same"`  // pairs of people that may be one
	Learn   int    `json:"learn"` // files that the search does not know completely yet
	Wait    string `json:"wait"`  // why learning waits: battery, memory or error
	AI      struct {
		Ready   bool   `json:"ready"`
		Sees    bool   `json:"sees"` // photo search and people
		Loading bool   `json:"loading"`
		Got     int64  `json:"got"`
		Size    int64  `json:"size"`
		Error   string `json:"error"`
	} `json:"ai"`
}

// Status returns counts and progress.
func (e *Engine) Status() Status {
	s := Status{Busy: e.busy.Load()}
	s.AI.Ready, s.AI.Sees = e.ready(), e.sees()
	s.Same = e.questions.Load()
	var fresh int
	e.DB.QueryRow(`SELECT COUNT(*) FROM files WHERE ` + e.unlearned()).Scan(&s.Learn)
	e.DB.QueryRow(`SELECT COUNT(*),COALESCE(SUM(state IN ('new','wait') AND cloud=0),0),COALESCE(SUM(state='new' AND cloud=0),0),COALESCE(SUM(state IN ('plan','stuck')),0),COALESCE(SUM(twin<>0),0) FROM files`).
		Scan(&s.Files, &s.Left, &fresh, &s.Check, &s.Copies)
	e.DB.QueryRow(`SELECT COUNT(*) FROM moves WHERE state='done'`).Scan(&s.Renamed)
	e.DB.QueryRow(`SELECT COUNT(*) FROM folders`).Scan(&s.Folders)
	e.prog.Lock()
	defer e.prog.Unlock()
	p := &e.prog
	s.Phase, s.ID, s.File, s.Hold, s.Done, s.Last, s.Looks, s.New = p.Phase, p.ID, p.File, p.Hold, p.Done, p.Last, p.Looks, p.New
	s.Wait = p.Wait
	if e.paused.Load() {
		s.Hold = "paused"
	}
	switch n := p.Done - p.Base; {
	case s.Busy && s.Phase == "Reading": // a file that was read and now waits for the AI counts as progress here
		s.Done, s.Left = s.Done+s.Left-fresh, fresh
	case s.Busy && s.Phase == "Naming" && n >= 3:
		s.Seconds = int(time.Since(p.Began).Seconds() / float64(n) * float64(s.Left))
	}
	s.AI.Loading, s.AI.Got, s.AI.Size, s.AI.Error = p.Cancel != nil, p.Got, p.Size, p.AIError
	if p.Cancel == nil {
		s.AI.Size = e.AI.Need()
	}
	return s
}

// Item is one file on the screen.
type Item struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	New    string `json:"new"`
	Dir    string `json:"dir"`
	Kind   string `json:"kind"`
	State  string `json:"state"`
	Why    string `json:"why"`
	Source string `json:"source"`
	Sure   bool   `json:"sure"`
	Size   int64  `json:"size"`
	Thumb  bool   `json:"thumb"`
	Twin   int64  `json:"twin"`
	Of     string `json:"of"` // the file this one copies
}

// List returns files waiting for a decision ("check") or exact copies ("copies").
func (e *Engine) List(view string) []Item {
	where := `f.state IN ('plan','stuck') ORDER BY f.state,f.dir,f.newname`
	if view == "copies" {
		where = `f.twin<>0 ORDER BY f.twin,f.name`
	}
	out := []Item{}
	r, err := e.DB.Query(`SELECT f.id,f.name,f.newname,f.dir,f.kind,f.state,CASE WHEN f.note<>'' THEN f.note ELSE f.why END,f.source,f.sure,f.size,f.thumb IS NOT NULL,f.twin,COALESCE(o.path,'')
		FROM files f LEFT JOIN files o ON o.id=f.twin WHERE ` + where + ` LIMIT 2000`)
	if err != nil {
		return out
	}
	defer r.Close()
	for r.Next() {
		var i Item
		if r.Scan(&i.ID, &i.Name, &i.New, &i.Dir, &i.Kind, &i.State, &i.Why, &i.Source, &i.Sure, &i.Size, &i.Thumb, &i.Twin, &i.Of) == nil {
			out = append(out, i)
		}
	}
	return out
}

// Thumb returns the small picture of a file.
func (e *Engine) Thumb(id int64) []byte {
	var b []byte
	if err := e.DB.QueryRow(`SELECT thumb FROM files WHERE id=?`, id).Scan(&b); err != nil && err != sql.ErrNoRows {
		return nil
	}
	return b
}

// Path returns the location of an indexed file.
func (e *Engine) Path(id int64) (path string, ok bool) {
	ok = e.DB.QueryRow(`SELECT path FROM files WHERE id=?`, id).Scan(&path) == nil
	return
}
