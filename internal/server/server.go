// Package server is the screen's local backend. It listens on this computer only and needs a private key.
package server

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"beeruva/internal/engine"
	"beeruva/internal/sys"
	"beeruva/internal/update"
)

// Server serves the screen.
type Server struct {
	E       *engine.Engine
	Web     fs.FS
	Version string
	Quit    func()
	Update  *update.Updater

	port    int
	cookie  string // session key kept by the browser window
	Secret  string // lets a second launch of the app ask this one to open its window
	mu      sync.Mutex
	tickets map[string]time.Time // one-time keys used to open the window
	static  http.HandlerFunc
	telling atomic.Bool
}

var types = map[string]string{"": "text/html; charset=utf-8", ".css": "text/css; charset=utf-8", ".js": "text/javascript; charset=utf-8", ".png": "image/png"}

func key() string { b := make([]byte, 24); rand.Read(b); return hex.EncodeToString(b) }

// Start begins listening and returns the port.
func (s *Server) Start(port int) (int, error) {
	l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return 0, err
	}
	s.port = l.Addr().(*net.TCPAddr).Port
	s.cookie, s.Secret, s.tickets = key(), key(), map[string]time.Time{}
	files := http.FileServerFS(s.Web)
	s.static = func(w http.ResponseWriter, r *http.Request) {
		if t := types[path.Ext(r.URL.Path)]; t != "" { // otherwise Go first reads every file type in the Windows registry, 0.1 to 0.3 s
			w.Header().Set("Content-Type", t)
		}
		files.ServeHTTP(w, r)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /open", s.open)
	another := func(fn func(path string)) http.HandlerFunc { // calls from a second launch of the app
		return func(w http.ResponseWriter, r *http.Request) {
			if !equal(r.Header.Get("X-Beeruva"), s.Secret) {
				http.Error(w, "no", http.StatusForbidden)
				return
			}
			path, _ := io.ReadAll(io.LimitReader(r.Body, 64<<10))
			fn(string(path))
		}
	}
	mux.HandleFunc("POST /show", another(func(string) { sys.OpenUI(s.Link()) }))
	mux.HandleFunc("POST /stop", another(func(string) { s.quitSoon() }))
	mux.HandleFunc("POST /name", another(s.Name))
	mux.HandleFunc("POST /folder", another(s.Folder))
	api := http.NewServeMux()
	s.routes(api)
	api.Handle("GET /", s.static)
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

// Show opens the screen on one of its views.
func (s *Server) Show(view string) { sys.OpenUI(s.Link() + "&view=" + view) }

// Folder opens the screen to add a folder.
func (s *Server) Folder(path string) { sys.OpenUI(s.Link() + "&folder=" + url.QueryEscape(path)) }

// Name gives a file that was right-clicked a new name.
func (s *Server) Name(path string) {
	if !s.E.Ask([]string{path}) && s.telling.CompareAndSwap(false, true) { // one message, also when many files were selected
		go func() {
			sys.Alert("Namakaran", "Namakaran cannot rename this:\n\n"+path+"\n\nIt renames photos, videos, PDFs and Office documents, but not inside the folders of Windows and of programs.")
			s.telling.Store(false)
		}()
	}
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
		fmt.Fprint(w, "This link was already used. Open Namakaran again from its icon.")
		return
	}
	http.SetCookie(w, &http.Cookie{Name: s.cookieName(), Value: s.cookie, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
	// The screen itself, not a redirect: that saves a page load, and a strict cookie is not sent on a redirect that
	// began outside the browser. The script takes the used key out of the address.
	r.URL.Path = "/"
	s.static(w, r)
}

// quitSoon lets the answer reach the caller first.
func (s *Server) quitSoon() { go func() { time.Sleep(200 * time.Millisecond); s.Quit() }() }

func (s *Server) cookieName() string { return "namakaran" + strconv.Itoa(s.port) }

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
			fmt.Fprint(w, "Open Namakaran from its icon to see this page.")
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
	ID    int64         `json:"id"`
	IDs   []int64       `json:"ids"`
	Batch int64         `json:"batch"`
	Files []engine.Want `json:"files"`
	Path  string        `json:"path"`
	Name  string        `json:"name"`
	On    bool          `json:"on"`
	Deep  bool          `json:"deep"`
	Auto  bool          `json:"auto"`
	Rows  []engine.Row  `json:"rows"`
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
	get("/api/list", func(r *http.Request) any { return e.List(r.URL.Query().Get("view")) })
	get("/api/history", func(r *http.Request) any {
		before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
		return e.History(before)
	})
	get("/api/browse", func(r *http.Request) any { return browse(r.URL.Query().Get("path")) })
	get("/api/settings", func(*http.Request) any {
		return map[string]any{"folders": e.Folders(), "autostart": sys.Autostart(), "canAutostart": sys.CanAutostart(), "version": s.Version, "data": e.Dir, "canRemove": Uninstaller() != "",
			"menu": sys.Menu(), "faces": e.Get("faces") != "off", "kinds": e.Kinds()}
	})
	number := func(r *http.Request, k string) int64 {
		n, _ := strconv.ParseInt(r.URL.Query().Get(k), 10, 64)
		return n
	}
	for path, fn := range map[string]func(int64) []byte{"/api/thumb": e.Thumb, "/api/pic": e.Pic, "/api/face": e.Face} {
		m.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
			b := fn(number(r, "id"))
			if len(b) == 0 {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "image/jpeg")
			w.Write(b)
		})
	}
	get("/api/search", func(r *http.Request) any {
		q := r.URL.Query()
		l := e.Search(q.Get("q"), q.Get("kind"), number(r, "who"))
		return map[string]any{"total": len(l), "files": l[:min(len(l), max(120, int(number(r, "most"))))]}
	})
	get("/api/overview", func(*http.Request) any { return e.Overview() })
	m.HandleFunc("GET /api/file", func(w http.ResponseWriter, r *http.Request) {
		d, err := e.File(number(r, "id"))
		send(w, d, err)
	})
	post(m, "/api/warm", func(input) (any, error) { e.Warm(); return nil, nil })
	post(m, "/api/person", func(in input) (any, error) { return nil, e.NamePerson(in.ID, in.Name) })
	post(m, "/api/person/hide", func(in input) (any, error) { return e.HidePerson(in.ID) })
	get("/api/people", func(*http.Request) any { return map[string]any{"same": e.Questions(), "people": e.People(1)} })
	get("/api/looks", func(r *http.Request) any { return e.Looks(number(r, "id")) })
	post(m, "/api/person/same", func(in input) (any, error) { return e.Same(in.IDs) })
	post(m, "/api/person/different", func(in input) (any, error) {
		if len(in.IDs) != 2 {
			return nil, fmt.Errorf("two people are needed")
		}
		return nil, e.Different(in.IDs[0], in.IDs[1], in.On)
	})
	post(m, "/api/person/split", func(in input) (any, error) { return e.Split(in.ID) }) // the id of the look
	post(m, "/api/person/restore", func(in input) (any, error) { return nil, e.Restore(in.Rows) })
	post(m, "/api/person/not", func(in input) (any, error) { return nil, e.NotThem(in.ID) }) // the id of the face
	post(m, "/api/faces", func(in input) (any, error) { return nil, e.Faces(in.On) })
	post(m, "/api/teach", func(in input) (any, error) {
		n, err := e.Teach(in.ID, in.Name)
		return map[string]int{"others": n}, err
	})
	post(m, "/api/teach/remove", func(in input) (any, error) { return nil, e.Unteach(in.ID) })
	post(m, "/api/menu", func(in input) (any, error) {
		v := "off"
		if in.On {
			v = s.Version
		}
		e.Set("menu", v)
		return nil, sys.SetMenu(in.On, engine.Endings())
	})

	post(m, "/api/scan", func(input) (any, error) {
		again, looks := e.Look()
		return map[string]any{"again": again, "looks": looks}, nil
	})
	post(m, "/api/pause", func(in input) (any, error) { e.Pause(in.On); return nil, nil })
	post(m, "/api/force", func(input) (any, error) { e.Force(); return nil, nil })
	post(m, "/api/rename", func(in input) (any, error) { return e.Rename(in.Files), nil })
	post(m, "/api/undo", func(in input) (any, error) {
		if in.Batch != 0 {
			in.IDs = e.Batch(in.Batch)
		}
		return e.Undo(in.IDs), nil
	})
	post(m, "/api/keep", func(in input) (any, error) { e.Keep(in.IDs, in.On); return nil, nil })
	post(m, "/api/recycle", func(in input) (any, error) { return e.Recycle(in.IDs), nil })
	post(m, "/api/folders/add", func(in input) (any, error) { return nil, e.AddFolder(in.Path, in.Deep, in.Auto) })
	post(m, "/api/folders/set", func(in input) (any, error) { return nil, e.SetFolder(in.ID, in.Deep, in.Auto) })
	post(m, "/api/folders/remove", func(in input) (any, error) { return nil, e.RemoveFolder(in.ID) })
	post(m, "/api/ai/setup", func(input) (any, error) { e.Setup(); return nil, nil })
	post(m, "/api/ai/cancel", func(input) (any, error) { e.CancelSetup(); return nil, nil })
	post(m, "/api/autostart", func(in input) (any, error) { return nil, sys.SetAutostart(in.On) })
	post(m, "/api/quit", func(input) (any, error) { s.quitSoon(); return nil, nil })
	post(m, "/api/remove", func(input) (any, error) { // it asks first, and closes this app itself
		if exec.Command(Uninstaller()).Start() != nil {
			return nil, fmt.Errorf("the uninstaller did not start. Open Windows Settings, then Apps, and remove Namakaran there")
		}
		return nil, nil
	})
	get("/api/update", func(*http.Request) any { return s.Update.Status() })
	post(m, "/api/update/check", func(input) (any, error) { s.Update.Check(); return s.Update.Status(), nil })
	post(m, "/api/update/install", func(input) (any, error) { s.Update.Install(false); return nil, nil })
	post(m, "/api/update/set", func(in input) (any, error) { s.Update.Set(in.On, in.Auto); return nil, nil })
	for path, fn := range map[string]func(string) error{"/api/file/open": sys.OpenFile, "/api/file/reveal": sys.Reveal} {
		post(m, path, func(in input) (any, error) {
			p, ok := e.Path(in.ID)
			if !ok {
				return nil, fmt.Errorf("the file is no longer in the index")
			}
			if _, err := os.Stat(p); err != nil {
				return nil, fmt.Errorf("the file was moved or deleted")
			}
			return nil, fn(p)
		})
	}
}

// Uninstaller returns the program that removes this app, or nothing for a copy that was only unpacked.
func Uninstaller() string {
	exe, _ := os.Executable()
	p := filepath.Join(filepath.Dir(exe), "Uninstall.exe")
	if _, err := os.Stat(p); err != nil {
		return ""
	}
	return p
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
