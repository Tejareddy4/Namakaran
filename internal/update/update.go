// Package update finds a newer version on the download page and installs it.
package update

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"beeruva/internal/fetch"
)

// Variables, so the update test can point them at itself.
var (
	feed  = "https://api.github.com/repos/Tejareddy4/Namakaran/releases/latest"
	files = "https://github.com/Tejareddy4/" // any repository of the owner, so that the repository can be renamed
)

const setupFile = "Namakaran-Setup.exe"

// Status is what the screen shows.
type Status struct {
	Version string `json:"version"` // the newer version, or nothing
	Checked int64  `json:"checked"` // when the page last answered
	Size    int64  `json:"size"`
	Got     int64  `json:"got"`
	Busy    bool   `json:"busy"` // downloading or installing
	Error   string `json:"error"`
	Look    bool   `json:"look"` // look once a day
	Auto    bool   `json:"auto"` // install without asking
}

// Updater keeps the app up to date.
type Updater struct {
	version, dir string
	get          func(string) string
	set          func(string, string) error

	mu       sync.Mutex
	st       Status
	url, sha string
}

// New makes an updater for the running version. Its choices are kept with get and set.
func New(version, data string, get func(string) string, set func(string, string) error) *Updater {
	return &Updater{version: version, dir: filepath.Join(data, "update"), get: get, set: set}
}

// Newer reports whether version a comes after b. Versions look like 2.1.0.
func Newer(a, b string) bool {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < 3; i++ {
		var m, n int
		if i < len(x) {
			m, _ = strconv.Atoi(x[i])
		}
		if i < len(y) {
			n, _ = strconv.Atoi(y[i])
		}
		if m != n {
			return m > n
		}
	}
	return false
}

// Run looks for a new version once a day, unless the person switched that off. idle tells when installing disturbs nobody.
func (u *Updater) Run(idle func() bool) {
	os.RemoveAll(u.dir) // the setup program that installed this version
	time.Sleep(time.Minute)
	var last time.Time
	for {
		if u.get("nolook") == "" {
			if time.Since(last) > 24*time.Hour {
				last = time.Now()
				u.Check()
			}
			if u.get("autoupdate") != "" && u.Status().Version != "" && idle() {
				u.Install(true)
			}
		}
		time.Sleep(10 * time.Minute)
	}
}

// Set saves the person's choices.
func (u *Updater) Set(look, auto bool) {
	mark := func(on bool) string {
		if on {
			return "1"
		}
		return ""
	}
	u.set("nolook", mark(!look))
	u.set("autoupdate", mark(auto))
}

// Status returns the state for the screen.
func (u *Updater) Status() Status {
	u.mu.Lock()
	defer u.mu.Unlock()
	s := u.st
	s.Look, s.Auto = u.get("nolook") == "", u.get("autoupdate") != ""
	return s
}

func (u *Updater) fail(err error) {
	u.mu.Lock()
	u.st.Busy, u.st.Error = false, err.Error()
	u.mu.Unlock()
}

type release struct {
	Tag    string `json:"tag_name"`
	Assets []struct {
		Name   string `json:"name"`
		URL    string `json:"browser_download_url"`
		Digest string `json:"digest"`
		Size   int64  `json:"size"`
	} `json:"assets"`
}

// Check asks the download page for the newest version. Nothing about the person or their files is sent.
func (u *Updater) Check() {
	r, _ := http.NewRequest("GET", feed, nil)
	r.Header.Set("User-Agent", "Namakaran")
	c := http.Client{Timeout: 20 * time.Second}
	res, err := c.Do(r)
	if err != nil {
		u.fail(errors.New("The download page did not answer. Check the internet connection"))
		return
	}
	defer res.Body.Close()
	var v release
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&v) != nil {
		u.fail(errors.New("The download page answered " + res.Status + ". Try again later"))
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	u.st.Error, u.st.Checked = "", time.Now().Unix()
	if u.st.Busy {
		return
	}
	u.st.Version = ""
	tag := strings.TrimPrefix(v.Tag, "v")
	if !Newer(tag, u.version) {
		return
	}
	for _, a := range v.Assets {
		sha, ok := strings.CutPrefix(a.Digest, "sha256:")
		if a.Name == setupFile && ok && len(sha) == 64 && strings.HasPrefix(a.URL, files) {
			u.st.Version, u.st.Size, u.url, u.sha = tag, a.Size, a.URL, sha
			return
		}
	}
	u.st.Error = "Version " + tag + " is out, but its setup file is not there yet. Try again later"
}

// Install downloads the setup program, checks it and starts it. The setup closes this app, replaces it, moves any copy
// in another folder to the Recycle Bin and opens the new version. The records stay where they are.
// ponytail: the checksum comes from the same page as the file; sign the setup if the page itself must not be trusted.
func (u *Updater) Install(quiet bool) {
	u.mu.Lock()
	if u.st.Busy || u.st.Version == "" {
		u.mu.Unlock()
		return
	}
	u.st.Busy, u.st.Got, u.st.Error = true, 0, ""
	url, sha := u.url, u.sha
	u.mu.Unlock()
	go func() {
		if err := os.MkdirAll(u.dir, 0o700); err != nil {
			u.fail(err)
			return
		}
		exe := filepath.Join(u.dir, setupFile)
		err := fetch.File(context.Background(), url, sha, exe, func(n int64) { u.mu.Lock(); u.st.Got = n; u.mu.Unlock() })
		if err != nil {
			u.fail(err)
			return
		}
		open := "/OPEN"
		if quiet {
			open = "/BACK"
		}
		c := exec.Command(exe, "/S", open)
		if err := c.Start(); err != nil {
			u.fail(errors.New("The setup could not start. An antivirus may be blocking it"))
			return
		}
		c.Wait() // normally this app is closed long before the setup ends
		u.fail(errors.New("The update did not finish. Nothing was changed. Try again"))
	}()
}
