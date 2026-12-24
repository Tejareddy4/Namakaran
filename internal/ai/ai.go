// Package ai talks to a language model on this computer. It refuses every address that is not this computer.
package ai

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode"

	"beeruva/internal/sys"
)

// ErrNotLocal is returned for any address outside this computer.
var ErrNotLocal = errors.New("only an AI running on this computer is allowed")

// LocalURL checks that an address points to this computer.
func LocalURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" {
		return ErrNotLocal
	}
	if h := u.Hostname(); h != "localhost" {
		if ip := net.ParseIP(h); ip == nil || !ip.IsLoopback() {
			return ErrNotLocal
		}
	}
	return nil
}

// client can only connect to this computer: no proxy, no redirects, loopback addresses only.
var client = &http.Client{
	Transport: &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			if host == "localhost" {
				host = "127.0.0.1"
			}
			if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
				return nil, ErrNotLocal
			}
			return (&net.Dialer{Timeout: 2 * time.Second}).DialContext(ctx, network, net.JoinHostPort(host, port))
		},
		MaxIdleConns: 1, IdleConnTimeout: 20 * time.Second,
	},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// Engine is either the small built-in one (llama-server plus a model file) or Ollama.
type Engine struct {
	Dir string // folder that may hold llama-server and a .gguf model

	mu    sync.Mutex
	cmd   *exec.Cmd
	gone  chan struct{} // closed when the engine process ends
	base  string
	key   string // private key, so nothing else on this computer can use the engine
	timer *time.Timer
}

// Choice is one model the person can pick.
type Choice struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	MB   int    `json:"mb"`
}

const ollamaURL = "http://127.0.0.1:11434"

func serverExe(dir string) string {
	n := "llama-server"
	if runtime.GOOS == "windows" {
		n += ".exe"
	}
	return filepath.Join(dir, n)
}

// Models lists the models found on this computer. Cloud models offered by Ollama are left out.
func (e *Engine) Models() []Choice {
	out := []Choice{}
	if _, err := os.Stat(serverExe(e.Dir)); err == nil {
		m, _ := filepath.Glob(filepath.Join(e.Dir, "*.gguf"))
		for _, f := range m {
			if st, err := os.Stat(f); err == nil && !strings.HasPrefix(filepath.Base(f), "mmproj") {
				out = append(out, Choice{"file:" + filepath.Base(f), strings.TrimSuffix(filepath.Base(f), ".gguf"), int(st.Size() / 1e6)})
			}
		}
	}
	ctx, stop := context.WithTimeout(context.Background(), 2*time.Second)
	defer stop()
	r, _ := http.NewRequestWithContext(ctx, "GET", ollamaURL+"/api/tags", nil)
	if res, err := client.Do(r); err == nil {
		defer res.Body.Close()
		var t struct {
			Models []struct {
				Name       string `json:"name"`
				Size       int64  `json:"size"`
				RemoteHost string `json:"remote_host"`
			} `json:"models"`
		}
		if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&t) == nil {
			for _, m := range t.Models {
				if m.RemoteHost != "" || strings.Contains(strings.ToLower(m.Name), "cloud") || strings.Contains(m.Name, "embed") {
					continue
				}
				out = append(out, Choice{"ollama:" + m.Name, m.Name + " (Ollama)", int(m.Size / 1e6)})
			}
		}
	}
	return out
}

// Stop frees the memory used by the built-in engine.
func (e *Engine) Stop() { e.mu.Lock(); defer e.mu.Unlock(); e.stop() }

func (e *Engine) stop() {
	if e.timer != nil {
		e.timer.Stop()
	}
	if e.cmd != nil {
		_ = e.cmd.Process.Kill()
		<-e.gone
		e.cmd = nil
	}
}

func (e *Engine) start(model string) error {
	if e.cmd != nil {
		select {
		case <-e.gone: // it crashed since the last question
			e.cmd = nil
		default:
			return nil
		}
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	threads := min(runtime.NumCPU(), max(2, runtime.NumCPU()/2)) // one thread alone stalled in testing
	k := make([]byte, 16)
	rand.Read(k)
	e.key = hex.EncodeToString(k)
	c := exec.Command(serverExe(e.Dir), "-m", filepath.Join(e.Dir, filepath.Base(model)), "-c", "2048", "-np", "1",
		"-t", fmt.Sprint(threads), "--host", "127.0.0.1", "--port", fmt.Sprint(port), "--cache-ram", "0")
	c.Dir = e.Dir
	sys.Quiet(c)
	c.Env = append(os.Environ(), "LLAMA_API_KEY="+e.key)
	if runtime.GOOS != "windows" {
		c.Env = append(c.Env, "LD_LIBRARY_PATH="+e.Dir)
	}
	if err := c.Start(); err != nil {
		return err
	}
	gone := make(chan struct{})
	go func() { _ = c.Wait(); close(gone) }()
	e.cmd, e.gone, e.base = c, gone, fmt.Sprintf("http://127.0.0.1:%d", port)
	for end := time.Now().Add(90 * time.Second); time.Now().Before(end); time.Sleep(250 * time.Millisecond) {
		select {
		case <-gone:
			e.cmd = nil
			return errors.New("the AI engine stopped as soon as it started. It may not support this computer")
		default:
		}
		if res, err := client.Get(e.base + "/health"); err == nil {
			res.Body.Close()
			if res.StatusCode == 200 {
				return nil
			}
		}
	}
	e.stop()
	return errors.New("the AI engine did not start")
}

// Unload frees the model's memory once a round of naming is done.
func (e *Engine) Unload(model string) {
	name, ok := strings.CutPrefix(model, "ollama:")
	if !ok {
		e.Stop()
		return
	}
	b, _ := json.Marshal(map[string]any{"model": name, "keep_alive": 0})
	if res, err := client.Post(ollamaURL+"/api/generate", "application/json", bytes.NewReader(b)); err == nil {
		res.Body.Close()
	}
}

// NeedMB estimates the free memory a model needs before it is worth loading.
func NeedMB(modelMB int) int { return modelMB*3/2 + 500 }

const instructions = `You name documents. Reply with JSON only.
title: what the document is and who it is about, in at most 7 words copied from the document. No dates, no ID or account numbers.`

// Name asks the model for a title. It is not asked for a folder: in testing, models small enough
// for a basic laptop picked wrong folders too often, while the built-in rules did not.
func (e *Engine) Name(ctx context.Context, model, file, text string) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var a struct{ Title string }
	if e.timer != nil {
		e.timer.Stop()
	}
	base, name, managed := ollamaURL, strings.TrimPrefix(model, "ollama:"), false
	if f, ok := strings.CutPrefix(model, "file:"); ok {
		if err := e.start(f); err != nil {
			return "", err
		}
		base, name, managed = e.base, "local", true
	}
	if err := LocalURL(base); err != nil {
		return "", err
	}
	if r := []rune(text); len(r) > 1400 {
		text = string(r[:1400])
	}
	body, _ := json.Marshal(map[string]any{
		"model": name, "temperature": 0, "max_tokens": 60, "reasoning_effort": "none",
		"chat_template_kwargs": map[string]any{"enable_thinking": false},
		"messages": []map[string]string{
			{"role": "system", "content": instructions},
			{"role": "user", "content": "Current file name: " + file + "\n\nDocument text:\n" + text},
		},
		"response_format": map[string]any{"type": "json_schema", "json_schema": map[string]any{"name": "file", "schema": map[string]any{
			"type": "object", "additionalProperties": false, "required": []string{"title"},
			"properties": map[string]any{"title": map[string]any{"type": "string", "maxLength": 60}},
		}}},
	})
	ctx, stop := context.WithTimeout(ctx, 2*time.Minute)
	defer stop()
	req, _ := http.NewRequestWithContext(ctx, "POST", base+"/v1/chat/completions", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if managed {
		req.Header.Set("Authorization", "Bearer "+e.key)
	}
	res, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if res.StatusCode != 200 {
		b, _ := io.ReadAll(io.LimitReader(res.Body, 300))
		return "", fmt.Errorf("the AI replied with an error: %s", b)
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&out); err != nil {
		return "", err
	}
	if managed {
		if e.timer != nil {
			e.timer.Stop()
		}
		e.timer = time.AfterFunc(45*time.Second, e.Stop)
	}
	if len(out.Choices) == 0 {
		return "", errors.New("empty answer")
	}
	if err := json.Unmarshal([]byte(out.Choices[0].Message.Content), &a); err != nil {
		return "", errors.New("the answer was not in the expected form")
	}
	return Trim(a.Title), nil
}

var loose = map[string]bool{"on": true, "to": true, "for": true, "by": true, "of": true, "the": true, "a": true, "an": true, "and": true, "with": true, "in": true, "near": true, "from": true, "at": true, "is": true}

// Trim keeps a title short and stops it from ending in the middle of a phrase.
func Trim(t string) string {
	f := strings.Fields(t)
	if len(f) > 9 {
		f = f[:9]
	}
	for len(f) > 2 && (loose[strings.ToLower(strings.Trim(f[len(f)-1], ".,-"))] || len([]rune(strings.Trim(f[len(f)-1], ".,-"))) < 2) {
		f = f[:len(f)-1]
	}
	return strings.Trim(strings.Join(f, " "), " .,-")
}

// Grounded checks that a title really comes from the document. Small models sometimes invent one.
func Grounded(title, text string) bool {
	low := strings.ToLower(text)
	n, ok := 0, 0
	for _, w := range strings.FieldsFunc(strings.ToLower(title), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsMark(r) }) {
		if len([]rune(w)) < 4 {
			continue
		}
		n++
		if len(w) > 5 {
			w = w[:len(w)-1] // allow plural and small endings
		}
		if strings.Contains(low, w) {
			ok++
		}
	}
	return n > 0 && ok*100 >= n*85
}
