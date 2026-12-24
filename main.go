// Sardu keeps folders tidy: it finds copies, gives files clear names, sorts them and finds them again.
// Everything runs on this computer.
package main

import (
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"sync"
	"time"

	"fyne.io/systray"

	"sardu/internal/engine"
	"sardu/internal/extract"
	"sardu/internal/server"
	"sardu/internal/sys"
)

//go:embed web
var web embed.FS

//go:embed build/icon.ico
var icon []byte

const version = "1.0.0"

type instance struct {
	Port   int
	Secret string
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "worker" {
		extract.RunWorker()
		return
	}
	data := flag.String("data", sys.DataDir(), "folder for Sardu's own files")
	background := flag.Bool("background", false, "start without opening the window")
	headless := flag.Bool("headless", false, "no tray icon; print the address instead")
	port := flag.Int("port", 0, "fixed port, 0 for any free one")
	flag.Parse()

	debug.SetGCPercent(60)
	debug.SetMemoryLimit(120 << 20)
	sys.LowerPriority()

	lock := filepath.Join(*data, "running.json")
	if wakeOther(lock) {
		return
	}
	e, err := engine.Open(*data)
	if err != nil {
		sys.Alert("Sardu", "Sardu could not open its index in "+*data+".\n\n"+err.Error())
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
		sys.Alert("Sardu", "Sardu could not start.\n\n"+err.Error())
		os.Exit(1)
	}
	b, _ := json.Marshal(instance{p, s.Secret})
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

func tray(e *engine.Engine, s *server.Server, quit func(), done chan struct{}) {
	systray.SetIcon(icon)
	systray.SetTooltip("Sardu")
	open := systray.AddMenuItem("Open Sardu", "")
	scan := systray.AddMenuItem("Scan now", "")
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
			case <-scan.ClickedCh:
				e.Scan(true)
			case <-stop.ClickedCh:
				quit()
			case <-done:
				systray.Quit()
				return
			case <-t.C:
				st := e.Status()
				tip := "Sardu: all tidy"
				if n := st.Sort + st.Copies; n == 1 {
					tip = "Sardu: 1 file waiting"
				} else if n > 1 {
					tip = fmt.Sprintf("Sardu: %d files waiting", n)
				}
				if tip != last {
					systray.SetTooltip(tip)
					last = tip
				}
			}
		}
	}()
}

// wakeOther asks an already running Sardu to open its window.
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
	r.Header.Set("X-Sardu", i.Secret)
	c := http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{Proxy: nil}}
	res, err := c.Do(r)
	if err != nil {
		return false
	}
	res.Body.Close()
	return res.StatusCode == 200
}
