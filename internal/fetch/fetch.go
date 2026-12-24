// Package fetch downloads a file and checks it before anyone can use it.
package fetch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"
)

// File saves url as dst if its SHA-256 is sha. A stopped download carries on where it left off.
func File(ctx context.Context, url, sha, dst string, progress func(int64)) error {
	tmp := dst + ".part"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	have, _ := f.Seek(0, io.SeekEnd)
	r, err := http.NewRequestWithContext(ctx, "GET", url, nil)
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
	if hex.EncodeToString(h.Sum(nil)) != sha {
		os.Remove(tmp)
		return errors.New("A file did not download correctly, so it was thrown away. Try again")
	}
	return os.Rename(tmp, dst)
}
