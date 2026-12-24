package extract

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"runtime"
	"runtime/debug"
	"sync"
	"time"

	"beeruva/internal/sys"
)

type request struct {
	Op, Path, Ext string
	Max           int
}

type reply struct {
	Text string  `json:",omitempty"`
	Pic  Picture `json:",omitempty"`
	Err  string  `json:",omitempty"`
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
			if q.Op == "picture" {
				a.Pic, err = ReadPicture(q.Path)
			} else {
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

// Helper talks to the worker process. It starts it on demand and stops it when idle.
type Helper struct {
	mu    sync.Mutex
	cmd   *exec.Cmd
	in    io.WriteCloser
	out   *bufio.Reader
	timer *time.Timer
}

func (h *Helper) stop() {
	if h.cmd != nil {
		h.in.Close()
		_ = h.cmd.Process.Kill()
		_ = h.cmd.Wait()
		h.cmd = nil
	}
}

// Close stops the worker process.
func (h *Helper) Close() { h.mu.Lock(); defer h.mu.Unlock(); h.stop() }

func (h *Helper) ask(q request) (reply, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.timer != nil {
		h.timer.Stop()
	}
	if h.cmd == nil {
		exe, err := os.Executable()
		if err != nil {
			return reply{}, err
		}
		c := exec.Command(exe, "worker")
		sys.Quiet(c)
		in, err := c.StdinPipe()
		if err != nil {
			return reply{}, err
		}
		out, err := c.StdoutPipe()
		if err != nil {
			return reply{}, err
		}
		if err := c.Start(); err != nil {
			return reply{}, err
		}
		h.cmd, h.in, h.out = c, in, bufio.NewReaderSize(out, 64<<10)
	}
	b, _ := json.Marshal(q)
	if _, err := h.in.Write(append(b, '\n')); err != nil {
		h.stop()
		return reply{}, err
	}
	type res struct {
		b   []byte
		err error
	}
	ch := make(chan res, 1)
	out := h.out
	go func() { b, err := out.ReadBytes('\n'); ch <- res{b, err} }()
	var a reply
	select {
	case r := <-ch:
		if r.err != nil {
			h.stop()
			return a, errors.New("could not read this file")
		}
		if err := json.Unmarshal(r.b, &a); err != nil {
			h.stop()
			return a, err
		}
	case <-time.After(30 * time.Second):
		h.stop()
		return a, errors.New("took too long to read")
	}
	h.timer = time.AfterFunc(20*time.Second, h.Close)
	if a.Err != "" {
		return a, errors.New(a.Err)
	}
	return a, nil
}

// Text reads a document's text in the helper process.
func (h *Helper) Text(path, ext string, max int) (string, error) {
	a, err := h.ask(request{Op: "text", Path: path, Ext: ext, Max: max})
	return a.Text, err
}

// Picture reads a picture's details in the helper process.
func (h *Helper) Picture(path string) (Picture, error) {
	a, err := h.ask(request{Op: "picture", Path: path})
	return a.Pic, err
}
