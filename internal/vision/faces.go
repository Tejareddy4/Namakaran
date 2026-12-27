package vision

import (
	"bytes"
	"image"
	"image/jpeg"
	"math"
	"sort"

	"golang.org/x/image/draw"
)

const (
	findSide = 640
	minScore = 0.75
	minFace  = 30 // pixels; smaller ones cannot be told apart
	maxFaces = 30
)

type box struct {
	x, y, w, h, score float64
	marks             [5][2]float64 // eyes, nose and corners of the mouth
}

func (m *Models) findFaces(pic *image.RGBA) ([]Face, error) {
	if err := m.get(&m.find, FindFile, "input", "cls_8", "cls_16", "cls_32", "obj_8", "obj_16", "obj_32", "bbox_8", "bbox_16", "bbox_32", "kps_8", "kps_16", "kps_32"); err != nil {
		return nil, err
	}
	w, h := pic.Rect.Dx(), pic.Rect.Dy()
	k := min(1, float64(findSide)/float64(max(w, h)))
	small := image.NewRGBA(image.Rect(0, 0, findSide, findSide))
	draw.BiLinear.Scale(small, image.Rect(0, 0, int(float64(w)*k), int(float64(h)*k)), pic, pic.Rect, draw.Src, nil)
	in := make([]float32, 3*findSide*findSide)
	for i := range findSide * findSide {
		for c := range 3 { // blue first
			in[c*findSide*findSide+i] = float32(small.Pix[i*4+2-c])
		}
	}
	const a, b, c = 80 * 80, 40 * 40, 20 * 20
	out, err := run(m.find, in, []int64{1, 3, findSide, findSide}, a, b, c, a, b, c, a*4, b*4, c*4, a*10, b*10, c*10)
	if err != nil {
		return nil, err
	}
	var all []box
	for l, step := range []int{8, 16, 32} {
		s := float64(step)
		for i := range out[l] {
			score := math.Sqrt(float64(max(0, min(1, out[l][i])) * max(0, min(1, out[l+3][i]))))
			if score < minScore {
				continue
			}
			col, row := float64(i%(findSide/step)), float64(i/(findSide/step))
			d, p := out[l+6][i*4:], out[l+9][i*10:]
			f := box{score: score, w: math.Exp(float64(d[2])) * s / k, h: math.Exp(float64(d[3])) * s / k}
			f.x, f.y = (col+float64(d[0]))*s/k-f.w/2, (row+float64(d[1]))*s/k-f.h/2
			for j := range f.marks {
				f.marks[j] = [2]float64{(col + float64(p[j*2])) * s / k, (row + float64(p[j*2+1])) * s / k}
			}
			all = append(all, f)
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].score > all[j].score })
	var found []Face
	var kept []box
next:
	for _, f := range all {
		for _, o := range kept {
			if overlap(f, o) > 0.3 {
				continue next
			}
		}
		if kept = append(kept, f); f.w < minFace || len(found) == maxFaces {
			continue
		}
		if err := m.get(&m.faces, FaceFile, "data", "fc1"); err != nil {
			return nil, err
		}
		v, err := run(m.faces, straighten(pic, f), []int64{1, 3, faceSide, faceSide}, 128)
		if err != nil {
			return nil, err
		}
		found = append(found, Face{int(f.w), pack(v[0]), portrait(pic, f)})
	}
	return found, nil
}

func overlap(a, b box) float64 {
	w := min(a.x+a.w, b.x+b.w) - max(a.x, b.x)
	h := min(a.y+a.h, b.y+b.h) - max(a.y, b.y)
	if w <= 0 || h <= 0 {
		return 0
	}
	return w * h / (a.w*a.h + b.w*b.h - w*h)
}

const faceSide = 112

// Where the model expects the eyes, the nose and the corners of the mouth.
var ideal = [5][2]float64{{38.2946, 51.6963}, {73.5318, 51.5014}, {56.0252, 71.7366}, {41.5493, 92.3655}, {70.7299, 92.2041}}

// straighten turns and scales a face so that its marks lie where the model expects them.
func straighten(pic *image.RGBA, f box) []float32 {
	var mx, my, ix, iy float64
	for i := range ideal {
		mx, my, ix, iy = mx+f.marks[i][0]/5, my+f.marks[i][1]/5, ix+ideal[i][0]/5, iy+ideal[i][1]/5
	}
	// The best turn and scale from the straight face back to the photo: z -> a*z + move, with points as complex numbers.
	var re, im, size float64
	for i := range ideal {
		x, y, u, v := ideal[i][0]-ix, ideal[i][1]-iy, f.marks[i][0]-mx, f.marks[i][1]-my
		re, im, size = re+x*u+y*v, im+x*v-y*u, size+x*x+y*y
	}
	re, im = re/size, im/size
	out := make([]float32, 3*faceSide*faceSide)
	w, h := pic.Rect.Dx(), pic.Rect.Dy()
	for y := range faceSide {
		for x := range faceSide {
			dx, dy := float64(x)-ix, float64(y)-iy
			px, py := re*dx-im*dy+mx, im*dx+re*dy+my
			x0, y0 := math.Floor(px), math.Floor(py)
			for _, c := range [4][3]float64{{0, 0, (x0 + 1 - px) * (y0 + 1 - py)}, {1, 0, (px - x0) * (y0 + 1 - py)}, {0, 1, (x0 + 1 - px) * (py - y0)}, {1, 1, (px - x0) * (py - y0)}} {
				if sx, sy := int(x0+c[0]), int(y0+c[1]); sx >= 0 && sy >= 0 && sx < w && sy < h {
					p := pic.Pix[sy*pic.Stride+sx*4:]
					for k := range 3 {
						out[k*faceSide*faceSide+y*faceSide+x] += float32(c[2]) * float32(p[k])
					}
				}
			}
		}
	}
	return out
}

// portrait cuts out the face with some room around it.
func portrait(pic *image.RGBA, f box) []byte {
	r := max(f.w, f.h) * 0.75
	cx, cy := f.x+f.w/2, f.y+f.h/2
	src := image.Rect(int(cx-r), int(cy-r), int(cx+r), int(cy+r)).Intersect(pic.Rect)
	if k := min(src.Dx(), src.Dy()); k > 0 { // still a square at the edge of the photo
		src = image.Rect(src.Min.X+(src.Dx()-k)/2, src.Min.Y+(src.Dy()-k)/2, src.Min.X+(src.Dx()+k)/2, src.Min.Y+(src.Dy()+k)/2)
	}
	dst := image.NewRGBA(image.Rect(0, 0, 112, 112))
	draw.BiLinear.Scale(dst, dst.Rect, pic, src, draw.Src, nil)
	var b bytes.Buffer
	jpeg.Encode(&b, dst, &jpeg.Options{Quality: 80})
	return b.Bytes()
}
