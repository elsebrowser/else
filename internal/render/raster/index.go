package raster

import (
	"image"
	"math"
	"slices"

	"github.com/elsebrowser/else/internal/render/paint"
)

const bandHeight = 512

// A nil index means use the original linear scan. Limit both tall documents
// and many overlapping backgrounds so indexing cannot multiply memory unboundedly.
type rowIndex [][]int

func buildIndex(list *paint.List) rowIndex {
	height := list.Bounds.Dy()
	if height <= bandHeight || height > bandHeight*16384 || len(list.Commands) < 64 {
		return nil
	}
	rows := make(rowIndex, (height+bandHeight-1)/bandHeight)
	budget := min(1<<20, 8*len(list.Commands))
	for i := range list.Commands {
		cmd := &list.Commands[i]
		b := pageBounds(cmd).Intersect(list.Bounds)
		if b.Empty() {
			continue
		}
		first, last := bands(list.Bounds, b)
		budget -= last - first + 1
		if budget < 0 {
			return nil
		}
		for y := first; y <= last; y++ {
			rows[y] = append(rows[y], i)
		}
	}
	return rows
}

func bands(bounds, r image.Rectangle) (int, int) {
	return (r.Min.Y - bounds.Min.Y) / bandHeight, (r.Max.Y - 1 - bounds.Min.Y) / bandHeight
}

// A tile reads a single sorted row. Wider vertical spans deduplicate
// commands crossing row boundaries before replay in original paint order.
func (p *Painter) candidates(r image.Rectangle) ([]int, bool) {
	if r == p.list.Bounds || p.oneShot {
		return nil, false
	}
	if !p.indexed {
		p.rows = buildIndex(p.list)
		p.indexed = true
	}
	if p.rows == nil {
		return nil, false
	}
	if !r.In(p.list.Bounds) {
		return nil, false // The index has only what is on the page.
	}
	a, b := bands(p.list.Bounds, r)
	if a == b {
		return p.rows[a], true
	}
	p.scratch = p.scratch[:0]
	for _, row := range p.rows[a : b+1] {
		if len(p.scratch)+len(row) >= len(p.list.Commands) {
			return nil, false
		}
		p.scratch = append(p.scratch, row...)
	}
	slices.Sort(p.scratch)
	return slices.Compact(p.scratch), true
}

// reach is how far outside its bounds a command may paint: the side bearings and
// overhangs of text, or the second line or waves of a line on it.
func reach(cmd *paint.Command) int {
	if cmd.Line != nil {
		return 3*cmd.Bounds.Dy() + 12 // rounding, at down to 0.5x
	}
	if cmd.Style == nil {
		return 0
	}
	return int(math.Ceil(cmd.Style.Size))
}

// pageBounds is the area of the page that a command may paint.
func pageBounds(cmd *paint.Command) image.Rectangle {
	b := inkBounds(cmd)
	if cmd.Transform != nil {
		b = cmd.Transform.Bounds(b.Sub(cmd.Bounds.Min)).Add(cmd.Bounds.Min).Inset(-1)
	}
	if cmd.Clip != nil {
		b = b.Intersect(*cmd.Clip)
	}
	return b
}

func inkBounds(cmd *paint.Command) image.Rectangle {
	b := cmd.Bounds.Inset(-reach(cmd))
	shadows, bounds := cmd.Shadows, b
	if cmd.Box != nil {
		shadows, bounds = cmd.Box.Shadows, cmd.Bounds
	}
	for _, sh := range shadows {
		if sh.Inset {
			continue
		}
		// Four box passes extend at most four sigma plus rounding.
		// Cover kernel, spread and offset rounding down to 0.5x.
		pad := max(0, sh.Spread) + int(math.Ceil(2*sh.Blur)) + 12
		b = b.Union(bounds.Add(sh.Offset).Inset(-pad))
	}
	return b
}
