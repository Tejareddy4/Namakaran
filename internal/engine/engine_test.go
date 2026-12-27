package engine

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"beeruva/internal/extract"
	"beeruva/internal/sys"
)

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "worker" { // the engine starts itself as a helper
		extract.RunWorker()
		return
	}
	os.Exit(m.Run())
}

const invoice = "Tax Invoice\nSold By: Kaveri Stores\nInvoice No: 12\nInvoice Date: 04/12/2026\n"
const aadhaar = "Government of India\nRavi Kumar Sample\nDOB: 14/02/1995\nMALE\n0000 1111 2222"

var pic = func() []byte {
	var b bytes.Buffer
	jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, 40, 30)), nil)
	return b.Bytes()
}()

// setup makes a folder with files. Pictures "contain" their own bytes: words after "text:" can be read, words after
// "shows:" are what the pretend AI sees.
func setup(t *testing.T, auto bool, files map[string]string) (*Engine, string) {
	t.Helper()
	base := t.TempDir()
	in := filepath.Join(base, "in")
	os.MkdirAll(in, 0o755)
	at := time.Now().Add(-time.Hour)
	var names []string
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		p := filepath.Join(in, n)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(files[n]), 0o644)
		at = at.Add(time.Second)
		os.Chtimes(p, at, at)
	}
	e, err := Open(filepath.Join(base, "data"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	e.force.Store(true)
	e.ready = func() bool { return true }
	e.sees = func() bool { return false }
	e.look = func(p, kind string) (extract.View, error) {
		b, err := os.ReadFile(p)
		if err != nil || bytes.HasPrefix(b, []byte("broken")) {
			return extract.View{}, errors.New("broken")
		}
		text, ok := strings.CutPrefix(string(b), "text:")
		if !ok {
			text = ""
		}
		return extract.View{Text: text, Pic: pic}, nil
	}
	e.see = func(context.Context, []byte) (string, error) {
		id, _ := e.showing()
		p, _ := e.Path(id)
		b, _ := os.ReadFile(p)
		return strings.TrimPrefix(string(b), "shows:"), nil
	}
	e.title = func(context.Context, string, string) (string, error) { return "Borewell repair request", nil }
	e.recycle = os.Remove
	// Straight into the index: Go's temporary folder is one that Namakaran refuses to touch.
	e.DB.Exec(`INSERT INTO folders(path,key,deep,auto) VALUES(?,?,1,?)`, in, sys.PathKey(in), auto)
	e.round(true)
	return e, in
}

func (e *Engine) showing() (int64, string) {
	e.prog.Lock()
	defer e.prog.Unlock()
	return e.prog.ID, e.prog.File
}

func names(dir string) string {
	var out []string
	filepath.Walk(dir, func(p string, i os.FileInfo, err error) error {
		if err == nil && !i.IsDir() {
			rel, _ := filepath.Rel(dir, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(out)
	return strings.Join(out, "|")
}

func snapshot(dir string) string {
	s := ""
	for _, n := range strings.Split(names(dir), "|") {
		b, _ := os.ReadFile(filepath.Join(dir, n))
		st, _ := os.Stat(filepath.Join(dir, n))
		s += fmt.Sprintln(n, st.ModTime().UnixNano(), string(b))
	}
	return s
}

func want(t *testing.T, dir string, list ...string) {
	t.Helper()
	sort.Strings(list)
	if got := names(dir); got != strings.Join(list, "|") {
		t.Fatalf("got\n  %s\nwant\n  %s", strings.ReplaceAll(got, "|", "\n  "), strings.Join(list, "\n  "))
	}
}

func moves(e *Engine) (out []int64) {
	for _, p := range e.History(0) {
		if p.State == "done" {
			out = append(out, p.ID)
		}
	}
	return
}

var messy = map[string]string{
	"aadhar 1.jpg": "text:" + aadhaar, "aadhar 2.jpg": "text:" + strings.Replace(aadhaar, "Ravi Kumar", "Lakshmi Devi", 1),
	"aadhar 1 - Copy.jpg": "text:" + aadhaar, "aadhar 1 - Copy - Copy.jpg": "text:" + aadhaar,
	"download (3).txt": invoice, "IMG_20260512_101112.jpg": "shows:A brown cow rests on a grassy hill.", "sub/VID-20260601-WA0001.mp4": "shows:Children playing cricket",
	"scan0001.txt": "Respected sir, please repair the borewell in our village as soon as possible", "Trip to Goa - Copy.jpg": "shows:Beach", "Teja Resume 2026.txt": "Career objective", "photo.zip": "zip",
}

func TestAutomaticRenamingThenUndo(t *testing.T) {
	t.Parallel()
	e, in := setup(t, true, messy)
	want(t, in, "Ravi Kumar Sample Aadhaar Card.jpg", "Ravi Kumar Sample Aadhaar Card (2).jpg", "Ravi Kumar Sample Aadhaar Card (3).jpg", "Lakshmi Devi Sample Aadhaar Card.jpg",
		"Kaveri Stores Invoice 2026-12-04.txt", "Brown cow rests on grassy hill 2026-05-12.jpg", "sub/Children playing cricket 2026-06-01.mp4",
		"Borewell repair request.txt", "Trip to Goa.jpg", "Teja Resume 2026.txt", "photo.zip")
	if s := e.Status(); s.Renamed != 9 || s.Left != 0 || s.Check != 0 || s.Copies != 2 {
		t.Errorf("%+v", s)
	}
	before := names(in)
	e.round(true) // a second look must not change a thing
	if names(in) != before {
		t.Fatalf("renamed again: %s", names(in))
	}
	if out := e.Undo(moves(e)); out.Done != 9 || len(out.Failed) != 0 {
		t.Fatalf("%+v", out)
	}
	var old []string
	for n := range messy {
		old = append(old, n)
	}
	want(t, in, old...)
	e.round(true) // undone means: leave it alone
	want(t, in, old...)
}

func TestNothingIsRenamedWithoutApproval(t *testing.T) {
	t.Parallel()
	e, in := setup(t, false, messy)
	before := snapshot(in)
	list := e.List("check")
	if len(list) != 9 || len(moves(e)) != 0 {
		t.Fatalf("%d suggestions, %d renames", len(list), len(moves(e)))
	}
	e.Keep([]int64{list[0].ID}, true)
	var w []Want
	for _, i := range list[1:] {
		w = append(w, Want{ID: i.ID})
	}
	if snapshot(in) != before {
		t.Fatal("a file changed before anything was approved")
	}
	if out := e.Rename(w); out.Done != 8 || len(out.Failed) != 0 {
		t.Fatalf("%+v", out)
	}
	if out := e.Undo(moves(e)); out.Done != 8 || snapshot(in) != before {
		t.Fatalf("undo did not restore everything: %+v", out)
	}
}

func TestChangedMissingAndLockedOutNamesAreSafe(t *testing.T) {
	t.Parallel()
	e, in := setup(t, false, map[string]string{"download.txt": invoice, "doc.txt": invoice + "b", "Kaveri Stores Invoice 2026-12-04.txt": "precious"})
	os.WriteFile(filepath.Join(in, "download.txt"), []byte("edited after the scan"), 0o644)
	var w []Want
	for _, i := range e.List("check") {
		w = append(w, Want{ID: i.ID})
	}
	out := e.Rename(w)
	if out.Done != 1 || len(out.Failed) != 1 {
		t.Fatalf("%+v", out)
	}
	want(t, in, "download.txt", "Kaveri Stores Invoice 2026-12-04.txt", "Kaveri Stores Invoice 2026-12-04 (2).txt")
	if b, _ := os.ReadFile(filepath.Join(in, "Kaveri Stores Invoice 2026-12-04.txt")); string(b) != "precious" {
		t.Fatal("an existing file was overwritten")
	}
	os.WriteFile(filepath.Join(in, "doc.txt"), []byte("newer"), 0o644) // the old name is taken again
	e.Undo(moves(e))
	want(t, in, "download.txt", "Kaveri Stores Invoice 2026-12-04.txt", "doc.txt", "doc (2).txt")
}

func TestTypedNamesStayInTheFolderAndKeepTheirType(t *testing.T) {
	t.Parallel()
	e, in := setup(t, false, map[string]string{"scan.jpg": "broken"})
	i := e.List("check")[0]
	if i.State != "stuck" || i.Why == "" {
		t.Fatalf("%+v", i)
	}
	if out := e.Rename([]Want{{i.ID, `..\..\evil:name?.exe`}}); out.Done != 1 {
		t.Fatalf("%+v", out)
	}
	want(t, in, "evil name .exe.jpg")
	if out := e.Rename([]Want{{i.ID, "Amma birthday.jpg"}}); out.Done != 1 {
		t.Fatalf("%+v", out)
	}
	want(t, in, "Amma birthday.jpg")
}

func TestWaitsForTheAIAndForPause(t *testing.T) {
	t.Parallel()
	e, in := setup(t, true, map[string]string{"a1.txt": invoice})
	e.ready = func() bool { return false }
	os.WriteFile(filepath.Join(in, "IMG_1.jpg"), []byte("shows:Red car"), 0o644)
	os.WriteFile(filepath.Join(in, "IMG_2.jpg"), []byte("text:"+aadhaar), 0o644)
	e.round(true)
	want(t, in, "Kaveri Stores Invoice 2026-12-04.txt", "IMG_1.jpg", "Ravi Kumar Sample Aadhaar Card.jpg") // rules work without the AI
	if s := e.Status(); s.Hold != "ai" || s.Left != 1 {
		t.Fatalf("%+v", s)
	}
	e.ready = func() bool { return true }
	e.paused.Store(true)
	e.force.Store(true)
	e.round(false)
	want(t, in, "Kaveri Stores Invoice 2026-12-04.txt", "IMG_1.jpg", "Ravi Kumar Sample Aadhaar Card.jpg")
	e.paused.Store(false)
	e.force.Store(true)
	e.round(false)
	want(t, in, "Kaveri Stores Invoice 2026-12-04.txt", "Red car.jpg", "Ravi Kumar Sample Aadhaar Card.jpg")
}

func TestOneBadFileDoesNotBlockTheRest(t *testing.T) {
	t.Parallel()
	e, in := setup(t, true, nil)
	e.see = func(context.Context, []byte) (string, error) {
		if _, f := e.showing(); f == "IMG_2.jpg" {
			return "", errors.New("bad picture")
		}
		return "Red car", nil
	}
	for i := 1; i < 4; i++ {
		os.WriteFile(filepath.Join(in, fmt.Sprintf("IMG_%d.jpg", i)), []byte(fmt.Sprint("shows:", i)), 0o644)
	}
	e.force.Store(true)
	e.round(true)
	want(t, in, "IMG_2.jpg", "Red car.jpg", "Red car (2).jpg")
}

func TestCrashDuringRenameCanBeUndone(t *testing.T) {
	t.Parallel()
	e, in := setup(t, false, map[string]string{"a.txt": "one", "b.txt": "two"})
	e.DB.Exec(`INSERT INTO batches(id,at) VALUES(7,1)`) // the state a power cut would leave: written down, one done
	for _, n := range []string{"a", "b"} {
		e.DB.Exec(`INSERT INTO moves(batch,src,dst,state) VALUES(7,?,?,'planned')`, filepath.Join(in, n+".txt"), filepath.Join(in, n+" new.txt"))
	}
	os.Rename(filepath.Join(in, "a.txt"), filepath.Join(in, "a new.txt"))
	e.recover()
	if out := e.Undo(moves(e)); out.Done != 1 {
		t.Fatalf("%+v", out)
	}
	want(t, in, "a.txt", "b.txt")
}

func TestLeavesProjectsProgramsAndDownloadsAlone(t *testing.T) {
	t.Parallel()
	e, _ := setup(t, true, map[string]string{"site/package.json": "{}", "site/img1.jpg": "shows:x", "web/index.html": "x", "web/1.png": "shows:x", "tool/run.exe": "x", "tool/lib.dll": "x", "tool/1.jpg": "shows:x",
		"film.mp4.crdownload": "x", ".hidden.jpg": "x", "~$open.docx": "x", "data.csv": "x"})
	if n := e.Status().Files; n != 0 {
		t.Fatalf("%d files indexed", n)
	}
}

func TestOnlyTrueCopiesAreRecycled(t *testing.T) {
	t.Parallel()
	e, in := setup(t, true, map[string]string{"Trip.jpg": "shows:Same picture", "Trip - Copy.jpg": "shows:Same picture", "Trip - Copy (2).jpg": "shows:Same picture"})
	l := e.List("copies")
	if len(l) != 2 || filepath.Base(l[0].Of) != "Trip.jpg" {
		t.Fatalf("%+v", l)
	}
	os.WriteFile(filepath.Join(in, l[0].Name), []byte("shows:Edited since"), 0o644)
	if out := e.Recycle([]int64{l[0].ID, l[1].ID}); out.Done != 1 || len(out.Failed) != 1 {
		t.Fatalf("%+v", out)
	}
	want(t, in, "Trip.jpg", l[0].Name)
}

func TestVersion1HistoryAndFoldersCarryOver(t *testing.T) {
	dir := t.TempDir()
	db, _ := sql.Open("sqlite", "file:"+filepath.ToSlash(filepath.Join(dir, "index.db")))
	for _, q := range []string{`CREATE TABLE folders(id INTEGER PRIMARY KEY, path TEXT NOT NULL, key TEXT NOT NULL UNIQUE, deep INTEGER NOT NULL DEFAULT 0)`, `CREATE TABLE files(id INTEGER PRIMARY KEY, loose INTEGER)`,
		`CREATE TABLE batches(id INTEGER PRIMARY KEY, at INTEGER NOT NULL, undone INTEGER NOT NULL DEFAULT 0)`, `CREATE TABLE moves(id INTEGER PRIMARY KEY, batch INTEGER NOT NULL, src TEXT NOT NULL, dst TEXT NOT NULL, state TEXT NOT NULL, note TEXT NOT NULL DEFAULT '')`,
		`INSERT INTO folders(path,key) VALUES('C:\x','c:\x')`, `INSERT INTO batches(id,at) VALUES(1,5)`} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	os.MkdirAll(filepath.Join(dir, "lib"), 0o755)
	os.WriteFile(filepath.Join(dir, "lib", "new.txt"), []byte("x"), 0o644)
	db.Exec(`INSERT INTO moves(batch,src,dst,state) VALUES(1,?,?,'done')`, filepath.Join(dir, "old.txt"), filepath.Join(dir, "lib", "new.txt"))
	db.Close()
	for i := 0; i < 2; i++ { // opening twice must not start over
		e, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		if f := e.Folders(); len(f) != 1 || f[0].Auto {
			t.Fatalf("an old folder must not start renaming by itself: %+v", f)
		}
		if i == 1 {
			if out := e.Undo(moves(e)); out.Done != 1 {
				t.Fatalf("%+v", out)
			}
			if _, err := os.Stat(filepath.Join(dir, "old.txt")); err != nil {
				t.Fatal("the version 1 move was not undone")
			}
		}
		e.Close()
	}
}

// The original must stay the original after its copy was renamed after it, or Recycle would remove the wrong one.
func TestOriginalStaysTheOriginal(t *testing.T) {
	t.Parallel()
	e, in := setup(t, true, map[string]string{"document (3).txt": invoice, "Kaveri bill for Dad.txt": invoice})
	want(t, in, "Kaveri bill for Dad.txt", "Kaveri bill for Dad (2).txt")
	e.round(true)
	l := e.List("copies")
	if len(l) != 1 || l[0].Name != "Kaveri bill for Dad (2).txt" {
		t.Fatalf("%+v", l)
	}
}

// A look the person asks for must find new files, try the ones without a name again, and say when it is done.
func TestLookAgain(t *testing.T) {
	t.Parallel()
	e, in := setup(t, true, map[string]string{"scan1.jpg": "broken", "Trip to Goa.jpg": "shows:Beach", "Old trip.jpg": "shows:Hill"})
	if l := e.List("check"); len(l) != 1 || l[0].State != "stuck" {
		t.Fatalf("%+v", l)
	}
	e.look = func(string, string) (extract.View, error) { return extract.View{Pic: pic}, nil } // it can be opened now
	os.WriteFile(filepath.Join(in, "scan2.jpg"), []byte("shows:Blue bus"), 0o644)
	os.Remove(filepath.Join(in, "Old trip.jpg"))
	again, looks := e.Look()
	<-e.wake // as the background loop does
	e.force.Store(true)
	e.round(true)
	s := e.Status()
	if again != 1 || s.Looks != looks || s.New != 1 || s.Files != 3 || s.Check != 0 {
		t.Fatalf("again %d, looks %d, %+v", again, looks, s)
	}
	want(t, in, "Broken.jpg", "Blue bus.jpg", "Trip to Goa.jpg")
	e.round(true)
	if s := e.Status(); s.New != 0 || s.Files != 3 {
		t.Fatalf("an unchanged folder: %+v", s)
	}
}

func TestNewFilesInInnerFoldersAreNoticed(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("only Windows reports changes")
	}
	dir, stop, ended, got := t.TempDir(), make(chan struct{}), make(chan error, 1), make(chan string, 99) // got: only what is worth a look
	os.MkdirAll(filepath.Join(dir, "a", "b"), 0o755)
	go func() {
		ended <- sys.WatchTree(dir, true, stop, func(n string, added bool) {
			if worthALook(n, added) {
				got <- n
			}
		})
	}()
	time.Sleep(300 * time.Millisecond)
	os.WriteFile(filepath.Join(dir, "a", "b", "నా ఫోటో.jpg"), []byte("x"), 0o644)
	if err := os.Rename(filepath.Join(dir, "a"), filepath.Join(dir, "c")); err != nil {
		t.Error("an inner folder is locked:", err)
	}
	for _, n := range []string{filepath.Join("a", "b", "నా ఫోటో.jpg"), "c"} { // the new file, then the folder under its new name
		for found := false; !found; {
			select {
			case x := <-got:
				found = x == n
			case <-time.After(5 * time.Second):
				t.Fatal("not reported: ", n)
			}
		}
	}
	if worthALook(filepath.Join("node_modules", "x", "1.png"), true) || worthALook("a", false) || worthALook("film.crdownload", true) {
		t.Error("woken for nothing")
	}
	close(stop)
	select {
	case err := <-ended:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(5 * time.Second):
		t.Error("it did not stop")
	}
}
