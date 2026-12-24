package classify

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
)

// Result is a suggestion for one file.
type Result struct {
	Type   string // document type label, empty when unknown
	Folder string
	Name   string // new name without extension; empty keeps the current name
	Score  int    // 0 to 100
	Why    string
	Who    string
}

func norm(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte(' ')
	space := true
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) {
			b.WriteRune(unicode.ToLower(r))
			space = false
		} else if !space {
			b.WriteByte(' ')
			space = true
		}
	}
	if !space {
		b.WriteByte(' ')
	}
	return b.String()
}

type hits struct {
	t     *Type
	score int
	words []string
}

func match(name, text string) []hits {
	body := norm(text)
	title := norm(splitCamel(name))
	tight := ""
	if strings.Count(body, " ")*14 < len(body) { // PDF with missing spaces
		tight = strings.ReplaceAll(body, " ", "")
	}
	top := body // words near the top say more about what the document is
	if len(top) > 700 {
		top = top[:700]
	}
	has := func(k string) bool {
		if strings.Contains(body, " "+k+" ") {
			return true
		}
		return tight != "" && len(k) >= 9 && strings.Contains(tight, strings.ReplaceAll(k, " ", ""))
	}
	var out []hits
	for i := range Types {
		t := &Types[i]
		h := hits{t: t}
		add := func(list []string, pts int) {
			for _, k := range list {
				if has(k) {
					h.score += pts
					if pts == 3 && strings.Contains(top, " "+k+" ") {
						h.score += 2
					}
					if pts > 1 {
						h.words = append(h.words, k)
					}
				}
				if pts > 1 && strings.Contains(title, " "+k+" ") {
					h.score += pts + 1
					h.words = append(h.words, k)
				}
			}
		}
		add(t.Strong, 3)
		add(t.Medium, 2)
		if h.score > 0 { // weak words only support a real match
			add(t.Weak, 1)
		}
		if l := strings.ToLower(t.Label); h.score == 0 && strings.Contains(title, " "+l+" ") {
			h.score, h.words = 4, []string{l}
		}
		if h.score > 0 {
			out = append(out, h)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].score > out[j].score })
	return out
}

// Rule is a personal rule: any file containing Word goes to Folder.
type Rule struct{ Word, Folder string }

// Document looks at a document's name and text and suggests a folder and a name.
func Document(stem, text string, rules []Rule, rename string) Result {
	h := match(stem, text)
	var r Result
	if len(h) > 0 && h[0].score >= 2 {
		best := h[0]
		r.Type, r.Folder = best.t.Label, best.t.Folder
		switch {
		case best.score >= 7:
			r.Score = 92
		case best.score >= 5:
			r.Score = 82
		case best.score >= 4:
			r.Score = 72
		case best.score >= 3:
			r.Score = 60
		default:
			r.Score = 40
		}
		if len(h) > 1 && h[1].t.Folder != best.t.Folder && best.score-h[1].score < 2 {
			r.Score -= 25
		}
		w := uniq(best.words)
		if len(w) > 3 {
			w = w[:3]
		}
		r.Why = "Mentions " + quoteList(w)
		r.Who = who(best.t, text)
		junk := Unclear(stem)
		date := BestDate(text, stem, best.t.Monthly)
		if !junk && r.Score >= 80 && (r.Who != "" || date != "") {
			junk = addsNothing(stem, best.t) // "payslip.pdf" is true, but which month?
		}
		if rename == "all" || rename != "never" && junk {
			parts := []string{r.Type}
			if r.Who != "" {
				parts = append(parts, r.Who)
			}
			if date != "" {
				parts = append(parts, date)
			}
			r.Name = strings.Join(parts, " - ")
		}
	}
	if len(rules) > 0 {
		all := norm(stem + " " + text)
		for _, u := range rules {
			if k := strings.TrimSpace(norm(u.Word)); k != "" && strings.Contains(all, " "+k+" ") {
				r.Folder, r.Score, r.Why = u.Folder, 95, `Your rule for "`+u.Word+`"`
				break
			}
		}
	}
	return r
}

// addsNothing reports whether every word of a name is already covered by the document type.
func addsNothing(stem string, t *Type) bool {
	known := " " + strings.ToLower(t.Label) + " " + strings.Join(t.Strong, " ") + " " + strings.Join(t.Medium, " ") + " doc document file copy pdf scan my new "
	n := 0
	for _, w := range strings.Fields(norm(splitCamel(CopyStem(stem)))) {
		if !strings.Contains(known, " "+w+" ") {
			return false
		}
		n++
	}
	return n > 0
}

func uniq(in []string) (out []string) {
	seen := map[string]bool{}
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return
}

func quoteList(w []string) string {
	for i := range w {
		w[i] = `"` + w[i] + `"`
	}
	if len(w) > 1 {
		return strings.Join(w[:len(w)-1], ", ") + " and " + w[len(w)-1]
	}
	return strings.Join(w, "")
}

var reCamel = regexp.MustCompile(`([a-z])([A-Z])`)

func splitCamel(s string) string { return reCamel.ReplaceAllString(s, "$1 $2") }

var (
	reJunk = regexp.MustCompile(`(?i)^((download(ed)?|doc(ument)?|scan(ned)?|img|image|pic|photo|file|untitled|new( microsoft)?( word| excel| text| powerpoint| rich text)?( document| worksheet| presentation)?|unnamed|temp|tmp|test|copy( of)?|final|attachment|pdf|print|page|output|export|data|response|report|letter|form|note|notes|abc|xyz|aaa|adobe scan|camscanner|whatsapp (image|document|video|audio)|book|sheet|presentation|view|get|index|converted|merged|signed|compressed|statement|invoice|bill|receipt|certificate|application|e?ticket)[\s_\-]*)+[\s_\-().0-9]*$`)
	reCopy = regexp.MustCompile(`(?i)(\s*\(\d+\)|\s*-\s*copy(\s*\(\d+\))?|\s+copy)+$`)
	reHex  = regexp.MustCompile(`(?i)^[0-9a-f]{8,}(-[0-9a-f]{4,})*$`)
	reWA   = regexp.MustCompile(`(?i)^(doc|img|vid|aud|ptt|stk)-\d{8}-wa\d+`)
	reDate = regexp.MustCompile(`\d+`)
)

// CopyStem removes " (1)" and " - Copy" endings.
func CopyStem(stem string) string { return strings.TrimSpace(reCopy.ReplaceAllString(stem, "")) }

// Unclear reports whether a file name says nothing useful, such as "scan0042" or "download (3)".
func Unclear(stem string) bool {
	s := CopyStem(stem)
	if s == "" || reWA.MatchString(s) || reHex.MatchString(s) || reJunk.MatchString(s) {
		return true
	}
	plain := strings.TrimSpace(strings.Map(func(r rune) rune {
		if r == '_' || r == '-' || r == '.' {
			return ' '
		}
		return r
	}, splitCamel(s)))
	if reJunk.MatchString(plain) {
		return true
	}
	words, letters, digits, longest := 0, 0, 0, 0
	for _, w := range strings.Fields(plain) {
		l, d := 0, 0
		for _, r := range w {
			if unicode.IsLetter(r) || unicode.IsMark(r) {
				l++
			} else if unicode.IsDigit(r) {
				d++
			}
		}
		letters += l
		digits += d
		if l >= 3 && d == 0 {
			words++
		}
		if len(w) > longest {
			longest = len(w)
		}
	}
	if words == 0 && letters < 6 {
		return true
	}
	return words == 0 && digits >= 4 || words <= 1 && digits > letters*2 && digits >= 10 || words == 0 && longest >= 16
}
