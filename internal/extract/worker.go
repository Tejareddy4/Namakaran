package extract

import (
	"bufio"
	"encoding/json"
	"os"
	"runtime"
	"runtime/debug"
	"time"

	"beeruva/internal/place"
	"beeruva/internal/sys"
	"beeruva/internal/vision"
)

type request struct {
	Op, Path, Ext string // for "photo" and "words", Path is the folder with the models
	Text          string `json:",omitempty"`
	Max           int
	Lat, Lon      float64 `json:",omitempty"`
	Pic           []byte  `json:",omitempty"` // a JPEG
	Page          bool    `json:",omitempty"` // it is a page of a document
}

type reply struct {
	Text  string       `json:",omitempty"`
	Err   string       `json:",omitempty"`
	Sight vision.Sight `json:",omitzero"`
}

// RunWorker answers requests on standard input until it closes.
func RunWorker() {
	sys.LowerPriority()
	debug.SetGCPercent(50)
	debug.SetMemoryLimit(220 << 20)
	go func() { // give up on a file that eats memory; the main app starts a fresh helper
		var m runtime.MemStats
		for range time.Tick(150 * time.Millisecond) {
			runtime.ReadMemStats(&m)
			if m.HeapAlloc > 480<<20 {
				os.Exit(3)
			}
		}
	}()
	var models vision.Models
	in := bufio.NewReader(os.Stdin)
	out := json.NewEncoder(os.Stdout)
	for {
		line, err := in.ReadBytes('\n')
		if err != nil {
			return
		}
		var q request
		var a reply
		if json.Unmarshal(line, &q) != nil {
			return
		}
		func() {
			defer func() {
				if recover() != nil {
					a.Err = "could not read this file"
				}
			}()
			var err error
			switch models.Dir = q.Path; q.Op {
			case "place":
				a.Text = place.Name(q.Lat, q.Lon)
			case "photo":
				a.Sight, err = models.Photo(q.Pic, q.Page)
			case "words":
				a.Sight.Print, err = models.Words(q.Text)
			default:
				a.Text, err = Text(q.Path, q.Ext, q.Max)
			}
			if err != nil {
				a.Err = err.Error()
			}
		}()
		if out.Encode(a) != nil {
			return
		}
	}
}
