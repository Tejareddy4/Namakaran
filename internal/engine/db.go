// Package engine watches folders, finds better names for badly named files, renames them in place and undoes renames.
package engine

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	_ "modernc.org/sqlite"

	"beeruva/internal/ai"
	"beeruva/internal/extract"
	"beeruva/internal/sys"
	"beeruva/internal/vision"
)

const schema = `
CREATE TABLE IF NOT EXISTS settings(k TEXT PRIMARY KEY, v TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS folders(id INTEGER PRIMARY KEY, path TEXT NOT NULL, key TEXT NOT NULL UNIQUE, deep INTEGER NOT NULL DEFAULT 0, auto INTEGER NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS files(
  id INTEGER PRIMARY KEY, path TEXT NOT NULL, key TEXT NOT NULL UNIQUE, root INTEGER NOT NULL, dir TEXT NOT NULL, name TEXT NOT NULL, ext TEXT NOT NULL,
  kind TEXT NOT NULL, size INTEGER NOT NULL, mtime INTEGER NOT NULL, cloud INTEGER NOT NULL DEFAULT 0, seen INTEGER NOT NULL DEFAULT 0, -- seen: only for versions before 2.4
  part TEXT NOT NULL DEFAULT '', full TEXT NOT NULL DEFAULT '', twin INTEGER NOT NULL DEFAULT 0,
  state TEXT NOT NULL, newname TEXT NOT NULL DEFAULT '', why TEXT NOT NULL DEFAULT '', source TEXT NOT NULL DEFAULT '', sure INTEGER NOT NULL DEFAULT 0,
  note TEXT NOT NULL DEFAULT '', text TEXT NOT NULL DEFAULT '', thumb BLOB);
CREATE INDEX IF NOT EXISTS files_size ON files(size);
CREATE INDEX IF NOT EXISTS files_state ON files(state, mtime);
CREATE INDEX IF NOT EXISTS files_path ON files(path);
CREATE INDEX IF NOT EXISTS files_full ON files(full) WHERE full<>'';
CREATE TABLE IF NOT EXISTS batches(id INTEGER PRIMARY KEY, at INTEGER NOT NULL, undone INTEGER NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS moves(id INTEGER PRIMARY KEY, batch INTEGER NOT NULL, src TEXT NOT NULL, dst TEXT NOT NULL, state TEXT NOT NULL, note TEXT NOT NULL DEFAULT '');
CREATE INDEX IF NOT EXISTS moves_batch ON moves(batch);
CREATE TABLE IF NOT EXISTS prints(file INTEGER PRIMARY KEY, print BLOB NOT NULL);
-- A person can have several rows, one for each look: with a beard, as a child.
CREATE TABLE IF NOT EXISTS people(id INTEGER PRIMARY KEY, name TEXT NOT NULL DEFAULT '', hide INTEGER NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS faces(id INTEGER PRIMARY KEY, file INTEGER NOT NULL, person INTEGER NOT NULL, size INTEGER NOT NULL, print BLOB NOT NULL, pic BLOB NOT NULL);
CREATE INDEX IF NOT EXISTS faces_file ON faces(file);
CREATE INDEX IF NOT EXISTS faces_person ON faces(person);
CREATE TABLE IF NOT EXISTS kinds(id INTEGER PRIMARY KEY, label TEXT NOT NULL, words TEXT NOT NULL);
`

// Added in version 3: what a file is, when and where it is from, and the index for the search box.
var added = []string{
	`ALTER TABLE files ADD COLUMN asked INTEGER NOT NULL DEFAULT 0`, // the person asked for this file with a right-click
	`ALTER TABLE files ADD COLUMN study INTEGER NOT NULL DEFAULT 0`, // 0 not looked at for the search, 1 its words, 2 its picture too
	`ALTER TABLE files ADD COLUMN type TEXT NOT NULL DEFAULT ''`,
	`ALTER TABLE files ADD COLUMN day TEXT NOT NULL DEFAULT ''`,
	`ALTER TABLE files ADD COLUMN since TEXT NOT NULL DEFAULT ''`, // valid from
	`ALTER TABLE files ADD COLUMN till TEXT NOT NULL DEFAULT ''`,  // valid until
	`ALTER TABLE files ADD COLUMN place TEXT NOT NULL DEFAULT ''`,
	`ALTER TABLE files ADD COLUMN about TEXT NOT NULL DEFAULT ''`, // more words to find it by
	`CREATE INDEX files_study ON files(study)`,
	`CREATE VIRTUAL TABLE find USING fts5(name, about, text, content='files', content_rowid='id', tokenize="unicode61 remove_diacritics 2 categories 'L* N* M* Co'")`,
	`CREATE TRIGGER find_add AFTER INSERT ON files BEGIN INSERT INTO find(rowid,name,about,text) VALUES(new.id,new.name,new.about,new.text); END`,
	`CREATE TRIGGER find_change AFTER UPDATE OF name,about,text ON files WHEN old.name<>new.name OR old.about<>new.about OR old.text<>new.text BEGIN
		INSERT INTO find(find,rowid,name,about,text) VALUES('delete',old.id,old.name,old.about,old.text);
		INSERT INTO find(rowid,name,about,text) VALUES(new.id,new.name,new.about,new.text); END`,
	`CREATE TRIGGER find_remove AFTER DELETE ON files BEGIN
		INSERT INTO find(find,rowid,name,about,text) VALUES('delete',old.id,old.name,old.about,old.text);
		DELETE FROM prints WHERE file=old.id; DELETE FROM faces WHERE file=old.id; END`,
	`INSERT INTO find(find) VALUES('rebuild')`,
	`PRAGMA user_version=3`,
}

// Added in version 4: a row in people is one group of faces, and who says which person it belongs to. Before, rows with
// the same name were one person. apart holds the pairs that the person called different.
var joined = []string{
	`ALTER TABLE people ADD COLUMN who INTEGER NOT NULL DEFAULT 0`,
	`UPDATE people SET who=COALESCE((SELECT MIN(q.id) FROM people q WHERE q.name<>'' AND q.name=people.name),id)`,
	`CREATE INDEX people_who ON people(who)`,
	`CREATE TABLE apart(a INTEGER NOT NULL, b INTEGER NOT NULL, PRIMARY KEY(a,b)) WITHOUT ROWID`,
	`PRAGMA user_version=4`,
}

// Engine is the app's core.
type Engine struct {
	DB   *sql.DB
	Dir  string
	AI   *ai.Engine
	read *extract.Reader

	// What the engine needs from outside, so tests can stand in for Windows and the model.
	look    func(path, kind string) (extract.View, error)
	sees    func() bool // the models for photo search are here
	photo   func(jpeg []byte, page bool) (vision.Sight, error)
	words   func(text string) ([]byte, error)
	ready   func() bool
	title   func(ctx context.Context, name, text string) (string, error)
	see     func(ctx context.Context, jpeg []byte) (string, error)
	recycle func(path string) error

	// Show opens the window on a view, when files that someone right-clicked need a decision.
	Show func(view string)

	mu        sync.Mutex // one writer at a time
	busy      atomic.Bool
	paused    atomic.Bool
	force     atomic.Bool
	rush      atomic.Bool       // someone right-clicked a file and waits for its name
	centres   map[int64]*centre // the average face of each person; nil until needed, guarded by mu
	askAgain  atomic.Bool       // faces or people changed since Questions looked
	questions atomic.Int64      // how many there are
	batch     int64             // history entry for the automatic renames of this round
	prog      progress
	wake      chan struct{}
	rewatch   chan struct{}
	stop      chan struct{}
}

type progress struct {
	sync.Mutex
	Phase, File, Hold string
	ID                int64
	Done              int
	Base              int // files finished before the AI phase began
	Began             time.Time
	Last              int64
	Looks, New        int
	AIError           string
	Got, Size         int64
	Wait              string             // why learning waits: battery, memory or error
	Cancel            context.CancelFunc // set while the model is being downloaded
}

func (e *Engine) show(phase string, id int64, file string) {
	e.prog.Lock()
	e.prog.Phase, e.prog.ID, e.prog.File = phase, id, file
	e.prog.Unlock()
}

func (e *Engine) setLast() { e.prog.Lock(); e.prog.Last = time.Now().Unix(); e.prog.Unlock() }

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
	if err := prepare(db); err != nil {
		db.Close()
		return nil, err
	}
	e := &Engine{DB: db, Dir: dir, AI: &ai.Engine{Dir: filepath.Join(dir, "ai")}, recycle: sys.Recycle,
		wake: make(chan struct{}, 1), rewatch: make(chan struct{}, 1), stop: make(chan struct{})}
	e.read = extract.NewReader(dir, e.AI.SearchDir())
	e.look, e.ready, e.title, e.see = e.read.Look, e.AI.Ready, e.AI.Title, e.AI.See
	e.sees, e.photo, e.words = e.AI.Sees, e.read.Photo, e.read.Words
	e.paused.Store(e.Get("paused") != "")
	e.askAgain.Store(true) // counts the questions in the first round
	e.recover()
	return e, nil
}

// prepare creates the tables. An index from version 1, which sorted files into folders, keeps its watched folders and
// its history, so old moves can still be undone. Those folders start with automatic renaming off.
func prepare(db *sql.DB) error {
	var version, old int
	db.QueryRow(`PRAGMA user_version`).Scan(&version)
	db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name='folders'`).Scan(&old)
	if version < 2 && old > 0 {
		for _, q := range []string{`DROP TABLE IF EXISTS files`, `DROP TABLE IF EXISTS plans`, `DROP TABLE IF EXISTS fts`, `ALTER TABLE folders ADD COLUMN auto INTEGER NOT NULL DEFAULT 0`} {
			if _, err := db.Exec(q); err != nil && !strings.Contains(err.Error(), "duplicate column") {
				return err
			}
		}
	}
	if _, err := db.Exec(schema); err != nil {
		return err
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for i, step := range [][]string{added, joined} {
		for _, q := range step {
			if version >= 3+i {
				break
			}
			if _, err := tx.Exec(q); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// Close stops helpers and closes the index.
func (e *Engine) Close() {
	close(e.stop)
	e.CancelSetup()
	e.AI.Stop()
	e.read.Close()
	e.mu.Lock()
	defer e.mu.Unlock()
	e.DB.Close()
}

func (e *Engine) stopped() bool {
	select {
	case <-e.stop:
		return true
	default:
		return false
	}
}

func (e *Engine) exec(q string, a ...any) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	_, err := e.DB.Exec(q, a...)
	return err
}

// Get reads a setting.
func (e *Engine) Get(k string) (v string) {
	e.DB.QueryRow(`SELECT v FROM settings WHERE k=?`, k).Scan(&v)
	return
}

// Set saves a setting.
func (e *Engine) Set(k, v string) error {
	return e.exec(`INSERT INTO settings(k,v) VALUES(?,?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, k, v)
}

// Folder is a watched folder.
type Folder struct {
	ID    int64  `json:"id"`
	Path  string `json:"path"`
	Deep  bool   `json:"deep"` // also the folders inside it
	Auto  bool   `json:"auto"` // rename without asking
	Files int    `json:"files"`
}

// Folders lists the watched folders.
func (e *Engine) Folders() []Folder {
	out := []Folder{}
	r, err := e.DB.Query(`SELECT id,path,deep,auto,(SELECT COUNT(*) FROM files WHERE root=folders.id) FROM folders ORDER BY path`)
	if err != nil {
		return out
	}
	defer r.Close()
	for r.Next() {
		var f Folder
		if r.Scan(&f.ID, &f.Path, &f.Deep, &f.Auto, &f.Files) == nil {
			out = append(out, f)
		}
	}
	return out
}

// AddFolder starts watching a folder.
func (e *Engine) AddFolder(p string, deep, auto bool) error {
	p = filepath.Clean(strings.TrimSpace(p))
	st, err := os.Stat(p)
	if err != nil || !st.IsDir() || !filepath.IsAbs(p) {
		return userErr("That folder was not found. Check the path and try again.")
	}
	if why := sys.ProtectedFolder(p); why != "" {
		return userErr(why)
	}
	if sys.Inside(e.Dir, p) {
		return userErr("That folder holds Namakaran's own files.")
	}
	err = e.exec(`INSERT INTO folders(path,key,deep,auto) VALUES(?,?,?,?) ON CONFLICT(key) DO UPDATE SET deep=excluded.deep, auto=excluded.auto`, p, sys.PathKey(p), deep, auto)
	e.changed()
	return err
}

// SetFolder changes how a folder is handled.
func (e *Engine) SetFolder(id int64, deep, auto bool) error {
	err := e.exec(`UPDATE folders SET deep=?,auto=? WHERE id=?`, deep, auto, id)
	e.changed()
	return err
}

// RemoveFolder stops watching a folder. No file is touched.
func (e *Engine) RemoveFolder(id int64) error {
	err := e.exec(`DELETE FROM folders WHERE id=?`, id)
	e.changed()
	return err
}

func (e *Engine) changed() {
	select {
	case e.rewatch <- struct{}{}:
	default:
	}
	e.Wake()
}

type userErr string

func (u userErr) Error() string { return string(u) }

// IsUser reports whether an error message is meant for the person.
func IsUser(err error) bool { _, ok := err.(userErr); return ok }
