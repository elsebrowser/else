package box

import "testing"

// Only the last word of a run takes what is left to the next 1/64 of a pixel.
func TestRunsRoundUp(t *testing.T) {
	k := new(Box)
	for _, c := range []struct {
		rest float64
		want unit
	}{{0.26, 641}, {0, 640}, {-0.3, 640}} {
		br := breaker{run: run{box: k, rest: c.rest}, tokens: []Item{{Box: k, Width: 320}, {Box: k, Width: 640}}}
		br.end()
		if first, last := br.tokens[0].Width, br.tokens[1].Width; first != 320 || last != c.want {
			t.Errorf("rest %v: widths %d and %d, want 320 and %d", c.rest, first, last, c.want)
		}
	}
}
