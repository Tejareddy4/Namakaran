package engine

import (
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"beeruva/internal/vision"
)

// Found is a file that the search shows.
type Found struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Dir   string `json:"dir"`
	Kind  string `json:"kind"`
	Type  string `json:"type"`
	Day   string `json:"day"`
	Since string `json:"since"`
	Till  string `json:"till"`
	Place string `json:"place"`
	Thumb bool   `json:"thumb"`
	Alike bool   `json:"alike"` // found by what the photo shows, not by words

	mtime int64
	rank  float64
}

// same holds other spellings and words for what the index knows under one word.
var same = map[string]string{"aadhar": "aadhaar", "adhar": "aadhaar", "adhaar": "aadhaar", "license": "licence", "marksheet": "marks", "marklist": "marks", "cv": "resume", "biodata": "resume",
	"photos": "photo", "pic": "photo", "pics": "photo", "picture": "photo", "pictures": "photo", "image": "photo", "images": "photo", "videos": "video", "documents": "document", "docs": "document", "papers": "document"}

var filler = map[string]bool{"a": true, "an": true, "the": true, "with": true, "in": true, "on": true, "at": true, "of": true, "and": true, "my": true, "is": true, "are": true, "for": true, "from": true, "to": true,
	"wearing": true, "his": true, "her": true, "near": true, "by": true, "show": true, "find": true, "me": true, "all": true}

func terms(q string) (out []string) {
	for _, w := range strings.FieldsFunc(strings.ToLower(q), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r) }) {
		if s := same[w]; s != "" {
			w = s
		}
		if !filler[w] && len(out) < 12 {
			out = append(out, w)
		}
	}
	return
}

// How much closer a photo must be to the words than to "something", and how far below the best one it may be.
// Measured on 240 public photos with captions: 85% of the right photos are found, and about half of those shown are right.
const (
	alikeMin = .02
	alikeGap = .05
)

// ids collects rows of a file and a number.
func (e *Engine) ids(q string, a ...any) map[int64]float64 {
	out := map[int64]float64{}
	r, err := e.DB.Query(q, a...)
	if err != nil {
		return out
	}
	defer r.Close()
	for r.Next() {
		var id int64
		var n float64
		if r.Scan(&id, &n) == nil {
			out[id] = n
		}
	}
	return out
}

// Search finds files by their name, their words, their type, date and place, the people in them, and what photos show.
// Every word has to fit. Files that fit by words come first, then photos that look like the rest of the words.
// kind is photo, video, document or empty, and who is a person's id or 0.
func (e *Engine) Search(q, kind string, who int64) []Found {
	where := map[string]string{"photo": ` AND kind='image'`, "video": ` AND kind='video'`, "document": ` AND kind NOT IN ('image','video')`}[kind]
	var a []any
	if who != 0 {
		where += ` AND id IN (SELECT file FROM faces WHERE person IN (SELECT id FROM people WHERE ` + alike + `))`
		a = append(a, who)
	}
	r, err := e.DB.Query(`SELECT id,name,dir,kind,type,day,since,till,place,thumb IS NOT NULL,mtime FROM files WHERE twin=0`+where, a...)
	if err != nil {
		return []Found{}
	}
	var files []*Found
	for r.Next() {
		f := new(Found)
		if r.Scan(&f.ID, &f.Name, &f.Dir, &f.Kind, &f.Type, &f.Day, &f.Since, &f.Till, &f.Place, &f.Thumb, &f.mtime) == nil {
			files = append(files, f)
		}
	}
	r.Close()

	words := terms(q)
	facts := make([]map[int64]float64, len(words)) // for each word, the files it fits
	person, name := make([]bool, len(words)), make([]bool, len(words))
	for i, w := range words {
		quoted := `"` + w + `"*` // terms leaves only letters and digits, so nothing needs escaping
		facts[i] = e.ids(`SELECT rowid,-bm25(find,8,5,1) FROM find WHERE find MATCH ?`, quoted)
		for id := range e.ids(`SELECT f.file,1 FROM faces f JOIN people p ON p.id=f.person WHERE p.hide=0 AND (' '||lower(p.name)||' ') LIKE '% '||?||' %'`, w) {
			facts[i][id] += 20
			person[i] = true
		}
		// A word from a place, or from the name of a paper, such as "Ravi" in "Ravi Kumar PAN Card", is a name.
		// No photo looks like it.
		e.DB.QueryRow(`SELECT EXISTS(SELECT 1 FROM find JOIN files ON files.id=find.rowid WHERE find MATCH ? AND files.type<>'')
			OR EXISTS(SELECT 1 FROM files WHERE ' '||lower(place) LIKE '% '||?||'%')`, `name:`+quoted, w).Scan(&name[i])
	}

	out := []Found{}
	looks := map[string][]*Found{} // photos that miss some words, by those words
	for _, f := range files {
		var miss []string
		ok := true
		for i, w := range words {
			if n, fits := facts[i][f.ID]; fits {
				f.rank += n
			} else if ok = ok && !person[i] && !name[i] && w[0] < 0x80 && !unicode.IsDigit(rune(w[0])); ok {
				miss = append(miss, w)
			}
		}
		switch {
		case !ok:
		case len(miss) == 0:
			out = append(out, *f)
		case f.Kind == "image" || f.Kind == "video":
			k := strings.Join(miss, " ")
			looks[k] = append(looks[k], f)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if d := out[i].rank - out[j].rank; d > .5 || d < -.5 {
			return d > 0
		}
		return out[i].mtime > out[j].mtime
	})
	anyone := who != 0
	for _, p := range person {
		anyone = anyone || p
	}
	if len(looks) > 0 && len(looks) < 9 && e.sees() {
		out = append(out, e.lookAlike(looks, anyone)...)
	}
	return out
}

// lookAlike picks the photos that look like the words. Among the photos of one person it shows all of them, the best
// first: what someone wears is hard to see for the small model, so a fixed limit would often leave nothing.
func (e *Engine) lookAlike(groups map[string][]*Found, person bool) (out []Found) {
	zero, say := "a photo of something", "a photo of "
	if person {
		zero, say = "a person", "a person, "
	}
	base, err := e.words(zero)
	if err != nil {
		return nil
	}
	prints := map[int64][]byte{} // ponytail: read each time, 512 bytes a photo; keep them in memory if someone has 100 000
	r, err := e.DB.Query(`SELECT file,print FROM prints`)
	if err != nil {
		return nil
	}
	for r.Next() {
		var id int64
		var p []byte
		if r.Scan(&id, &p) == nil {
			prints[id] = p
		}
	}
	r.Close()
	for k, list := range groups {
		w, err := e.words(say + k)
		if err != nil {
			return nil
		}
		for _, f := range list {
			if p := prints[f.ID]; len(p) > 0 {
				f.rank, f.Alike = vision.Like(p, w)-vision.Like(p, base), true
				out = append(out, *f)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].rank > out[j].rank })
	for i, f := range out {
		if !person && (f.rank < alikeMin || f.rank < out[0].rank-alikeGap) {
			return out[:i]
		}
	}
	return out
}

// Warm loads the model for words before someone has finished typing.
func (e *Engine) Warm() {
	if e.sees() {
		go e.words("photo")
	}
}

// Group is a place or a type of paper with its number of files.
type Group struct {
	Name  string `json:"name"`
	Files int    `json:"files"`
}

func (e *Engine) groups(col string) []Group {
	out := []Group{}
	r, err := e.DB.Query(`SELECT ` + col + `,COUNT(*) n FROM files WHERE twin=0 AND ` + col + `<>'' GROUP BY 1 ORDER BY n DESC,1 LIMIT 60`)
	if err != nil {
		return out
	}
	defer r.Close()
	for r.Next() {
		var g Group
		if r.Scan(&g.Name, &g.Files) == nil {
			out = append(out, g)
		}
	}
	return out
}

// Overview is what the search page offers before anything is typed.
type Overview struct {
	People []Person `json:"people"`
	Places []Group  `json:"places"`
	Types  []Group  `json:"types"`
}

// Overview lists the people, places and types of papers.
func (e *Engine) Overview() Overview {
	return Overview{e.People(2), e.groups("place"), e.groups("type")}
}

// Details is everything Namakaran knows about one file.
type Details struct {
	Found
	Path   string   `json:"path"`
	Size   int64    `json:"size"`
	Old    string   `json:"old"` // the name it had
	Text   string   `json:"text"`
	Paper  bool     `json:"paper"` // it has enough printed words to teach its kind
	People []Person `json:"people"`
}

// File returns what is known about one file.
func (e *Engine) File(id int64) (d Details, err error) {
	d.ID = id
	if e.DB.QueryRow(`SELECT name,dir,kind,type,day,since,till,place,thumb IS NOT NULL,path,size,text FROM files WHERE id=?`, id).
		Scan(&d.Name, &d.Dir, &d.Kind, &d.Type, &d.Day, &d.Since, &d.Till, &d.Place, &d.Thumb, &d.Path, &d.Size, &d.Text) != nil {
		return d, userErr("That file is no longer there.")
	}
	d.Paper = letters(d.Text) >= 40
	if r := []rune(d.Text); len(r) > 600 {
		d.Text = string(r[:600]) + "…"
	}
	if e.DB.QueryRow(`SELECT src FROM moves WHERE dst=? AND state='done' ORDER BY id DESC LIMIT 1`, d.Path).Scan(&d.Old) == nil {
		d.Old = filepath.Base(d.Old)
	}
	d.People = e.peopleIn(id)
	return d, nil
}

// Pic returns a larger picture of a file.
func (e *Engine) Pic(id int64) []byte {
	var path, kind, ext string
	if e.DB.QueryRow(`SELECT path,kind,ext FROM files WHERE id=? AND cloud=0`, id).Scan(&path, &kind, &ext) == nil {
		if ext == "pdf" {
			kind = "pdf"
		}
		if kind == "image" || kind == "video" || kind == "pdf" {
			if v, err := e.look(path, kind); err == nil {
				return v.Pic
			}
		}
	}
	return e.Thumb(id)
}
