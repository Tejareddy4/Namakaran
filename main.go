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
)

//go:embed web
var web embed.FS

//go:embed build/icon.ico
var icon []byte

const version = "2.0.0"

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
	flag.Parse()

	debug.SetGCPercent(60)
	debug.SetMemoryLimit(120 << 20)

	if !adoptOld(*data) {
		sys.Alert("Beeruva", "Beeruva is the new name of Sardu, and the old app is still running.\n\nRight-click its icon near the clock, choose Quit, then open Beeruva again. Your settings and history will carry over.")
		os.Exit(1)
	}
	lock := filepath.Join(*data, "running.json")
	if other := running(lock); other != "" && other != version {
		sys.Alert("Beeruva", "An older Beeruva is still running.\n\nRight-click its icon near the clock, choose Quit, then open this one again. Your folders and history carry over.")
		os.Exit(1)
	}
	if wakeOther(lock) {
		return
	}
	e, err := engine.Open(*data)
	if err != nil {
		sys.Alert("Beeruva", "Beeruva could not open its index in "+*data+".\n\n"+err.Error())
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	static, _ := fs.Sub(web, "web")
	s := &server.Server{E: e, Web: static, Version: version}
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

// wakeOther asks an already running Beeruva to open its window.
func wakeOther(lock string) bool {
	b, err := os.ReadFile(lock)
	if err != nil {
		return false
	}
	var i instance
	if json.Unmarshal(b, &i) != nil || i.Port == 0 {
		return false
	}
	r, _ := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d/show", i.Port), nil)
	r.Header.Set("X-Beeruva", i.Secret)
	c := http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{Proxy: nil}}
	res, err := c.Do(r)
	if err != nil {
		return false
	}
	res.Body.Close()
	return res.StatusCode == 200
}
