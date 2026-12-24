package update

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"2.1.0", "2.0.9", true}, {"2.10.0", "2.9.0", true}, {"2.1.0", "2.1.0", false}, {"2.0.0", "2.1.0", false}, {"2.1.0", "1", true}, {"", "2.1.0", false}, {"junk", "2.1.0", false}} {
		if Newer(c.a, c.b) != c.want {
			t.Errorf("Newer(%q, %q) should be %v", c.a, c.b, c.want)
		}
	}
}

// Only a newer setup from the right place and with a checksum may be offered.
func TestCheck(t *testing.T) {
	page := ""
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if page == "" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, page)
	}))
	defer s.Close()
	feed = s.URL
	kept := map[string]string{}
	u := New("2.1.0", t.TempDir(), func(k string) string { return kept[k] }, func(k, v string) error { kept[k] = v; return nil })
	sum := "sha256:" + strings.Repeat("a", 64)
	answer := func(tag, url, digest string) string {
		return fmt.Sprintf(`{"tag_name":%q,"assets":[{"name":"Namakaran-Setup.exe","browser_download_url":%q,"digest":%q,"size":5}]}`, tag, url, digest)
	}
	for _, c := range []struct {
		page, version string
		bad           bool
	}{
		{"", "", true},
		{answer("v2.2.0", files+"v2.2.0/Namakaran-Setup.exe", sum), "2.2.0", false},
		{answer("v2.1.0", files+"v2.1.0/Namakaran-Setup.exe", sum), "", false},
		{answer("v2.2.0", "https://example.com/Namakaran-Setup.exe", sum), "", true},
		{answer("v2.2.0", files+"v2.2.0/Namakaran-Setup.exe", ""), "", true},
	} {
		page = c.page
		u.Check()
		if s := u.Status(); s.Version != c.version || (s.Error != "") != c.bad {
			t.Errorf("%s: %+v", c.page, s)
		}
	}
	if s := u.Status(); !s.Look || s.Auto {
		t.Errorf("by default it should look but not install: %+v", s)
	}
	u.Set(false, true)
	if s := u.Status(); s.Look || !s.Auto {
		t.Errorf("choices were not kept: %+v", s)
	}
}
