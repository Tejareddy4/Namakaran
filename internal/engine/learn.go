package engine

import (
	"strings"
	"sync/atomic"
	"time"

	"beeruva/internal/classify"
	"beeruva/internal/extract"
	"beeruva/internal/sys"
	"beeruva/internal/vision"
)

const (
	batteryFiles = 50  // on battery, learning about more files than this waits for the charger
	learnMB      = 500 // free memory wanted for the models that look at photos; they use about 350 MB
	sameKind     = .6  // share of the printed words that two papers of one kind have in common
)

// unlearned is the SQL condition for files that the search does not know completely yet. Copies are left out: the
// original is found.
func (e *Engine) unlearned() string {
	if e.sees() {
		return `study<2 AND twin=0 AND cloud=0`
	}
	return `study<1 AND twin=0 AND cloud=0`
}

// learnAll reads what is left, mostly files that had a good name already, so the search finds them too.
func (e *Engine) learnAll() {
	e.wait("")
	where := e.unlearned() + ` AND state<>'new'`
	var bad atomic.Int32
	var left int
	e.DB.QueryRow(`SELECT COUNT(*) FROM files WHERE ` + where).Scan(&left)
	e.each(where, func() bool {
		if e.halt() || len(e.wake) > 0 {
			return false
		}
		if bad.Load() > 2 {
			e.wait("error")
			return false
		}
		if e.force.Load() {
			return true
		}
		if left > batteryFiles && sys.OnBattery() {
			e.wait("battery")
			return false
		}
		if free := sys.FreeRAMMB(); free > 0 && free < learnMB {
			e.wait("memory")
			return false
		}
		return true
	}, func(f row) bool {
		e.show("Learning", f.id, f.name)
		v, _ := e.open(&f)
		if e.learn(f, v) != nil {
			bad.Add(1)
			return false
		}
		return true
	})
}

func (e *Engine) wait(why string) { e.prog.Lock(); e.prog.Wait = why; e.prog.Unlock() }

// learn saves what a file is, when and where it is from and who is in it. f.text and f.thumb hold what open found.
func (e *Engine) learn(f row, v extract.View) error {
	s := stem(f.name)
	r := e.identify(s, f.text)
	if r.Score < 60 {
		r = classify.Result{}
	}
	day := v.Day
	if day == "" || r.Type != "" && r.Date != "" { // the date on a paper counts, not when its photo was taken
		if day = r.Date; day == "" {
			day = classify.BestDate("", s, false)
		}
	}
	town := ""
	if v.Lat != 0 || v.Lon != 0 {
		town = e.read.Place(v.Lat, v.Lon)
	}
	study := 2
	var sight vision.Sight
	var err error
	if len(v.Pic) > 0 {
		if !e.sees() {
			study = 1
		} else if sight, err = e.photo(v.Pic, f.ext == "pdf"); err != nil {
			study = 1
		}
	}
	words := []string{r.Type, town, kindWord[f.kind]}
	for _, d := range []string{day, r.Till} {
		for _, layout := range []string{"2006-01-02", "2006-01"} {
			if t, err := time.Parse(layout, d); err == nil {
				words = append(words, t.Format("January 2006"))
			}
		}
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	tx, bad := e.DB.Begin()
	if bad != nil {
		return bad
	}
	defer tx.Rollback()
	tx.Exec(`UPDATE files SET study=?,type=?,day=?,since=?,till=?,place=?,about=?,text=?,thumb=CASE WHEN state IN `+pending+` THEN thumb ELSE COALESCE(?,thumb) END WHERE id=?`,
		study, r.Type, day, r.From, r.Till, town, strings.Join(strings.Fields(strings.Join(words, " ")), " "), f.text, extract.Shrink(f.thumb, listSide), f.id)
	if study == 2 {
		tx.Exec(`DELETE FROM prints WHERE file=?`, f.id)
		tx.Exec(`DELETE FROM faces WHERE file=?`, f.id)
		if len(sight.Print) > 0 {
			tx.Exec(`INSERT INTO prints(file,print) VALUES(?,?)`, f.id, sight.Print)
		}
		if e.Get("faces") != "off" {
			e.addFaces(tx, f.id, sight.Faces)
		}
	}
	if bad := tx.Commit(); bad != nil {
		e.centres = nil // it may hold faces that were not saved
		return bad
	}
	return err
}

var kindWord = map[string]string{"image": "photo", "video": "video", "doc": "document", "sheet": "document sheet", "slides": "document slides"}

// identify says what a paper is. The kinds that the person taught come before the built-in ones.
func (e *Engine) identify(stem, text string) classify.Result {
	best, label := sameKind, ""
	for _, k := range e.Kinds() {
		if s := classify.Share(k.marks, text); s >= best {
			best, label = s, k.Label
		}
	}
	if label != "" {
		return classify.Taught(label, stem, text)
	}
	return classify.Document(stem, text)
}

// Kind is a kind of paper that the person taught, such as "10th Class Short Memo".
type Kind struct {
	ID    int64  `json:"id"`
	Label string `json:"label"`
	marks []string
}

// Kinds lists them.
func (e *Engine) Kinds() []Kind {
	out := []Kind{}
	r, err := e.DB.Query(`SELECT id,label,words FROM kinds ORDER BY label,id`)
	if err != nil {
		return out
	}
	defer r.Close()
	for r.Next() {
		var k Kind
		var w string
		if r.Scan(&k.ID, &k.Label, &w) == nil {
			k.marks = strings.Fields(w)
			out = append(out, k)
		}
	}
	return out
}

// Teach remembers what the person calls papers like this one. Others like it that still wait for a name get one now.
// It returns how many others there are.
func (e *Engine) Teach(id int64, label string) (others int, err error) {
	label = classify.SafeName(label)
	var text string
	if e.DB.QueryRow(`SELECT text FROM files WHERE id=?`, id).Scan(&text) != nil {
		return 0, userErr("That file is no longer there.")
	}
	if label == "" {
		return 0, userErr("Type what you call this kind of paper.")
	}
	marks := classify.Marks(text, classify.Taught(label, "", text).Who)
	if len(marks) < 5 {
		return 0, userErr("There are too few printed words in it to recognise others like it.")
	}
	if err := e.exec(`INSERT INTO kinds(label,words) VALUES(?,?)`, label, strings.Join(marks, " ")); err != nil {
		return 0, err
	}
	r, err := e.DB.Query(`SELECT id,text FROM files WHERE text<>''`)
	if err != nil {
		return 0, err
	}
	var ids []int64
	for r.Next() {
		var i int64
		var t string
		if r.Scan(&i, &t) == nil && classify.Share(marks, t) >= sameKind {
			ids = append(ids, i)
		}
	}
	r.Close()
	for _, i := range ids { // names that Namakaran gave before are made again; a name that the person typed stays
		e.exec(`UPDATE files SET study=0,state=CASE WHEN state IN ('plan','stuck') OR state='done' AND source<>'you' THEN 'new' ELSE state END WHERE id=?`, i)
	}
	e.Wake()
	return len(ids) - 1, nil
}

// Unteach forgets a kind. Names that were given stay.
func (e *Engine) Unteach(id int64) error { return e.exec(`DELETE FROM kinds WHERE id=?`, id) }
