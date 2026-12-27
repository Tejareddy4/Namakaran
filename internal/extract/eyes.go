package extract

import (
	"bufio"
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/image/draw"

	"beeruva/internal/sys"
	"beeruva/internal/vision"
)

//go:embed look.ps1
var lookScript []byte

// proc is a helper process that answers one line of JSON with another. It starts on demand and stops when idle.
type proc struct {
	command func() (*exec.Cmd, error)
	limit   time.Duration // longest wait for one answer
	idle    time.Duration // it closes after this time without questions

	mu    sync.Mutex
	cmd   *exec.Cmd
	in    io.WriteCloser
	out   *bufio.Reader
	timer *time.Timer
}

func (p *proc) stop() {
	if p.cmd != nil {
		p.in.Close()
		_ = p.cmd.Process.Kill()
		_ = p.cmd.Wait()
		p.cmd = nil
	}
}

func (p *proc) close() { p.mu.Lock(); defer p.mu.Unlock(); p.stop() }

func (p *proc) start() error {
	c, err := p.command()
	if err != nil {
		return err
	}
	sys.Quiet(c)
	in, err := c.StdinPipe()
	if err != nil {
		return err
	}
	out, err := c.StdoutPipe()
	if err != nil {
		return err
	}
	if err := c.Start(); err != nil {
		return err
	}
	p.cmd, p.in, p.out = c, in, bufio.NewReaderSize(out, 64<<10)
	return nil
}

// Lanes is how many files can be read at the same time.
const Lanes = 2

type pool [Lanes]proc

// ask uses the first helper that is free, so a second one only starts when two files are read at once.
func (l *pool) ask(q, a any) error {
	for i := range l {
		if l[i].mu.TryLock() {
			defer l[i].mu.Unlock()
			return l[i].ask(q, a)
		}
	}
	l[0].mu.Lock()
	defer l[0].mu.Unlock()
	return l[0].ask(q, a)
}

func (l *pool) close() {
	for i := range l {
		l[i].close()
	}
}

// ask sends one question. The caller holds the lock.
func (p *proc) ask(q, a any) error {
	if p.timer != nil {
		p.timer.Stop()
	}
	if p.cmd == nil {
		if err := p.start(); err != nil {
			return err
		}
	}
	b, _ := json.Marshal(q)
	if _, err := p.in.Write(append(b, '\n')); err != nil {
		p.stop()
		return err
	}
	type res struct {
		b   []byte
		err error
	}
	ch := make(chan res, 1)
	out := p.out
	go func() { b, err := out.ReadBytes('\n'); ch <- res{b, err} }()
	select {
	case r := <-ch:
		if r.err != nil {
			p.stop()
			return errors.New("could not read this file")
		}
		if err := json.Unmarshal(r.b, a); err != nil {
			p.stop()
			return err
		}
	case <-time.After(p.limit):
		p.stop()
		return errors.New("took too long to read")
	}
	p.timer = time.AfterFunc(p.idle, p.close)
	return nil
}

// Reader reads files in helper processes, so a broken file can never crash or bloat the main app.
type Reader struct {
	dir        string
	count      atomic.Int64
	text, eyes pool
	mind       proc // the models that look at photos
	models     string
}

// NewReader keeps its script and small previews in dir. The models for photo search are in the folder models.
func NewReader(dir, models string) *Reader {
	r := &Reader{dir: dir, models: models}
	left, _ := filepath.Glob(filepath.Join(dir, "preview*.jpg")) // after a crash
	for _, f := range left {
		os.Remove(f)
	}
	script := sync.OnceValues(func() (string, error) {
		f := filepath.Join(dir, "look.ps1")
		return f, os.WriteFile(f, lookScript, 0o600)
	})
	worker := func() (*exec.Cmd, error) {
		exe, err := os.Executable()
		return exec.Command(exe, "worker"), err
	}
	r.mind.command, r.mind.limit, r.mind.idle = worker, time.Minute, 90*time.Second
	for i := range Lanes {
		text, eyes := &r.text[i], &r.eyes[i]
		text.idle, eyes.idle = 20*time.Second, 20*time.Second
		text.limit, eyes.limit = time.Minute, 2*time.Minute // generous: on a busy laptop other programs go first
		text.command = worker
		eyes.command = func() (*exec.Cmd, error) {
			f, err := script()
			return exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", f), err
		}
	}
	return r
}

// Close stops the helpers.
func (r *Reader) Close() { r.text.close(); r.eyes.close(); r.mind.close() }

// Rest frees the memory of the models that look at photos.
func (r *Reader) Rest() { r.mind.close() }

// Text reads a document's own text.
func (r *Reader) Text(path, ext string, max int) (string, error) {
	var a reply
	err := r.text.ask(request{Op: "text", Path: path, Ext: ext, Max: max}, &a)
	if err == nil && a.Err != "" {
		err = errors.New(a.Err)
	}
	return a.Text, err
}

// Place names the town at a position, or nothing.
func (r *Reader) Place(lat, lon float64) string {
	var a reply
	r.text.ask(request{Op: "place", Lat: lat, Lon: lon}, &a)
	return a.Text
}

func (r *Reader) think(q request) (vision.Sight, error) {
	r.mind.mu.Lock()
	defer r.mind.mu.Unlock()
	var a reply
	q.Path = r.models
	err := r.mind.ask(q, &a)
	if err == nil && a.Err != "" {
		err = errors.New(a.Err)
	}
	return a.Sight, err
}

// Photo finds what a picture shows and the faces in it. A page of a document is only searched for faces.
func (r *Reader) Photo(jpeg []byte, page bool) (vision.Sight, error) {
	return r.think(request{Op: "photo", Pic: jpeg, Page: page})
}

// Words turns a description into a fingerprint to compare with those of photos.
func (r *Reader) Words(text string) ([]byte, error) {
	s, err := r.think(request{Op: "words", Text: text})
	return s.Print, err
}

// View is what Windows can tell about a picture, a PDF's first page or a video.
type View struct {
	Text     string  // the words in it
	Pic      []byte  // a JPEG of at most 1024 pixels
	Day      string  // when it was taken, such as 2026-04-12
	Lat, Lon float64 // where it was taken; both 0 when unknown
}

// Look reads a picture, a PDF's first page or a video.
func (r *Reader) Look(path, kind string) (v View, err error) {
	out := filepath.Join(r.dir, fmt.Sprintf("preview%d.jpg", r.count.Add(1)))
	defer os.Remove(out)
	var a struct {
		View
		Err string
	}
	if err := r.eyes.ask(map[string]string{"path": path, "kind": kind, "out": out}, &a); err != nil {
		return v, err
	}
	if a.Err != "" {
		return v, errors.New(a.Err)
	}
	a.Pic, err = os.ReadFile(out)
	a.Text = clean(a.Text)
	return a.View, err
}

// Shrink makes a preview small enough to keep for the list on screen.
func Shrink(b []byte, side int) []byte {
	src, err := jpeg.Decode(bytes.NewReader(b))
	if err != nil {
		return nil
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	if big := max(w, h); big > side {
		w, h = max(1, w*side/big), max(1, h*side/big)
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
	var out bytes.Buffer
	if jpeg.Encode(&out, dst, &jpeg.Options{Quality: 78}) != nil {
		return nil
	}
	return out.Bytes()
}
