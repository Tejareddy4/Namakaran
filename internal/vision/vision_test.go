package vision

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestLike(t *testing.T) {
	a, b := []byte{100, 0, 156}, []byte{156, 0, 100} // 156 is -100 as a signed byte
	if Like(a, a) < .999 || Like(a, b) > -.999 || Like(a, a[:2]) != -1 {
		t.Error(Like(a, a), Like(a, b), Like(a, a[:2]))
	}
}

// The word parts must be the same as in CLIP's own tokenizer, or a search finds the wrong photos without any error.
// Needs the downloaded word list: BEERUVA_SEARCH=<data folder>/ai/search-1
func TestTokens(t *testing.T) {
	file := filepath.Join(os.Getenv("BEERUVA_SEARCH"), MergesFile)
	if os.Getenv("BEERUVA_SEARCH") == "" {
		t.Skip("no search models here")
	}
	b, err := loadBPE(file)
	if err != nil {
		t.Fatal(err)
	}
	want := []int64{49406, 320, 1125, 539, 600, 2641, 568, 736, 339, 268, 2523, 267, 15304, 273, 271, 273, 277, 256, 49407}
	if got := b.tokens("A photo of Teja's red T-shirt, café 2026!"); !slices.Equal(got[:len(want)], want) {
		t.Error(got)
	}
}
