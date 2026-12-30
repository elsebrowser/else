package raster

import (
	"image"
	"slices"

	"github.com/elsebrowser/else/internal/render/paint"
)

// cut keeps only what is inside any of some outlines, by the alpha of a mask, or
// is inside any at each depth. letters draws the text that a command has.
func (c *Canvas) cut(commands []*paint.Command, origin image.Point, factor float64, letters func(*paint.Letters) *image.RGBA) {
	// Apply each depth in first-seen order, since every pass rounds alpha.
	// A single depth needs no grouping.
	if !slices.ContainsFunc(commands, func(o *paint.Command) bool { return o.Cut.Depth != commands[0].Cut.Depth }) {
		c.cutDepth(commands, origin, factor, letters)
		return
	}
	var depths []int
	groups := make(map[int][]*paint.Command)
	for _, cmd := range commands {
		d := cmd.Cut.Depth
		if groups[d] == nil {
			depths = append(depths, d)
		}
		groups[d] = append(groups[d], cmd)
	}
	for _, d := range depths {
		c.cutDepth(groups[d], origin, factor, letters)
	}
}

func (c *Canvas) cutDepth(commands []*paint.Command, origin image.Point, factor float64, letters func(*paint.Letters) *image.RGBA) {
	area := c.Image.Rect
	inside := make([]float32, area.Dx())
	most := make([]float32, area.Dx())
	edges := make([]edgeScan, len(commands))
	var text *image.RGBA
	for i, cmd := range commands {
		edges[i] = outline(cmd, origin, factor)
		if cmd.Letters != nil && text == nil {
			var all paint.Letters
			for _, o := range commands {
				if o.Letters != nil {
					all.Commands = append(all.Commands, o.Letters.Commands...)
				}
			}
			text = letters(&all)
		}
	}
	for y := area.Min.Y; y < area.Max.Y; y++ {
		clear(most)
		for i, cmd := range commands {
			clear(inside)
			edges[i].cover(inside, area.Min.X, y, cmd.Cut.EvenOdd)
			for x, v := range inside {
				most[x] = max(most[x], v)
			}
		}
		if text != nil {
			for x, p := 0, row(text, area, y); x < len(most); x++ {
				most[x] = max(most[x], float32(p[4*x+3])/255)
			}
		}
		for x, p := 0, row(c.Image, area, y); x < len(most); x++ {
			p[4*x+3] = uint8(float32(p[4*x+3])*min(1, most[x]) + .5)
		}
	}
}

// edge is a line from top to bottom that is not level.
type edge struct {
	top, bottom, x, slope float64 // x is at the top
	turn                  int     // 1 if it was drawn downwards, and otherwise -1
}

type edgeScan struct {
	active, pending []edge
}

func outline(cmd *paint.Command, origin image.Point, factor float64) edgeScan {
	var edges []edge
	at := func(p [2]float64) (x, y float64) {
		x, y = p[0], p[1]
		return (x+float64(cmd.Bounds.Min.X))*factor - float64(origin.X), (y+float64(cmd.Bounds.Min.Y))*factor - float64(origin.Y)
	}
	for _, line := range cmd.Cut.Lines {
		if m := cmd.Transform; m != nil {
			line = m.Polygon(line)
		}
		for i, p := range line {
			a, b := at(line[(i+len(line)-1)%len(line)])
			x, y := at(p)
			switch {
			case b < y:
				edges = append(edges, edge{b, y, a, (x - a) / (y - b), 1})
			case b > y:
				edges = append(edges, edge{y, b, x, (a - x) / (b - y), -1})
			}
		}
	}
	slices.SortFunc(edges, func(a, b edge) int {
		if a.top < b.top {
			return -1
		}
		if a.top > b.top {
			return 1
		}
		return 0
	})
	return edgeScan{active: edges[:0], pending: edges}
}

// cover adds the share of each pixel in a row that is inside some edges. It
// looks along eight lines through the row.
func (scan *edgeScan) cover(out []float32, left, y int, evenOdd bool) {
	// Rows arrive from top to bottom. Keep only edges crossing this row,
	// reusing the consumed prefix of the sorted edges for the active list.
	active := scan.active[:0]
	for _, e := range scan.active {
		if e.bottom > float64(y) {
			active = append(active, e)
		}
	}
	for len(scan.pending) > 0 && scan.pending[0].top < float64(y+1) {
		e := scan.pending[0]
		scan.pending = scan.pending[1:]
		if e.bottom > float64(y) {
			active = append(active, e)
		}
	}
	scan.active = active

	const samples = 8
	type crossing struct {
		x    float64
		turn int
	}
	var crossings []crossing
	for s := range samples {
		at := float64(y) + (float64(s)+.5)/samples
		crossings = crossings[:0]
		for _, e := range active {
			if e.top > at {
				break
			}
			if e.bottom > at {
				crossings = append(crossings, crossing{e.x + (at-e.top)*e.slope - float64(left), e.turn})
			}
		}
		slices.SortFunc(crossings, func(a, b crossing) int {
			if a.x < b.x {
				return -1
			}
			if a.x > b.x {
				return 1
			}
			return 0
		})
		turns := 0
		for i, from := range crossings {
			turns += from.turn
			if turns == 0 || evenOdd && turns%2 == 0 || i+1 == len(crossings) {
				continue
			}
			a, b := max(0, from.x), min(float64(len(out)), crossings[i+1].x)
			for x := int(a); float64(x) < b; x++ {
				out[x] += float32(min(b, float64(x+1))-max(a, float64(x))) / samples
			}
		}
	}
}
