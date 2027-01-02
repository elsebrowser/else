package layout

import (
	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/render/box"
	"github.com/elsebrowser/else/internal/render/paint"
)

// kept is a layout to paint again when only colours and the like have moved.
type kept struct {
	laid          *box.Result
	width, height int
	zoom          float64
	zooms         bool        // whether any element has a zoom of its own
	list          *paint.List // the last one made of it
}

// Rest lets go of what is kept for a page while it moves.
func (p *Prepared) Rest() {
	if p.kept != nil {
		p.kept.laid.Close()
		p.kept = nil
	}
}

// Advance moves a page's clock on, and returns its display list if it looks
// different by then. Some other elements can be styled again too. The page must
// have been laid out at this size.
func (p *Prepared) Advance(now float64, others []styles.Restyle, width, height int, zoom float64) (*paint.List, error) {
	if p.Motion == nil || p.render == nil || p.Styles == nil {
		return nil, nil
	}
	p.Motion.Now = max(now, p.Motion.Now)
	if len(others) == 0 && p.Motion.Wake() > p.Motion.Now {
		return nil, nil
	}
	old, ok := p.render.last.Advance(p.Styles, p.Fonts, others)
	if !ok {
		p.Rest()
		p.Styles, _ = p.ComputeStyles(width)
		p.Styles.BindFonts(p.Fonts)
	} else if len(old) == 0 {
		return nil, nil
	}
	if p.Redraw != nil {
		p.Redraw(old)
	}
	if k := p.kept; k != nil && k.width == width && k.height == height && k.zoom == zoom && !k.zooms {
		if touched, ok := k.laid.Repaint(old); ok {
			if list := k.laid.Retouch(old, touched, k.list, p.Backgrounds); list != nil {
				k.list = list
				return list, nil
			}
			return p.draw(k.laid, p.Styles, height), nil
		}
	}
	p.Rest()
	laid, _, err := p.lay(width, height, zoom, recordNone)
	if err != nil {
		return nil, err
	}
	p.kept = p.keep(laid, width, height, zoom)
	return p.draw(laid, p.Styles, height), nil
}

func (p *Prepared) keep(laid *box.Result, width, height int, zoom float64) *kept {
	return &kept{laid: laid, width: width, height: height, zoom: zoom, zooms: p.Styles.Zooms()}
}
