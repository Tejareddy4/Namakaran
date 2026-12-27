package engine

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"beeruva/internal/extract"
	"beeruva/internal/sys"
	"beeruva/internal/vision"
)

// eyes makes pretend models: a photo that "shows" some words has a fingerprint with one number for each known thing,
// and one face for each known person.
func eyes(e *Engine) {
	things := []string{"beach", "dog", "cap", "something"}
	print := func(s string) []byte {
		b := bytes.Repeat([]byte{1}, len(things))
		for i, t := range things {
			if strings.Contains(strings.ToLower(s), t) {
				b[i] = 100
			}
		}
		if bytes.Count(b, []byte{1}) == len(b) { // it knows none of the words
			b[len(b)-1] = 100
		}
		return b
	}
	look := e.look
	e.look = func(p, kind string) (extract.View, error) { // the picture carries its text to the pretend model
		v, err := look(p, kind)
		b, _ := os.ReadFile(p)
		v.Pic = append(bytes.Clone(v.Pic), b...)
		if strings.Contains(string(b), "@goa") {
			v.Lat, v.Lon, v.Day = 15.5439, 73.7553, "2026-04-12"
		}
		return v, err
	}
	e.sees = func() bool { return true }
	e.words = func(s string) ([]byte, error) { return print(s), nil }
	e.photo = func(b []byte, page bool) (s vision.Sight, err error) {
		s.Print = print(string(b))
		for i, who := range []string{"T1", "T2", "R1"} { // two looks of T, and R
			if bytes.Contains(b, []byte(who)) {
				f := bytes.Repeat([]byte{0}, 8)
				f[i] = 90
				s.Faces = append(s.Faces, vision.Face{Size: 50 - i, Print: f, Pic: pic})
			}
		}
		return
	}
}

func found(l []Found) string {
	var out []string
	for _, f := range l {
		s := f.Name
		if f.Alike {
			s = "~" + s
		}
		out = append(out, s)
	}
	return strings.Join(out, "|")
}

func TestSearch(t *testing.T) {
	t.Parallel()
	e, in := setup(t, false, map[string]string{
		"a holiday.jpg": "shows:beach T1 @goa", "b evening.jpg": "shows:cap T2", "c party.jpg": "shows:nothing T1 R1", "d walk.jpg": "shows:dog", "e trip.jpg": "shows:nothing R1",
		"Teja 10th memo.txt": "Board of Secondary Education\nMemorandum of Marks\nName: Teja Sample", "Lease.txt": "Rental agreement for the house in Khammam", "నా ఇల్లు.txt": "ఖమ్మం లో ఇల్లు"})
	eyes(e)
	e.force.Store(true)
	e.round(true)
	if s := e.Status(); s.Learn != 0 {
		t.Fatalf("%+v", s)
	}
	try := func(q, kind, want string) {
		t.Helper()
		if got := found(e.Search(q, kind, 0)); got != want {
			t.Errorf("%q gave %q, want %q", q, got, want)
		}
	}
	try("goa", "", "a holiday.jpg")
	try("April 2026", "", "a holiday.jpg")
	try("khammam", "", "Lease.txt")
	try("ఖమ్మం", "", "నా ఇల్లు.txt")
	try("10th class memo", "document", "Teja 10th memo.txt")
	try("dog", "", "~d walk.jpg")
	try("teja", "", "Teja 10th memo.txt") // a name: no photo "looks like" it

	p := e.People(2)
	if len(p) != 2 || p[0].Files != 2 || p[1].Files != 2 {
		t.Fatalf("%+v", p)
	}
	in2 := func(file string) (id int64) { // the first person in a file
		var f int64
		e.DB.QueryRow(`SELECT id FROM files WHERE name=?`, file).Scan(&f)
		return e.peopleIn(f)[0].ID
	}
	e.NamePerson(in2("a holiday.jpg"), "Teja")
	e.NamePerson(in2("b evening.jpg"), "teja") // the same person with another look
	if p = e.People(2); len(p) != 2 || p[0].Name != "Teja" || p[0].Files != 3 {
		t.Fatalf("%+v", p)
	}
	if got := found(e.Search("teja", "", 0)); !strings.Contains(got, "Teja 10th memo.txt") || strings.Count(got, "|") != 3 {
		t.Error(got)
	}
	try("teja goa", "", "a holiday.jpg")
	if got := found(e.Search("Teja with a cap", "", 0)); !strings.HasPrefix(got, "~b evening.jpg") {
		t.Error(got)
	}
	if n := len(e.Search("", "", p[0].ID)); n != 3 {
		t.Error(n)
	}

	os.WriteFile(filepath.Join(in, "IMG_7.jpg"), []byte("shows:Man standing on beach T1 @goa"), 0o644) // a new photo of someone known
	e.see = func(context.Context, []byte) (string, error) { return "Man standing on beach", nil }
	e.force.Store(true)
	e.round(true)
	var id int64
	e.DB.QueryRow(`SELECT id FROM files WHERE newname='Teja standing on beach in Calangute Goa 2026-04-12.jpg'`).Scan(&id)
	d, err := e.File(id)
	if err != nil || d.Place != "Calangute, Goa, India" || len(d.People) != 1 || d.People[0].Name != "Teja" {
		t.Fatalf("%+v %v", d, err)
	}
	if e.NotThem(d.People[0].Face); len(e.namesIn(d.ID)) != 0 {
		t.Error("the face still belongs to them")
	}
	e.Faces(false)
	var n int
	if e.DB.QueryRow(`SELECT COUNT(*) FROM faces`).Scan(&n); n != 0 || len(e.People(2)) != 0 {
		t.Error("faces were kept")
	}
}

func TestTaughtKind(t *testing.T) {
	t.Parallel()
	card := func(name, marks string) string {
		return "Sri Chaitanya High School\nProgress Card\nName: " + name + "\nTelugu Hindi English Mathematics Science Social\n" + marks
	}
	e, in := setup(t, false, map[string]string{"scan1.txt": card("Ravi Kumar", "88 77"), "scan2.txt": card("Lakshmi Devi", "70 71")})
	l := e.List("check")
	if len(l) != 2 {
		t.Fatalf("%+v", l)
	}
	e.Rename([]Want{{l[0].ID, "Ravi progress"}})
	if n, err := e.Teach(l[0].ID, "Progress Card"); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	e.round(false)
	if l = e.List("check"); len(l) != 1 || !strings.HasSuffix(l[0].New, " Progress Card.txt") {
		t.Fatalf("%+v", l)
	}
	want(t, in, "Ravi progress.txt", filepath.Base(l[0].Name)) // the typed name stays
	e.Rename([]Want{{l[0].ID, ""}})
	if n, err := e.Teach(l[0].ID, "Term Report"); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	e.round(false)
	if l = e.List("check"); len(l) != 1 || !strings.HasSuffix(l[0].New, " Term Report.txt") {
		t.Fatalf("a name that Namakaran gave was not made again: %+v", l)
	}
}

// Not parallel: it changes the environment, because tests run in a folder that belongs to programs.
func TestRightClick(t *testing.T) {
	for _, k := range []string{"LOCALAPPDATA", "APPDATA"} {
		t.Setenv(k, "")
	}
	e, _ := setup(t, false, nil)
	out := t.TempDir() // not a watched folder
	write := func(n, s string) string {
		p := filepath.Join(out, n)
		os.WriteFile(p, []byte(s), 0o644)
		return p
	}
	shown := ""
	e.Show = func(v string) { shown += v }
	e.paused.Store(true) // someone waits for it, so a pause does not matter
	a, b := write("scan 1.jpg", "text:"+aadhaar), write("Trip to Goa.jpg", "shows:Beach")
	if !e.Ask([]string{a}) || e.Ask([]string{write("data.csv", "x")}) || e.Ask([]string{out}) {
		t.Error("wrong files accepted")
	}
	e.round(true)
	want(t, out, "Ravi Kumar Sample Aadhaar Card.jpg", "Trip to Goa.jpg", "data.csv")
	if shown != "" {
		t.Error("the window opened for nothing")
	}
	e.Ask([]string{b})
	e.round(true)
	want(t, out, "Ravi Kumar Sample Aadhaar Card.jpg", "Trip to Goa.jpg", "data.csv") // it had a good name: the person decides
	if l := e.List("check"); shown != "check" || len(l) != 1 || l[0].New != "Beach.jpg" {
		t.Errorf("%q %+v", shown, l)
	}
	e.paused.Store(false)
	e.round(true)
	if n := e.Status().Files; n != 2 {
		t.Error("files outside the watched folders were forgotten", n)
	}
	os.Remove(b)
	e.round(true)
	if n := e.Status().Files; n != 1 {
		t.Error("a deleted file is still known", n)
	}
	if o := e.Undo(moves(e)); o.Done != 1 {
		t.Errorf("%+v", o)
	}
	want(t, out, "scan 1.jpg", "data.csv")
}

func TestSamePerson(t *testing.T) {
	t.Parallel()
	photos := map[string]string{
		"sheet.jpg": "100,0,0 98,20,0 99,0,14 0,0,100", // passport photos of one person, three times, and someone else
		"boy.jpg":   "30,95,0", "boy2.jpg": "31,95,0",  // the same person as a child: too different to join, enough to ask
		"other.jpg": "0,0,100",
	}
	for n, c := range photos {
		photos[n] = "shows:nothing " + c
	}
	e, _ := setup(t, false, photos)
	eyes(e)
	e.photo = func(b []byte, page bool) (s vision.Sight, err error) {
		s.Print = []byte{1}
		for i, w := range strings.Fields(string(b)) {
			if p := strings.Split(w, ","); len(p) == 3 && len(w) < 12 && !strings.ContainsFunc(w, unicode.IsLetter) && w[0] < 0x80 {
				f := vision.Face{Size: 90 - i, Pic: pic}
				for _, x := range p {
					n, _ := strconv.Atoi(x)
					f.Print = append(f.Print, byte(n))
				}
				s.Faces = append(s.Faces, f)
			}
		}
		return
	}
	e.force.Store(true)
	e.round(true)
	all := e.People(1)
	if len(all) != 3 || e.Status().Same != 1 {
		t.Fatalf("%+v %d", all, e.Status().Same)
	}
	q := e.Questions()
	a, b := q[0].A, q[0].B
	if err := e.Different(a.ID, b.ID, true); err != nil || len(e.Questions()) != 0 {
		t.Error("asked again after the answer", err)
	}
	e.Different(a.ID, b.ID, false)
	if len(e.Questions()) != 1 {
		t.Error("the answer was not taken back")
	}
	e.NamePerson(b.ID, "Teja")
	was, err := e.Same([]int64{a.ID, b.ID})
	if p := e.People(1); err != nil || len(p) != 2 || p[0].Name != "Teja" || p[0].Files != 3 || p[0].Looks != 2 || len(e.Questions()) != 0 {
		t.Fatalf("%+v %v", p, err)
	}
	if n := len(e.Search("teja", "", 0)); n != 3 {
		t.Error("found", n)
	}
	if e.Restore(was); len(e.People(1)) != 3 {
		t.Error("joining was not undone")
	}
	e.Same([]int64{a.ID, b.ID})
	looks := e.Looks(a.ID)
	if len(looks) != 2 {
		t.Fatalf("%+v", looks)
	}
	was, err = e.Split(looks[0].ID)
	if p := e.People(1); err != nil || len(p) != 3 || p[0].Name != "Teja" || p[1].Name != "" || len(e.Questions()) != 0 {
		t.Fatalf("%+v %v", p, err)
	}
	e.Restore(was)
	was, _ = e.HidePerson(looks[1].ID)
	if len(e.People(1)) != 1 {
		t.Error("not hidden")
	}
	e.Restore(was)
	var face int64
	e.DB.QueryRow(`SELECT f.id FROM faces f JOIN files x ON x.id=f.file WHERE x.name='boy.jpg'`).Scan(&face)
	e.NotThem(face)
	if p := e.People(1); len(p) != 3 || p[0].Files != 2 || len(e.Questions()) != 0 {
		t.Errorf("%+v", p)
	}
	if _, err := e.Same([]int64{a.ID}); err == nil {
		t.Error("one person was joined")
	}
}

// In version 3, rows with the same name were one person.
func TestVersion3PeopleCarryOver(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	db, _ := sql.Open("sqlite", "file:"+filepath.ToSlash(filepath.Join(dir, "index.db")))
	for _, q := range append(append([]string{schema}, added...), `INSERT INTO people(id,name) VALUES(1,''),(2,'Teja'),(3,''),(4,'Teja')`,
		`INSERT INTO faces(file,person,size,print,pic) VALUES(1,1,1,x'01',x'01'),(1,2,1,x'01',x'01'),(1,3,1,x'01',x'01'),(2,4,1,x'01',x'01')`) {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	for range 2 {
		e, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		if p := e.People(1); len(p) != 3 || p[0].Name != "Teja" || p[0].ID != 2 || p[0].Files != 2 || p[0].Looks != 2 {
			t.Errorf("%+v", p)
		}
		e.Close()
	}
}

func TestVersion2IndexCarriesOver(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	db, _ := sql.Open("sqlite", "file:"+filepath.ToSlash(filepath.Join(dir, "index.db")))
	old, _, _ := strings.Cut(schema, "CREATE TABLE IF NOT EXISTS prints")
	p := filepath.Join(dir, "x", "Kaveri bill.txt")
	for _, q := range []string{old, `PRAGMA user_version=2`, `INSERT INTO files(path,key,root,dir,name,ext,kind,size,mtime,state,text) VALUES('` + p + `','` + sys.PathKey(p) + `',1,'','Kaveri bill.txt','txt','doc',1,1,'done','Sold by Kaveri Stores')`} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	for range 2 {
		e, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		if got := found(e.Search("stores kaveri", "", 0)); got != "Kaveri bill.txt" {
			t.Error(got)
		}
		e.Close()
	}
}
