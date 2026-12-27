package server

import (
	"io"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
	"testing/fstest"

	"beeruva/internal/engine"
)

func TestTheKeyOpensTheScreenOnce(t *testing.T) {
	e, err := engine.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	s := &Server{E: e, Web: fstest.MapFS{"index.html": {Data: []byte("the screen")}, "app.js": {Data: []byte("1")}}}
	if _, err := s.Start(0); err != nil {
		t.Fatal(err)
	}
	jar, _ := cookiejar.New(nil)
	me, other := &http.Client{Jar: jar}, &http.Client{}
	get := func(c *http.Client, url string) (int, string, string) {
		r, err := c.Get(url)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		return r.StatusCode, r.Header.Get("Content-Type"), string(b)
	}
	link := s.Link()
	base, _, _ := strings.Cut(link, "/open")
	if code, kind, body := get(me, link); code != 200 || kind != "text/html; charset=utf-8" || body != "the screen" {
		t.Error(code, kind, body)
	}
	if code, kind, _ := get(me, base+"/app.js"); code != 200 || kind != "text/javascript; charset=utf-8" {
		t.Error(code, kind)
	}
	for _, u := range []string{link, base + "/", base + "/app.js", base + "/api/status"} {
		if code, _, _ := get(other, u); code != 403 {
			t.Error("open to anyone:", u, code)
		}
	}
}
