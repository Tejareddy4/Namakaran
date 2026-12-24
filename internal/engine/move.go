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

// Outcome reports what a move or an undo did.
type Outcome struct {
	Batch  int64    `json:"batch"`
	Done   int      `json:"done"`
	Failed []string `json:"failed"`
}

// hold stops background work while the person waits.
func (e *Engine) hold() func() { e.pause.Store(true); return func() { e.pause.Store(false) } }

// Apply moves the chosen files. The plan is written down first, so even a power cut can be undone.
func (e *Engine) Apply(ids []int64) (Outcome, error) {
	defer e.hold()()
	out := Outcome{Failed: []string{}}
	lib := e.Library()
	if err := os.MkdirAll(lib, 0o755); err != nil {
		return out, userErr("The library folder could not be created. Pick another one in Settings.")
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	type item struct {
		file, size, mtime, move int64
		src, dst                string
	}
	var items []item
	taken := map[string]bool{}
	for _, id := range ids {
		var it item
		var folder, name string
		if e.DB.QueryRow(`SELECT f.id,f.size,f.mtime,f.path,p.folder,p.name FROM plans p JOIN files f ON f.id=p.file WHERE f.id=? AND p.skipped=0`, id).
			Scan(&it.file, &it.size, &it.mtime, &it.src, &folder, &name) != nil {
			continue
		}
		dir := filepath.Join(lib, filepath.FromSlash(classify.SafeFolder(folder)))
		if !sys.Inside(dir, lib) {
			continue
		}
		it.dst = freeName(filepath.Join(dir, classify.SafeName(name)), taken)
		taken[sys.PathKey(it.dst)] = true
		items = append(items, it)
	}
	if len(items) == 0 {
		return out, nil
	}
	tx, err := e.DB.Begin()
	if err != nil {
		return out, err
	}
	r, err := tx.Exec(`INSERT INTO batches(at) VALUES(?)`, time.Now().Unix())
	if err != nil {
		tx.Rollback()
		return out, err
	}
	out.Batch, _ = r.LastInsertId()
	for i := range items {
		r, err := tx.Exec(`INSERT INTO moves(batch,src,dst,state) VALUES(?,?,?,'planned')`, out.Batch, items[i].src, items[i].dst)
		if err != nil {
			tx.Rollback()
			return out, err
		}
		items[i].move, _ = r.LastInsertId()
	}
	if err := tx.Commit(); err != nil {
		return out, err
	}
	for _, it := range items {
		err := func() error {
			st, err := os.Lstat(it.src)
			if err != nil {
				return errors.New("it is no longer there")
			}
			if st.Size() != it.size || st.ModTime().UnixNano() != it.mtime {
				return errChanged
			}
			if err := os.MkdirAll(filepath.Dir(it.dst), 0o755); err != nil {
				return errors.New("the folder could not be created")
			}
			return moveFile(it.src, it.dst)
		}()
		if err != nil {
			e.DB.Exec(`UPDATE moves SET state='failed',note=? WHERE id=?`, plainErr(err), it.move)
			out.Failed = append(out.Failed, filepath.Base(it.src)+": "+plainErr(err))
			continue
		}
		out.Done++
		e.DB.Exec(`UPDATE moves SET state='done' WHERE id=?`, it.move)
		e.relocate(it.file, it.dst, false)
		e.DB.Exec(`DELETE FROM plans WHERE file=?`, it.file)
	}
	if out.Done == 0 {
		e.DB.Exec(`DELETE FROM moves WHERE batch=?`, out.Batch)
		e.DB.Exec(`DELETE FROM batches WHERE id=?`, out.Batch)
		out.Batch = 0
	}
	return out, nil
}

func (e *Engine) relocate(id int64, dst string, loose bool) {
	name := filepath.Base(dst)
	e.DB.Exec(`UPDATE files SET path=?,key=?,dir=?,name=?,loose=?,seen=? WHERE id=?`, dst, sys.PathKey(dst), filepath.Dir(dst), name, loose, time.Now().UnixNano(), id)
	e.DB.Exec(`UPDATE fts SET name=? WHERE rowid=?`, searchName(dst, e.Library()), id)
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

// freeName adds " (2)" and so on until no file has that name.
func freeName(p string, taken map[string]bool) string {
	ext := filepath.Ext(p)
	base := strings.TrimSuffix(p, ext)
	for i := 2; ; i++ {
		if _, err := os.Lstat(p); errors.Is(err, fs.ErrNotExist) && !taken[sys.PathKey(p)] {
			return p
		}
		p = fmt.Sprintf("%s (%d)%s", base, i, ext)
	}
}

// moveFile never overwrites. Across drives it copies, checks the copy byte for byte, then removes the original.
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

// Undo puts every file of a batch back where it came from, with its old name.
func (e *Engine) Undo(batch int64) (Outcome, error) {
	defer e.hold()()
	out := Outcome{Batch: batch, Failed: []string{}}
	e.mu.Lock()
	defer e.mu.Unlock()
	rows, err := e.DB.Query(`SELECT id,src,dst FROM moves WHERE batch=? AND state='done' ORDER BY id DESC`, batch)
	if err != nil {
		return out, err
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
	if len(list) == 0 {
		return out, userErr("There is nothing left to undo here.")
	}
	lib := e.Library()
	roots := e.Folders()
	for _, m := range list {
		err := func() error {
			if _, err := os.Lstat(m.dst); err != nil {
				return errors.New("it was moved or renamed since")
			}
			if err := os.MkdirAll(filepath.Dir(m.src), 0o755); err != nil {
				return errors.New("its old folder could not be opened")
			}
			back := freeName(m.src, nil)
			if err := moveFile(m.dst, back); err != nil {
				return err
			}
			var id int64
			if e.DB.QueryRow(`SELECT id FROM files WHERE key=?`, sys.PathKey(m.dst)).Scan(&id) == nil {
				loose := false
				for _, f := range roots {
					loose = loose || sys.PathKey(filepath.Dir(back)) == sys.PathKey(f.Path) || f.Deep && sys.Inside(back, f.Path)
				}
				e.relocate(id, back, loose)
			}
			return nil
		}()
		if err != nil {
			out.Failed = append(out.Failed, filepath.Base(m.dst)+": "+plainErr(err))
			continue
		}
		out.Done++
		e.DB.Exec(`UPDATE moves SET state='undone' WHERE id=?`, m.id)
		for d := filepath.Dir(m.dst); sys.Inside(d, lib) && sys.PathKey(d) != sys.PathKey(lib); d = filepath.Dir(d) {
			if os.Remove(d) != nil { // only removes folders that are empty
				break
			}
		}
	}
	if len(out.Failed) == 0 {
		e.DB.Exec(`UPDATE batches SET undone=1 WHERE id=?`, batch)
	}
	e.Scan(true)
	return out, nil
}

// recover settles moves that were cut short by a crash or power cut.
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
		os.Remove(m.dst + ".beeruva-part")
		if s != nil && d == nil {
			e.DB.Exec(`UPDATE moves SET state='done' WHERE id=?`, m.id)
		} else {
			e.DB.Exec(`UPDATE moves SET state='failed',note='Beeruva was closed before this file was moved' WHERE id=?`, m.id)
		}
	}
}

// Batch is one entry in the history.
type Batch struct {
	ID    int64  `json:"id"`
	At    int64  `json:"at"`
	Moved int    `json:"moved"`
	Back  int    `json:"back"`
	Items []Move `json:"items"`
}

// Move is one moved file.
type Move struct {
	From  string `json:"from"`
	To    string `json:"to"`
	State string `json:"state"`
	Note  string `json:"note"`
}

// History lists past moves, newest first.
func (e *Engine) History() []Batch {
	out := []Batch{}
	r, err := e.DB.Query(`SELECT b.id,b.at,SUM(m.state IN ('done','undone')),SUM(m.state='undone') FROM batches b JOIN moves m ON m.batch=b.id GROUP BY b.id ORDER BY b.id DESC LIMIT 60`)
	if err != nil {
		return out
	}
	for r.Next() {
		var b Batch
		r.Scan(&b.ID, &b.At, &b.Moved, &b.Back)
		out = append(out, b)
	}
	r.Close()
	for i := range out {
		out[i].Items = []Move{}
		r, err := e.DB.Query(`SELECT src,dst,state,note FROM moves WHERE batch=? ORDER BY id LIMIT 200`, out[i].ID)
		if err != nil {
			continue
		}
		for r.Next() {
			var m Move
			r.Scan(&m.From, &m.To, &m.State, &m.Note)
			out[i].Items = append(out[i].Items, m)
		}
		r.Close()
	}
	return out
}
