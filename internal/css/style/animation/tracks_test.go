package animation

import "testing"

func TestTrackLists(t *testing.T) {
	for _, c := range []struct {
		from, to string
		part     float64
		want     string // empty if the lists don't match
	}{
		{"10px 20px", "20px 40px", .5, "15px 30px"},
		{"10px 1fr", "20px 2fr", -2, "0px 0fr"},
		{"1fr 1fr", "2fr auto", .4, "1.4fr 1fr"},
		{"1fr [a] 1fr", "[b] 2fr 1fr", .5, "[b] 1.5fr 1fr"},
		{"minmax(10px, 1fr)", "minmax(20px, auto)", .5, "minmax(15px, auto)"},
		{"fit-content(10px)", "fit-content(20px)", .5, "fit-content(15px)"},
		{"repeat(2, 10px [a])", "repeat(2, 20px)", .25, "repeat(2, 12.5px [a])"},
		{"repeat(2, 10px)", "repeat(3, 10px)", .5, ""},
		{"repeat(auto-fill, 10px)", "repeat(auto-fill, 20px)", .5, ""},
		{"none", "10px", .5, ""},
		{"10px", "subgrid", .5, ""},
		{"10px 20px", "10px", .5, ""},
		{"repeat(", "10px", .5, ""},
		{"minmax()", "minmax()", .5, "minmax()"},
	} {
		if got, ok := MixTracks(c.from, c.to, c.part); ok != (c.want != "") || got != c.want {
			t.Errorf("%s to %s at %v: %q, want %q", c.from, c.to, c.part, got, c.want)
		}
	}
	for _, c := range [][3]string{
		{"1fr 50px", "2fr 10%", "3fr calc(50px + 10%)"},
		{"1fr auto", "2fr 1fr", "3fr 1fr"},
		{"1fr", "1fr 1fr", ""},
	} {
		if got, _ := AddTracks(c[0], c[1]); got != c[2] {
			t.Errorf("%s added to %s: %q, want %q", c[1], c[0], got, c[2])
		}
	}
}
