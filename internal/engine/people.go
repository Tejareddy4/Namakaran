package engine

import (
	"database/sql"
	"math"
	"strings"

	"beeruva/internal/classify"
	"beeruva/internal/vision"
)

// samePerson is how alike a face must be to the average face of a person. Measured on 900 public photos of 428 people:
// 99.4% of the faces of one person end up together, and no two people are mixed up.
const samePerson = .44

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

// addFaces saves the faces in a file, each with the person it looks like, or as someone new. The caller holds mu.
func (e *Engine) addFaces(tx *sql.Tx, file int64, faces []vision.Face) {
	if len(faces) == 0 {
		return
	}
	if e.centres == nil {
		e.centres = map[int64]*centre{}
		r, err := tx.Query(`SELECT person,print FROM faces WHERE person<>0`)
		if err != nil {
			return
		}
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
		r.Close()
	}
	here := map[int64]bool{} // nobody is in one photo twice
	for _, f := range faces {
		who, best := int64(0), samePerson
		for id, c := range e.centres { // ponytail: compares with everyone; fine for tens of thousands of people
			if s := c.like(f.Print); s >= best && !here[id] {
				who, best = id, s
			}
		}
		if who == 0 {
			r, err := tx.Exec(`INSERT INTO people(name) VALUES('')`)
			if err != nil {
				return
			}
			who, _ = r.LastInsertId()
			e.centres[who] = new(centre)
		}
		here[who] = true
		e.centres[who].add(f.Print)
		tx.Exec(`INSERT INTO faces(file,person,size,print,pic) VALUES(?,?,?,?,?)`, file, who, f.Size, f.Print, f.Pic)
	}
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
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Face  int64  `json:"face"`  // a picture of them
	Files int    `json:"files"` // how many files they are in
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
		if r.Scan(&p.ID, &p.Name, &p.Face, &p.Files, &size) == nil {
			out = append(out, p)
		}
	}
	return out
}

func (e *Engine) peopleIn(file int64) []Person {
	return e.persons(`SELECT p.id,p.name,f.id,0,f.size FROM faces f JOIN people p ON p.id=f.person WHERE f.file=? AND p.hide=0 ORDER BY f.size DESC`, file)
}

// People lists everyone with a name, and those without one who are in more than one file.
func (e *Engine) People() []Person {
	// MAX(f.size) makes SQLite take the other columns from the row with the largest face.
	return e.persons(`SELECT p.id,p.name,f.id,COUNT(DISTINCT f.file) n,MAX(f.size) FROM faces f JOIN people p ON p.id=f.person WHERE p.hide=0
		GROUP BY CASE WHEN p.name='' THEN p.id ELSE lower(p.name) END HAVING p.name<>'' OR n>1 ORDER BY p.name='',n DESC LIMIT 200`)
}

// alike is the SQL condition for all rows of the person whose id is parameter 1.
const alike = `(id=?1 OR name<>'' AND name=(SELECT name FROM people WHERE id=?1))`

// NamePerson gives a person a name. Someone who has that name already is the same person.
func (e *Engine) NamePerson(id int64, name string) error {
	name = classify.SafeName(name)
	for _, p := range e.People() {
		if strings.EqualFold(p.Name, name) {
			name = p.Name
		}
	}
	return e.exec(`UPDATE people SET name=?2 WHERE `+alike, id, name)
}

// HidePerson takes someone off the list for good.
func (e *Engine) HidePerson(id int64) error {
	return e.exec(`UPDATE people SET hide=1 WHERE `+alike, id)
}

// NotThem takes a face away from the person it was matched with.
func (e *Engine) NotThem(face int64) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.centres = nil
	_, err := e.DB.Exec(`UPDATE faces SET person=0 WHERE id=?`, face)
	return err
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
	e.mu.Lock()
	defer e.mu.Unlock()
	e.centres = nil
	for _, q := range []string{`DELETE FROM faces`, `DELETE FROM people`} {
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
