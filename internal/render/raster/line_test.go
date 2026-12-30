package raster

import (
	"encoding/hex"
	"image"
	"image/color"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/render/paint"
)

// Each row is the coverage of the pixels that Chrome paints, for a line that
// starts at the left with its top at the row numbered 0.
func TestLineStyles(t *testing.T) {
	for _, tc := range []struct {
		style              string
		side, thick, width int
		top, near          int // near is how far a pixel may be from Chrome's, which samples curves coarsely
		rows               string
	}{
		{"double", 1, 1, 4, 0, 0, "ffffffff ........ ffffffff"},
		{"double", -1, 2, 4, -3, 0, "ffffffff ffffffff ........ ffffffff ffffffff"},
		{"double", 0, 1, 4, 0, 0, "ffffffff ........ ffffffff"},
		{"dotted", 1, 1, 8, 0, 0, "ff..ff..ff..ff.."},
		{"dotted", 1, 3, 10, 0, 0, "ffffff......ffffff.. ffffff......ffffff.. ffffff......ffffff.."},
		{"dotted", 1, 4, 12, 0, 44, "40bfbf40........40bfbf40 bfffffbf........bfffffbf bfffffbf........bfffffbf 40bfbf40........40bfbf40"},
		{"dashed", 1, 1, 40, 0, 40, "ffffff....bfffff40..80ffff80..40ffffbf....bfffff40..80ffff80..40ffffbf....ffffff"},
		{"dashed", 1, 2, 41, 0, 40, strings.Repeat("ffffffffffff....40ffffffffffbf....80ffffffffff80....bfffffffffff40....ffffffffffff ", 2)},
		{"wavy", 1, 1, 14, 0, 80, "........40............40.... ......80ffbf80......80ffbf80 80..40ff40..8080..40ff40..80 80bfff80......80bfff80...... ....40............40........"},
		{"wavy", 1, 2, 12, 0, 80, "............404080...... ..........40ffffffff80.. 80........ffffbf80ffff80 ff80....80ff80....80ffff ffff80bfffff........80ff 80ffffffff40..........80 ....804040.............."},
	} {
		const pad = 20
		c := New(tc.width+2*pad, 60)
		area := image.Rect(pad, 30, pad+tc.width, 30+tc.thick)
		c.line(area, &paint.Line{Style: tc.style, Side: tc.side}, color.RGBA{A: 255})
		// Tiles must join, wherever they are cut.
		whole := *c.Image
		tiled := New(tc.width+2*pad, 60)
		for x := 0; x < tc.width+2*pad; x += 7 {
			part := Canvas{Image: tiled.Image.SubImage(image.Rect(x, 0, x+7, 60)).(*image.RGBA)}
			part.line(area, &paint.Line{Style: tc.style, Side: tc.side}, color.RGBA{A: 255})
		}
		if string(tiled.Image.Pix) != string(whole.Pix) {
			t.Errorf("%s %d: tiles don't join", tc.style, tc.thick)
		}
		rows := strings.Fields(tc.rows)
		for y := range whole.Rect.Dy() {
			want := make([]byte, tc.width)
			if k := y - 30 - tc.top; k >= 0 && k < len(rows) {
				want, _ = hex.DecodeString(strings.ReplaceAll(rows[k], ".", "0"))
			}
			got := make([]byte, tc.width)
			bad := len(want) != len(got)
			for x := range got {
				got[x] = whole.RGBAAt(pad+x, y).A
				bad = bad || max(int(got[x]), int(want[x]))-min(int(got[x]), int(want[x])) > tc.near
			}
			if bad {
				t.Errorf("%s %d, row %d:\n%x, want\n%x", tc.style, tc.thick, y-30, got, want)
			}
		}
	}
}

func TestLineGaps(t *testing.T) {
	c := New(40, 4)
	c.gapped(image.Rect(0, 1, 20, 2), &paint.Line{Gaps: [][2]float64{{-2, 1.3}, {4.6, 8}, {7, 9.4}, {18, 25}}}, color.RGBA{A: 255}, 1)
	got := ""
	for x := range 22 {
		got += map[bool]string{true: "-", false: " "}[c.Image.RGBAAt(x, 1).A == 255]
	}
	if want := " ----    ---------    "; got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}
