package decoration

import (
	"image"
	"image/color"
	"math"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/render/paint"

	"golang.org/x/net/html"
)

// Outline returns the commands for the outline of a box, as Chrome draws it.
func Outline(n *html.Node, c *styles.Computed, box Box) []paint.Command {
	o := c.Outline
	ink := c.OutlineInk()
	if ink.A == 0 {
		return nil
	}
	width, away := max(1, int(o.Width+1e-6)), int(math.Trunc(max(-1<<20, min(1<<20, o.Offset))))
	if o.Style == "auto" {
		// This one is half over the edge, however wide it asks to be.
		width, away = 2, away-1
	}
	if o.Inset {
		away = -width
	}
	corners := OuterCorners(c, box)
	ring := func(width, away int, style string) paint.Command {
		area := box.Bounds
		// It never closes up when it is far inside.
		for _, side := range [2][2]*int{{&area.Min.X, &area.Max.X}, {&area.Min.Y, &area.Max.Y}} {
			low, high := *side[0]-away-width, *side[1]+away+width
			if least := 2 * width; high-low < least {
				low = (*side[0]+*side[1])/2 - width
				high = low + least
			}
			*side[0], *side[1] = low, high
		}
		cmd := paint.Command{Node: n, Bounds: area, Box: &paint.Box{Border: [4]int{width, width, width, width}, BorderColour: [4]color.RGBA{ink, ink, ink, ink}, BorderStyle: [4]string{style, style, style, style}}}
		for i, r := range corners {
			if r.X > 0 && r.Y > 0 {
				cmd.Box.Corners[i] = image.Pt(max(0, r.X+away+width), max(0, r.Y+away+width))
			}
		}
		return cmd
	}
	if o.Style == "double" && width > 2 {
		line := (width + 1) / 3
		return []paint.Command{ring(line, away, ""), ring(line, away+width-line, "")}
	}
	return []paint.Command{ring(width, away, o.Style)}
}
