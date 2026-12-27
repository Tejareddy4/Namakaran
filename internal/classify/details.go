package classify

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

var months = map[string]int{"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "jun": 6, "jul": 7, "aug": 8, "sep": 9, "oct": 10, "nov": 11, "dec": 12}

const mon = `(jan(?:uary)?|feb(?:ruary)?|mar(?:ch)?|apr(?:il)?|may|june?|july?|aug(?:ust)?|sept?(?:ember)?|oct(?:ober)?|nov(?:ember)?|dec(?:ember)?)`

var (
	reISO   = regexp.MustCompile(`\b(19[5-9]\d|20[0-4]\d)[-/.](0?[1-9]|1[0-2])[-/.](0?[1-9]|[12]\d|3[01])\b`)
	reDMY   = regexp.MustCompile(`\b(0?[1-9]|[12]\d|3[01])[-/.](0?[1-9]|1[0-2])[-/.](19[5-9]\d|20[0-4]\d|\d{2})\b`)
	reDMonY = regexp.MustCompile(`(?i)\b(0?[1-9]|[12]\d|3[01])(?:st|nd|rd|th)?[-\s,/]*` + mon + `[a-z]*\.?[-\s,/']*(19[5-9]\d|20[0-4]\d|\d{2})\b`)
	reMonDY = regexp.MustCompile(`(?i)\b` + mon + `\.?\s+(0?[1-9]|[12]\d|3[01])(?:st|nd|rd|th)?,?\s+(19[5-9]\d|20[0-4]\d)\b`)
	reMonY  = regexp.MustCompile(`(?i)\b` + mon + `[-\s,']*(20[0-4]\d)\b`)
	reStem  = regexp.MustCompile(`(20[0-4]\d)(0[1-9]|1[0-2])(0[1-9]|[12]\d|3[01])`)
)

type dated struct {
	y, m, d int // d is 0 for a month only
	pos     int
	score   int
}

func year(s string) int {
	n, _ := strconv.Atoi(s)
	if n < 100 {
		if n > time.Now().Year()%100+1 {
			return 1900 + n
		}
		return 2000 + n
	}
	return n
}

// Dates finds every date in the text.
func Dates(text string) []dated {
	if len(text) > 6000 {
		text = text[:6000]
	}
	var out []dated
	add := func(y, m, d, pos int) {
		if d > 0 && time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC).Day() != d {
			return
		}
		out = append(out, dated{y: y, m: m, d: d, pos: pos})
	}
	at := func(i []int, n int) string { return text[i[2*n]:i[2*n+1]] }
	num := func(s string) int { n, _ := strconv.Atoi(s); return n }
	for _, i := range reISO.FindAllStringSubmatchIndex(text, 30) {
		add(year(at(i, 1)), num(at(i, 2)), num(at(i, 3)), i[0])
	}
	for _, i := range reDMY.FindAllStringSubmatchIndex(text, 30) {
		add(year(at(i, 3)), num(at(i, 2)), num(at(i, 1)), i[0])
	}
	for _, i := range reDMonY.FindAllStringSubmatchIndex(text, 30) {
		add(year(at(i, 3)), months[strings.ToLower(at(i, 2))[:3]], num(at(i, 1)), i[0])
	}
	for _, i := range reMonDY.FindAllStringSubmatchIndex(text, 30) {
		add(year(at(i, 3)), months[strings.ToLower(at(i, 1))[:3]], num(at(i, 2)), i[0])
	}
	for _, i := range reMonY.FindAllStringSubmatchIndex(text, 30) {
		add(year(at(i, 2)), months[strings.ToLower(at(i, 1))[:3]], 0, i[0])
	}
	return out
}

var goodNear = []string{"invoice date", "bill date", "statement date", "date of issue", "issue date", "issued", "dated", "receipt date", "report date", "journey", "travel date", "exam date", "date of exam", "for the month", "pay period", "bill month", "order date", "date:", "date :", "period", "date -", "held on", "departure"}
var badNear = []string{"birth", "dob", "d.o.b", "born", "due", "valid", "expir", "until", "before", "last date", "established", "since", "renewal"}

// BestDate picks the date that belongs in the file name, or returns an empty string.
func BestDate(text, stem string, monthly bool) string {
	now := time.Now()
	ds := Dates(text)
	low := strings.ToLower(text[:min(len(text), 6200)])
	best := -1
	for i := range ds {
		d := &ds[i]
		if d.y < 1990 || d.y > now.Year()+1 {
			d.score = -100
			continue
		}
		from := max(0, d.pos-32)
		if d.pos > len(low) {
			continue
		}
		near := low[from:d.pos]
		if k := strings.LastIndexByte(near, '\n'); k >= 0 && len(strings.TrimSpace(near[k:])) > 2 {
			near = near[k:]
		}
		for k, w := range goodNear {
			if strings.Contains(near, w) {
				d.score += 7
				if k > 4 { // the first few are the clearest
					d.score -= 2
				}
				break
			}
		}
		for _, w := range badNear {
			if strings.Contains(near, w) {
				d.score -= 8
				break
			}
		}
		if monthly && strings.HasSuffix(strings.TrimSpace(near), " to") { // "01/11/2026 to 30/11/2026"
			d.score += 8
		}
		if d.d == 0 && !monthly {
			d.score -= 2
		}
		if time.Date(d.y, time.Month(d.m), max(d.d, 1), 0, 0, 0, 0, time.Local).After(now.AddDate(0, 6, 0)) {
			d.score -= 4
		}
		d.score -= min(d.pos/900, 4)
		if best < 0 || d.score > ds[best].score {
			best = i
		}
	}
	if best >= 0 && ds[best].score > -4 {
		d := ds[best]
		if monthly || d.d == 0 {
			return fmt.Sprintf("%04d-%02d", d.y, d.m)
		}
		return fmt.Sprintf("%04d-%02d-%02d", d.y, d.m, d.d)
	}
	if m := reStem.FindStringSubmatch(stem); m != nil {
		if monthly {
			return m[1] + "-" + m[2]
		}
		return m[1] + "-" + m[2] + "-" + m[3]
	}
	return ""
}

var banks = [][2]string{
	{"state bank of india", "SBI"}, {"hdfc bank", "HDFC Bank"}, {"icici bank", "ICICI Bank"}, {"axis bank", "Axis Bank"},
	{"kotak mahindra", "Kotak Bank"}, {"union bank of india", "Union Bank"}, {"canara bank", "Canara Bank"}, {"bank of baroda", "Bank of Baroda"},
	{"punjab national bank", "PNB"}, {"indian overseas bank", "IOB"}, {"indian bank", "Indian Bank"}, {"bank of india", "Bank of India"},
	{"central bank of india", "Central Bank"}, {"idfc first", "IDFC First"}, {"indusind", "IndusInd Bank"}, {"yes bank", "Yes Bank"},
	{"federal bank", "Federal Bank"}, {"rbl bank", "RBL Bank"}, {"au small finance", "AU Bank"}, {"american express", "American Express"},
	{"telangana grameena bank", "Telangana Grameena Bank"}, {"andhra pradesh grameena", "AP Grameena Bank"}, {"grameena vikas bank", "Grameena Vikas Bank"},
	{"karnataka bank", "Karnataka Bank"}, {"south indian bank", "South Indian Bank"}, {"bank of maharashtra", "Bank of Maharashtra"}, {"idbi", "IDBI Bank"}, {"uco bank", "UCO Bank"},
}

var insurers = [][2]string{
	{"life insurance corporation", "LIC"}, {"star health", "Star Health"}, {"hdfc ergo", "HDFC Ergo"}, {"icici lombard", "ICICI Lombard"}, {"bajaj allianz", "Bajaj Allianz"},
	{"new india assurance", "New India Assurance"}, {"acko", "Acko"}, {"go digit", "Digit"}, {"tata aig", "Tata AIG"}, {"sbi life", "SBI Life"}, {"care health", "Care Health"},
	{"niva bupa", "Niva Bupa"}, {"united india insurance", "United India"}, {"oriental insurance", "Oriental Insurance"}, {"national insurance", "National Insurance"},
}

var utilities = [][2]string{
	{"airtel", "Airtel"}, {"jio", "Jio"}, {"bsnl", "BSNL"}, {"act fibernet", "ACT Fibernet"}, {"vodafone", "Vi"},
	{"southern power distribution company of telangana", "TGSPDCL"}, {"northern power distribution company of telangana", "TGNPDCL"},
	{"tgspdcl", "TGSPDCL"}, {"tsspdcl", "TGSPDCL"}, {"tgnpdcl", "TGNPDCL"}, {"tsnpdcl", "TGNPDCL"}, {"apspdcl", "APSPDCL"}, {"apepdcl", "APEPDCL"}, {"bescom", "BESCOM"},
}

func pick(list [][2]string, body string) string {
	at, name := -1, ""
	for _, b := range list {
		if i := strings.Index(body, " "+b[0]); i >= 0 && (at < 0 || i < at) {
			at, name = i, b[1]
		}
	}
	return name
}

const person = `((?:[A-Z][A-Za-z]*\.?[ \t]+){0,3}[A-Z][A-Za-z]{2,}(?:[ \t]+[A-Z]\b)?)`

var (
	rePerson  = regexp.MustCompile(`(?:certify that|certified that|presented to|awarded to)\s*:?\s*(?:(?:Mr|Ms|Mrs|Sri|Smt|Kum|Miss|Shri)\b\.?\s*/?\s*)*` + person)
	reNameIs  = regexp.MustCompile(`(?im)^\s*(?:patient name|name of the (?:patient|candidate|student|employee)|patient|candidate(?:'s)? name|student name|employee name|passenger name|insured name|name)[ \t]*[:\-][ \t]*(?:(?:Mr|Ms|Mrs|Sri|Smt|Kum|Miss|Shri|Master|Baby)\b\.?[ \t]*)?((?:[A-Za-z]+(?:-[A-Za-z]+)*\.?[ \t]?){1,4})`)
	reSeller  = regexp.MustCompile(`(?im)^\s*(?:sold by|seller|supplier|from|vendor)[ \t]*[:\-][ \t]*([A-Za-z][A-Za-z0-9&.,' \-]{3,48})`)
	rePaidTo  = regexp.MustCompile(`(?im)^\s*(?:paid|payment|sent|transferred) to[ \t]*:?[ \t]*\n?[ \t]*([A-Za-z][A-Za-z0-9&.,' \-]{2,48})`)
	reNoTitle = regexp.MustCompile(`(?i)invoice|receipt|payment|paid|success|transaction|statement|date|page|gstin|original|duplicate|copy|phone|email|@|www|http|address|road|street|quotation|bill|order|payslip|salary|curriculum|resume|\bno\b|contact|mobile|certificate|report|government|department|:|\d{3}`)
)

func who(t *Type, text string) string {
	if len(text) > 5000 {
		text = text[:5000]
	}
	body := norm(text)
	var w string
	switch t.Label {
	case "Bank Statement", "Credit Card Statement", "Loan":
		w = pick(banks, body)
	case "Insurance Policy":
		w = pick(insurers, body)
	case "Electricity Bill", "Phone or Internet Bill":
		w = pick(utilities, body)
	case "Invoice", "Receipt", "Quotation", "Purchase Order":
		if m := reSeller.FindStringSubmatch(text); m != nil {
			w = m[1]
		} else if m := rePaidTo.FindStringSubmatch(text); m != nil {
			w = m[1]
		} else {
			w = heading(text, 5)
		}
	case "Payslip", "Offer Letter", "Experience Letter":
		w = heading(text, 4)
	case "Resume":
		w = heading(text, 3)
		if n := len(strings.Fields(w)); n < 1 || n > 4 {
			w = ""
		}
	case "Certificate", "Income Certificate", "EWS Certificate", "Community Certificate", "Residence Certificate", "Degree Certificate", "Birth Certificate":
		if m := rePerson.FindStringSubmatch(text); m != nil {
			w = m[1]
		}
	case "Aadhaar Card", "PAN Card", "Driving Licence", "Voter ID", "Passport":
		if m := reNameIs.FindStringSubmatch(text); m != nil {
			w = m[1]
		} else {
			w = cardName(text)
		}
	case "Marks Memo", "Hall Ticket", "Lab Report", "Prescription", "Discharge Summary", "Travel Ticket", "Form 16", "Exam Application":
		if m := reNameIs.FindStringSubmatch(text); m != nil {
			w = m[1]
		}
	}
	if t.Group == "Finance/Bills" || t.Group == "Finance/Bank Statements" || t.Group == "Finance/Credit Cards" || t.Group == "Finance/Insurance" || t.Label == "Loan" {
		return w // already a proper short name
	}
	return tidyName(reTail.ReplaceAllString(w, ""))
}

// Words from the next column that sometimes stick to a person's name.
var reTail = regexp.MustCompile(`(?i)[ \t]+(age|sex|gender|date|hall|roll|reg|registration|father|mother|s/o|d/o|w/o|dob|id|no|ref|pnr|designation|department)\b.*$`)

// heading returns the first line that looks like a company or person name.
func heading(text string, lines int) string {
	n := 0
	for _, l := range strings.Split(text, "\n") {
		l, _, _ = strings.Cut(strings.TrimSpace(l), "\t")
		if l == "" {
			continue
		}
		if n++; n > lines {
			return ""
		}
		letters := 0
		for _, r := range l {
			if unicode.IsLetter(r) || r == ' ' || r == '&' || r == '.' {
				letters++
			}
		}
		c := len([]rune(l))
		if c >= 4 && c <= 48 && letters*10 >= c*9 && !reNoTitle.MatchString(l) {
			return l
		}
	}
	return ""
}

func tidyName(s string) string {
	s = HideNumbers(s)
	s = strings.Trim(strings.Join(strings.Fields(s), " "), " .,-'")
	if len([]rune(s)) < 3 {
		return ""
	}
	if s == strings.ToUpper(s) && len(s) > 5 { // TEJA REDDY becomes Teja Reddy
		f := strings.Fields(strings.ToLower(s))
		for i, w := range f {
			r := []rune(w)
			r[0] = unicode.ToUpper(r[0])
			f[i] = string(r)
		}
		s = strings.Join(f, " ")
	}
	r := []rune(s)
	if len(r) > 40 {
		s = strings.TrimSpace(string(r[:40]))
	}
	return s
}

var reLongNo = regexp.MustCompile(`\d[\d\s-]{6,}\d`)

// HideNumbers removes long ID and account numbers from a suggested name but keeps dates.
func HideNumbers(s string) string {
	return strings.Join(strings.Fields(reLongNo.ReplaceAllStringFunc(s, func(m string) string {
		t := strings.TrimSpace(m)
		if len(t) == 10 && reISO.MatchString(t) {
			return m
		}
		return ""
	})), " ")
}

// NeedsTitle lists the document types where "what is it about" matters more than the type itself,
// so a title written by the local AI beats the built-in name.
func NeedsTitle(t string) bool {
	switch t {
	case "", "Meeting Notes", "Application Letter", "Agreement", "Rental Agreement", "Project Report", "Study Notes":
		return true
	}
	return false
}

var reOnDate = regexp.MustCompile(`(?i)\s*,?\s+((held )?on|dated|date)\s+\d.*$`)

// TitleWithDate puts one clean date at the end of a title.
func TitleWithDate(title, date string) string {
	title = strings.Trim(HideNumbers(title), " -,.")
	if r := []rune(title); len(r) > 0 {
		r[0] = unicode.ToUpper(r[0])
		title = string(r)
	}
	if date == "" {
		return title
	}
	if t := reOnDate.ReplaceAllString(title, ""); len(t) > 5 {
		title = t
	}
	return title + " " + date
}

var reserved = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[0-9]|lpt[0-9])(\..*)?$`)

// SafeName turns text into a name Windows accepts.
func SafeName(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 32 || strings.ContainsRune(`<>:"/\|?*`, r) {
			return ' '
		}
		return r
	}, s)
	s = strings.Trim(strings.Join(strings.Fields(s), " "), " .")
	for len(s) > 140 {
		r := []rune(s)
		s = strings.TrimRight(string(r[:len(r)-1]), " .")
	}
	if reserved.MatchString(s) {
		s += "_"
	}
	return s
}
