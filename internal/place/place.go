// Package place turns the position of a photo into the name of a town, without the internet.
// The list is made from GeoNames (geonames.org, CC BY 4.0): towns with at least 5000 people, and every one GeoNames lists for India.
package place

import (
	"bufio"
	"bytes"
	"compress/gzip"
	_ "embed"
	"math"
	"strconv"
	"strings"
)

//go:embed places.gz
var packed []byte

// Name returns "Calangute, Goa, India" for a position. Far from every town it leaves the town out.
func Name(lat, lon float64) string {
	z, err := gzip.NewReader(bytes.NewReader(packed))
	if err != nil || lat == 0 && lon == 0 || math.Abs(lat) > 90 || math.Abs(lon) > 180 {
		return ""
	}
	narrow := math.Cos(lat * math.Pi / 180) // degrees of longitude are shorter away from the equator
	best := math.MaxFloat64
	var country, state, town, inCountry, inState string
	for s := bufio.NewScanner(z); s.Scan(); {
		l := s.Text()
		switch l[0] {
		case '=':
			country = l[1:]
			continue
		case '+':
			state = l[1:]
			continue
		}
		f := strings.Split(l, "\t")
		y, _ := strconv.ParseFloat(f[1], 64)
		x, _ := strconv.ParseFloat(f[2], 64)
		dy, dx := y/1000-lat, math.Abs(x/1000-lon)
		dx = min(dx, 360-dx) * narrow
		if d := dy*dy + dx*dx; d < best {
			best, town, inState, inCountry = d, f[0], state, country
		}
	}
	km := math.Sqrt(best) * 111
	if km > 400 { // at sea
		return ""
	}
	var out []string
	for _, p := range []string{town, inState, inCountry} {
		if p == "" || p == town && km > 40 || len(out) > 0 && out[len(out)-1] == p {
			continue
		}
		out = append(out, p)
	}
	return strings.Join(out, ", ")
}
