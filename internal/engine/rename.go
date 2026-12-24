package engine

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"beeruva/internal/classify"
	"beeruva/internal/sys"
)

// Outcome reports what a rename, an undo or a clean-up did.
type Outcome struct {
	Moves  []int64  `json:"moves"` // for Undo
	Done   int      `json:"done"`
	Failed []string `json:"failed"`
}

func (o *Outcome) fail(name string, err error) {
	o.Failed = append(o.Failed, name+": "+plainErr(err))
}

// Want is a file to rename. An empty name means the suggested one.
type Want struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

var errChanged = errors.New("the file changed after Namakaran looked at it")

// Rename renames files where they are. The file's type (its ending) always stays the same.
func (e *Engine) Rename(list []Want) Outcome {
	var batch int64
	out := e.rename(list, &batch)
	if out.Done > 0 {
		e.Wake() // copies of these files may be waiting for the name
	}
	return out
}

func (e *Engine) rename(list []Want, batch *int64) Outcome {
	out := Outcome{Moves: []int64{}, Failed: []string{}}
	for _, w := range list {
		e.renameOne(w, batch, &out)
	}
	return out
}

func (e *Engine) renameOne(w Want, batch *int64, out *Outcome) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var path, ext, planned, state string
	var size, mtime int64
	if e.DB.QueryRow(`SELECT path,ext,newname,state,size,mtime FROM files WHERE id=?`, w.ID).Scan(&path, &ext, &planned, &state, &size, &mtime) != nil {
		return
	}
	typed := w.Name != ""
	if !typed {
		if w.Name = planned; planned == "" || state != "plan" { // already handled elsewhere
			return
		}
	}
	old := filepath.Base(path)
	if ext != "" && strings.EqualFold(extOf(w.Name), ext) {
		w.Name = stem(w.Name)
	}
	name := classify.SafeName(w.Name)
	if name == "" {
		out.fail(old, errors.New("a file needs a name"))
		return
	}
	dst := freeName(filepath.Join(filepath.Dir(path), name+filepath.Ext(path)), path)
	if dst == path {
		e.DB.Exec(`UPDATE files SET state='ok' WHERE id=?`, w.ID)
		return
	}
	var move int64
	err := func() error {
		st, err := os.Lstat(path)
		if err != nil {
			return errors.New("it is no longer there")
		}
		if st.Size() != size || st.ModTime().UnixNano() != mtime {
			return errChanged
		}
		// Written down first, so even a power cut in the middle can be undone.
		if *batch == 0 {
			r, err := e.DB.Exec(`INSERT INTO batches(at) VALUES(?)`, time.Now().Unix())
			if err != nil {
				return err
			}
			*batch, _ = r.LastInsertId()
		}
		r, err := e.DB.Exec(`INSERT INTO moves(batch,src,dst,state) VALUES(?,?,?,'planned')`, *batch, path, dst)
		if err != nil {
			return err
		}
		move, _ = r.LastInsertId()
		return sys.MoveNoReplace(path, dst)
	}()
	if err != nil {
		if move != 0 {
			e.DB.Exec(`DELETE FROM moves WHERE id=?`, move)
		}
		if errors.Is(err, errChanged) {
			e.Wake()
		}
		e.DB.Exec(`UPDATE files SET note=? WHERE id=?`, "Not renamed: "+plainErr(err), w.ID)
		out.fail(old, err)
		return
	}
	out.Done++
	out.Moves = append(out.Moves, move)
	e.DB.Exec(`UPDATE moves SET state='done' WHERE id=?`, move)
	e.relocate(w.ID, dst, "done")
	if typed {
		e.DB.Exec(`UPDATE files SET source='you',why='You chose this name' WHERE id=?`, w.ID)
	}
}

func (e *Engine) relocate(id int64, dst, state string) {
	e.DB.Exec(`DELETE FROM files WHERE key=? AND id<>?`, sys.PathKey(dst), id)
	e.DB.Exec(`UPDATE files SET path=?,key=?,dir=?,name=?,state=?,note='',seen=? WHERE id=?`, dst, sys.PathKey(dst), filepath.Dir(dst), filepath.Base(dst), state, time.Now().UnixNano(), id)
}

// Keep leaves files as they are for good, or puts them back on the list.
func (e *Engine) Keep(ids []int64, on bool) {
	state := "new"
	if on {
		state = "keep"
	}
	for _, id := range ids {
		e.exec(`UPDATE files SET state=?,note='' WHERE id=? AND state<>'done'`, state, id)
	}
	if !on {
		e.Wake()
	}
}

func plainErr(err error) string {
	switch {
	case errors.Is(err, fs.ErrPermission):
		return "Windows did not allow it, or another program is using it"
	case strings.Contains(err.Error(), "being used by another process"):
		return "another program is using it"
	case strings.Contains(err.Error(), "not enough space"), strings.Contains(err.Error(), "no space left"):
		return "the drive is full"
	}
	return err.Error()
}

// freeName adds " (2)" and so on until no other file has that name. self is the file being renamed.
func freeName(p, self string) string {
	ext := filepath.Ext(p)
	base := strings.TrimSuffix(p, ext)
	for i := 2; ; i++ {
		if _, err := os.Lstat(p); errors.Is(err, fs.ErrNotExist) || self != "" && sys.PathKey(p) == sys.PathKey(self) {
			return p
		}
		p = fmt.Sprintf("%s (%d)%s", base, i, ext)
	}
}

// moveFile never overwrites. Renames stay in one folder, but undoing a move made by version 1 can cross drives:
// then it copies, checks the copy byte for byte, and removes the original.
func moveFile(src, dst string) error {
	err := sys.MoveNoReplace(src, dst)
	if err == nil || !sys.IsOtherDrive(err) {
		return err
	}
	tmp := dst + ".beeruva-part"
	if err := copyFile(src, tmp); err != nil {
		os.Remove(tmp)
		return err
	}
	a, err1 := hashFile(src, 0)
	b, err2 := hashFile(tmp, 0)
	if err1 != nil || err2 != nil || a != b {
		os.Remove(tmp)
		return errors.New("the copy did not match, so nothing was changed")
	}
	if err := sys.MoveNoReplace(tmp, dst); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Remove(src); err != nil {
		os.Remove(dst)
		return err
	}
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	st, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Chtimes(dst, time.Now(), st.ModTime())
}

// Undo gives files their old names back. They are then left alone for good.
func (e *Engine) Undo(moves []int64) Outcome {
	out := Outcome{Moves: []int64{}, Failed: []string{}}
	e.mu.Lock()
	defer e.mu.Unlock()
	for i := len(moves) - 1; i >= 0; i-- { // newest first, so names free up in the right order
		var src, dst string
		if e.DB.QueryRow(`SELECT src,dst FROM moves WHERE id=? AND state='done'`, moves[i]).Scan(&src, &dst) != nil {
			continue
		}
		err := func() error {
			if _, err := os.Lstat(dst); err != nil {
				return errors.New("it was moved or renamed since")
			}
			if err := os.MkdirAll(filepath.Dir(src), 0o755); err != nil {
				return errors.New("its old folder could not be opened")
			}
			back := freeName(src, dst)
			if err := moveFile(dst, back); err != nil {
				return err
			}
			var id int64
			if e.DB.QueryRow(`SELECT id FROM files WHERE key=?`, sys.PathKey(dst)).Scan(&id) == nil {
				e.relocate(id, back, "keep")
			}
			return nil
		}()
		if err != nil {
			out.fail(filepath.Base(dst), err)
			continue
		}
		out.Done++
		e.DB.Exec(`UPDATE moves SET state='undone' WHERE id=?`, moves[i])
	}
	return out
}

// recover settles renames that were cut short by a crash or power cut.
func (e *Engine) recover() {
	rows, err := e.DB.Query(`SELECT id,src,dst FROM moves WHERE state='planned'`)
	if err != nil {
		return
	}
	type mv struct {
		id       int64
		src, dst string
	}
	var list []mv
	for rows.Next() {
		var m mv
		rows.Scan(&m.id, &m.src, &m.dst)
		list = append(list, m)
	}
	rows.Close()
	for _, m := range list {
		_, s := os.Lstat(m.src)
		_, d := os.Lstat(m.dst)
		if s != nil && d == nil {
			e.DB.Exec(`UPDATE moves SET state='done' WHERE id=?`, m.id)
			var id int64
			if e.DB.QueryRow(`SELECT id FROM files WHERE key=?`, sys.PathKey(m.src)).Scan(&id) == nil {
				e.relocate(id, m.dst, "done")
			}
		} else {
			e.DB.Exec(`DELETE FROM moves WHERE id=?`, m.id)
		}
	}
}

// Recycle sends exact copies to the Recycle Bin. Each one is compared with its original again, byte for byte, right before.
func (e *Engine) Recycle(ids []int64) Outcome {
	out := Outcome{Moves: []int64{}, Failed: []string{}}
	for _, id := range ids {
		var path, keep string
		if e.DB.QueryRow(`SELECT f.path,o.path FROM files f JOIN files o ON o.id=f.twin WHERE f.id=?`, id).Scan(&path, &keep) != nil {
			continue
		}
		a, err1 := hashFile(path, 0)
		b, err2 := hashFile(keep, 0)
		if err1 != nil || err2 != nil || a != b || sys.PathKey(path) == sys.PathKey(keep) {
			out.fail(filepath.Base(path), errors.New("it is no longer the same as "+filepath.Base(keep)))
			continue
		}
		if err := e.recycle(path); err != nil {
			out.fail(filepath.Base(path), err)
			continue
		}
		out.Done++
		e.exec(`DELETE FROM files WHERE id=?`, id)
	}
	return out
}

// Past is one rename in the history.
type Past struct {
	ID    int64  `json:"id"`
	Batch int64  `json:"batch"`
	At    int64  `json:"at"`
	Old   string `json:"old"`
	New   string `json:"new"`
	Dir   string `json:"dir"`
	From  string `json:"from"` // the old folder, only for moves made by version 1
	State string `json:"state"`
	File  int64  `json:"file"`
	Kind  string `json:"kind"`
	Why   string `json:"why"`
	By    string `json:"by"`
	Thumb bool   `json:"thumb"`
	Count int    `json:"count"` // renames of the same round that can still be undone
}

// Batch lists the renames of one round that can still be undone, oldest first.
func (e *Engine) Batch(id int64) (out []int64) {
	r, err := e.DB.Query(`SELECT id FROM moves WHERE batch=? AND state='done' ORDER BY id`, id)
	if err != nil {
		return nil
	}
	defer r.Close()
	for r.Next() {
		var m int64
		if r.Scan(&m) == nil {
			out = append(out, m)
		}
	}
	return
}

// History lists renames, newest first.
func (e *Engine) History(before int64) []Past {
	out := []Past{}
	if before <= 0 {
		before = 1 << 62
	}
	r, err := e.DB.Query(`SELECT m.id,m.batch,b.at,m.src,m.dst,m.state,COALESCE(f.id,0),COALESCE(f.kind,''),COALESCE(f.why,''),COALESCE(f.source,''),f.thumb IS NOT NULL,
		(SELECT COUNT(*) FROM moves x WHERE x.batch=m.batch AND x.state='done')
		FROM moves m JOIN batches b ON b.id=m.batch LEFT JOIN files f ON f.path=m.dst WHERE m.state IN ('done','undone') AND m.id<? ORDER BY m.id DESC LIMIT 200`, before)
	if err != nil {
		return out
	}
	defer r.Close()
	for r.Next() {
		var p Past
		var src, dst string
		if r.Scan(&p.ID, &p.Batch, &p.At, &src, &dst, &p.State, &p.File, &p.Kind, &p.Why, &p.By, &p.Thumb, &p.Count) != nil {
			continue
		}
		p.Old, p.New, p.Dir = filepath.Base(src), filepath.Base(dst), filepath.Dir(dst)
		if d := filepath.Dir(src); sys.PathKey(d) != sys.PathKey(p.Dir) {
			p.From = d
		}
		if p.Kind == "" {
			p.Kind = classify.Kind(extOf(dst))
		}
		out = append(out, p)
	}
	return out
}
