package vision

import (
	"errors"
	"os"
	"regexp"
	"strings"
)

// bpe cuts text into the word parts that CLIP knows. The list of merges also gives every part its number.
type bpe struct {
	letter [256]string
	rank   map[string]int // "a b" is merged before parts with a higher rank
	id     map[string]int64
}

const mergeCount = 49152 - 256 - 2 // as in OpenAI's simple_tokenizer.py

func loadBPE(file string) (*bpe, error) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	b := &bpe{rank: map[string]int{}, id: map[string]int64{}}
	var order []string
	give := func(i int, r rune) { b.letter[i] = string(r); order = append(order, string(r)) }
	plain := func(i int) bool { return i > 32 && i < 127 || i > 160 && i < 173 || i > 173 }
	for i := range 256 {
		if plain(i) {
			give(i, rune(i))
		}
	}
	for i, n := 0, 256; i < 256; i++ {
		if !plain(i) {
			give(i, rune(n))
			n++
		}
	}
	add := func(s string) { b.id[s] = int64(len(b.id)) }
	for _, s := range order {
		add(s)
	}
	for _, s := range order {
		add(s + "</w>")
	}
	lines := strings.Split(strings.ReplaceAll(string(raw), "\r", ""), "\n")[1:] // the first line is a version
	for i, l := range lines {
		x, y, ok := strings.Cut(l, " ")
		if !ok || i == mergeCount {
			break
		}
		b.rank[l] = i
		add(x + y)
	}
	add("<start>")
	add("<end>")
	if b.id["<end>"] != 49407 {
		return nil, errors.New("the word list is damaged")
	}
	return b, nil
}

var reWords = regexp.MustCompile(`'s|'t|'re|'ve|'m|'ll|'d|\p{L}+|\p{N}|[^\s\p{L}\p{N}]+`)

func (b *bpe) tokens(text string) []int64 {
	out := []int64{b.id["<start>"]}
	for _, w := range reWords.FindAllString(strings.ToLower(text), -1) {
		var p []string
		for _, c := range []byte(w) {
			p = append(p, b.letter[c])
		}
		p[len(p)-1] += "</w>"
		for len(p) > 1 {
			best, at := mergeCount, -1
			for i := range len(p) - 1 {
				if r, ok := b.rank[p[i]+" "+p[i+1]]; ok && r < best {
					best, at = r, i
				}
			}
			if at < 0 {
				break
			}
			p[at] += p[at+1]
			p = append(p[:at+1], p[at+2:]...)
		}
		for _, x := range p {
			out = append(out, b.id[x])
		}
	}
	if len(out) > 76 {
		out = out[:76]
	}
	return append(out, b.id["<end>"])
}
