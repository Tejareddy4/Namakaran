package extract

import (
	"bytes"
	"encoding/binary"
	"io"
	"os"
	"strings"
)

func taken(file string) string {
	f, err := os.Open(file)
	if err != nil {
		return ""
	}
	defer f.Close()
	head := make([]byte, 128<<10)
	n, _ := io.ReadFull(f, head)
	return exif(head[:n])
}

// exif reads the date taken from the start of a JPEG file.
func exif(b []byte) (taken string) {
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
