package classify

import (
	"regexp"
	"strings"
	"unicode"
)

// Need says what a file name needs.
type Need int

const (
	Good  Need = iota // leave it alone
	Clean             // only "copy copy (2)" has to go
	Read              // the name says nothing, so look inside the file
)

// Check decides from the name alone, so files with good names are never opened.
func Check(stem string) Need {
	base := CopyStem(stem)
	if reSeries.MatchString(base) {
		if base != stem {
			return Clean
		}
		return Good
	}
	if Unclear(base) || typeOnly(base) {
		return Read
	}
	if m := reNumbered.FindStringSubmatch(base); m != nil && (Unclear(m[1]) || typeOnly(m[1])) { // "aadhaar 3", "other2"
		return Read
	}
	if base != stem {
		return Clean
	}
	return Good
}

// reSeries is a name whose number means something, such as "Chapter 3".
var reSeries = regexp.MustCompile(`(?i)^(chapter|ch|lecture|unit|module|part|week|day|semester|sem|class|lesson|episode|season|vol|volume|version|step|assignment|exercise|round|level)[\s_\-.]*\d{1,3}$`)

var reNumbered = regexp.MustCompile(`^(.*[\p{L}\p{M})])[\s_\-.]*\d{1,3}$`)

// known holds, for each document type, the words that say no more than the type itself.
var known = func() (out []string) {
	for _, t := range Types {
		out = append(out, " "+strings.ToLower(t.Label)+" "+strings.Join(t.Strong, " ")+" "+strings.Join(t.Medium, " ")+" doc document file copy pdf scan my new ")
	}
	return
}()

// typeOnly reports a name such as "aadhar" or "electricity bill": true, but whose, and which one?
func typeOnly(stem string) bool {
	words := strings.Fields(norm(splitCamel(CopyStem(stem))))
next:
	for _, k := range known {
		for _, w := range words {
			if !strings.Contains(k, " "+w+" ") {
				continue next
			}
		}
		return len(words) > 0
	}
	return false
}

// DocName builds "Ravi Kumar Aadhaar Card", "Ravi Kumar Income Certificate 2025-06-02 valid 2025-2026" or "Kaveri Stores Invoice 2026-12-04".
func DocName(r Result) string {
	who := r.Who
	if strings.Contains(norm(who), norm(r.Type)) {
		who = ""
	}
	return SafeName(strings.Join(strings.Fields(who+" "+r.Type+" "+r.Date+" "+r.Span()), " "))
}

var (
	reLead   = regexp.MustCompile(`(?i)^\s*(?:(?:this|the|here|it|there|an?)\s+)?(?:(?:is|are|shows?|image|picture|photo|photograph|screenshot|close-?up|view|scene)\s+)*(?:of\s+)?(?:(?:an?|the|some)\s+)?`)
	reCalled = regexp.MustCompile(`\s+(?:named|called)(?:\s+\p{Lu}[\p{L}'-]*)+`) // the model cannot know names, so it made this up
	article  = map[string]bool{"a": true, "an": true, "the": true, "its": true, "his": true, "her": true, "their": true}
	joint    = map[string]bool{"with": true, "on": true, "in": true, "at": true, "near": true, "of": true, "that": true, "which": true, "through": true, "over": true, "under": true, "by": true, "from": true, "to": true, "for": true, "while": true, "against": true, "behind": true, "beside": true, "into": true, "during": true}
	vague    = map[string]bool{"image": true, "picture": true, "photo": true, "text": true, "unknown": true, "object": true, "background": true, "none": true}
)

// CaptionName turns the model's caption into a short file name, or nothing if it is of no use.
func CaptionName(c string) string {
	c, _, _ = strings.Cut(strings.TrimSpace(c), "\n")
	if i := strings.IndexAny(c, ",.;:!?("); i > 0 {
		c = c[:i]
	}
	c = reCalled.ReplaceAllString(c, "")
	c = reLead.ReplaceAllString(strings.Trim(c, `"'* `), "")
	var w []string
	for _, x := range strings.Fields(c) {
		if !article[strings.ToLower(x)] {
			w = append(w, x)
		}
	}
	if len(w) > 7 { // end before a joining word, not in the middle of a phrase
		cut := 7
		for i := 2; i <= 7; i++ {
			if joint[strings.ToLower(w[i])] {
				cut = i
			}
		}
		w = w[:cut]
	}
	for len(w) > 0 && (joint[strings.ToLower(w[len(w)-1])] || strings.EqualFold(w[len(w)-1], "and") || strings.EqualFold(w[len(w)-1], "is")) {
		w = w[:len(w)-1]
	}
	if len(w) == 0 || len(w) == 1 && (vague[strings.ToLower(w[0])] || len([]rune(w[0])) < 3) {
		return ""
	}
	r := []rune(HideNumbers(strings.Join(w, " ")))
	if len(r) == 0 {
		return ""
	}
	r[0] = unicode.ToUpper(r[0])
	return SafeName(string(r))
}

var (
	reUID     = regexp.MustCompile(`(?:^|[^\d])\d{4} \d{4} \d{4}(?:[^\d]|$)`)
	reBorn    = regexp.MustCompile(`(?i)\b(dob|d\.o\.b|date of birth|year of birth|yob)\b|\b(s/o|d/o|w/o|c/o)\b`)
	reNameTag = regexp.MustCompile(`(?i)(^|[/|\s])name\s*:?$`)
	reNotName = regexp.MustCompile(`(?i)government|govt|india|authority|identi|department|permanent|account|number|card|male|father|husband|mother|birth|address|aadhaar|enrol|licen[cs]e|signature|income|\bto\b|\bvid\b`)
)

// cardName finds the holder's name on an ID card, where the name usually has no label.
func cardName(text string) string {
	var lines []string
	for _, l := range strings.Split(text, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
	}
	name := func(l string) string {
		n := 0
		for _, r := range l {
			if unicode.IsLetter(r) && r > 127 || unicode.IsDigit(r) {
				return ""
			}
			if unicode.IsLetter(r) {
				n++
			}
		}
		if f := len(strings.Fields(l)); n < 4 || n*10 < len(l)*8 || len(l) > 40 || f > 5 || reNotName.MatchString(l) || !unicode.IsUpper([]rune(l)[0]) {
			return ""
		}
		return l
	}
	for i, l := range lines { // "Name", then the name on the next line
		if i+1 < len(lines) && reNameTag.MatchString(l) && !reNotName.MatchString(l) {
			if n := name(lines[i+1]); n != "" {
				return n
			}
		}
	}
	for i, l := range lines { // an older PAN card prints the holder's name right under the heading
		if strings.Contains(strings.ToLower(l), "income tax department") {
			for _, m := range lines[i+1 : min(len(lines), i+4)] {
				if n := name(m); n != "" {
					return n
				}
			}
		}
	}
	for i, l := range lines { // Aadhaar prints it just above the date of birth
		if reBorn.MatchString(l) {
			for k := i - 1; k >= 0 && k >= i-3; k-- {
				if n := name(lines[k]); n != "" {
					return n
				}
			}
		}
	}
	return ""
}
