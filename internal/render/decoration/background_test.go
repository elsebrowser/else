package decoration

import (
	"image"
	"strings"
	"testing"

	styles "github.com/elsebrowser/else/internal/css/style"

	"golang.org/x/net/html"
)

// A background that isn't repeated is rounded to a whole pixel once, together
// with its box. The places are those of Chrome in a box 40px high.
func TestBackgroundIsRoundedWithItsBox(t *testing.T) {
	for _, test := range []struct {
		position, size string
		top            float64
		from, to       int
	}{
		{"50% 50%", "100% 39px", 0, 1, 40},
		{"50% 50%", "100% 39px", 0.5, 1, 40},
		{"50% 50%", "100% 39px", 0.9, 1, 40},
		{"50% 50%", "100% 37px", 0.9, 2, 39},
		{"0 3.5px", "100% 30px", 0.9, 4, 34},
		{"0 100%", "100% 39px", 0.4, 1, 40},
		{"0 100%", "100% 39px", 0.5, 2, 41},
		{"0 -3.5px", "100% 30px", 0.2, -3, 27},
		{"0 0", "100% 30px", 0.4, 0, 30},
		{"0 0", "100% 30px", 0.6, 1, 31},
	} {
		root, err := html.Parse(strings.NewReader(`<p style="background:linear-gradient(red,blue) ` + test.position + `/` + test.size + ` no-repeat">x`))
		if err != nil {
			t.Fatal(err)
		}
		styled := styles.Compute(root)
		for n := range root.Descendants() {
			if n.Data != "p" {
				continue
			}
			c, start := styled[n], int(test.top+0.5)
			box := Box{Bounds: image.Rect(0, start, 20, start+40), Lost: [2]float64{0, test.top - float64(start)}}
			cmds := Commands(n, &c, box, nil)
			if len(cmds) != 1 || cmds[0].Bounds != image.Rect(0, test.from, 20, test.to) {
				t.Errorf("%+v: %+v", test, cmds)
			}
		}
	}
}
