package graphics

import (
	"image"
	"math"

	"github.com/elsebrowser/else/internal/render/paint"

	"golang.org/x/net/html"
)

type distantImages map[*html.Node]image.Rectangle

func nearImage(bounds image.Rectangle, d Display, screens int) bool {
	return d.Height <= 0 || bounds.Min.Y <= d.Top+(screens+1)*d.Height && bounds.Max.Y >= d.Top-screens*d.Height
}

// ImageRange tracks placeholder positions after reflow. Ask for another
// layout half a screen before the next unloaded image enters the viewport.
func (u *PageResources) ImageRange(list *paint.List, d Display) *[2]int {
	if u == nil || len(u.distant) == 0 || d.Height <= 0 {
		return nil
	}
	for _, cmd := range list.Commands {
		if _, ok := u.distant[cmd.Node]; ok && cmd.Image != nil {
			u.distant[cmd.Node] = cmd.Bounds
		}
	}
	for _, box := range list.Boxes {
		if _, ok := u.distant[box.Node]; ok {
			u.distant[box.Node] = box.Transformed()
		}
	}
	lo, hi := 0, math.MaxInt32
	for _, bounds := range u.distant {
		if bounds.Min.Y > d.Top+d.Height {
			hi = min(hi, max(d.Top, bounds.Min.Y-d.Height-d.Height/2))
		} else {
			lo = max(lo, min(d.Top, bounds.Max.Y+d.Height/2))
		}
	}
	return &[2]int{lo, hi}
}
