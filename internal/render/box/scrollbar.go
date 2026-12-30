package box

import (
	"image"
	"image/color"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/render/paint"
	"golang.org/x/net/html/atom"
)

// Author-styled scrollbars overlay the scrollport. They do not change the
// content size or the scroll range. Default indicators stay platform-owned.
func (p *painter) overlayBars(k piece) {
	f := k.f
	c := f.Box.Style
	if k.own.viewport(f) || k.skip || !styledBars(c) {
		return
	}
	var scroll paint.Scroller
	if k.scroll != nil {
		scroll = *k.scroll
	} else {
		scroll.Min, scroll.Max = f.scrolls()
	}
	port := f.decorated(k.own.at).PaddingBox()
	p.paintBars(c, c, scroll, port, func(cmd paint.Command) { cmd.Node = f.Box.Node; p.emit(k.own, cmd) })
}

func styledBars(c *styles.Computed) bool {
	if c.Invisible || c.ScrollbarWidth == "none" {
		return false
	}
	return c.HasScrollbarColour() || c.ScrollbarWidth == "thin"
}

// Overflow may propagate from the body, but scrollbar styles come from the root.
func (p *painter) viewportBars(root *Fragment) {
	node := p.page.Root
	if node == nil {
		return
	}
	if node.DataAtom != atom.Html {
		node = node.FirstChild
	}
	for ; node != nil; node = node.NextSibling {
		if node.DataAtom != atom.Html {
			continue
		}
		c := p.page.Styles[node]
		if !styledBars(&c) {
			return
		}
		overflow := &c
		if !c.ClipX && !c.ClipY && !c.Confined() {
			for child := node.FirstChild; child != nil; child = child.NextSibling {
				if child.DataAtom == atom.Body {
					body := p.page.Styles[child]
					if !body.Confined() && body.Display != styles.None {
						overflow = &body
					}
					break
				}
			}
		}
		scroll := p.page.Scroll[node]
		reach := root.reach()
		scroll.Max.X = max(0, max(root.Size.X, reach.Max.X).Round()-p.viewport.Dx())
		scroll.Max.Y = max(0, max(root.Size.Y, reach.Max.Y).Round()-p.viewport.Dy())
		out := p.front
		if !p.page.Layers {
			out = p.doc
		}
		p.paintBars(&c, overflow, scroll, p.viewport, func(cmd paint.Command) { cmd.Node = node; out.Commands = append(out.Commands, cmd) })
		return
	}
}

func (p *painter) paintBars(c, overflow *styles.Computed, scroll paint.Scroller, port image.Rectangle, emit func(paint.Command)) {
	if port.Empty() || p.page.NoScrollbars {
		return
	}
	thumb, track, custom := c.ScrollbarColours()
	if !custom && c.ScrollbarWidth != "thin" {
		return
	}
	width := 12
	if c.ScrollbarWidth == "thin" {
		width = 6
	}
	if !custom {
		thumb = color.RGBA{80, 80, 80, 170}
	}
	span := scroll.Max.Sub(scroll.Min)
	offset := scroll.Offset.Sub(scroll.Min)
	vertical := (overflow.ScrollY || !overflow.ClipY) && (span.Y > 0 || overflow.AlwaysBarY)
	horizontal := (overflow.ScrollX || !overflow.ClipX) && (span.X > 0 || overflow.AlwaysBarX)
	bar := func(rect image.Rectangle, vertical bool, extent, extra, pos int) {
		rect = rect.Intersect(port)
		if rect.Empty() {
			return
		}
		draw := func(ink color.RGBA) {
			if ink.A != 0 {
				emit(paint.Command{Bounds: rect, Colour: ink})
			}
		}
		draw(track)
		if extra <= 0 {
			if !custom {
				draw(color.RGBA{40, 40, 40, 64})
			}
			return
		}
		start, end := &rect.Min.X, &rect.Max.X
		if vertical {
			start, end = &rect.Min.Y, &rect.Max.Y
		}
		length := *end - *start
		size := min(length, max(width, int(float64(length)*float64(extent)/(float64(extent)+float64(extra)))))
		*start += int(float64(length-size) * float64(max(0, min(pos, extra))) / float64(extra))
		*end = *start + size
		draw(thumb)
	}
	width = min(width, port.Dx(), port.Dy())
	x, y := port.Max.X, port.Max.Y
	if vertical {
		x -= width
	}
	if horizontal {
		y -= width
	}
	if vertical {
		bar(image.Rect(x, port.Min.Y, port.Max.X, y), true, port.Dy(), span.Y, offset.Y)
	}
	if horizontal {
		bar(image.Rect(port.Min.X, y, x, port.Max.Y), false, port.Dx(), span.X, offset.X)
	}
}
