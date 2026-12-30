package box

import (
	"cmp"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/css/value"
	domframe "github.com/elsebrowser/else/internal/dom/frame"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/render/decoration"
	"github.com/elsebrowser/else/internal/render/svg"

	"golang.org/x/net/html/atom"
)

func naturalOf(v *svg.Scalable) svg.Natural {
	if v == nil {
		return svg.Natural{}
	}
	return v.Natural
}

// natural returns the size and ratio a replaced box has before CSS sizes it.
func natural(b *Box) (w, h unit, ratio float64) {
	w, h, ratio = b.unzoomed()
	if by := b.Style.Magnified(); by != 1 {
		w, h = scaled(w, by), scaled(h, by)
	}
	return w, h, ratio
}

// unzoomed is what the size would be without the zoom property.
func (b *Box) unzoomed() (w, h unit, ratio float64) {
	by := b.Style.Magnified()
	if drawn(b.Node) && !b.contains(styles.ContainSize) {
		w, h, ratio, _ = sketch(b)
		return w, h, ratio
	}
	if b.Image != nil {
		size := b.Image.Bounds().Size()
		w, h = px(size.X), px(size.Y)
		if b.Density > 0 {
			w, h = units(float64(size.X)/b.Density), units(float64(size.Y)/b.Density)
		}
		if _, ok := b.Image.(*svg.Scalable); !ok && size.Y > 0 {
			// The size at its density loses part of a pixel, which its ratio keeps.
			ratio = float64(size.X) / float64(size.Y)
		}
	}
	fluid := false
	if v, ok := b.Image.(*svg.Scalable); ok && v.Ratio > 0 {
		ratio = v.Ratio
	} else if ok && v.Fluid != [2]bool{} {
		// It has a size, but no ratio.
		fluid = true
	} else if own := naturalOf(v); ok && (v.Preview || own.Width > 0 && own.Height > 0) {
		// Its raster is whole pixels, which its own size need not be.
		w, h, ratio = units(own.Width), units(own.Height), own.Ratio
		if b.Density > 0 {
			w, h = units(own.Width/b.Density), units(own.Height/b.Density)
		}
	} else if own.Empty != [2]bool{} {
		// A side that it says is zero shows nothing until it is given a size.
		w, h, ratio, fluid = units(own.Width), units(own.Height), own.Ratio, own.Ratio == 0
		if ratio > 0 {
			h = max(h, scaled(w, 1/ratio))
		}
	}
	if v, ok := b.Image.(*svg.Scalable); ok && marks(b) {
		// The mark of a list item is as large as a letter, but for what it says.
		em := units(b.Style.Style.Size / by)
		if ratio > 0 {
			w = min(em, scaled(em, ratio))
			h = scaled(w, 1/ratio)
		}
		if v.Fluid[0] {
			w = em
		}
		if v.Fluid[1] {
			h = em
		}
	}
	if v, ok := b.Image.(*decoration.VideoFrame); ok {
		ratio = float64(w) / float64(h)
		w, h = px(300), units(300/ratio)
		if v.Size.X > 0 {
			w, h, ratio = px(v.Size.X), px(v.Size.Y), 0
		}
	}
	if b.Image != nil {
		if area, ok := decoration.Shown(b.Style, b.Image, decoration.Density(b.Density, b.Style.Zoom)); ok {
			w, h = units((area[2]-area[0])/by), units((area[3]-area[1])/by)
			ratio, fluid = float64(w)/float64(h), false
		}
	}
	attr := b.sizeAttribute
	if h > 0 && ratio == 0 && !fluid {
		ratio = float64(w) / float64(h)
	} else if h == 0 && (b.Node.DataAtom == atom.Video || domframe.IsFrame(b.Node)) {
		// A video has a size before it loads, but no ratio. So does a frame.
		w, h = px(300), px(150)
	}
	if b.Image == nil && b.Style.Replaces(b.Node) {
		w, h = px(300), px(150)
	}
	if b.Node.DataAtom == atom.Canvas && b.Image == nil {
		// Nothing draws on a canvas, but it takes up space.
		w, h = px(300), px(150)
		if v, ok := attr("width"); ok {
			w = v
		}
		if v, ok := attr("height"); ok {
			h = v
		}
		if h > 0 {
			ratio = float64(w) / float64(h)
		}
	}
	if b.contains(styles.ContainSize) {
		// A picture keeps its size from its box, with any ratio it had.
		for _, side := range []struct {
			kind   styles.Containment
			own    styles.Length
			length *unit
		}{{styles.ContainWidth, b.Style.IntrinsicWidth, &w}, {styles.ContainHeight, b.Style.IntrinsicHeight, &h}} {
			if b.contains(side.kind) {
				*side.length = scaled(resolve(side.own, 0), 1/by)
			}
		}
		ratio = 0
		if (b.Node.DataAtom == atom.Canvas || b.Node.DataAtom == atom.Img) && b.Style.AspectRatio == 0 && !b.Style.AutoRatio {
			ratio = b.attributeRatio()
		}
		if b.Node.DataAtom == atom.Canvas {
			return w, h, cmp.Or(b.Style.AspectRatio, ratio)
		}
	}
	// Video dimensions are presentation hints, never an intrinsic size.
	aw, okW := attr("width")
	ah, okH := attr("height")
	if b.Node.DataAtom == atom.Video {
		okW, okH = false, false
	}
	okW, okH = okW && !b.overrides(b.Style.Width), okH && !b.overrides(b.Style.Height)
	switch {
	case okW && okH:
		w, h = aw, ah
		if ratio == 0 && ah > 0 {
			ratio = float64(aw) / float64(ah)
		}
	case okW && ratio > 0:
		w, h = aw, scaled(aw, 1/ratio)
	case okH && ratio > 0:
		w, h = scaled(ah, ratio), ah
	case okW:
		w = aw
	case okH:
		h = ah
	}
	if r := b.Style.AspectRatio; r > 0 && (ratio == 0 || !b.Style.AutoRatio) {
		ratio = r
		if !okH || b.Node.DataAtom == atom.Canvas {
			h = scaled(w, 1/r)
		}
	}
	return w, h, ratio
}

// sizeAttribute is the width or height an element's attribute gives it.
func (b *Box) sizeAttribute(key string) (unit, bool) {
	v, _ := state.Attr(cmp.Or(b.Style.Sized, b.Node), key)
	x, err := value.WholeNumber(v)
	return px(min(max(x, 0), 1<<20)), err == nil && x >= 0
}

// attributeRatio is the shape that the width and height attributes give an
// element, or 0 without both.
func (b *Box) attributeRatio() float64 {
	w, _ := b.sizeAttribute("width")
	h, _ := b.sizeAttribute("height")
	if h == 0 {
		return 0
	}
	return float64(w) / float64(h)
}

// marks reports whether a picture is the list-style-image of a list item.
func marks(b *Box) bool { return b.Style.ListMark }

func scaled(v unit, by float64) unit { return units(pixels(v) * by) }

// overrides reports whether a style of auto replaces the width or height
// attribute. Until a picture loads, the attributes still give it its space.
func (b *Box) overrides(l styles.Length) bool {
	return l.Keyword != 0 || b.Image != nil && l.Set && l.Auto
}

// replaced sizes an image or a video. It has no children to lay out, so its size is
// its natural size, a CSS size, or one of those scaled by its ratio.
func (e *engine) replaced(b *Box, in input, extraW, extraH unit) point {
	c := b.Style
	w, h, ratio := natural(b)
	// Replaced content contributes to the row measurement using the cell's
	// specified height. A taller sibling must not change that percentage basis.
	if !b.Out && (relies(c.Height) || relies(c.MinHeight) || relies(c.MaxHeight)) {
		p := b.Parent
		for p != nil && p.Part != TableCell && p.Format != Table && (p.Node == nil || p.Kind == Inline) {
			p = p.Parent
		}
		if p != nil && p.Part == TableCell && definite(p.Style.Height) {
			in.height = resolve(p.Style.Height, 0)
			if p.Style.BorderBox {
				in.height = max(0, in.height-used(p, max(0, in.avail)).inner(0, 2))
			}
		}
	}
	open := in.avail >= unbounded // to find what it asks for by itself
	if open {
		in.avail = -1
	}
	given := func(key string, l styles.Length) bool {
		_, ok := state.Attr(b.Node, key)
		return ok && !b.overrides(l)
	}
	size := func(l styles.Length, base, extra, otherwise unit) unit {
		if !l.Set || l.Auto || l.DependsOnBase() && base < 0 {
			return otherwise
		}
		v := resolve(l, max(base, 0))
		if c.BorderBox {
			v = max(0, v-extra)
		}
		return v
	}
	cw, ch := size(c.Width, in.avail, extraW, -1), size(c.Height, in.height, extraH, -1)
	u := used(b, max(0, in.avail))
	room := func(l styles.Length, base, extra unit, i, j int, otherwise unit) unit {
		if base = filling(l, base); !fills(l) || base < 0 {
			return otherwise
		}
		margins := u.margin[i] + u.margin[j]
		if i == 0 {
			margins = b.outside(l, u)
		}
		return max(0, base-margins-extra)
	}
	if fills(c.Width) {
		cw = room(c.Width, in.avail, extraW, 1, 3, -1)
	}
	if fills(c.Height) {
		ch = room(c.Height, in.height, extraH, 0, 2, -1)
	}
	lowW, highW := size(c.MinWidth, in.avail, extraW, 0), size(c.MaxWidth, in.avail, extraW, endless)
	lowH, highH := size(c.MinHeight, in.height, extraH, 0), size(c.MaxHeight, in.height, extraH, endless)
	// Other keywords are the size it would have by itself.
	if c.MinWidth.Keyword != 0 || c.MaxWidth.Keyword != 0 {
		own := highW
		if hugged(c.MinWidth) || hugged(c.MaxWidth) {
			free := in
			free.forceW = -1
			own = e.replaced(unsized(b), free, extraW, extraH).X
		}
		if l := c.MinWidth; hugged(l) {
			lowW = own
		} else {
			lowW = room(l, in.avail, extraW, 1, 3, lowW)
		}
		if l := c.MaxWidth; hugged(l) {
			highW = own
		} else {
			highW = room(l, in.avail, extraW, 1, 3, highW)
		}
	}
	if c.MinHeight.Keyword != 0 || c.MaxHeight.Keyword != 0 {
		own := highH
		if hugged(c.MinHeight) || hugged(c.MaxHeight) {
			free := in
			free.forceH = -1
			own = e.replaced(unraised(b), free, extraW, extraH).Y
		}
		if l := c.MinHeight; hugged(l) {
			lowH = own
		} else {
			lowH = room(l, in.height, extraH, 0, 2, lowH)
		}
		if l := c.MaxHeight; hugged(l) {
			highH = own
		} else {
			highH = room(l, in.height, extraH, 0, 2, highH)
		}
	}
	if in.forceW >= 0 {
		cw = max(0, in.forceW-extraW)
		lowW, highW = 0, endless
	}
	if in.forceH >= 0 {
		ch = max(0, in.forceH-extraH)
		lowH, highH = 0, endless
	}
	highW, highH = max(lowW, highW), max(lowH, highH)
	// A ratio that the style gives is of the box that box-sizing names.
	padW, padH := unit(0), unit(0)
	if c.BorderBox && c.AspectRatio > 0 && !c.AutoRatio {
		padW, padH = extraW, extraH
	}
	tall := func(w unit) unit { return max(0, scaled(w+padW, 1/ratio)-padH) }
	wide := func(h unit) unit { return max(0, scaled(h+padH, ratio)-padW) }
	if padW > 0 || padH > 0 {
		h = tall(w)
	}
	// A drawing with a ratio but no size of its own fills the width there is.
	v, ok := b.Image.(*svg.Scalable)
	fluid := ok && v.Ratio > 0 && !marks(b) && !given("width", c.Width) && (!given("height", c.Height) || ch < 0 && c.Height.DependsOnBase())
	if b.Node.DataAtom == atom.Video && b.Image == nil && ratio > 0 {
		fluid = true
	}
	if drawn(b.Node) {
		_, _, _, fluid = sketch(b)
	}
	if fluid && open {
		// One that takes the space there is doesn't ask for any, but one with a
		// share of it is as wide as a picture of no size.
		if automatic(c.Width) {
			in.avail = 0
		} else if set(c.Width) && c.Width.DependsOnBase() {
			w = scaled(px(300), c.Magnified())
			h = tall(w)
		}
	}
	if fluid && !b.contains(styles.ContainSize) && cw < 0 && ch < 0 && in.avail >= 0 {
		available := in.avail
		if b.Out {
			// Percentages above use the whole containing block. A drawing
			// with only a ratio fits in what is left between the insets.
			left, _ := offset(c.Left, in.avail)
			right, _ := offset(c.Right, in.avail)
			available = max(0, available-left-right)
		}
		w = max(0, available-extraW-u.margin[1]-u.margin[3])
		h = tall(w)
	}
	switch {
	case cw >= 0 && ch >= 0:
		w, h = cw, ch
	case cw >= 0:
		if w = max(lowW, min(cw, highW)); ratio > 0 {
			h = tall(w)
		}
	case ch >= 0:
		if h = max(lowH, min(ch, highH)); ratio > 0 {
			w = wide(h)
		}
	case ratio > 0:
		// With both automatic, a limit on one changes the other to match, as
		// far as its own limits allow.
		switch overW, overH, underW, underH := w > highW, h > highH, w < lowW, h < lowH; {
		case overW && overH && float64(highW+padW)*float64(h+padH) <= float64(highH+padH)*float64(w+padW), overW && !overH && !underH:
			w = highW
			h = tall(w)
			// Chrome works the width back out from the height, which is
			// rounded down, and that can move an edge by a pixel.
			w = min(w, wide(h))
		case overH && !underW:
			h = highH
			w = wide(h)
		case underW && underH && float64(lowW+padW)*float64(h+padH) <= float64(lowH+padH)*float64(w+padW), underH && !overW && !underW:
			h = lowH
			w = wide(h)
		case underW && !overH:
			w = lowW
			h = tall(w)
		}
	}
	w, h = max(lowW, min(w, highW)), max(lowH, min(h, highH))
	return pt(w, h)
}
