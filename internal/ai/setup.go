package ai

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The model is Qwen3.5 0.8B with its picture reader, both Apache 2.0. It was the best of three small open
// models tested on a 16 GB laptop: about 1.2 GB of memory and 2 to 3 seconds for a photo, without a graphics card.
// ponytail: CPU build only. The Vulkan build was about twice as fast but took 0.8 GB more memory and a minute to start the first time.
const (
	engineTag = "b13689"
	hf        = "https://huggingface.co/unsloth/Qwen3.5-0.8B-GGUF/resolve/6ab461498e2023f6e3c1baea90a8f0fe38ab64d0/"
	modelFile = "Qwen3.5-0.8B-Q4_K_M.gguf"
	eyesFile  = "Qwen3.5-0.8B-mmproj-F16.gguf"
)

type part struct {
	file, url, sha string
	size           int64
}

var parts = []part{
	{"engine-" + engineTag + ".zip", "https://github.com/ggml-org/llama.cpp/releases/download/" + engineTag + "/llama-" + engineTag + "-bin-win-cpu-x64.zip",
		"31a6fbf02585597785f319d1b2a2a28e23af658fb9e9bd67637d7ce36463ed03", 27_000_000},
	{eyesFile, hf + "mmproj-F16.gguf", "56e4c6cfe73b0c82e3e82bc518d7591997e61d81f723fc41a586f4fa69ea2453", 204_987_232},
	{modelFile, hf + modelFile, "bd258782e35f7f458f8aced1adc053e6e92e89bc735ba3be89d38a06121dc517", 532_517_120},
}

// SetupBytes is about how much Setup downloads.
const SetupBytes = 27_000_000 + 204_987_232 + 532_517_120

func (e *Engine) engineDir() string { return filepath.Join(e.Dir, "engine-"+engineTag) }

// Ready reports whether the model and its engine are on this computer.
func (e *Engine) Ready() bool {
	for _, f := range []string{serverExe(e.engineDir()), filepath.Join(e.Dir, modelFile), filepath.Join(e.Dir, eyesFile)} {
		if _, err := os.Stat(f); err != nil {
			return false
		}
	}
	return true
}

// Setup downloads the engine and the model. It is the only thing in the app that uses the internet, and only when
// the person asks for it. Every file is checked against a fixed checksum. A stopped download carries on where it left off.
func (e *Engine) Setup(ctx context.Context, progress func(got int64)) error {
	if err := os.MkdirAll(e.Dir, 0o700); err != nil {
		return err
	}
	var before int64
	for _, p := range parts {
		dst := filepath.Join(e.Dir, p.file)
		unpacked := strings.HasSuffix(p.file, ".zip")
		done := dst
		if unpacked {
			done = serverExe(e.engineDir())
		}
		if _, err := os.Stat(done); err != nil {
			if err := download(ctx, p, dst, func(n int64) { progress(before + n) }); err != nil {
				return err
			}
			if unpacked {
				if err := unpack(dst, e.engineDir()); err != nil {
					return err
				}
				os.Remove(dst)
			}
		}
		before += p.size
		progress(before)
	}
	return nil
}

func download(ctx context.Context, p part, dst string, progress func(int64)) error {
	tmp := dst + ".part"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	have, _ := f.Seek(0, io.SeekEnd)
	r, err := http.NewRequestWithContext(ctx, "GET", p.url, nil)
	if err != nil {
		return err
	}
	if have > 0 {
		r.Header.Set("Range", fmt.Sprintf("bytes=%d-", have))
	}
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("the download could not start. Check the internet connection and try again")
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusPartialContent:
	case http.StatusRequestedRangeNotSatisfiable: // it was already complete
		res.Body = http.NoBody
	case http.StatusOK:
		if err := f.Truncate(0); err != nil {
			return err
		}
		have, _ = f.Seek(0, io.SeekStart)
	default:
		return fmt.Errorf("the download site answered %s", res.Status)
	}
	buf := make([]byte, 256<<10)
	last := time.Now()
	for {
		n, err := res.Body.Read(buf)
		if n > 0 {
			if _, err := f.Write(buf[:n]); err != nil {
				return errors.New("the download could not be saved. The drive may be full")
			}
			if have += int64(n); time.Since(last) > 200*time.Millisecond {
				last = time.Now()
				progress(have)
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return errors.New("the connection was lost. Try again and it carries on from here")
		}
	}
	h := sha256.New()
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	f.Close()
	if hex.EncodeToString(h.Sum(nil)) != p.sha {
		os.Remove(tmp)
		return errors.New("a file did not download correctly, so it was thrown away. Try again")
	}
	return os.Rename(tmp, dst)
}

// unpack keeps only what the server needs. It builds the folder under another name first, so a half-finished one is never used.
func unpack(file, dir string) error {
	z, err := zip.OpenReader(file)
	if err != nil {
		return err
	}
	defer z.Close()
	tmp := dir + ".part"
	os.RemoveAll(tmp)
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return err
	}
	for _, f := range z.File {
		n := filepath.Base(filepath.FromSlash(f.Name)) // the base name only, so nothing can land outside the folder
		low := strings.ToLower(n)
		if f.FileInfo().IsDir() || low != "llama-server.exe" && !strings.HasSuffix(low, ".dll") && !strings.HasPrefix(low, "license") {
			continue
		}
		if err := func() error {
			in, err := f.Open()
			if err != nil {
				return err
			}
			defer in.Close()
			out, err := os.Create(filepath.Join(tmp, n))
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, in); err != nil {
				out.Close()
				return err
			}
			return out.Close()
		}(); err != nil {
			return err
		}
	}
	os.RemoveAll(dir)
	return os.Rename(tmp, dir)
}
