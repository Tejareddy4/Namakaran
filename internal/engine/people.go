package engine

import (
	"database/sql"
	"math"
	"sort"
	"strings"

	"beeruva/internal/classify"
	"beeruva/internal/vision"
)

// samePerson is how alike a face must be to the average face of a person. Measured on 900 public photos of 428 people:
// 99.4% of the faces of one person end up together, and no two people are mixed up.
const samePerson = .44

// sameSheet is the same for two faces in one picture, which are mostly two people. But a sheet of passport photos, or an
// ID card with its small second portrait, shows one person more than once. Of 87 pairs of people in one public photo,
// the most alike reached 0.38.
const sameSheet = .5

// From here on it is worth asking whether two people are the same. 0.8% of all pairs of different people reach the
// first, and 0.03% the second, which is for people with one photo each: there are many more of those.
const (
	maybeSame   = .3
	maybeSingle = .4
)

// centre is the sum of all faces of one person.
type centre []float64

func (c *centre) add(print []byte) {
	if *c == nil {
		*c = make(centre, len(print))
	}
	if len(*c) != len(print) {
		return
	}
	n := 1e-9
	for _, b := range print {
		n += float64(int8(b)) * float64(int8(b))
	}
	for i, b := range print {
		(*c)[i] += float64(int8(b)) / math.Sqrt(n)
	}
}

func (c centre) like(print []byte) float64 {
	if len(c) != len(print) {
		return -1
	}
	ab, aa, bb := 0., 1e-9, 1e-9
	for i, b := range print {
		x := float64(int8(b))
		ab, aa, bb = ab+c[i]*x, aa+c[i]*c[i], bb+x*x
	}
	return ab / math.Sqrt(aa*bb)
}

// vector returns the direction of the sum, so that comparing two of them is one multiplication for each number.
func (c centre) vector() []float32 {
	n := 1e-9
	for _, x := range c {
		n += x * x
	}
	out := make([]float32, len(c))
	for i, x := range c {
		out[i] = float32(x / math.Sqrt(n))
	}
	return out
}

func dot(a, b []float32) (s float32) {
	if len(a) != len(b) {
		return -1
	}
	for i, x := range a {
		s += x * b[i]
	}
	return
}

type querier interface {
	Query(string, ...any) (*sql.Rows, error)
}

// loadCentres reads the saved faces, once. The caller holds mu.
func (e *Engine) loadCentres(db querier) error {
	if e.centres != nil {
		return nil
	}
	r, err := db.Query(`SELECT person,print FROM faces WHERE person<>0`)
	if err != nil {
		return err
	}
	defer r.Close()
	e.centres = map[int64]*centre{}
	for r.Next() {
		var id int64
		var p []byte
		if r.Scan(&id, &p) == nil {
			if e.centres[id] == nil {
				e.centres[id] = new(centre)
			}
			e.centres[id].add(p)
		}
	}
	return nil
}

func newPerson(tx *sql.Tx) (id int64, err error) {
	r, err := tx.Exec(`INSERT INTO people(name) VALUES('')`)
	if err != nil {
		return 0, err
	}
	id, _ = r.LastInsertId()
	_, err = tx.Exec(`UPDATE people SET who=id WHERE id=?`, id)
	return id, err
}

// addFaces saves the faces in a file, each with the person it looks like, or as someone new. The caller holds mu.
func (e *Engine) addFaces(tx *sql.Tx, file int64, faces []vision.Face) {
	if len(faces) == 0 || e.loadCentres(tx) != nil {
		return
	}
	here := map[int64]bool{}
	for _, f := range faces {
		who, best := int64(0), -1.
		for id, c := range e.centres { // ponytail: compares with everyone; fine for tens of thousands of people
			s := c.like(f.Print)
			if s >= samePerson && s > best && (!here[id] || s >= sameSheet) {
				who, best = id, s
			}
		}
		if who == 0 {
			var err error
			if who, err = newPerson(tx); err != nil {
				return
			}
			e.centres[who] = new(centre)
		}
		here[who] = true
		e.centres[who].add(f.Print)
		tx.Exec(`INSERT INTO faces(file,person,size,print,pic) VALUES(?,?,?,?,?)`, file, who, f.Size, f.Print, f.Pic)
	}
	e.askAgain.Store(true)
}

// namesIn returns the names of the people in a photo, the largest face first.
func (e *Engine) namesIn(file int64) (out []string) {
	for _, p := range e.peopleIn(file) {
		if p.Name != "" && len(out) < 3 {
			out = append(out, p.Name)
		}
	}
	return
}

// Person is someone in the photos.
type Person struct {
	ID    int64   `json:"id"`
	Name  string  `json:"name"`
	Face  int64   `json:"face"`            // a picture of them
	Files int     `json:"files"`           // how many files they are in
	Looks int     `json:"looks,omitempty"` // how many groups of faces were joined to make this person
	More  []int64 `json:"more,omitempty"`  // more pictures, for the question whether two people are the same
}

func (e *Engine) persons(q string, a ...any) []Person {
	out := []Person{}
	r, err := e.DB.Query(q, a...)
	if err != nil {
		return out
	}
	defer r.Close()
	for r.Next() {
		var p Person
		var size int
		if r.Scan(&p.ID, &p.Name, &p.Face, &p.Files, &p.Looks, &size) == nil {
			out = append(out, p)
		}
	}
	return out
}

// In these three, MAX(f.size) makes SQLite take the other columns from the row with the largest face.

func (e *Engine) peopleIn(file int64) []Person {
	return e.persons(`SELECT p.who,p.name,f.id,0,0,MAX(f.size) s FROM faces f JOIN people p ON p.id=f.person WHERE f.file=? AND p.hide=0 GROUP BY p.who ORDER BY s DESC`, file)
}

// People lists everyone with a name, and those without one who are in at least so many files.
func (e *Engine) People(atLeast int) []Person {
	return e.persons(`SELECT p.who,p.name,f.id,COUNT(DISTINCT f.file) n,COUNT(DISTINCT p.id),MAX(f.size) FROM faces f JOIN people p ON p.id=f.person WHERE p.hide=0
		GROUP BY p.who HAVING p.name<>'' OR n>=? ORDER BY p.name='',n DESC,p.who LIMIT 2000`, atLeast)
}

// Looks lists the groups of faces that were joined to make a person. The ID is that of the group.
func (e *Engine) Looks(id int64) []Person {
	return e.persons(`SELECT p.id,p.name,f.id,COUNT(DISTINCT f.file) n,1,MAX(f.size) FROM faces f JOIN people p ON p.id=f.person WHERE p.`+alike+` GROUP BY p.id ORDER BY n DESC,p.id`, id)
}

// alike is the SQL condition for all rows of the person whose id is parameter 1.
const alike = `who=(SELECT who FROM people WHERE id=?1)`

// Row is how a row of a person was before a change, so the change can be undone.
type Row struct {
	ID   int64  `json:"id"`
	Who  int64  `json:"who"`
	Name string `json:"name"`
	Hide bool   `json:"hide"`
}

// change alters people and returns how they were. ids are the people it is about.
func (e *Engine) change(ids []int64, fn func(tx *sql.Tx, was []Row) error) (was []Row, err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	defer e.askAgain.Store(true)
	tx, err := e.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	seen := map[int64]bool{}
	for _, id := range ids {
		r, err := tx.Query(`SELECT id,who,name,hide FROM people WHERE `+alike+` ORDER BY id`, id)
		if err != nil {
			return nil, err
		}
		n := len(was)
		for r.Next() {
			var w Row
			if r.Scan(&w.ID, &w.Who, &w.Name, &w.Hide) == nil && !seen[w.ID] {
				was = append(was, w)
			}
		}
		r.Close()
		for _, w := range was[n:] {
			seen[w.ID] = true
		}
	}
	if len(was) == 0 {
		return nil, userErr("That person is no longer in the list.")
	}
	if err := fn(tx, was); err != nil {
		return nil, err
	}
	return was, tx.Commit()
}

// join makes one person of all these rows, with the first name there is.
func join(tx *sql.Tx, was []Row) error {
	name := ""
	for _, w := range was {
		if name == "" {
			name = w.Name
		}
	}
	for _, w := range was {
		if _, err := tx.Exec(`UPDATE people SET who=?,name=? WHERE id=?`, was[0].Who, name, w.ID); err != nil {
			return err
		}
		for _, x := range was {
			tx.Exec(`DELETE FROM apart WHERE a=? AND b=?`, w.ID, x.ID)
		}
	}
	return nil
}

// Same makes one person of several. If more than one has a name, the first one counts.
func (e *Engine) Same(ids []int64) ([]Row, error) {
	if len(ids) < 2 {
		return nil, userErr("Choose two people or more.")
	}
	return e.change(ids, join)
}

// Different remembers that two people are not the same, or forgets it.
func (e *Engine) Different(a, b int64, on bool) error {
	e.askAgain.Store(true)
	if on {
		return e.exec(`INSERT OR IGNORE INTO apart(a,b) VALUES(?,?)`, min(a, b), max(a, b))
	}
	return e.exec(`DELETE FROM apart WHERE a=? AND b=?`, min(a, b), max(a, b))
}

// Split takes one group of faces out of a person again. It becomes someone without a name.
func (e *Engine) Split(look int64) ([]Row, error) {
	return e.change([]int64{look}, func(tx *sql.Tx, was []Row) error {
		if len(was) < 2 {
			return userErr("There is nothing to separate.")
		}
		first := int64(0) // the number that the others share from now on
		for _, w := range was {
			who, name := w.ID, ""
			if w.ID != look {
				if first == 0 {
					first = w.ID
				}
				who, name = first, w.Name
			}
			if _, err := tx.Exec(`UPDATE people SET who=?,name=? WHERE id=?`, who, name, w.ID); err != nil {
				return err
			}
		}
		_, err := tx.Exec(`INSERT OR IGNORE INTO apart(a,b) VALUES(?,?)`, min(look, first), max(look, first)) // do not ask at once whether they are the same
		return err
	})
}

// Restore undoes Same, Split or HidePerson.
func (e *Engine) Restore(was []Row) error {
	ids := make([]int64, len(was))
	for i, w := range was {
		ids[i] = w.ID
	}
	_, err := e.change(ids, func(tx *sql.Tx, _ []Row) error {
		for _, w := range was {
			if _, err := tx.Exec(`UPDATE people SET who=?,name=?,hide=? WHERE id=? AND EXISTS(SELECT 1 FROM people WHERE id=?)`, w.Who, classify.SafeName(w.Name), w.Hide, w.ID, w.Who); err != nil {
				return err
			}
		}
		return nil
	})
	return err
}

// NamePerson gives a person a name. Someone who has that name already is the same person.
func (e *Engine) NamePerson(id int64, name string) error {
	name = classify.SafeName(name)
	ids := []int64{id}
	for _, p := range e.People(1) {
		if name != "" && strings.EqualFold(p.Name, name) {
			name = p.Name
			ids = append(ids, p.ID)
		}
	}
	_, err := e.change(ids, func(tx *sql.Tx, was []Row) error {
		for i := range was {
			was[i].Name = name
		}
		return join(tx, was)
	})
	return err
}

// HidePerson takes someone off the list.
func (e *Engine) HidePerson(id int64) ([]Row, error) {
	return e.change([]int64{id}, func(tx *sql.Tx, _ []Row) error {
		_, err := tx.Exec(`UPDATE people SET hide=1 WHERE `+alike, id)
		return err
	})
}

// NotThem takes a face away from the person it was matched with. It becomes someone new, who can get a name.
func (e *Engine) NotThem(face int64) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.centres = nil
	e.askAgain.Store(true)
	tx, err := e.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var was int64
	if tx.QueryRow(`SELECT person FROM faces WHERE id=?`, face).Scan(&was) != nil {
		return userErr("That face is no longer there.")
	}
	id, err := newPerson(tx)
	if err != nil {
		return err
	}
	// The same page can hold this person more than once, so all their faces in this file go.
	tx.Exec(`UPDATE faces SET person=?1 WHERE file=(SELECT file FROM faces WHERE id=?2) AND person IN (SELECT id FROM people WHERE who=(SELECT who FROM people WHERE id=?3))`, id, face, was)
	tx.Exec(`INSERT INTO apart(a,b) VALUES(?,?)`, was, id)
	return tx.Commit()
}

// Pair is a question: are these two the same person?
type Pair struct {
	A Person `json:"a"`
	B Person `json:"b"`
}

// Questions lists pairs that may be the same person, the most alike first.
func (e *Engine) Questions() []Pair {
	e.askAgain.Store(false)
	all := e.People(1)
	looks := make([][][]float32, len(all))
	at := map[int64]int{}  // person to place in all
	who := map[int64]int{} // group of faces to place in all
	for i, p := range all {
		at[p.ID] = i
	}
	e.mu.Lock()
	if e.loadCentres(e.DB) != nil {
		e.mu.Unlock()
		return []Pair{}
	}
	for id, w := range e.ids(`SELECT id,who FROM people WHERE hide=0`) {
		if i, ok := at[int64(w)]; ok && e.centres[id] != nil {
			who[id] = i
			looks[i] = append(looks[i], e.centres[id].vector())
		}
	}
	e.mu.Unlock()
	apart := map[[2]int]bool{}
	if r, err := e.DB.Query(`SELECT a,b FROM apart`); err == nil {
		for r.Next() {
			var a, b int64
			if r.Scan(&a, &b) == nil {
				i, ok1 := who[a]
				j, ok2 := who[b]
				if ok1 && ok2 {
					apart[[2]int{min(i, j), max(i, j)}] = true
				}
			}
		}
		r.Close()
	}
	type match struct {
		i, j int
		like float32
	}
	var found []match
	for i := range all { // ponytail: compares everyone with everyone; People lists at most 2000, which takes about 0.3 seconds
		for j := i + 1; j < len(all); j++ {
			if all[i].Name != "" && all[j].Name != "" || apart[[2]int{i, j}] {
				continue // two different names were given on purpose
			}
			need := float32(maybeSame)
			if all[i].Name == "" && all[i].Files < 2 && all[j].Files < 2 { // two strangers with one photo each
				need = maybeSingle
			}
			best := float32(-1)
			for _, a := range looks[i] {
				for _, b := range looks[j] {
					best = max(best, dot(a, b))
				}
			}
			if best >= need {
				found = append(found, match{i, j, best})
			}
		}
	}
	sort.Slice(found, func(a, b int) bool { return found[a].like > found[b].like })
	out, asked := []Pair{}, make([]int, len(all))
	for _, m := range found { // at most two questions about one person at a time; an answer brings up the next
		if asked[m.i] < 2 && asked[m.j] < 2 && len(out) < 50 {
			asked[m.i]++
			asked[m.j]++
			out = append(out, Pair{e.withMore(all[m.i]), e.withMore(all[m.j])})
		}
	}
	e.questions.Store(int64(len(out)))
	return out
}

func (e *Engine) withMore(p Person) Person {
	r, err := e.DB.Query(`SELECT id FROM faces WHERE person IN (SELECT id FROM people WHERE `+alike+`) AND id<>?2 ORDER BY size DESC LIMIT 4`, p.ID, p.Face)
	if err != nil {
		return p
	}
	defer r.Close()
	for r.Next() {
		var id int64
		if r.Scan(&id) == nil {
			p.More = append(p.More, id)
		}
	}
	return p
}

// Faces switches the recognition of people on, or off, which also deletes everything it saved about faces.
func (e *Engine) Faces(on bool) error {
	if on {
		e.Set("faces", "")
		err := e.exec(`UPDATE files SET study=1 WHERE study=2 AND (kind IN ('image','video') OR ext='pdf')`)
		e.Wake()
		return err
	}
	e.Set("faces", "off")
	defer e.questions.Store(0)
	e.mu.Lock()
	defer e.mu.Unlock()
	e.centres = nil
	for _, q := range []string{`DELETE FROM faces`, `DELETE FROM people`, `DELETE FROM apart`} {
		if _, err := e.DB.Exec(q); err != nil {
			return err
		}
	}
	return nil
}

// Face returns the picture of a face.
func (e *Engine) Face(id int64) (b []byte) {
	e.DB.QueryRow(`SELECT pic FROM faces WHERE id=?`, id).Scan(&b)
	return
}
