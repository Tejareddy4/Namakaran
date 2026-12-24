// Package server is the screen's local backend. It listens on this computer only and needs a private key.
package server

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"beeruva/internal/ai"
	"beeruva/internal/engine"
	"beeruva/internal/sys"
)

// Server serves the screen.
type Server struct {
	E       *engine.Engine
	Web     fs.FS
	Version string
	Quit    func()

	port    int
	cookie  string // session key kept by the browser window
	Secret  string // lets a second launch of the app ask this one to open its window
	mu      sync.Mutex
	tickets map[string]time.Time // one-time keys used to open the window
}

func key() string { b := make([]byte, 24); rand.Read(b); return hex.EncodeToString(b) }

// Start begins listening and returns the port.
func (s *Server) Start(port int) (int, error) {
	l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return 0, err
	}
	s.port = l.Addr().(*net.TCPAddr).Port
	s.cookie, s.Secret, s.tickets = key(), key(), map[string]time.Time{}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /open", s.open)
	mux.HandleFunc("POST /show", func(w http.ResponseWriter, r *http.Request) {
		if !equal(r.Header.Get("X-Beeruva"), s.Secret) {
			http.Error(w, "no", http.StatusForbidden)
			return
		}
		sys.OpenUI(s.Link())
	})
	api := http.NewServeMux()
	s.routes(api)
	api.Handle("GET /", http.FileServerFS(s.Web))
	mux.Handle("/", s.guard(api))
	hs := &http.Server{Handler: s.headers(mux), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
	go hs.Serve(l)
	return s.port, nil
}

// Link makes a one-time address that opens the screen.
func (s *Server) Link() string {
	t := key()
	s.mu.Lock()
	s.tickets[t] = time.Now().Add(2 * time.Minute)
	s.mu.Unlock()
	return fmt.Sprintf("http://127.0.0.1:%d/open?k=%s", s.port, t)
}

func equal(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

func (s *Server) open(w http.ResponseWriter, r *http.Request) {
	k := r.URL.Query().Get("k")
	s.mu.Lock()
	end, ok := s.tickets[k]
	delete(s.tickets, k)
	s.mu.Unlock()
	if !ok || time.Now().After(end) {
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprint(w, "This link was already used. Open Beeruva again from its icon.")
		return
	}
	http.SetCookie(w, &http.Cookie{Name: s.cookieName(), Value: s.cookie, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
	// A page, not a redirect: a strict cookie is not sent on a redirect that began outside the browser.
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprint(w, `<!doctype html><meta http-equiv="refresh" content="0;url=/"><title>Beeruva</title><link rel="icon" href="data:,">`)
}

func (s *Server) cookieName() string { return "beeruva" + strconv.Itoa(s.port) }

func (s *Server) headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != fmt.Sprintf("127.0.0.1:%d", s.port) { // blocks other websites from reaching in
			http.Error(w, "no", http.StatusForbidden)
			return
		}
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(s.cookieName())
		if err != nil || !equal(c.Value, s.cookie) {
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, "Open Beeruva from its icon to see this page.")
			return
		}
		if r.Method != "GET" && r.Header.Get("Content-Type") != "application/json" {
			http.Error(w, "no", http.StatusUnsupportedMediaType)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
		next.ServeHTTP(w, r)
	})
}

func send(w http.ResponseWriter, v any, err error) {
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		msg := "Something went wrong: " + err.Error()
		if engine.IsUser(err) {
			msg = err.Error()
		}
		json.NewEncoder(w).Encode(map[string]string{"error": msg})
		return
	}
	if v == nil {
		v = map[string]bool{"ok": true}
	}
	json.NewEncoder(w).Encode(v)
}

type input struct {
	ID       int64             `json:"id"`
	IDs      []int64           `json:"ids"`
	Path     string            `json:"path"`
	Folder   string            `json:"folder"`
	Name     string            `json:"name"`
	On       bool              `json:"on"`
	Settings map[string]string `json:"settings"`
}

func post(m *http.ServeMux, path string, fn func(in input) (any, error)) {
	m.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
		var in input
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			send(w, nil, err)
			return
		}
		v, err := fn(in)
		send(w, v, err)
	})
}

func (s *Server) routes(m *http.ServeMux) {
	e := s.E
	get := func(path string, fn func(r *http.Request) any) {
		m.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) { send(w, fn(r), nil) })
	}
	get("/api/status", func(*http.Request) any { return e.Status() })
	get("/api/suggestions", func(r *http.Request) any { return e.Suggestions(r.URL.Query().Get("skipped") == "1") })
	get("/api/history", func(*http.Request) any { return e.History() })
	get("/api/shelves", func(*http.Request) any { return e.Shelves() })
	get("/api/search", func(r *http.Request) any {
		q := r.URL.Query()
		return e.Search(q.Get("q"), q.Get("folder"), 200)
	})
	get("/api/models", func(*http.Request) any {
		return map[string]any{"models": e.AI.Models(), "dir": e.AI.Dir, "free": sys.FreeRAMMB()}
	})
	get("/api/browse", func(r *http.Request) any { return browse(r.URL.Query().Get("path")) })
	get("/api/settings", func(*http.Request) any {
		return map[string]any{"folders": e.Folders(), "library": e.Library(), "cloudy": engine.InCloud(e.Library()), "rename": e.Get("rename", "unclear"),
			"rules": e.Get("rules", ""), "ai": e.Get("ai", ""), "autostart": sys.Autostart(), "canAutostart": sys.CanAutostart(), "version": s.Version, "data": e.Dir}
	})

	post(m, "/api/scan", func(input) (any, error) { e.Scan(true); return nil, nil })
	post(m, "/api/ainow", func(input) (any, error) { e.NameNow(); return nil, nil })
	post(m, "/api/apply", func(in input) (any, error) { return e.Apply(in.IDs) })
	post(m, "/api/undo", func(in input) (any, error) { return e.Undo(in.ID) })
	post(m, "/api/edit", func(in input) (any, error) { return e.Edit(in.ID, in.Folder, in.Name) })
	post(m, "/api/skip", func(in input) (any, error) { e.Skip(in.IDs, in.On); return nil, nil })
	post(m, "/api/folders/add", func(in input) (any, error) { return nil, e.AddFolder(in.Path) })
	post(m, "/api/folders/remove", func(in input) (any, error) { return nil, e.RemoveFolder(in.ID) })
	post(m, "/api/folders/deep", func(in input) (any, error) { return nil, e.SetDeep(in.ID, in.On) })
	post(m, "/api/quit", func(input) (any, error) {
		go func() { time.Sleep(200 * time.Millisecond); s.Quit() }()
		return nil, nil
	})
	post(m, "/api/file/open", func(in input) (any, error) {
		p, kind, ok := e.Path(in.ID)
		if !ok {
			return nil, fmt.Errorf("the file is no longer in the index")
		}
		if _, err := os.Stat(p); err != nil {
			return nil, fmt.Errorf("the file was moved or deleted. Scan again to refresh the list")
		}
		if kind == "app" || kind == "code" { // never run programs or scripts from here
			return nil, sys.Reveal(p)
		}
		return nil, sys.OpenFile(p)
	})
	post(m, "/api/file/reveal", func(in input) (any, error) {
		p, _, ok := e.Path(in.ID)
		if !ok {
			return nil, fmt.Errorf("the file is no longer in the index")
		}
		return nil, sys.Reveal(p)
	})
	post(m, "/api/settings", func(in input) (any, error) {
		for k, v := range in.Settings {
			switch k {
			case "rename":
				if v != "unclear" && v != "all" && v != "never" {
					continue
				}
			case "library":
				v = filepath.Clean(strings.TrimSpace(v))
				if !filepath.IsAbs(v) {
					return nil, fmt.Errorf("the library needs a full folder path")
				}
				if why := sys.ProtectedFolder(v); why != "" {
					return nil, fmt.Errorf("%s", why)
				}
				for _, f := range e.Folders() {
					if sys.PathKey(f.Path) == sys.PathKey(v) {
						return nil, fmt.Errorf("the library must be a different folder from the ones being tidied")
					}
				}
			case "autostart":
				if err := sys.SetAutostart(v == "1"); err != nil {
					return nil, err
				}
				continue
			case "ai":
				if v != "" && !strings.HasPrefix(v, "file:") && !strings.HasPrefix(v, "ollama:") {
					return nil, ai.ErrNotLocal
				}
				e.DB.Exec(`UPDATE files SET aist=0`)
			case "rules":
			default:
				continue
			}
			if err := e.Set(k, v); err != nil {
				return nil, err
			}
		}
		e.Scan(true)
		return nil, nil
	})
}

type place struct {
	Path   string  `json:"path"`
	Parent string  `json:"parent"`
	Dirs   []entry `json:"dirs"`
	Error  string  `json:"error"`
}

type entry struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// browse lists folders so the person can pick one without typing a path.
func browse(p string) place {
	out := place{Dirs: []entry{}}
	if p == "" {
		h, _ := os.UserHomeDir()
		for _, n := range []string{"Downloads", "Desktop", "Documents", "Pictures", "Videos", "Music"} {
			for _, base := range []string{h, os.Getenv("OneDrive")} {
				if d := filepath.Join(base, n); base != "" {
					if st, err := os.Stat(d); err == nil && st.IsDir() {
						name := n
						if base != h {
							name += " (OneDrive)"
						}
						out.Dirs = append(out.Dirs, entry{name, d})
					}
				}
			}
		}
		for _, d := range sys.Drives() {
			out.Dirs = append(out.Dirs, entry{d, d})
		}
		return out
	}
	p = filepath.Clean(p)
	out.Path = p
	if up := filepath.Dir(p); up != p {
		out.Parent = up
	}
	ents, err := os.ReadDir(p)
	if err != nil {
		out.Error = "This folder could not be opened."
		return out
	}
	for _, d := range ents {
		if !d.IsDir() {
			continue
		}
		if info, err := d.Info(); err != nil || sys.Skippable(d.Name(), info) {
			continue
		}
		out.Dirs = append(out.Dirs, entry{d.Name(), filepath.Join(p, d.Name())})
	}
	sort.Slice(out.Dirs, func(i, j int) bool { return strings.ToLower(out.Dirs[i].Name) < strings.ToLower(out.Dirs[j].Name) })
	return out
}
