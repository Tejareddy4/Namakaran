package place

import "testing"

func TestName(t *testing.T) {
	for _, c := range []struct {
		lat, lon float64
		want     string
	}{
		{15.5439, 73.7553, "Calangute, Goa, India"},
		{17.385, 78.4867, "Hyderabad, Telangana, India"},
		{48.8566, 2.3522, "Paris, Île-de-France, France"},
		{0, 0, ""}, {-45, -140, ""},
	} {
		if got := Name(c.lat, c.lon); got != c.want {
			t.Errorf("%v %v: got %q, want %q", c.lat, c.lon, got, c.want)
		}
	}
}
