package engine

import (
	"os"
	"path/filepath"

	"beeruva/internal/classify"
	"beeruva/internal/sys"
)

// Ask names files that someone right-clicked, before everything else. They can be in any folder of the person's own.
// It reports whether all of them are files that Namakaran may rename.
func (e *Engine) Ask(paths []string) bool {
	n := 0
	for _, p := range paths {
		p = filepath.Clean(p)
		st, err := os.Lstat(p)
		if err != nil || !filepath.IsAbs(p) || !st.Mode().IsRegular() || !renames(extOf(p)) || sys.SystemFolder(p) || sys.Inside(p, e.Dir) {
			continue
		}
		state, note, cloud := "new", "", sys.CloudOnly(st)
		if cloud {
			state, note = "stuck", "It is only online. Open it once, so that Windows downloads it"
		}
		e.exec(`INSERT INTO files(path,key,root,dir,name,ext,kind,size,mtime,cloud,state,note,asked) VALUES(?,?,0,?,?,?,?,?,?,?,?,?,1)
			ON CONFLICT(key) DO UPDATE SET size=excluded.size,mtime=excluded.mtime,cloud=excluded.cloud,state=excluded.state,note=excluded.note,asked=1`,
			p, sys.PathKey(p), filepath.Dir(p), filepath.Base(p), extOf(p), classify.Kind(extOf(p)), st.Size(), st.ModTime().UnixNano(), cloud, state, note)
		n++
	}
	if n > 0 {
		e.rush.Store(true) // whatever runs now stops after its current file
		e.Wake()
	}
	return n == len(paths)
}

// nameAsked works on right-clicked files, also while Namakaran is paused or on battery: someone is waiting.
// If one of them needs a decision, the window opens.
func (e *Engine) nameAsked() {
	rush := e.rush.Swap(false)
	for !e.stopped() {
		f, ok := e.next(`asked=1 AND state='new'`)
		if !ok {
			break
		}
		e.show("Reading", f.id, f.name)
		e.readOne(f)
	}
	for !e.stopped() && e.ready() {
		f, ok := e.next(`asked=1 AND state='wait'`)
		if !ok {
			break
		}
		e.show("Naming", f.id, f.name)
		if e.askOne(f) != nil && !e.stopped() {
			e.stuck(f, "The AI had trouble with this file")
		}
	}
	e.renameSure()
	var open int
	e.DB.QueryRow(`SELECT COUNT(*) FROM files WHERE asked=1 AND state IN ('plan','stuck','wait')`).Scan(&open)
	e.exec(`UPDATE files SET asked=0 WHERE asked=1 AND state NOT IN ` + pending)
	if rush && open > 0 && e.Show != nil {
		e.Show("check")
	}
}
