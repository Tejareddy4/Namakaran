// Package engine indexes files, suggests names and folders, moves files safely and undoes moves.
package engine

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	_ "modernc.org/sqlite"

	"beeruva/internal/ai"
	"beeruva/internal/extract"
	"beeruva/internal/sys"
)

const schema = `
CREATE TABLE IF NOT EXISTS settings(k TEXT PRIMARY KEY, v TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS folders(id INTEGER PRIMARY KEY, path TEXT NOT NULL, key TEXT NOT NULL UNIQUE, deep INTEGER NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS files(
  id INTEGER PRIMARY KEY, path TEXT NOT NULL, key TEXT NOT NULL UNIQUE, dir TEXT NOT NULL, name TEXT NOT NULL, ext TEXT NOT NULL,
  kind TEXT NOT NULL DEFAULT '', size INTEGER NOT NULL, mtime INTEGER NOT NULL, loose INTEGER NOT NULL DEFAULT 0, cloud INTEGER NOT NULL DEFAULT 0,
  seen INTEGER NOT NULL DEFAULT 0, part TEXT NOT NULL DEFAULT '', full TEXT NOT NULL DEFAULT '',
  w INTEGER NOT NULL DEFAULT 0, h INTEGER NOT NULL DEFAULT 0, taken TEXT NOT NULL DEFAULT '', camera INTEGER NOT NULL DEFAULT 0, look INTEGER NOT NULL DEFAULT 0,
  readst INTEGER NOT NULL DEFAULT 0, note TEXT NOT NULL DEFAULT '', head TEXT NOT NULL DEFAULT '', type TEXT NOT NULL DEFAULT '',
  aist INTEGER NOT NULL DEFAULT 0, aititle TEXT NOT NULL DEFAULT '');
CREATE INDEX IF NOT EXISTS files_size ON files(size);
CREATE INDEX IF NOT EXISTS files_full ON files(full) WHERE full<>'';
CREATE TABLE IF NOT EXISTS plans(
  file INTEGER PRIMARY KEY, kind TEXT NOT NULL, folder TEXT NOT NULL, name TEXT NOT NULL, why TEXT NOT NULL, score INTEGER NOT NULL,
  source TEXT NOT NULL, twin INTEGER NOT NULL DEFAULT 0, edited INTEGER NOT NULL DEFAULT 0, skipped INTEGER NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS batches(id INTEGER PRIMARY KEY, at INTEGER NOT NULL, undone INTEGER NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS moves(id INTEGER PRIMARY KEY, batch INTEGER NOT NULL, src TEXT NOT NULL, dst TEXT NOT NULL, state TEXT NOT NULL, note TEXT NOT NULL DEFAULT '');
CREATE INDEX IF NOT EXISTS moves_batch ON moves(batch);
CREATE VIRTUAL TABLE IF NOT EXISTS fts USING fts5(name, body, tokenize="unicode61 remove_diacritics 2 categories 'L* N* Co Mn Mc'", prefix='2 3');
`

// DupFolder holds extra copies. Files in it are never suggested as the copy to keep.
const DupFolder = "_Duplicates"

// Engine is the app's core.
type Engine struct {
	DB   *sql.DB
	Dir  string
	AI   *ai.Engine
	read extract.Helper

	mu      sync.Mutex // one writer at a time: scan, apply or undo
	busy    atomic.Bool
	pause   atomic.Bool // set while the person is waiting on an apply or undo
	prog    progress
	wake    chan bool // true for a scan the person asked for
	aiNow   atomic.Bool
	dirty   chan struct{}
	rewatch chan struct{}
	stop    chan struct{}
}

type progress struct {
	sync.Mutex
	Phase       string
	Done, Total int
	Last        int64
	Skipped     int
	AIError     string
}

func (p *progress) set(phase string, done, total int) {
	p.Lock()
	p.Phase, p.Done, p.Total = phase, done, total
	p.Unlock()
}

// Open opens or creates the index in dir.
func Open(dir string) (*Engine, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	dsn := "file:" + strings.ReplaceAll(filepath.ToSlash(filepath.Join(dir, "index.db")), "?", "%3f") +
		"?_pragma=busy_timeout(8000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=cache_size(-3000)&_pragma=temp_store(FILE)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(3)
	db.SetMaxIdleConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, err
	}
	e := &Engine{DB: db, Dir: dir, AI: &ai.Engine{Dir: filepath.Join(dir, "ai")}, wake: make(chan bool, 1),
		dirty: make(chan struct{}, 1), rewatch: make(chan struct{}, 1), stop: make(chan struct{})}
	if h, err := os.UserHomeDir(); err == nil && e.Get("library", "") == "" {
		old := filepath.Join(h, "Sardu Library") // the app's first name; keep using that folder if it is there
		if st, err := os.Stat(old); err == nil && st.IsDir() {
			e.Set("library", old)
		}
	}
	e.recover()
	return e, nil
}

// Close stops helpers and closes the index.
func (e *Engine) Close() {
	close(e.stop)
	e.AI.Stop()
	e.read.Close()
	e.mu.Lock()
	defer e.mu.Unlock()
	e.DB.Close()
}

// Get reads a setting.
func (e *Engine) Get(k, def string) string {
	var v string
	if e.DB.QueryRow(`SELECT v FROM settings WHERE k=?`, k).Scan(&v) != nil {
		return def
	}
	return v
}

// Set saves a setting.
func (e *Engine) Set(k, v string) error {
	_, err := e.DB.Exec(`INSERT INTO settings(k,v) VALUES(?,?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, k, v)
	return err
}

// Library is the folder where sorted files go.
func (e *Engine) Library() string {
	h, _ := os.UserHomeDir()
	return e.Get("library", filepath.Join(h, "Beeruva Library"))
}

// InCloud reports whether a path sits in a folder that a sync app copies to the internet.
func InCloud(p string) bool {
	low := strings.ToLower(filepath.ToSlash(p))
	for _, n := range []string{"/onedrive", "/dropbox", "/google drive", "/my drive", "/icloud"} {
		if strings.Contains(low, n) {
			return true
		}
	}
	return false
}

// Folder is a watched folder.
type Folder struct {
	ID   int64  `json:"id"`
	Path string `json:"path"`
	Deep bool   `json:"deep"`
}

// Folders lists the watched folders.
func (e *Engine) Folders() []Folder {
	out := []Folder{}
	r, err := e.DB.Query(`SELECT id,path,deep FROM folders ORDER BY path`)
	if err != nil {
		return out
	}
	defer r.Close()
	for r.Next() {
		var f Folder
		if r.Scan(&f.ID, &f.Path, &f.Deep) == nil {
			out = append(out, f)
		}
	}
	return out
}

// AddFolder starts watching a folder.
func (e *Engine) AddFolder(p string) error {
	p = filepath.Clean(strings.TrimSpace(p))
	st, err := os.Stat(p)
	if err != nil || !st.IsDir() || !filepath.IsAbs(p) {
		return userErr("That folder was not found. Check the path and try again.")
	}
	if why := sys.ProtectedFolder(p); why != "" {
		return userErr(why)
	}
	if sys.Inside(p, e.Library()) {
		return userErr("That folder is part of your library, which is already covered.")
	}
	if sys.Inside(e.Dir, p) {
		return userErr("That folder holds Beeruva's own files.")
	}
	_, err = e.DB.Exec(`INSERT INTO folders(path,key) VALUES(?,?) ON CONFLICT(key) DO NOTHING`, p, sys.PathKey(p))
	e.changed()
	return err
}

// RemoveFolder stops watching a folder. No file is touched.
func (e *Engine) RemoveFolder(id int64) error {
	_, err := e.DB.Exec(`DELETE FROM folders WHERE id=?`, id)
	e.changed()
	return err
}

// SetDeep chooses whether files in subfolders should be sorted too.
func (e *Engine) SetDeep(id int64, deep bool) error {
	_, err := e.DB.Exec(`UPDATE folders SET deep=? WHERE id=?`, deep, id)
	e.changed()
	return err
}

func (e *Engine) changed() {
	select {
	case e.rewatch <- struct{}{}:
	default:
	}
	e.Scan(true)
}

type userErr string

func (u userErr) Error() string { return string(u) }

// IsUser reports whether an error message is meant for the person.
func IsUser(err error) bool { _, ok := err.(userErr); return ok }
