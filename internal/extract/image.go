package extract

import (
	"bytes"
	"encoding/binary"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math/bits"
	"os"
	"strings"

	_ "golang.org/x/image/bmp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// Picture holds the details used to group photos and spot near-identical ones.
type Picture struct {
	W, H   int
	Taken  string // "2006:01:02 15:04:05" from the camera, or empty
	Camera bool
	Hash   uint64 // 0 when the picture is too plain to compare safely
}

// ReadPicture reads size, camera date and a look-alike hash.
func ReadPicture(file string) (Picture, error) {
	var p Picture
	f, err := os.Open(file)
	if err != nil {
		return p, err
	}
	defer f.Close()
	cfg, format, err := image.DecodeConfig(f)
	if err != nil {
		return p, err
	}
	p.W, p.H = cfg.Width, cfg.Height
	if format == "jpeg" {
		f.Seek(0, io.SeekStart)
		head := make([]byte, 128<<10)
		n, _ := io.ReadFull(f, head)
		p.Taken, p.Camera = exif(head[:n])
	}
	if p.W*p.H > 26_000_000 || p.W < 32 || p.H < 32 {
		return p, nil // too big to open comfortably on a small laptop
	}
	f.Seek(0, io.SeekStart)
	img, _, err := image.Decode(f)
	if err != nil {
		return p, nil
	}
	small := image.NewGray(image.Rect(0, 0, 9, 8))
	mid := image.NewRGBA(image.Rect(0, 0, 72, 64))
	draw.ApproxBiLinear.Scale(mid, mid.Bounds(), img, img.Bounds(), draw.Src, nil)
	draw.BiLinear.Scale(small, small.Bounds(), mid, mid.Bounds(), draw.Src, nil)
	lo, hi := 255, 0
	for _, v := range small.Pix {
		lo, hi = min(lo, int(v)), max(hi, int(v))
	}
	var h uint64
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			h <<= 1
			if small.GrayAt(x, y).Y > small.GrayAt(x+1, y).Y {
				h |= 1
			}
		}
	}
	if n := bits.OnesCount64(h); hi-lo >= 24 && n >= 8 && n <= 56 {
		p.Hash = h
	}
	return p, nil
}

// exif reads the date taken and camera maker from the start of a JPEG file.
func exif(b []byte) (taken string, camera bool) {
	defer func() { _ = recover() }()
	i := bytes.Index(b, []byte("Exif\x00\x00"))
	if i < 0 {
		return
	}
	t := b[i+6:]
	var o binary.ByteOrder = binary.LittleEndian
	if t[0] == 'M' {
		o = binary.BigEndian
	}
	var walk func(off uint32, depth int)
	walk = func(off uint32, depth int) {
		n := int(o.Uint16(t[off:]))
		for k := 0; k < n && k < 200; k++ {
			e := t[int(off)+2+k*12:]
			tag, cnt, val := o.Uint16(e), o.Uint32(e[4:]), o.Uint32(e[8:])
			switch tag {
			case 0x010F, 0x0110:
				camera = true
			case 0x8769:
				if depth == 0 {
					walk(val, 1)
				}
			case 0x9003, 0x0132:
				if cnt >= 19 && (taken == "" || tag == 0x9003) {
					s := string(t[val : val+19])
					if !strings.HasPrefix(s, "0000") {
						taken = s
					}
				}
			}
		}
	}
	walk(o.Uint32(t[4:]), 0)
	return
}
