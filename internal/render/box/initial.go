package box

import (
	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/render/typography"
)

// sizeInitial sizes the cap from the first line's cap to the requested
// baseline. The surrounding lines use the normal float exclusion.
func sizeInitial(c, parent *styles.Computed) {
	faces := typography.Faces{}
	defer faces.Close()
	rise, drop := parent.LineSize(faces, 1)
	line := rise + drop
	capHeight := pixels(faces.CapHeight(parent.Style))
	face := c.Style
	face.Size = 1000
	ratio := pixels(faces.CapHeight(face)) / face.Size
	if ratio <= 0 {
		return
	}
	size := ((c.InitialSize-1)*line + capHeight) / ratio
	c.Size = size
	c.Line = styles.Length{Set: true, Value: size}
	c.Float = "left"
	if parent.RTL {
		c.Float = "right"
	}
	c.Display = styles.Block
	c.TextIndent = styles.Offset{}
	start, end := 0, 2
	before := rise - capHeight
	if parent.Sideways {
		start, end = 3, 1
		if parent.VerticalRL {
			start, end = end, start
		}
		if !parent.SidewaysMode {
			before = (c.InitialSize*line - size) / 2
		}
	}
	add := func(side int, v float64) {
		m := &c.Margin[side]
		if !m.Percent {
			m.Set, m.Signed, m.Value = true, true, m.Value+v
		}
	}
	add(start, before)
	if c.InitialSink > c.InitialSize {
		add(end, max(0, c.InitialSink*line-size-before))
	}
}

func (b *Box) initialLetter() bool {
	return b.Style.InitialSize > 0 && b.Node != nil && b.Node.Data == "::first-letter"
}

func (l *liner) placeInitial(k *Box, a *adrift) {
	// The indent moves the initial and its exclusion together.
	side := 3
	if k.Style.Float == "right" {
		side = 1
	}
	if l.room.ctx.floats.vertical {
		side = 0
		if startsBottom(k.Style) {
			side = 2
		}
	}
	a.frag.Margin[side] += l.indent
	a.size.X += l.indent
	l.x -= l.indent
	l.indent = 0
	for _, f := range l.room.ctx.floats.list {
		if f.initial {
			l.y = max(l.y, f.rect.Max.Y-l.room.ctx.y)
		}
	}
	if !k.Style.Sideways && len(k.Children) == 1 {
		for _, ch := range k.Children[0].Text {
			if bounds, _, ok := l.e.faces.Face(k.Style.Style).GlyphBounds(ch); ok {
				_, down := l.e.faces.Line(k.Style.Style)
				a.size.Y -= max(0, px(down)-bounds.Max.Y)
			}
			break
		}
	}
}

func (l *liner) alignInitial(extra unit) {
	// Extra ascent from annotations can occupy space above a raised
	// first line. Move the initial down by the remaining ascent.
	for _, f := range l.floats {
		if !f.Box.initialLetter() {
			continue
		}

		used := min(l.initialLift, extra)
		l.y -= used
		f.Pos.Y += extra - used
		fs := l.room.ctx.floats
		for i := len(fs.list) - 1; i >= 0; i-- {
			if fs.list[i].initial {
				fs.list[i].rect.Max.Y += extra - used
				break
			}
		}
	}
}
