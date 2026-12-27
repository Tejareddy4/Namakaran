// Package vision turns photos, faces and search words into fingerprints: lists of numbers that are close together when
// the contents are alike. Everything runs on this computer, inside the helper process.
//
// The models: CLIP ViT-B/32 by OpenAI (MIT) for what a photo shows, YuNet (MIT) to find faces and SFace (Apache 2.0) to
// tell them apart. InsightFace, which Immich uses, is more exact, but its models may only be used for research.
package vision

import (
	"bytes"
	"image"
	"image/jpeg"
	"math"
	"path/filepath"
	"runtime"

	"golang.org/x/image/draw"
)

// The files that Load needs, all in one folder.
const (
	RuntimeFile = "onnxruntime.dll"
	EyesFile    = "clip-eyes.onnx"
	WordsFile   = "clip-words.onnx"
	MergesFile  = "clip-merges.txt"
	FindFile    = "yunet.onnx"
	FaceFile    = "sface.onnx"
)

// Files lists them all.
var Files = []string{RuntimeFile, EyesFile, WordsFile, MergesFile, FindFile, FaceFile}

// Models loads each network the first time it is needed.
type Models struct {
	Dir string

	lib                      *runtimeLib
	eyes, words, find, faces *model
	bpe                      *bpe
}

// Face is a face in a photo.
type Face struct {
	Size  int    // width in pixels of the preview
	Print []byte // its fingerprint
	Pic   []byte // a small JPEG of it
}

// Sight is what a photo holds.
type Sight struct {
	Print []byte
	Faces []Face
}

func (m *Models) get(to **model, file, in string, out ...string) (err error) {
	if *to != nil {
		return nil
	}
	if m.lib == nil {
		if m.lib, err = loadRuntime(m.Dir, min(4, max(1, runtime.NumCPU()/2))); err != nil {
			return err
		}
	}
	*to, err = m.lib.load(filepath.Join(m.Dir, file), in, out...)
	if err != nil {
		*to = nil
	}
	return err
}

// Photo looks at a JPEG. The fingerprint of the whole picture is left out for a page of a document.
func (m *Models) Photo(b []byte, page bool) (s Sight, err error) {
	src, err := jpeg.Decode(bytes.NewReader(b))
	if err != nil {
		return s, err
	}
	pic := image.NewRGBA(image.Rect(0, 0, src.Bounds().Dx(), src.Bounds().Dy()))
	draw.Draw(pic, pic.Bounds(), src, src.Bounds().Min, draw.Src)
	if !page {
		if err := m.get(&m.eyes, EyesFile, "pixel_values", "image_embeds"); err != nil {
			return s, err
		}
		out, err := run(m.eyes, clipInput(pic), []int64{1, 3, clipSide, clipSide}, clipSize)
		if err != nil {
			return s, err
		}
		s.Print = pack(out[0])
	}
	s.Faces, err = m.findFaces(pic)
	return s, err
}

// Words returns the fingerprint of a description, to compare with those of photos.
func (m *Models) Words(text string) ([]byte, error) {
	if m.bpe == nil {
		b, err := loadBPE(filepath.Join(m.Dir, MergesFile))
		if err != nil {
			return nil, err
		}
		m.bpe = b
	}
	if err := m.get(&m.words, WordsFile, "input_ids", "text_embeds"); err != nil {
		return nil, err
	}
	ids := m.bpe.tokens(text)
	out, err := run(m.words, ids, []int64{1, int64(len(ids))}, clipSize)
	if err != nil {
		return nil, err
	}
	return pack(out[0]), nil
}

const (
	clipSide = 224
	clipSize = 512
)

// clipInput takes the middle square of the picture, as the model learned it.
func clipInput(pic *image.RGBA) []float32 {
	w, h := pic.Rect.Dx(), pic.Rect.Dy()
	k := min(w, h)
	sq := image.NewRGBA(image.Rect(0, 0, clipSide, clipSide))
	draw.CatmullRom.Scale(sq, sq.Rect, pic, image.Rect((w-k)/2, (h-k)/2, (w-k)/2+k, (h-k)/2+k), draw.Src, nil)
	mean, dev := [3]float32{0.48145466, 0.4578275, 0.40821073}, [3]float32{0.26862954, 0.26130258, 0.27577711}
	out := make([]float32, 3*clipSide*clipSide)
	for i := range clipSide * clipSide {
		for c := range 3 {
			out[c*clipSide*clipSide+i] = (float32(sq.Pix[i*4+c])/255 - mean[c]) / dev[c]
		}
	}
	return out
}

// pack keeps a fingerprint in one byte a number. Only its direction matters.
func pack(v []float32) []byte {
	var top float32
	for _, x := range v {
		top = max(top, x, -x)
	}
	out := make([]byte, len(v))
	for i, x := range v {
		out[i] = byte(int8(math.Round(float64(x / top * 127))))
	}
	return out
}

// Like says how alike two fingerprints are, from -1 to 1.
func Like(a, b []byte) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return -1
	}
	var ab, aa, bb int
	for i := range a {
		x, y := int(int8(a[i])), int(int8(b[i]))
		ab, aa, bb = ab+x*y, aa+x*x, bb+y*y
	}
	return float64(ab) / math.Sqrt(float64(aa)*float64(bb))
}
