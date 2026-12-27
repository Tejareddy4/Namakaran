// Package ai runs a small open model on this computer. Naming a file never uses the internet.
package ai

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode"

	"beeruva/internal/classify"
	"beeruva/internal/sys"
)

// client can only connect to this computer: no proxy, no redirects, loopback addresses only.
var client = &http.Client{
	Transport: &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, _, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
				return nil, errors.New("only an AI running on this computer is allowed")
			}
			return (&net.Dialer{Timeout: 2 * time.Second}).DialContext(ctx, network, addr)
		},
		MaxIdleConns: 1, IdleConnTimeout: 20 * time.Second,
	},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// ErrStart means the model itself does not run, so trying other files is of no use.
var ErrStart = errors.New("the AI could not start")

// Engine starts the model when it is needed and closes it when it is not.
type Engine struct {
	Dir string // holds llama-server and the model

	mu    sync.Mutex
	cmd   *exec.Cmd
	gone  chan struct{} // closed when the engine process ends
	base  string
	key   string // private key, so nothing else on this computer can use the engine
	timer *time.Timer
}

func serverExe(dir string) string {
	n := "llama-server"
	if runtime.GOOS == "windows" {
		n += ".exe"
	}
	return filepath.Join(dir, n)
}

// Stop frees the memory used by the model.
func (e *Engine) Stop() { e.mu.Lock(); defer e.mu.Unlock(); e.stop() }

// Running reports whether the model is loaded.
func (e *Engine) Running() bool { e.mu.Lock(); defer e.mu.Unlock(); return e.alive() }

func (e *Engine) alive() bool {
	if e.cmd == nil {
		return false
	}
	select {
	case <-e.gone:
		e.cmd = nil
		return false
	default:
		return true
	}
}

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

func (e *Engine) start(ctx context.Context) error {
	if e.alive() {
		return nil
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
	c := exec.Command(serverExe(e.engineDir()), "-m", filepath.Join(e.Dir, modelFile), "--mmproj", filepath.Join(e.Dir, eyesFile),
		"-c", "2048", "-np", "1", "-t", fmt.Sprint(threads), "--host", "127.0.0.1", "--port", fmt.Sprint(port), "--cache-ram", "0")
	c.Dir = e.engineDir()
	sys.Quiet(c)
	c.Env = append(os.Environ(), "LLAMA_API_KEY="+e.key)
	if err := c.Start(); err != nil {
		return fmt.Errorf("%w. An antivirus may be blocking it", ErrStart)
	}
	sys.Tie(c)
	gone := make(chan struct{})
	go func() { _ = c.Wait(); close(gone) }()
	e.cmd, e.gone, e.base = c, gone, fmt.Sprintf("http://127.0.0.1:%d", port)
	for end := time.Now().Add(3 * time.Minute); time.Now().Before(end); time.Sleep(250 * time.Millisecond) {
		if ctx.Err() != nil {
			e.stop()
			return ctx.Err()
		}
		if !e.alive() {
			return fmt.Errorf("%w. It stopped at once, so this computer may be too old or out of memory", ErrStart)
		}
		if res, err := client.Get(e.base + "/health"); err == nil {
			res.Body.Close()
			if res.StatusCode == 200 {
				return nil
			}
		}
	}
	e.stop()
	return fmt.Errorf("%w in time", ErrStart)
}

const titlePrompt = `You name documents. Reply with JSON only.
title: what the document is and who it is about, in at most 7 words copied from the document. No dates, no ID or account numbers.`

// Title asks for a title for a document's text. It returns nothing if the model made one up.
func (e *Engine) Title(ctx context.Context, file, text string) (string, error) {
	if r := []rune(text); len(r) > 1400 {
		text = string(r[:1400])
	}
	out, err := e.chat(ctx, map[string]any{
		"max_tokens": 60,
		"messages": []map[string]any{
			{"role": "system", "content": titlePrompt},
			{"role": "user", "content": "Current file name: " + file + "\n\nDocument text:\n" + text},
		},
		"response_format": map[string]any{"type": "json_schema", "json_schema": map[string]any{"name": "file", "schema": map[string]any{
			"type": "object", "additionalProperties": false, "required": []string{"title"},
			"properties": map[string]any{"title": map[string]any{"type": "string", "maxLength": 60}},
		}}},
	})
	if err != nil {
		return "", err
	}
	var a struct{ Title string }
	if json.Unmarshal([]byte(out), &a) != nil {
		return "", nil
	}
	t := classify.SafeName(classify.HideNumbers(trim(a.Title)))
	if !grounded(t, text) || classify.Unclear(t) {
		return "", nil
	}
	return t, nil
}

// Told only "no names of people", the model still named faces after famous people. This wording stopped that, and it also gives the clothes.
const seePrompt = "Caption this picture in 3 to 6 simple words. Only name what is clearly visible. For a person, say what they wear or do, never who they are."

// See asks what a picture shows.
func (e *Engine) See(ctx context.Context, jpeg []byte) (string, error) {
	return e.chat(ctx, map[string]any{
		"max_tokens": 24, "stop": []string{"\n"},
		"messages": []map[string]any{{"role": "user", "content": []map[string]any{
			{"type": "image_url", "image_url": map[string]string{"url": "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpeg)}},
			{"type": "text", "text": seePrompt},
		}}},
	})
}

func (e *Engine) chat(ctx context.Context, body map[string]any) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.timer != nil {
		e.timer.Stop()
	}
	if err := e.start(ctx); err != nil {
		return "", err
	}
	defer func() { e.timer = time.AfterFunc(45*time.Second, e.Stop) }()
	body["temperature"] = 0
	body["chat_template_kwargs"] = map[string]any{"enable_thinking": false}
	b, _ := json.Marshal(body)
	ctx, stop := context.WithTimeout(ctx, 2*time.Minute)
	defer stop()
	req, _ := http.NewRequestWithContext(ctx, "POST", e.base+"/v1/chat/completions", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+e.key)
	res, err := client.Do(req)
	if err != nil {
		return "", errors.New("the AI did not answer")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		b, _ := io.ReadAll(io.LimitReader(res.Body, 300))
		return "", fmt.Errorf("the AI replied with an error: %s", b)
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&out); err != nil || len(out.Choices) == 0 {
		return "", errors.New("the AI gave an empty answer")
	}
	return out.Choices[0].Message.Content, nil
}

var loose = map[string]bool{"on": true, "to": true, "for": true, "by": true, "of": true, "the": true, "a": true, "an": true, "and": true, "with": true, "in": true, "near": true, "from": true, "at": true, "is": true}

// trim keeps a title short and stops it from ending in the middle of a phrase.
func trim(t string) string {
	f := strings.Fields(t)
	if len(f) > 9 {
		f = f[:9]
	}
	for len(f) > 2 && (loose[strings.ToLower(strings.Trim(f[len(f)-1], ".,-"))] || len([]rune(strings.Trim(f[len(f)-1], ".,-"))) < 2) {
		f = f[:len(f)-1]
	}
	return strings.Trim(strings.Join(f, " "), " .,-")
}

// grounded checks that a title really comes from the document. Small models sometimes invent one.
func grounded(title, text string) bool {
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
