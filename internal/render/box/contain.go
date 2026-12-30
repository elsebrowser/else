package box

import (
	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/formstate"
)

// contains reports whether a box has a kind of containment in force.
func (b *Box) contains(kind styles.Containment) bool {
	return b.Node != nil && b.Style.Within&kind != 0
}

// emptied returns a box with nothing in it, whose size is that of a box with
// size containment.
func (b *Box) emptied() *Box {
	bare, style := *b, *b.Style
	style.Within &^= styles.ContainSize
	bare.Style, bare.cache = &style, nil
	bare.Children, bare.Outs, bare.Foreign, bare.Legend, bare.Marker, bare.Bullet = nil, nil, nil, nil, nil, ""
	if bare.Format == Lines {
		bare.Format = Flow
	}
	return &bare
}

// containedHeight returns the height of the content area of a box whose
// contents don't count towards it.
func (e *engine) containedHeight(f *Fragment, w unit) unit {
	b := f.Box
	if l := b.Style.IntrinsicHeight; l.Set {
		return resolve(l, 0)
	}
	if formstate.ListBox(b.Node) && !b.Style.Sideways {
		return e.listExtent(b)
	}
	if b.Format == Flow || b.Format == Lines {
		return 0
	}
	bare := &Fragment{Box: b.emptied(), least: f.least, most: f.most}
	if bare.sub = f.sub; b.Format == FlexRow || b.Format == FlexColumn {
		return 0
	}
	tall, _ := e.contents(bare, context{floats: &floats{}, root: true}, w, -1, -1)
	return tall
}

// containedWidth returns the width of the content area of a box whose contents
// don't count towards it.
func (e *engine) containedWidth(b *Box) (lo, hi unit) {
	if l := b.Style.IntrinsicWidth; l.Set {
		v := resolve(l, 0)
		return v, v
	}
	return e.content(b.emptied())
}
