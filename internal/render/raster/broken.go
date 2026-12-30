package raster

import (
	"image"
	"math"

	"github.com/elsebrowser/else/internal/render/paint"
)

// broken reports whether any side of a border has a gap in its ink.
func broken(box *paint.Box) bool {
	for i, w := range box.Border {
		if w > 0 && (box.BorderStyle[i] == "dashed" || box.BorderStyle[i] == "dotted" || box.BorderStyle[i] == "double") {
			return true
		}
	}
	return false
}

// ring is a border, with the widths of its sides and its outer radii.
type ring struct {
	bounds image.Rectangle
	width  [4]int
	radii  corners
}

// side returns the side of the border that a pixel is on. At a join, the
// corner is split along the line between its outer and inner vertices, by
// comparing distances in units of each side's width.
func (r *ring) side(x, y int) int {
	b := r.bounds
	dist := [4]int{y - b.Min.Y, b.Max.X - x - 1, b.Max.Y - y - 1, x - b.Min.X}
	side := 0
	for k, w := range r.width {
		if w > 0 && (r.width[side] == 0 || (2*dist[k]+1)*r.width[side] < (2*dist[side]+1)*w) {
			side = k
		}
	}
	return side
}

// strokes is the pattern along one side, with the gaps stretched or shrunk
// for a whole number of dashes to fit, as Chrome does.
type strokes struct {
	width, dash, gap float64
	round            bool
}

func newStrokes(style string, width int, length float64, closed bool) strokes {
	w := float64(width)
	s := strokes{width: w, dash: w, gap: w, round: style == "dotted" && width > 3}
	if style == "dashed" {
		s.dash = 2 * w
		if width < 3 {
			s.dash, s.gap = 3*w, 2*w
		}
	}
	// A side ends in a dash, while a loop has as many gaps as dashes.
	open := 1.
	if closed {
		open = 0
	}
	n := max(1, math.Floor((length+open*s.gap)/(s.dash+s.gap)))
	fewer, more := (length-n*s.dash)/max(1, n-open), (length-(n+1)*s.dash)/(n+1-open)
	if more <= 0 || math.Abs(fewer-s.gap) < math.Abs(more-s.gap) {
		more = fewer
	}
	s.gap = max(0, more)
	return s
}

// cover returns how much of a pixel is inked, given how far its centre is
// along the pattern and from the outer edge.
func (s strokes) cover(along, depth float64, smooth bool) float64 {
	period := s.dash + s.gap
	at := along - math.Floor(along/period)*period
	switch {
	case s.round:
		return min(1, max(0, s.width/2+.5-math.Hypot(at-s.width/2, depth-s.width/2)))
	case !smooth:
		if at < s.dash {
			return 1
		}
		return 0
	}
	inked := func(t float64) float64 {
		n := math.Floor(t / period)
		return n*s.dash + min(s.dash, t-n*period)
	}
	return inked(along+.5) - inked(along-.5)
}

// gaps clears the space between dashes and dots from the mask of a border.
// The pattern runs along each side of a square box, and once around a rounded
// one. Its phase is that of the whole box, whichever part is painted.
func (r *ring) gaps(mask *image.Alpha, styles [4]string) {
	b, loop := r.bounds, r.radii != corners{}
	size := b.Size()
	// Each corner's radii along the middle of the border, and how far around
	// the loop the corner after each side starts.
	var mid [4][2]float64
	var arc, start, straight [4]float64
	length := 0.
	if loop {
		for k, p := range r.radii {
			across, down := r.width[3], r.width[0]
			if k == 1 || k == 2 {
				across = r.width[1]
			}
			if k >= 2 {
				down = r.width[2]
			}
			mid[k] = [2]float64{max(0, float64(p.X)-float64(across)/2), max(0, float64(p.Y)-float64(down)/2)}
			arc[k] = math.Pi / 2 * math.Sqrt((mid[k][0]*mid[k][0]+mid[k][1]*mid[k][1])/2)
		}
		for k := range 4 {
			axis, whole := k%2, float64(size.X)-float64(r.width[1]+r.width[3])/2
			if axis == 1 {
				whole = float64(size.Y) - float64(r.width[0]+r.width[2])/2
			}
			straight[k] = max(0, whole-mid[k][axis]-mid[(k+1)%4][axis])
			start[k] = length
			length += straight[k] + arc[(k+1)%4]
		}
	}
	var pattern [4]strokes
	var cut [4]bool
	for k, style := range styles {
		if style == "double" {
			cut[k] = r.width[k] >= 3
			continue
		}
		if cut[k] = r.width[k] > 0 && (style == "dashed" || style == "dotted"); !cut[k] {
			continue
		}
		along := length
		if !loop {
			along = float64([2]int{size.X, size.Y}[k%2])
		}
		pattern[k] = newStrokes(style, r.width[k], along, loop)
	}
	for y := mask.Rect.Min.Y; y < mask.Rect.Max.Y; y++ {
		row := mask.Pix[mask.PixOffset(mask.Rect.Min.X, y):][:mask.Rect.Dx()]
		for i, v := range row {
			if v == 0 {
				continue
			}
			x := mask.Rect.Min.X + i
			k := r.side(x, y)
			if !cut[k] {
				continue
			}
			// Distances from the centre of the pixel to each side.
			left, top := float64(x-b.Min.X)+.5, float64(y-b.Min.Y)+.5
			edge := [4]float64{top, float64(size.X) - left, float64(size.Y) - top, left}
			along, depth := [4]float64{left, top, left, top}[k], edge[k]
			if loop {
				// Clockwise from the end of the corner before this side.
				from := edge[(k+3)%4] - mid[k][k%2] - float64(r.width[(k+3)%4])/2
				along = start[k] + min(straight[k], max(0, from))
				for c, p := range r.radii {
					before, after := (c+3)%4, c // the sides that meet here
					across, down := edge[3], edge[0]
					if c == 1 || c == 2 {
						across = edge[1]
					}
					if c >= 2 {
						down = edge[2]
					}
					if across >= float64(p.X) || down >= float64(p.Y) {
						continue
					}
					u, v := 1-across/float64(p.X), 1-down/float64(p.Y)
					turn := math.Atan2(v, u) // up from the left or right side
					if c%2 == 1 {
						turn = math.Atan2(u, v)
					}
					along = start[before] + straight[before] + arc[after]*turn*2/math.Pi
					depth = (1 - math.Hypot(u, v)) * float64(p.X+p.Y) / 2
				}
			}
			if styles[k] == "double" {
				line := float64((r.width[k] + 1) / 3)
				if depth >= line && depth < float64(r.width[k])-line {
					row[i] = 0
				}
				continue
			}
			row[i] = uint8(float64(v)*pattern[k].cover(along, depth, loop) + .5)
		}
	}
}
