// Beeruva gives badly named photos, videos and documents clear names, using what is inside them.
// Everything runs on this computer.
package main

import (
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"fyne.io/systray"

	"beeruva/internal/engine"
	"beeruva/internal/extract"
	"beeruva/internal/server"
	"beeruva/internal/sys"
	"beeruva/internal/update"
)

//go:embed web
var web embed.FS

//go:embed build/icon.ico
var icon []byte

var version = "2.1.0" // a variable, so the update test can build an older one

type instance struct {
	Port    int
	Secret  string
	Version string
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "worker" {
		extract.RunWorker()
		return
	}
	data := flag.String("data", sys.DataDir(), "folder for Beeruva's own files")
	background := flag.Bool("background", false, "start without opening the window")
	headless := flag.Bool("headless", false, "no tray icon; print the address instead")
	port := flag.Int("port", 0, "fixed port, 0 for any free one")
	stopOnly := flag.Bool("quit", false, "close this copy of Beeruva, if it is running")
	replace := flag.Bool("replace", false, "close other copies and move them to the Recycle Bin")
	flag.Parse()
	lock := filepath.Join(*data, "running.json")
	if *stopOnly || *replace { // used by the installer
		old := closeOthers(lock, *data == sys.DataDir(), !*replace)
		if *replace {
			recycleOld(old)
		}
		return
	}

	debug.SetGCPercent(60)
	debug.SetMemoryLimit(120 << 20)

	if !adoptOld(*data) {
		sys.Alert("Beeruva", "Beeruva is the new name of Sardu, and the old app is still running.\n\nRight-click its icon near the clock, choose Quit, then open Beeruva again. Your settings and history will carry over.")
		os.Exit(1)
	}
	if other := running(lock); other != "" && update.Newer(version, other) {
		if !sys.Ask("Beeruva", "An older Beeruva is running. Replace it with version "+version+"?\n\nYour folders and history are kept. The old app goes to the Recycle Bin.") {
			return
		}
		recycleOld(closeOthers(lock, *data == sys.DataDir(), false))
	}
	if tellOther(lock, "/show") {
		return
	}
	e, err := engine.Open(*data)
	if err != nil {
		sys.Alert("Beeruva", "Beeruva could not open its index in "+*data+".\n\n"+err.Error())
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	static, _ := fs.Sub(web, "web")
	up := update.New(version, *data, e.Get, e.Set)
	s := &server.Server{E: e, Web: static, Version: version, Update: up}
	var once sync.Once
	done := make(chan struct{})
	quit := func() { once.Do(func() { close(done) }) }
	s.Quit = quit
	p, err := s.Start(*port)
	if err != nil {
		sys.Alert("Beeruva", "Beeruva could not start.\n\n"+err.Error())
		os.Exit(1)
	}
	b, _ := json.Marshal(instance{p, s.Secret, version})
	os.WriteFile(lock, b, 0o600)
	go e.Run()
	go up.Run(func() bool { return !e.Status().Busy })

	end := func() { os.Remove(lock); e.Close() }
	if *headless {
		fmt.Println(s.Link())
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, os.Interrupt)
		select {
		case <-sig:
		case <-done:
		}
		end()
		return
	}
	if !*background {
		sys.OpenUI(s.Link())
	}
	systray.Run(func() { tray(e, s, quit, done) }, end)
}

// adoptOld takes over the index and history from the app's first name, Sardu.
// It returns false when the old app still has them open.
func adoptOld(data string) bool {
	old := filepath.Join(filepath.Dir(data), "Sardu")
	if runtime.GOOS != "windows" {
		old = filepath.Join(filepath.Dir(data), "sardu")
	}
	if data != sys.DataDir() {
		return true
	}
	defer sys.MoveAutostart("Sardu")
	if _, err := os.Stat(data); err == nil {
		return true
	}
	if _, err := os.Stat(old); err != nil {
		return true
	}
	if answers(filepath.Join(old, "running.json"), "Sardu") || os.Rename(old, data) != nil {
		return false
	}
	os.Remove(filepath.Join(data, "running.json"))
	return true
}

// answers reports whether an app with that name is running at the address saved in its lock file.
func answers(lock, name string) bool {
	b, err := os.ReadFile(lock)
	var i instance
	if err != nil || json.Unmarshal(b, &i) != nil || i.Port == 0 {
		return false
	}
	c := http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{Proxy: nil}}
	res, err := c.Get(fmt.Sprintf("http://127.0.0.1:%d/", i.Port))
	if err != nil {
		return false
	}
	defer res.Body.Close()
	page, _ := io.ReadAll(io.LimitReader(res.Body, 400))
	return strings.Contains(string(page), name)
}

func tray(e *engine.Engine, s *server.Server, quit func(), done chan struct{}) {
	systray.SetIcon(icon)
	systray.SetTooltip("Beeruva")
	open := systray.AddMenuItem("Open Beeruva", "")
	pause := systray.AddMenuItemCheckbox("Pause", "", e.Status().Hold == "paused")
	systray.AddSeparator()
	stop := systray.AddMenuItem("Quit", "")
	systray.SetOnTapped(func() { sys.OpenUI(s.Link()) })
	go func() {
		last := ""
		t := time.NewTicker(20 * time.Second)
		for {
			select {
			case <-open.ClickedCh:
				sys.OpenUI(s.Link())
			case <-pause.ClickedCh:
				if e.Pause(!pause.Checked()); pause.Checked() {
					pause.Uncheck()
				} else {
					pause.Check()
				}
			case <-stop.ClickedCh:
				quit()
			case <-done:
				systray.Quit()
				return
			case <-t.C:
				st := e.Status()
				tip := "Beeruva: every name is clear"
				if st.Hold == "paused" { // it can also be paused from the window
					tip = "Beeruva: paused"
					pause.Check()
				} else if pause.Uncheck(); st.Left > 0 {
					tip = fmt.Sprintf("Beeruva: %d to name", st.Left)
				} else if st.Check > 0 {
					tip = fmt.Sprintf("Beeruva: %d to check", st.Check)
				}
				if tip != last {
					systray.SetTooltip(tip)
					last = tip
				}
			}
		}
	}()
}

// running returns the version of the Beeruva that is running now, or nothing. Version 1 did not write its number.
func running(lock string) string {
	if !answers(lock, "Beeruva") {
		return ""
	}
	var i instance
	if b, err := os.ReadFile(lock); err != nil || json.Unmarshal(b, &i) != nil {
		return ""
	}
	if i.Version == "" {
		return "1"
	}
	return i.Version
}

// tellOther asks a Beeruva that is already running to open its window or to stop.
func tellOther(lock, what string) bool {
	b, err := os.ReadFile(lock)
	if err != nil {
		return false
	}
	var i instance
	if json.Unmarshal(b, &i) != nil || i.Port == 0 {
		return false
	}
	r, _ := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d%s", i.Port, what), nil)
	r.Header.Set("X-Beeruva", i.Secret)
	c := http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{Proxy: nil}}
	res, err := c.Do(r)
	if err != nil {
		return false
	}
	res.Body.Close()
	return res.StatusCode == 200
}

// closeOthers closes every running copy and returns where they were started from. A copy that uses another data
// folder is a test, so with a data folder of its own a test never touches the real app. With mine, copies in other
// folders are left running: the setup first frees its own folder, then --replace has to find those to remove them.
func closeOthers(lock string, real, mine bool) (exes []string) {
	var list []sys.Copy
	if real {
		me, _ := os.Executable()
		for _, c := range sys.Others() {
			if !mine || sys.PathKey(c.Exe) == sys.PathKey(me) {
				list = append(list, c)
			}
		}
		if mine && len(list) == 0 {
			return nil
		}
	}
	wait := time.Second
	if tellOther(lock, "/stop") {
		wait = 15 * time.Second
	}
	for _, c := range list {
		c.Ends(wait)
		exes = append(exes, c.Exe)
	}
	if real {
		os.Remove(lock) // left behind by a copy that had to be stopped
	}
	return exes
}

// recycleOld moves copies of the app that were just closed to the Recycle Bin, except this one.
func recycleOld(exes []string) {
	me, _ := os.Executable()
	for _, exe := range exes {
		if _, err := os.Stat(exe); err != nil || sys.PathKey(exe) == sys.PathKey(me) {
			continue
		}
		dir := filepath.Dir(exe)
		if !onlyApp(dir) {
			sys.Recycle(exe)
			continue
		}
		if sys.Recycle(dir) == nil { // unpacking the download made a folder around it, which is now empty
			if up := filepath.Dir(dir); strings.HasPrefix(strings.ToLower(filepath.Base(up)), "beeruva") {
				os.Remove(up) // fails when anything is left in it
			}
		}
	}
}

// onlyApp reports whether a folder holds nothing but what came in the download.
func onlyApp(dir string) bool {
	list, err := os.ReadDir(dir)
	for _, f := range list {
		switch strings.ToLower(f.Name()) {
		case "beeruva.exe", "readme.md", "readme.txt", "third_party.txt", "setup-ai.ps1":
		default:
			return false
		}
	}
	return err == nil
}
