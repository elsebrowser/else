package raster

import (
	"image"
	"math"
	"slices"

	"github.com/elsebrowser/else/internal/css/colour"
	"github.com/elsebrowser/else/internal/lib/blur"
	"github.com/elsebrowser/else/internal/render/paint"
)

// maxGroupStorage limits the pixels of the groups that are open at once.
// Any more are painted without their opacity or mask.
const maxGroupStorage = 32 << 20

// groups paints commands that are filtered, cut, masked or fade together on surfaces of their own.
type groups struct {
	bounds  map[*paint.Group]image.Rectangle // on the page, of what each one paints
	inside  map[*paint.Group]image.Rectangle // and what it needs to, if its filters reach further
	masks   map[*paint.Group][]int           // the commands that mask it
	cuts    map[*paint.Group][]*paint.Command
	rounds  map[*paint.Group]*paint.RoundClip // of the picture once it is filtered
	mask    func(over *Canvas, command int)   // paints one of those
	cut     func(over *Canvas, commands []*paint.Command)
	round   func(over *Canvas, clip *paint.RoundClip)
	filter  func(over *Canvas, filters []paint.Filter, shown image.Rectangle)
	open    []openGroup // outermost first
	storage int
	spare   []rgbaBuffer // for the surface at each depth
	masking rgbaBuffer
	soft    map[*paint.Group]*softCopy // those that are blurred already
}

type openGroup struct {
	*paint.Group
	under, over *Canvas
	area        image.Rectangle // of over that shows once it is filtered
	soft        *softCopy
	origin      image.Point
}

// measure finds the room that each group in a list needs.
func (g *groups) measure(list *paint.List) {
	g.bounds, g.inside, g.masks, g.cuts, g.rounds, g.soft = nil, nil, nil, nil, nil, nil
	var order []*paint.Group // each before those that it is in
	var add func(group *paint.Group)
	add = func(group *paint.Group) {
		if _, ok := g.bounds[group]; group != nil && !ok {
			add(group.Parent)
			g.bounds[group] = image.Rectangle{}
			order = append(order, group)
		}
	}
	var crops map[*paint.Group]image.Rectangle
	for i := range list.Commands {
		cmd := &list.Commands[i]
		if cmd.Group == nil {
			continue
		}
		if g.bounds == nil {
			g.bounds = map[*paint.Group]image.Rectangle{}
		}
		add(cmd.Group)
		switch {
		case cmd.Crop:
			if crops == nil {
				crops = map[*paint.Group]image.Rectangle{}
			}
			crops[cmd.Group] = *cmd.Clip
			if cmd.Rounds != nil {
				if g.rounds == nil {
					g.rounds = map[*paint.Group]*paint.RoundClip{}
				}
				g.rounds[cmd.Group] = cmd.Rounds
			}
		case cmd.Cut != nil:
			if g.cuts == nil {
				g.cuts = map[*paint.Group][]*paint.Command{}
			}
			g.cuts[cmd.Group] = append(g.cuts[cmd.Group], cmd)
		case cmd.Mask != nil:
			if g.masks == nil {
				g.masks = map[*paint.Group][]int{}
			}
			g.masks[cmd.Group] = append(g.masks[cmd.Group], i)
		default:
			g.bounds[cmd.Group] = g.bounds[cmd.Group].Union(pageBounds(cmd))
		}
	}
	for _, group := range slices.Backward(order) {
		b := g.bounds[group]
		reach := paint.Reach(group.Filters)
		if reach > 0 && !b.Empty() {
			b = b.Inset(-reach)
		}
		if crop, ok := crops[group]; ok {
			b = b.Intersect(crop)
		}
		if masks := g.masks[group]; masks != nil {
			var shown image.Rectangle
			for _, i := range masks {
				shown = shown.Union(pageBounds(&list.Commands[i]))
			}
			b = b.Intersect(shown)
		}
		if reach > 0 && !b.Empty() {
			if g.inside == nil {
				g.inside = map[*paint.Group]image.Rectangle{}
			}
			g.inside[group] = b.Inset(-reach).Intersect(g.bounds[group].Inset(-reach))
		}
		g.bounds[group] = b
		if group.Parent != nil {
			g.bounds[group.Parent] = g.bounds[group.Parent].Union(b)
		}
	}
}

// region is what has to be painted to show part of a page, as filters bring
// in what is near it.
func (g *groups) region(r image.Rectangle) image.Rectangle {
	all := r
	for group, inside := range g.inside {
		reach := 0
		for outer := group; outer != nil; outer = outer.Parent {
			reach += paint.Reach(outer.Filters)
		}
		if near := r.Inset(-reach); near.Overlaps(inside) {
			all = all.Union(near.Intersect(inside))
		}
	}
	return all
}

// blurs reports whether a group, or one that it is in, needs what is near a tile.
func (g *groups) blurs(group *paint.Group) bool {
	for ; group != nil && len(g.inside) > 0; group = group.Parent {
		if _, ok := g.inside[group]; ok {
			return true
		}
	}
	return false
}

// nested reports whether something in a group that blurs, or the group
// itself, takes the pixels behind it.
func (g *groups) nested(list *paint.List) bool {
	for i := range list.Commands {
		cmd := &list.Commands[i]
		if cmd.Backdrop != nil && g.blurs(cmd.Group) {
			return true
		}
		for group := cmd.Group; group != nil; group = group.Parent {
			if group.Through && g.blurs(group) {
				return true
			}
		}
	}
	return false
}

// enter returns the surface for commands in a group, finishing any others that
// they are not in.
func (g *groups) enter(c *Canvas, group *paint.Group, origin image.Point, factor float64) *Canvas {
	for len(g.open) > 0 && !group.In(g.open[len(g.open)-1].Group) {
		g.leave()
	}
	if len(g.open) > 0 {
		top := g.open[len(g.open)-1]
		if top.Group == group {
			return top.over
		}
	}
	if group == nil {
		return c
	}
	under := g.enter(c, group.Parent, origin, factor)
	pixels := func(r image.Rectangle) image.Rectangle {
		return image.Rectangle{Min: scaledPoint(r.Min, factor), Max: scaledPoint(r.Max, factor)}.Sub(origin)
	}
	area := pixels(g.bounds[group]).Inset(-1).Intersect(under.Image.Bounds())
	shown := area
	if group.Through && len(group.Filters) > 0 {
		// The extra sampling pixel belongs to the backdrop, not the
		// element. Do not composite its filtered colour outside the box.
		shown = pixels(g.bounds[group]).Intersect(under.Image.Bounds())
	}
	if inside, ok := g.inside[group]; ok {
		shown = pixels(g.bounds[group]).Intersect(under.Image.Bounds())
		near := under.Image.Bounds()
		if !group.Through {
			near = near.Inset(-int(math.Ceil(float64(paint.Reach(group.Filters))*factor)) - 1)
		}
		area = pixels(inside).Intersect(near)
		if shown.Empty() || g.soft[group] != nil {
			area = shown
		}
	}
	over := under
	if area.Empty() || fitsPixels(area.Size(), maxGroupStorage-g.storage) {
		over = &Canvas{g.surface(area)}
		g.storage += len(over.Image.Pix) / 4
		if group.Through {
			for y := area.Min.Y; y < area.Max.Y; y++ {
				copy(row(over.Image, area, y), row(under.Image, area, y))
			}
		}
	}
	g.open = append(g.open, openGroup{group, under, over, shown, g.soft[group], origin})
	return over
}

// surface returns a clear image, reusing the last one at this depth.
func (g *groups) surface(area image.Rectangle) *image.RGBA {
	depth := len(g.open)
	for len(g.spare) <= depth {
		g.spare = append(g.spare, nil)
	}
	return g.spare[depth].surface(area)
}

// A surface borrows its buffer until the next call. Avoid retaining
// unusually large layers for the lifetime of the painter.
type rgbaBuffer []byte

func (buf *rgbaBuffer) surface(area image.Rectangle) *image.RGBA {
	if area.Empty() || !fitsPixels(area.Size(), math.MaxInt/4) {
		return &image.RGBA{}
	}
	size := 4 * area.Dx() * area.Dy()
	if size > 16<<20 {
		return image.NewRGBA(area)
	}
	if cap(*buf) < size {
		*buf = make([]byte, size)
	} else {
		*buf = (*buf)[:size]
		clear(*buf)
	}
	return &image.RGBA{Pix: *buf, Stride: 4 * area.Dx(), Rect: area}
}

// leave filters the innermost group and merges it into what is under it.
func (g *groups) leave() {
	top := g.open[len(g.open)-1]
	g.open = g.open[:len(g.open)-1]
	if top.over == top.under {
		return
	}
	g.storage -= len(top.over.Image.Pix) / 4
	if top.soft != nil {
		blur.Enlarge(top.over.Image, top.area, top.soft.small, top.soft.n, top.origin)
	} else if len(top.Filters) > 0 {
		g.filter(top.over, top.Filters, top.area)
	}
	if top.Through || g.masks[top.Group] == nil && g.cuts[top.Group] == nil && g.rounds[top.Group] == nil {
		g.merge(top, top.area)
		return
	}
	for _, area := range painted(top.over.Image, top.area) {
		g.merge(top, area)
	}
}

// painted returns the parts of an area that have something in them, as
// a mask is often much larger than what it is for.
func painted(img *image.RGBA, area image.Rectangle) []image.Rectangle {
	const height = 16
	size := func(r image.Rectangle) int { return r.Dx() * r.Dy() }
	var parts []image.Rectangle
	for top := area.Min.Y; top < area.Max.Y; top += height {
		band := image.Rect(area.Min.X, top, area.Max.X, min(top+height, area.Max.Y))
		left, right := band.Dx(), 0
		for y := band.Min.Y; y < band.Max.Y; y++ {
			line := row(img, band, y)
			for x := 0; x < left; x++ {
				if line[4*x+3] != 0 {
					left = x
				}
			}
			for x := band.Dx() - 1; x >= right; x-- {
				if line[4*x+3] != 0 {
					right = x + 1
				}
			}
		}
		if left >= right {
			continue
		}
		band.Min.X, band.Max.X = area.Min.X+left, area.Min.X+right
		if n := len(parts); n > 0 {
			// Each part has a cost of its own, so join those that are alike.
			if both := parts[n-1].Union(band); size(both) <= (size(parts[n-1])+size(band))*5/4 {
				parts[n-1] = both
				continue
			}
		}
		parts = append(parts, band)
	}
	return parts
}

// merge cuts, masks, fades and blends part of a group into what is under it.
func (g *groups) merge(top openGroup, area image.Rectangle) {
	fade := int(math.Round(top.Alpha * (1 << 16)))
	var mask *Canvas
	if masks := g.masks[top.Group]; masks != nil && !area.Empty() {
		mask = &Canvas{g.masking.surface(area)}
		for _, i := range masks {
			g.mask(mask, i)
		}
	}
	cuts, clip := g.cuts[top.Group], g.rounds[top.Group]
	if (cuts != nil || clip != nil) && !area.Empty() {
		if mask == nil {
			mask = &Canvas{g.masking.surface(area)}
			for i := 3; i < len(mask.Image.Pix); i += 4 {
				mask.Image.Pix[i] = 255
			}
		}
		if cuts != nil {
			g.cut(mask, cuts)
		}
		g.round(mask, clip)
	}
	for y := area.Min.Y; y < area.Max.Y; y++ {
		dst, src := row(top.under.Image, area, y), row(top.over.Image, area, y)
		alpha, shown := fade, []byte(nil)
		if mask != nil {
			shown = row(mask.Image, area, y)
		}
		if top.Through {
			for i, v := range src {
				if shown != nil {
					alpha = (fade*int(shown[i|3]) + 127) / 255
				}
				dst[i] = uint8((int(v)*alpha + int(dst[i])*(1<<16-alpha) + 1<<15) >> 16)
			}
			continue
		}
		if top.Blend != "" {
			for i := range src {
				if shown != nil {
					alpha = (fade*int(shown[i|3]) + 127) / 255
				}
				src[i] = uint8((int(src[i])*alpha + 1<<15) >> 16)
			}
			colour.BlendPixels(dst, src, top.Blend)
			continue
		}
		for i := 0; i < len(src); i += 4 {
			if src[i+3] == 0 {
				continue
			}
			if shown != nil {
				alpha = (fade*int(shown[i+3]) + 127) / 255
			}
			rest := 255 - (int(src[i+3])*alpha+1<<15)>>16
			for k := i; k < i+4; k++ {
				dst[k] = uint8((int(src[k])*alpha+1<<15)>>16 + (int(dst[k])*rest+127)/255)
			}
		}
	}
}

// finish leaves every group.
func (g *groups) finish() {
	for len(g.open) > 0 {
		g.leave()
	}
}

func row(img *image.RGBA, area image.Rectangle, y int) []byte {
	if area.Empty() {
		return nil
	}
	i := img.PixOffset(area.Min.X, y)
	return img.Pix[i : i+4*area.Dx()]
}
