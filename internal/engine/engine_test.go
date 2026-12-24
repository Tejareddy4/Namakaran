package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"beeruva/internal/extract"
)

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "worker" { // the engine starts itself as a helper
		extract.RunWorker()
		return
	}
	os.Exit(m.Run())
}

func setup(t *testing.T, files map[string]string) (*Engine, string, string) {
	t.Helper()
	base := t.TempDir()
	in, lib := filepath.Join(base, "in"), filepath.Join(base, "lib")
	os.MkdirAll(in, 0o755)
	old := time.Now().Add(-time.Hour)
	for n, body := range files {
		p := filepath.Join(in, n)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(body), 0o644)
		old = old.Add(time.Second)
		os.Chtimes(p, old, old)
	}
	e, err := Open(filepath.Join(base, "data"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	e.Set("library", lib)
	if err := e.AddFolder(in); err != nil {
		t.Fatal(err)
	}
	e.runScan(true)
	return e, in, lib
}

func ids(e *Engine) (out []int64) {
	for _, s := range e.Suggestions(false) {
		out = append(out, s.ID)
	}
	return
}

func snapshot(dir string) map[string]string {
	m := map[string]string{}
	filepath.Walk(dir, func(p string, i os.FileInfo, err error) error {
		if err == nil && !i.IsDir() {
			b, _ := os.ReadFile(p)
			rel, _ := filepath.Rel(dir, p)
			m[rel] = fmt.Sprint(i.ModTime().UnixNano(), string(b))
		}
		return nil
	})
	return m
}

const invoice = "Tax Invoice\nSold By: Kaveri Stores\nInvoice No: 12\nInvoice Date: 04/12/2026\n"

func TestMoveThenUndoRestoresEverything(t *testing.T) {
	e, in, lib := setup(t, map[string]string{"download.txt": invoice, "download (1).txt": invoice, "doc.txt": invoice + "second", "x.zip": "zip", "todo.txt": "todo\n- call the electrician"})
	before := snapshot(in)
	out, err := e.Apply(ids(e))
	if err != nil || out.Done != 5 || len(out.Failed) != 0 {
		t.Fatalf("%+v %v", out, err)
	}
	if n := len(snapshot(in)); n != 0 {
		t.Fatalf("%d files left behind", n)
	}
	got := snapshot(lib)
	for _, want := range []string{"Finance/Invoices/Invoice - Kaveri Stores - 2026-12-04.txt", "Finance/Invoices/Invoice - Kaveri Stores - 2026-12-04 (2).txt"} {
		if _, ok := got[filepath.FromSlash(want)]; !ok {
			t.Errorf("missing %s in %v", want, keys(got))
		}
	}
	back, err := e.Undo(out.Batch)
	if err != nil || back.Done != 5 {
		t.Fatalf("%+v %v", back, err)
	}
	if after := snapshot(in); fmt.Sprint(after) != fmt.Sprint(before) {
		t.Fatalf("not the same:\n%v\n%v", keys(before), keys(after))
	}
	if n, _ := os.ReadDir(lib); len(n) != 0 {
		t.Errorf("empty folders left in the library: %v", n)
	}
	if _, err := e.Undo(out.Batch); err == nil {
		t.Error("the same undo ran twice")
	}
}

func keys(m map[string]string) (k []string) {
	for s := range m {
		k = append(k, s)
	}
	return
}

func TestChangedOrMissingFilesAreNotMoved(t *testing.T) {
	e, in, _ := setup(t, map[string]string{"download.txt": invoice, "doc.txt": invoice + "b", "scan.txt": invoice + "c"})
	list := ids(e)
	os.WriteFile(filepath.Join(in, "download.txt"), []byte("edited after the scan"), 0o644)
	os.Remove(filepath.Join(in, "doc.txt"))
	out, _ := e.Apply(list)
	if out.Done != 1 || len(out.Failed) != 2 {
		t.Fatalf("%+v", out)
	}
	if b, _ := os.ReadFile(filepath.Join(in, "download.txt")); string(b) != "edited after the scan" {
		t.Error("the edited file was touched")
	}
}

func TestNothingIsOverwritten(t *testing.T) {
	e, in, lib := setup(t, map[string]string{"download.txt": invoice})
	dst := filepath.Join(lib, "Finance", "Invoices", "Invoice - Kaveri Stores - 2026-12-04.txt")
	os.MkdirAll(filepath.Dir(dst), 0o755)
	os.WriteFile(dst, []byte("precious"), 0o644)
	out, _ := e.Apply(ids(e))
	if b, _ := os.ReadFile(dst); string(b) != "precious" || out.Done != 1 {
		t.Fatal("an existing file was overwritten")
	}
	os.WriteFile(filepath.Join(in, "download.txt"), []byte("new download"), 0o644)
	e.Undo(out.Batch)
	if b, _ := os.ReadFile(filepath.Join(in, "download.txt")); string(b) != "new download" {
		t.Fatal("undo overwrote a newer file")
	}
	if b, _ := os.ReadFile(filepath.Join(in, "download (2).txt")); string(b) != invoice {
		t.Fatal("undo lost the file")
	}
	if moveFile(dst, filepath.Join(in, "download.txt")) == nil {
		t.Fatal("moveFile replaced a file")
	}
}

func TestEditCannotLeaveTheLibraryOrChangeType(t *testing.T) {
	e, _, lib := setup(t, map[string]string{"download.txt": invoice})
	id := ids(e)[0]
	s, err := e.Edit(id, `..\..\Windows/../Bills`, `..\evil:name?.exe`)
	if err != nil || s.Folder != "Windows/Bills" || filepath.Ext(s.Name) != ".txt" {
		t.Fatalf("%+v %v", s, err)
	}
	if out, _ := e.Apply([]int64{id}); out.Done != 1 {
		t.Fatalf("%+v", out)
	}
	if n := len(snapshot(lib)); n != 1 {
		t.Fatalf("file is not in the library: %d", n)
	}
	if _, err := e.Edit(999, "a", "b"); err == nil {
		t.Error("edit of an unknown file worked")
	}
}

func TestCrashDuringMoveCanBeUndone(t *testing.T) {
	e, in, lib := setup(t, map[string]string{"a.txt": "one", "b.txt": "two"})
	os.MkdirAll(lib, 0o755)
	// The state a power cut would leave: both moves written down, only the first one done.
	e.DB.Exec(`INSERT INTO batches(id,at) VALUES(7,1)`)
	for _, n := range []string{"a.txt", "b.txt"} {
		e.DB.Exec(`INSERT INTO moves(batch,src,dst,state) VALUES(7,?,?,'planned')`, filepath.Join(in, n), filepath.Join(lib, n))
	}
	os.Rename(filepath.Join(in, "a.txt"), filepath.Join(lib, "a.txt"))
	e.recover()
	out, err := e.Undo(7)
	if err != nil || out.Done != 1 {
		t.Fatalf("%+v %v", out, err)
	}
	if n := len(snapshot(in)); n != 2 {
		t.Fatalf("%d files after undo", n)
	}
}

func TestLeavesProjectsProgramsAndDownloadsAlone(t *testing.T) {
	e, _, _ := setup(t, map[string]string{"site/package.json": "{}", "site/notes.txt": invoice, "tool/run.exe": "x", "tool/lib.dll": "x", "film.mp4.crdownload": "x",
		".hidden.txt": invoice, "~$open.docx": "x", "link.lnk": "x", "Papers/bill.txt": invoice})
	if s := e.Suggestions(false); len(s) != 0 {
		t.Fatalf("%+v", s)
	}
	if n := e.Status().Files; n != 1 {
		t.Fatalf("%d files indexed, want only Papers/bill.txt", n)
	}
	e.SetDeep(e.Folders()[0].ID, true)
	e.runScan(true)
	if s := e.Suggestions(false); len(s) != 1 {
		t.Fatalf("subfolders on: %+v", s)
	}
}

func TestSearch(t *testing.T) {
	e, _, _ := setup(t, map[string]string{"download.txt": invoice, "cv final.txt": "Career objective\nJava developer", "te.txt": "ఆధార్ కార్డు వివరాలు\nగ్రామం: ఇరవెండి", "letter.txt": "Respected sir, please repair the borewell"})
	e.Apply(ids(e))
	for q, want := range map[string]string{"kaveri": "Invoice - Kaveri Stores - 2026-12-04.txt", "bill from december": "Invoice - Kaveri Stores - 2026-12-04.txt", "resume": "cv final.txt",
		"గ్రామం": "Aadhaar Card.txt", "ఇరవెం": "Aadhaar Card.txt", "borewell repair": "Application Letter.txt", "my aadhaar": "Aadhaar Card.txt", `"weird* (query`: ""} {
		r := e.Search(q, "", 5)
		if want == "" {
			continue
		}
		if len(r) == 0 || r[0].Name != want {
			t.Errorf("%q gave %+v, want %s", q, r, want)
		}
	}
	if r := e.Search("", "Finance", 5); len(r) != 1 {
		t.Errorf("folder listing: %+v", r)
	}
}

func TestSkipAndEditSurviveARescan(t *testing.T) {
	e, _, _ := setup(t, map[string]string{"download.txt": invoice, "doc.txt": invoice + "b"})
	l := ids(e)
	e.Skip(l[:1], true)
	e.Edit(l[1], "Shop", "Kaveri bill")
	e.runScan(true)
	s := e.Suggestions(false)
	if len(s) != 1 || s[0].Folder != "Shop" || s[0].Name != "Kaveri bill.txt" {
		t.Fatalf("%+v", s)
	}
}

func TestOwnRuleWins(t *testing.T) {
	e, _, _ := setup(t, map[string]string{"download.txt": invoice})
	e.Set("rules", "kaveri stores = Shop/Kaveri\nbroken line\n = \n")
	e.runScan(true)
	if s := e.Suggestions(false); s[0].Folder != "Shop/Kaveri" {
		t.Fatalf("%+v", s)
	}
}
