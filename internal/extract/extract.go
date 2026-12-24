// Package extract reads text and picture details out of files.
// It runs inside a separate helper process, so a broken file can never crash or bloat the main app.
package extract

import (
	"archive/zip"
	"bufio"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/ledongthuc/pdf"
)

const maxPart = 24 << 20

// Readable lists the file types whose text can be read.
var Readable = map[string]bool{
	"txt": true, "md": true, "csv": true, "log": true, "html": true, "htm": true, "rtf": true, "eml": true,
	"docx": true, "xlsx": true, "pptx": true, "odt": true, "ods": true, "odp": true, "pdf": true,
}

// Text returns up to max bytes of plain text.
func Text(file, ext string, max int) (string, error) {
	var s string
	var err error
	switch ext {
	case "txt", "md", "csv", "log", "eml":
		s, err = plain(file, max)
	case "html", "htm":
		if s, err = plain(file, max*4); err == nil {
			s = stripHTML(s)
		}
	case "rtf":
		if s, err = plain(file, max*4); err == nil {
			s = stripRTF(s)
		}
	case "docx":
		s, err = zipXML(file, max, func(n string) bool { return n == "word/document.xml" }, "p", "tab")
	case "pptx":
		s, err = zipXML(file, max, func(n string) bool {
			return strings.HasPrefix(n, "ppt/slides/slide") && strings.HasSuffix(n, ".xml")
		}, "p", "")
	case "odt", "ods", "odp":
		s, err = zipXML(file, max, func(n string) bool { return n == "content.xml" }, "p", "tab")
	case "xlsx":
		s, err = xlsx(file, max)
	case "pdf":
		s, err = pdfText(file, max)
	default:
		return "", errors.New("unsupported type")
	}
	if len(s) > max {
		s = s[:max]
	}
	return clean(s), err
}

var manyBlank = regexp.MustCompile(`\n{3,}`)
var manyTab = regexp.MustCompile(` ?\t[ \t]*`)
var manySpace = regexp.MustCompile(`[ \x{00a0}]{2,}`)

func clean(s string) string {
	s = strings.ToValidUTF8(s, "")
	s = strings.Map(func(r rune) rune {
		if r == '\r' {
			return '\n'
		}
		if r < 32 && r != '\n' && r != '\t' || r == 0xFFFD {
			return -1
		}
		return r
	}, s)
	s = manyTab.ReplaceAllString(manySpace.ReplaceAllString(s, " "), "\t")
	return strings.TrimSpace(manyBlank.ReplaceAllString(s, "\n\n"))
}

func plain(file string, max int) (string, error) {
	f, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, int64(max)*2))
	if err != nil {
		return "", err
	}
	if len(b) >= 2 && (b[0] == 0xFF && b[1] == 0xFE || b[0] == 0xFE && b[1] == 0xFF) {
		big := b[0] == 0xFE
		u := make([]uint16, 0, len(b)/2)
		for i := 2; i+1 < len(b); i += 2 {
			if big {
				u = append(u, uint16(b[i])<<8|uint16(b[i+1]))
			} else {
				u = append(u, uint16(b[i+1])<<8|uint16(b[i]))
			}
		}
		return string(utf16.Decode(u)), nil
	}
	b = bytes.TrimPrefix(b, []byte("\xEF\xBB\xBF"))
	if bytes.IndexByte(b, 0) >= 0 {
		return "", errors.New("not a text file")
	}
	if len(b) > max {
		b = b[:max]
	}
	if !utf8.Valid(b) && !utf8.Valid(b[:len(b)-min(3, len(b))]) {
		r := make([]rune, len(b)) // old Windows text: treat every byte as Latin-1
		for i, c := range b {
			r[i] = rune(c)
		}
		return string(r), nil
	}
	return string(b), nil
}

var (
	reDrop = regexp.MustCompile(`(?is)<(script|style|head)[^>]*>.*?</(script|style|head)>`)
	reTag  = regexp.MustCompile(`(?s)<[^>]*>`)
	ents   = strings.NewReplacer("&nbsp;", " ", "&amp;", "&", "&lt;", "<", "&gt;", ">", "&quot;", `"`, "&#39;", "'")
	reRTF  = regexp.MustCompile(`\\'[0-9a-fA-F]{2}|\\[a-zA-Z]+-?\d* ?|[{}]|\\[^a-zA-Z]`)
	rePar  = regexp.MustCompile(`\\(par|line|row)\b ?`)
	reMeta = regexp.MustCompile(`(?s)\{\\(\*|fonttbl|colortbl|stylesheet|info|pict)[^{}]*(\{[^{}]*\}[^{}]*)*\}`)
)

func stripHTML(s string) string {
	return ents.Replace(reTag.ReplaceAllString(reDrop.ReplaceAllString(s, " "), "\n"))
}

func stripRTF(s string) string {
	return reRTF.ReplaceAllString(rePar.ReplaceAllString(reMeta.ReplaceAllString(s, ""), "\n"), "")
}

func zipXML(file string, max int, want func(string) bool, para, tab string) (string, error) {
	z, err := zip.OpenReader(file)
	if err != nil {
		return "", err
	}
	defer z.Close()
	var parts []*zip.File
	for _, f := range z.File {
		if want(f.Name) {
			parts = append(parts, f)
		}
	}
	if len(parts) == 0 {
		return "", errors.New("no text part found")
	}
	sort.Slice(parts, func(i, j int) bool {
		if len(parts[i].Name) != len(parts[j].Name) {
			return len(parts[i].Name) < len(parts[j].Name)
		}
		return parts[i].Name < parts[j].Name
	})
	var b strings.Builder
	for _, f := range parts {
		if b.Len() >= max {
			break
		}
		r, err := f.Open()
		if err != nil {
			continue
		}
		readXML(io.LimitReader(r, maxPart), &b, max, para, tab)
		r.Close()
		b.WriteByte('\n')
	}
	return b.String(), nil
}

func readXML(r io.Reader, b *strings.Builder, max int, para, tab string) {
	d := xml.NewDecoder(bufio.NewReader(r))
	d.Strict = false
	skip := 0
	for b.Len() < max {
		t, err := d.Token()
		if err != nil {
			return
		}
		switch t := t.(type) {
		case xml.StartElement:
			if t.Name.Local == "instrText" || t.Name.Local == "delText" {
				skip++
			} else if tab != "" && t.Name.Local == tab {
				b.WriteByte('\t')
			} else if t.Name.Local == "br" {
				b.WriteByte('\n')
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "instrText", "delText":
				skip--
			case para, "h":
				b.WriteByte('\n')
			case "tc", "table-cell":
				b.WriteByte('\t')
			}
		case xml.CharData:
			if skip == 0 {
				b.Write(t)
			}
		}
	}
}

func xlsx(file string, max int) (string, error) {
	z, err := zip.OpenReader(file)
	if err != nil {
		return "", err
	}
	defer z.Close()
	var shared []string
	var sheets []*zip.File
	for _, f := range z.File {
		if f.Name == "xl/sharedStrings.xml" {
			if r, err := f.Open(); err == nil {
				d := xml.NewDecoder(bufio.NewReader(io.LimitReader(r, maxPart)))
				var cur strings.Builder
				size := 0
				for size < 2<<20 {
					t, err := d.Token()
					if err != nil {
						break
					}
					switch t := t.(type) {
					case xml.CharData:
						cur.Write(t)
					case xml.EndElement:
						if t.Name.Local == "si" {
							size += cur.Len()
							shared = append(shared, strings.TrimSpace(cur.String()))
							cur.Reset()
						}
					}
				}
				r.Close()
			}
		} else if path.Dir(f.Name) == "xl/worksheets" {
			sheets = append(sheets, f)
		}
	}
	sort.Slice(sheets, func(i, j int) bool { return sheets[i].Name < sheets[j].Name })
	var b strings.Builder
	for i, f := range sheets {
		if i == 5 || b.Len() >= max {
			break
		}
		r, err := f.Open()
		if err != nil {
			continue
		}
		d := xml.NewDecoder(bufio.NewReader(io.LimitReader(r, maxPart)))
		isShared, inV := false, false
		for b.Len() < max {
			t, err := d.Token()
			if err != nil {
				break
			}
			switch t := t.(type) {
			case xml.StartElement:
				switch t.Name.Local {
				case "c":
					isShared = false
					for _, a := range t.Attr {
						isShared = isShared || a.Name.Local == "t" && a.Value == "s"
					}
				case "v", "t":
					inV = true
				}
			case xml.EndElement:
				switch t.Name.Local {
				case "v", "t":
					inV = false
					b.WriteByte(' ')
				case "row":
					b.WriteByte('\n')
				}
			case xml.CharData:
				if !inV {
					continue
				}
				if isShared {
					if n, err := strconv.Atoi(string(t)); err == nil && n >= 0 && n < len(shared) {
						b.WriteString(shared[n])
					}
				} else {
					b.Write(t)
				}
			}
		}
		r.Close()
	}
	return b.String(), nil
}

func pdfText(file string, max int) (out string, err error) {
	defer func() {
		if r := recover(); r != nil && out == "" {
			err = fmt.Errorf("damaged PDF: %v", r)
		}
	}()
	f, r, err := pdf.Open(file)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "password") || strings.Contains(strings.ToLower(err.Error()), "encrypt") {
			return "", errors.New("password")
		}
		return "", err
	}
	defer f.Close()
	var b strings.Builder
	n := r.NumPage()
	for i := 1; i <= n && i <= 40 && b.Len() < max; i++ {
		b.WriteString(pdfPage(r.Page(i)))
		b.WriteByte('\n')
		out = b.String()
	}
	return b.String(), nil
}

// pdfPage rebuilds lines from letter positions, because PDFs do not store spaces reliably.
func pdfPage(p pdf.Page) (s string) {
	defer func() { _ = recover() }()
	if p.V.IsNull() {
		return ""
	}
	items := p.Content().Text
	if len(items) == 0 {
		return ""
	}
	type line struct {
		y     float64
		items []pdf.Text
	}
	var lines []*line
	for _, t := range items {
		if t.S == "" {
			continue
		}
		tol := t.FontSize * 0.4
		if tol < 1.5 {
			tol = 1.5
		}
		var hit *line
		for k := len(lines) - 1; k >= 0 && k >= len(lines)-60; k-- {
			if d := lines[k].y - t.Y; d < tol && d > -tol {
				hit = lines[k]
				break
			}
		}
		if hit == nil {
			hit = &line{y: t.Y}
			lines = append(lines, hit)
		}
		hit.items = append(hit.items, t)
	}
	sort.SliceStable(lines, func(i, j int) bool { return lines[i].y > lines[j].y })
	var b strings.Builder
	for _, l := range lines {
		sort.SliceStable(l.items, func(i, j int) bool { return l.items[i].X < l.items[j].X })
		end := l.items[0].X
		for _, t := range l.items {
			gap := t.X - end
			if gap > t.FontSize*1.6 && b.Len() > 0 {
				b.WriteByte('\t') // a new column
			} else if gap > t.FontSize*0.18 && b.Len() > 0 {
				b.WriteByte(' ')
			}
			b.WriteString(t.S)
			end = t.X + t.W
		}
		b.WriteByte('\n')
	}
	return b.String()
}
