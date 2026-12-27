package classify

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// runsOut lists the groups of papers that are valid for a certain time.
var runsOut = map[string]bool{"Identity": true, "Vehicle": true, "Certificates": true, "Finance/Insurance": true, "Legal": true, "Education/Certificates": true}

var (
	reTill = regexp.MustCompile(`(?i)(valid(ity)?\s*(till|until|upto|up to|thru|through|to|:)|expir(y|es|ation)(\s*date)?|valid\s+date|validity|\bupto|\bup to|\btill|\buntil)[^\d\n]{0,14}$`)
	reFrom = regexp.MustCompile(`(?i)(valid(ity)?\s*from|with effect from|w\.?\s?e\.?\s?f\.?|effective (from|date)|commenc\w*|(period|insurance|cover|policy)[^\d\n]{0,24}from|start date)[^\d\n]{0,14}$`)
	reTo   = regexp.MustCompile(`(?i)^\s*(hrs|midnight|[\d: ]{0,9}(am|pm|hrs)?)?\s*(to|till|until|upto|up to|[-–])\s*(midnight|[\d:]{4,8}\s*(am|pm|hrs)?)?\s*(of|on)?\s*$`)
	reFY   = regexp.MustCompile(`(?i)(?:financial|academic|assessment|fiscal|acad\.?|fin\.?)\s*year\s*(?:of|is|:|-)?\s*(20\d\d)\s*[-–/]\s*(20)?(\d\d)\b|\b(?:for|during|valid)\s+(?:the\s+)?(?:years?|period|f\.?y\.?)?\s*:?\s*(20\d\d)\s*[-–/]\s*(20)?(\d\d)\b`)
	reSpan = regexp.MustCompile(`(?i)valid(?:ity)?\s*(?:is|:)?\s*(?:only\s*)?(?:for|period)?\s*(?:a\s*)?(?:period\s*of\s*)?(\d{1,2}|one|two|three|four|five|six|ten|twelve)\s*(?:\(\w+\)\s*)?(years?|months?)`)
	reEnds = regexp.MustCompile(`(?i)expiry|valid till|valid upto|valid until|validity`)
)

var numbers = map[string]int{"one": 1, "two": 2, "three": 3, "four": 4, "five": 5, "six": 6, "ten": 10, "twelve": 12}

func (d dated) String() string {
	if d.d == 0 {
		return fmt.Sprintf("%04d-%02d", d.y, d.m)
	}
	return fmt.Sprintf("%04d-%02d-%02d", d.y, d.m, d.d)
}

// Valid finds from when until when a paper is valid, each as a date, a month or only a year. issued is its own date, if known.
func Valid(text, issued string) (from, till string) {
	text = text[:min(len(text), 6000)]
	ds := Dates(text)
	for _, d := range ds {
		if d.y < 1950 || d.y > 2099 || d.pos > len(text) {
			continue
		}
		near := text[max(0, d.pos-44):d.pos]
		switch {
		case till == "" && reTill.MatchString(near):
			till = d.String()
		case from == "" && reFrom.MatchString(near):
			from = d.String()
			for _, x := range ds { // "from 01/04/2026 to 31/03/2027"
				if gap := x.pos - d.pos; till == "" && gap > 6 && gap < 60 && x.y >= d.y {
					between := strings.TrimLeft(text[d.pos:x.pos], " ")
					if _, rest, ok := cutDate(between); ok && reTo.MatchString(rest) {
						till = x.String()
					}
				}
			}
		}
	}
	if till == "" {
		if m := reFY.FindStringSubmatch(text); m != nil {
			a, b := m[1]+m[4], m[3]+m[6]
			if y, _ := strconv.Atoi(a); fmt.Sprintf("%02d", (y+1)%100) == b {
				return a, "20" + b
			}
		}
	}
	start := from
	if start == "" {
		start = issued
	}
	if at, err := time.Parse("2006-01-02", start); err == nil && till == "" {
		if m := reSpan.FindStringSubmatch(text); m != nil {
			n := numbers[strings.ToLower(m[1])]
			if n == 0 {
				n, _ = strconv.Atoi(m[1])
			}
			if strings.HasPrefix(strings.ToLower(m[2]), "y") {
				at = at.AddDate(n, 0, 0)
			} else {
				at = at.AddDate(0, n, 0)
			}
			return from, at.Format("2006-01-02")
		}
	}
	if till == "" && reEnds.MatchString(text) { // a passport prints the headings on one line and the dates on the next
		last := dated{}
		for _, d := range ds {
			if d.String() > last.String() {
				last = d
			}
		}
		if len(ds) > 1 && last.y >= 2000 && last.y < 2100 && last.String() > issued {
			till = last.String()
		}
	}
	if till != "" && from > till {
		from = ""
	}
	return from, till
}

// cutDate takes the date off the start of a text.
func cutDate(s string) (date, rest string, ok bool) {
	for _, re := range []*regexp.Regexp{reISO, reDMY, reDMonY, reMonDY, reMonY} {
		if i := re.FindStringIndex(s); i != nil && i[0] == 0 {
			return s[:i[1]], s[i[1]:], true
		}
	}
	return "", s, false
}

// Span writes the validity for a file name, such as "valid 2025-2026" or "valid till 2041-03-04".
func (r Result) Span() string {
	switch {
	case r.Till == "":
		return ""
	case r.From != "" && r.From[:4] != r.Till[:4]:
		return "valid " + r.From[:4] + "-" + r.Till[:4]
	}
	return "valid till " + r.Till
}

var (
	reTenth  = regexp.MustCompile(`(?i)\b(ssc|s\.s\.c|10\s?th|tenth|class x|x class|board of secondary education|secondary school (certificate|examination)|matriculation)\b`)
	reInter  = regexp.MustCompile(`(?i)\b(board of intermediate|intermediate public|intermediate)\b`)
	reTwelve = regexp.MustCompile(`(?i)\b(senior (school|secondary)|12\s?th|class xii|higher secondary)\b`)
	reShort  = regexp.MustCompile(`(?i)\bshort[\s_-]*(marks[\s_-]*)?memo|\bprovisional marks memo`)
	reLong   = regexp.MustCompile(`(?i)\blong[\s_-]*(marks[\s_-]*)?memo`)
)

// memo says which marks memo it is, such as "10th Class Short Memo". Boards print a short one first and a long one later.
func memo(stem, text string) string {
	all := strings.ReplaceAll(stem, "_", " ") + "\n" + text
	name, level := "Marks Memo", ""
	if reShort.MatchString(all) {
		name = "Short Memo"
	} else if reLong.MatchString(all) {
		name = "Long Memo"
	}
	switch {
	case reInter.MatchString(all):
		level = "Intermediate "
	case reTwelve.MatchString(all):
		level = "12th Class "
	case reTenth.MatchString(all):
		level = "10th Class "
	}
	return level + name
}

// Marks picks the printed words that all papers of one kind share: the headings, without numbers and the person's name.
func Marks(text, who string) (out []string) {
	seen := map[string]bool{}
	for _, w := range strings.Fields(norm(who)) {
		seen[w] = true
	}
	for _, w := range strings.Fields(norm(text)) {
		if len([]rune(w)) < 4 || seen[w] || strings.IndexFunc(w, unicode.IsDigit) >= 0 {
			continue
		}
		seen[w] = true
		if out = append(out, w); len(out) == 60 {
			break
		}
	}
	return
}

// Share says how many of those words another paper has, from 0 to 1.
func Share(marks []string, text string) float64 {
	if len(marks) < 5 {
		return 0
	}
	body, n := norm(text), 0
	for _, w := range marks {
		if strings.Contains(body, " "+w+" ") {
			n++
		}
	}
	return float64(n) / float64(len(marks))
}

// Taught is the result for a paper whose kind the person has named.
func Taught(label, stem, text string) Result {
	r := Result{Type: label, Score: 95, Why: "Looks like your “" + label + "”", Date: BestDate(text, stem, false)}
	if m := reNameIs.FindStringSubmatch(text); m != nil {
		r.Who = m[1]
	} else if m := rePerson.FindStringSubmatch(text); m != nil {
		r.Who = m[1]
	} else {
		r.Who = cardName(text)
	}
	r.Who = tidyName(reTail.ReplaceAllString(r.Who, ""))
	r.From, r.Till = Valid(text, r.Date)
	return r
}

var rePeople = regexp.MustCompile(`(?i)^((young|old|older|elderly|smiling|happy|little|small|adult|indian|two|three|four|five|several|group|of|a|the|bearded|tall)\s+)*(man|woman|boy|girl|person|people|men|women|boys|girls|lady|guy|child|children|kid|kids|baby|couple|friends|family|bride|groom)\b(\s+and\s+(man|woman|boy|girl|child|baby|dog))?`)

// WithPeople puts the names of people into a caption: "Man standing on beach" becomes "Teja standing on beach".
func WithPeople(caption string, names []string) string {
	if len(names) == 0 {
		return caption
	}
	who := names[0]
	if n := len(names); n > 1 {
		who = strings.Join(names[:n-1], ", ") + " and " + names[n-1]
	}
	if rest := rePeople.ReplaceAllString(caption, ""); rest != caption {
		return strings.TrimSpace(who + rest)
	}
	if caption == "" {
		return who
	}
	r := []rune(caption)
	r[0] = unicode.ToLower(r[0])
	return who + " " + string(r)
}
