package engine

import (
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"

	"beeruva/internal/classify"
	"beeruva/internal/sys"
)

var camel = regexp.MustCompile(`([a-z])([A-Z])`)

// searchName is what the name column of the search index holds: the name plus its library folders.
func searchName(p, lib string) string {
	n := filepath.Base(p)
	s := n + " " + camel.ReplaceAllString(stem(n), "$1 $2")
	if sys.Inside(p, lib) {
		if rel, err := filepath.Rel(lib, filepath.Dir(p)); err == nil {
			s += " " + rel
		}
	}
	return s
}

// Found is one search result.
type Found struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Folder string `json:"folder"`
	Path   string `json:"path"`
	Lib    bool   `json:"lib"`
	Kind   string `json:"kind"`
	Ext    string `json:"ext"`
	Size   int64  `json:"size"`
	At     int64  `json:"at"`
	Bit    string `json:"bit"` // matching piece of text; matches sit between \x01 and \x02
}

// Words that mean the same thing, so "cv" finds a resume without needing AI.
var same = func() map[string][]string {
	m := map[string][]string{}
	for _, g := range [][]string{
		{"bill", "invoice", "receipt"}, {"resume", "cv", "biodata", "curriculum"}, {"salary", "payslip", "payroll"},
		{"marks", "marksheet", "memo", "grade", "grades"}, {"aadhaar", "aadhar", "adhar", "uidai", "ఆధార్"}, {"licence", "license"},
		{"ticket", "pnr", "boarding"}, {"medicine", "prescription", "tablet"}, {"doctor", "hospital", "medical"},
		{"current", "electricity", "power"}, {"photo", "picture", "image"}, {"land", "pattadar", "pahani", "survey"},
		{"exam", "hall", "admit"}, {"quote", "quotation", "estimate"}, {"agreement", "contract", "deed"}, {"loan", "emi"},
		{"insurance", "policy"}, {"bank", "statement"}, {"tax", "itr", "form16"}, {"bike", "vehicle", "car", "rc"}, {"blood", "lab"},
	} {
		for _, a := range g {
			for _, b := range g {
				if a != b {
					m[a] = append(m[a], b)
				}
			}
		}
	}
	return m
}()

var kindWords = map[string]string{
	"pdf": "f.ext='pdf'", "pdfs": "f.ext='pdf'", "word": "f.ext IN ('doc','docx')", "excel": "f.kind='sheet'", "spreadsheet": "f.kind='sheet'",
	"ppt": "f.kind='slides'", "presentation": "f.kind='slides'", "video": "f.kind='video'", "videos": "f.kind='video'", "photos": "f.kind='image'",
	"photo": "f.kind='image'", "picture": "f.kind='image'", "pictures": "f.kind='image'", "image": "f.kind='image'", "images": "f.kind='image'",
	"zip": "f.kind='archive'", "audio": "f.kind='audio'", "installer": "f.kind='app'",
}

var filler = map[string]bool{"the": true, "my": true, "of": true, "from": true, "for": true, "in": true, "a": true, "an": true, "file": true, "files": true,
	"document": true, "documents": true, "show": true, "find": true, "me": true, "where": true, "is": true, "to": true, "with": true, "and": true, "on": true, "about": true}

var monthNo = map[string]string{"january": "01", "february": "02", "march": "03", "april": "04", "may": "05", "june": "06", "july": "07", "august": "08",
	"september": "09", "october": "10", "november": "11", "december": "12", "jan": "01", "feb": "02", "mar": "03", "apr": "04", "jun": "06", "jul": "07",
	"aug": "08", "sep": "09", "oct": "10", "nov": "11", "dec": "12"}

func timeWords(q string) (string, []string, []any) {
	now := time.Now()
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	month := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.Local)
	yr := time.Date(now.Year(), 1, 1, 0, 0, 0, 0, time.Local)
	for _, t := range []struct {
		words    string
		from, to time.Time
	}{
		{"today", day, now}, {"yesterday", day.AddDate(0, 0, -1), day}, {"this week", day.AddDate(0, 0, -6), now}, {"last week", day.AddDate(0, 0, -13), day.AddDate(0, 0, -5)},
		{"this month", month, now}, {"last month", month.AddDate(0, -1, 0), month}, {"this year", yr, now}, {"last year", yr.AddDate(-1, 0, 0), yr},
	} {
		if strings.Contains(" "+q+" ", " "+t.words+" ") {
			return strings.Replace(q, t.words, " ", 1), []string{"f.mtime BETWEEN ? AND ?"}, []any{t.from.UnixNano(), t.to.Add(time.Minute).UnixNano()}
		}
	}
	return q, nil, nil
}

// Search finds files by name, folder and content.
func (e *Engine) Search(q, folder string, limit int) []Found {
	lib := e.Library()
	q = strings.ToLower(strings.Join(strings.Fields(q), " "))
	rest, where, args := timeWords(q)
	if folder != "" {
		dir := filepath.Join(lib, filepath.FromSlash(classify.SafeFolder(folder)))
		where = append(where, `(f.dir=? OR substr(f.dir,1,?)=?)`)
		pre := dir + string(filepath.Separator)
		args = append(args, dir, len([]rune(pre)), pre)
	}
	var terms []string
	words := strings.FieldsFunc(rest, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r) })
	for _, w := range words {
		if filler[w] {
			continue
		}
		if k := kindWords[w]; k != "" && len(words) > 1 {
			where = append(where, k)
			continue
		}
		alt := []string{`"` + w + `"*`}
		for _, s := range same[w] {
			alt = append(alt, `"`+s+`"`)
		}
		if m := monthNo[w]; m != "" {
			alt = append(alt, `name : "`+m+`"`)
		}
		terms = append(terms, "("+strings.Join(alt, " OR ")+")")
	}
	if len(terms) == 0 {
		if len(where) == 0 {
			where = append(where, "1")
		}
		return e.found(`SELECT f.id,f.name,f.dir,f.kind,f.ext,f.size,f.mtime,'' FROM files f WHERE `+strings.Join(where, " AND ")+` ORDER BY f.mtime DESC LIMIT ?`, append(args, limit), lib)
	}
	run := func(join string) []Found {
		w := append([]string{"fts MATCH ?"}, where...)
		a := append([]any{strings.Join(terms, join)}, args...)
		return e.found(`SELECT f.id,f.name,f.dir,f.kind,f.ext,f.size,f.mtime,snippet(fts,1,char(1),char(2),'…',14) FROM fts JOIN files f ON f.id=fts.rowid
			WHERE `+strings.Join(w, " AND ")+` ORDER BY bm25(fts,8.0,1.0), f.mtime DESC LIMIT ?`, append(a, limit), lib)
	}
	out := run(" AND ")
	if len(out) == 0 && len(terms) > 1 {
		out = run(" OR ")
	}
	return out
}

func (e *Engine) found(q string, a []any, lib string) []Found {
	out := []Found{}
	r, err := e.DB.Query(q, a...)
	if err != nil {
		return out
	}
	defer r.Close()
	for r.Next() {
		var f Found
		var ns int64
		if r.Scan(&f.ID, &f.Name, &f.Folder, &f.Kind, &f.Ext, &f.Size, &ns, &f.Bit) != nil {
			continue
		}
		f.At = ns / 1e9
		f.Path = filepath.Join(f.Folder, f.Name)
		if sys.Inside(f.Folder, lib) {
			f.Lib = true
			if rel, err := filepath.Rel(lib, f.Folder); err == nil {
				f.Folder = filepath.ToSlash(rel)
			}
		}
		if !strings.Contains(f.Bit, "\x01") {
			f.Bit = ""
		}
		f.Bit = strings.Join(strings.Fields(f.Bit), " ")
		out = append(out, f)
	}
	return out
}

// Shelf is one library folder and how many files it holds.
type Shelf struct {
	Folder string `json:"folder"`
	Files  int    `json:"files"`
}

// Shelves lists the library's folders.
func (e *Engine) Shelves() []Shelf {
	out := []Shelf{}
	lib := e.Library()
	pre := lib + string(filepath.Separator)
	r, err := e.DB.Query(`SELECT dir,COUNT(*) FROM files WHERE substr(dir,1,?)=? GROUP BY dir ORDER BY dir`, len([]rune(pre)), pre)
	if err != nil {
		return out
	}
	defer r.Close()
	for r.Next() {
		var s Shelf
		r.Scan(&s.Folder, &s.Files)
		if rel, err := filepath.Rel(lib, s.Folder); err == nil {
			s.Folder = filepath.ToSlash(rel)
			out = append(out, s)
		}
	}
	return out
}

// Path returns the location of an indexed file.
func (e *Engine) Path(id int64) (path, kind string, ok bool) {
	ok = e.DB.QueryRow(`SELECT path,kind FROM files WHERE id=?`, id).Scan(&path, &kind) == nil
	return
}
