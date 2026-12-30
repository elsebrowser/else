package decoration

import (
	"image"
	"testing"

	styles "github.com/elsebrowser/else/internal/css/style"
)

// Round corners that are small beside the margin grow less than it does.
func TestMarginBoxClipCorners(t *testing.T) {
	for radius, want := range map[float64]float64{10: 34, 60: 110} {
		c := &styles.Computed{Corners: &styles.Corners{}, ClipPath: &styles.Shape{Box: "margin-box"}}
		for i := range c.Corners {
			c.Corners[i] = [2]styles.Length{{Set: true, Value: radius}, {Set: true, Value: radius}}
		}
		_, out := Clip(c, Box{Bounds: image.Rect(0, 0, 200, 200), Margin: [4]int{50, 50, 50, 50}})
		left := 1e9 // where the top edge starts, from the left of the margin box
		for _, line := range out.Lines {
			for _, p := range line {
				if p[1] < -49.99 {
					left = min(left, p[0]+50)
				}
			}
		}
		if left < want-1.5 || left > want+1.5 {
			t.Errorf("radius %v: the top edge starts at %v, want %v", radius, left, want)
		}
	}
}
