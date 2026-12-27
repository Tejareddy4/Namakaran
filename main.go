// Namakaran gives badly named photos, videos and documents clear names, using what is inside them.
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

var version = "3.1.0" // a variable, so the update test can build an older one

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
	data := flag.String("data", sys.DataDir(), "folder for Namakaran's own files")
	background := flag.Bool("background", false, "start without opening the window")
	headless := flag.Bool("headless", false, "no tray icon; print the address instead")
	port := flag.Int("port", 0, "fixed port, 0 for any free one")
	stopOnly := flag.Bool("quit", false, "close this copy of Namakaran, if it is running")
	name := flag.String("name", "", "give this file a clear name; used by the right-click menu")
	folder := flag.String("folder", "", "open the window to add this folder; used by the right-click menu")
	noMenu := flag.Bool("no-menu", false, "take Namakaran out of the right-click menu; used by the uninstaller")
	replace := flag.Bool("replace", false, "close other copies and move them to the Recycle Bin")
	flag.Parse()
	lock := filepath.Join(*data, "running.json")
	if *noMenu {
		sys.SetMenu(false, engine.Endings())
		return
	}
	if *stopOnly || *replace { // used by the installer
		old := closeOthers(lock, *data == sys.DataDir(), !*replace)
		if *replace {
			recycleOld(old)
		}
		return
	}

	debug.SetGCPercent(60)
	debug.SetMemoryLimit(120 << 20)

	real := *data == sys.DataDir()
	older := running(lock, "Namakaran")
	if older != "" && !update.Newer(version, older) {
		older = ""
	}
	if older != "" || real && running(beeruva(), "Beeruva") != "" {
		if !sys.Ask("Namakaran", "An older version is running. Replace it with Namakaran "+version+"?\n\nYour folders and history are kept. The old app goes to the Recycle Bin.") {
			return
		}
		recycleOld(closeOthers(lock, real, false))
	}
	if real {
		if name := adoptOld(*data); name != "" {
			sys.Alert("Namakaran", "Namakaran is the new name of "+name+", and the old app is still running.\n\nRight-click its icon near the clock, choose Quit, then open Namakaran again. Your settings and history will carry over.")
			os.Exit(1)
		}
	}
	what, text := "/show", ""
	switch {
	case *name != "":
		what, text = "/name", *name
	case *folder != "":
		what, text = "/folder", *folder
	}
	if tellOther(lock, what, text) {
		return
	}
	started := sys.Turn(*data) // the right-click menu starts one copy for each selected file; the first becomes the app
	if tellOther(lock, what, text) {
		return
	}
	e, err := engine.Open(*data)
	if err != nil {
		sys.Alert("Namakaran", "Namakaran could not open its index in "+*data+".\n\n"+err.Error())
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
	e.Show = s.Show
	p, err := s.Start(*port)
	if err != nil {
		sys.Alert("Namakaran", "Namakaran could not start.\n\n"+err.Error())
		os.Exit(1)
	}
	b, _ := json.Marshal(instance{p, s.Secret, version})
	os.WriteFile(lock, b, 0o600)
	started()
	if real && server.Uninstaller() != "" { // an installed copy adds itself to the right-click menu, unless that was switched off
		if v := e.Get("menu"); v != "off" && (v != version || !sys.Menu()) && sys.SetMenu(true, engine.Endings()) == nil {
			e.Set("menu", version)
		}
	}
	if *name != "" {
		s.Name(*name)
	}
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
	if *folder != "" {
		s.Folder(*folder)
	} else if !*background && *name == "" {
		sys.OpenUI(s.Link())
	}
	systray.Run(func() { tray(e, s, quit, done) }, end)
}

// beeruva is the lock file of the app under its earlier name.
func beeruva() string {
	return filepath.Join(filepath.Dir(sys.DataDir()), "Beeruva", "running.json")
}

// adoptOld takes over the index, history and AI from the app's earlier names, Beeruva and before that Sardu.
// When one of them still has them open, it returns that name.
func adoptOld(data string) string {
	for _, name := range []string{"Beeruva", "Sardu"} {
		old := filepath.Join(filepath.Dir(data), name)
		if runtime.GOOS != "windows" {
			old = filepath.Join(filepath.Dir(data), strings.ToLower(name))
		}
		_, taken := os.Stat(data)
		_, gone := os.Stat(old)
		if taken != nil && gone == nil {
			if answers(filepath.Join(old, "running.json"), name) {
				return name
			}
			// Beeruva 2.1 starts the setup from inside this folder, so it stays locked until the setup has ended.
			err := os.Rename(old, data)
			for i := 0; err != nil && i < 60; i++ {
				time.Sleep(250 * time.Millisecond)
				err = os.Rename(old, data)
			}
			if err != nil {
				return name
			}
			os.Remove(filepath.Join(data, "running.json"))
		}
		sys.MoveAutostart(name)
	}
	return ""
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
	systray.SetTooltip("Namakaran")
	open := systray.AddMenuItem("Open Namakaran", "")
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
				tip := "Namakaran: every name is clear"
				if st.Hold == "paused" { // it can also be paused from the window
					tip = "Namakaran: paused"
					pause.Check()
				} else if pause.Uncheck(); st.Left > 0 {
					tip = fmt.Sprintf("Namakaran: %d to name", st.Left)
				} else if st.Check > 0 {
					tip = fmt.Sprintf("Namakaran: %d to check", st.Check)
				}
				if tip != last {
					systray.SetTooltip(tip)
					last = tip
				}
			}
		}
	}()
}

// running returns the version of the app that is running now under that name, or nothing. Version 1 did not write its number.
func running(lock, name string) string {
	if !answers(lock, name) {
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

// tellOther asks a Namakaran that is already running to open its window, to stop or to name a file.
func tellOther(lock, what, text string) bool {
	b, err := os.ReadFile(lock)
	if err != nil {
		return false
	}
	var i instance
	if json.Unmarshal(b, &i) != nil || i.Port == 0 {
		return false
	}
	r, _ := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d%s", i.Port, what), strings.NewReader(text))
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
	if tellOther(lock, "/stop", "") || real && !mine && tellOther(beeruva(), "/stop", "") {
		wait = 15 * time.Second
	}
	for _, c := range list {
		c.Ends(wait)
		exes = append(exes, c.Exe)
	}
	if real {
		os.Remove(lock) // left behind by a copy that had to be stopped
		if !mine {
			os.Remove(beeruva())
		}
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
			up := filepath.Dir(dir)
			if name := strings.ToLower(filepath.Base(up)); strings.HasPrefix(name, "namakaran") || strings.HasPrefix(name, "beeruva") {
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
		case "namakaran.exe", "beeruva.exe", "readme.md", "readme.txt", "third_party.txt", "setup-ai.ps1":
		default:
			return false
		}
	}
	return err == nil
}
