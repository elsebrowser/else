package raster

import (
	"context"
	"fmt"
	"image"
	"image/draw"
	"math"
	"slices"

	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/render/svg"
	"github.com/elsebrowser/else/internal/render/typography"

	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
)

// fitsPixels checks the budget before multiplying the dimensions.
func fitsPixels(size image.Point, remaining int) bool {
	return size.X > 0 && size.Y > 0 && size.X <= remaining/size.Y
}

// Painter belongs to one worker. A retained list is immutable for its lifetime.
type Painter struct {
	background     tileBackground
	previous       *Canvas
	previousRegion image.Rectangle
	rows           rowIndex
	indexed        bool
	scratch        []int
	filters        []int
	nested         bool // whether a group that blurs uses the pixels behind it
	oneShot        bool
	list           *paint.List
	scale          int
	faces          typography.Faces
	glyphs         glyphCache
	masks          maskBuffers
	vectors        vectorCache
	groups         groups
	soft           []*softCopy
	softMembers    map[*paint.Group][]int
	lists          int
	// A transformed command can itself paint a rounded background.
	transformLayer, backgroundLayer, expanded rgbaBuffer
	maskLayer, nextMask                       rgbaBuffer
	filled, letters                           rgbaBuffer
}

func (p *Painter) Close() {
	p.faces.Close()
	*p = Painter{}
}

// Paint replays a document region at an integer backing scale. Coordinates
// remain relative to the full document until the final translation.
func Paint(list *paint.List, region image.Rectangle, scale int) (*Canvas, error) {
	p := Painter{oneShot: true}
	defer p.Close()
	return p.Paint(list, region, scale)
}

// Paint reuses faces across repeated paints at the same backing scale.
func (p *Painter) Paint(list *paint.List, region image.Rectangle, scale int) (*Canvas, error) {
	return p.PaintContext(context.Background(), list, region, scale)
}

// PaintContext stops between display commands and never returns a partial tile.
func (p *Painter) PaintContext(ctx context.Context, list *paint.List, region image.Rectangle, scale int) (*Canvas, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return p.paint(ctx, list, region, scale, false)
}

// Frame borrows the painter's scrolling buffer until its next call.
// The serial engine finishes writing each frame before requesting another.
// Use Paint for independently owned tiles.
func (p *Painter) Frame(list *paint.List, region image.Rectangle, scale int) (*Canvas, error) {
	return p.paint(context.Background(), list, region, scale, true)
}

func (p *Painter) paint(ctx context.Context, list *paint.List, region image.Rectangle, scale int, scroll bool) (*Canvas, error) {
	zoom := list.Zoom
	if zoom == 0 {
		zoom = 1
	}
	if !(zoom >= 0.5 && zoom <= 4) {
		return nil, fmt.Errorf("invalid paint zoom %g", zoom)
	}
	if scale < 1 || scale > 4 || region.Empty() || !region.In(list.Bounds) {
		return nil, fmt.Errorf("invalid paint region %v or scale %d", region, scale)
	}
	factor := zoom * float64(scale)
	// Snap absolute edges before translation so adjoining tiles agree.
	point := func(v image.Point) image.Point { return scaledPoint(v, factor) }
	origin := point(region.Min)
	size := point(region.Max).Sub(origin)
	// Bound the output allocation to 128 MiB. Tall pages can be painted in tiles.
	if !fitsPixels(size, 32<<20) {
		return nil, fmt.Errorf("paint region exceeds 32 megapixels")
	}

	if p.list != list {
		// The next frame of a page that moves has mostly the same letters.
		if p.list == nil || p.list.Zoom != list.Zoom {
			p.scale = 0
		}
		p.previous = nil
		p.background.update(p.list, list)
		p.list, p.rows, p.indexed, p.scratch = list, nil, false, nil
		p.filters = p.filters[:0]
		p.groups.measure(list)
		for i := range list.Commands {
			if f := list.Commands[i].Backdrop; f != nil && f.Reach() > 0 {
				p.filters = append(p.filters, i)
			}
		}
		p.nested = p.groups.nested(list)
		p.lists++
		p.soft = slices.DeleteFunc(p.soft, func(s *softCopy) bool { return p.lists-s.used > maxSoftIdle })
		p.softMembers = nil
		if !p.oneShot && len(p.groups.inside) > 0 {
			p.softMembers = p.groups.softGroups(list)
		}
	}
	// Scrolling reuses strips of a frame instead of complete tiles.
	if scroll || p.scale != scale {
		p.background = tileBackground{}
	}
	if p.scale != scale {
		p.glyphs = glyphCache{}
		p.vectors = vectorCache{}
		p.previous = nil
		p.groups.soft = nil
		p.faces.Close()
		p.scale, p.faces = scale, typography.Faces{}
	}
	// Copy complete rows shared with the previous frame, snapping both
	// endpoints in document pixels to avoid seams at fractional zoom.
	old := p.previousRegion
	reuse := scroll && p.previous != nil && old.Min.X == region.Min.X && old.Max.X == region.Max.X && old.Overlaps(region)
	if reuse && old == region {
		return p.previous, nil
	}
	var c *Canvas
	if scroll && p.previous != nil && p.previous.Image.Rect.Size() == size {
		c = p.previous
		if !reuse {
			clear(c.Image.Pix)
		}
	} else {
		c = New(size.X, size.Y)
	}
	if reuse {
		overlap := region.Intersect(old)
		dst := image.Rectangle{Min: point(overlap.Min), Max: point(overlap.Max)}.Sub(origin)
		// Both rectangles span complete rows. copy supports overlapping
		// slices in either scroll direction, including fractional zoom.
		srcY := point(overlap.Min).Y - point(old.Min).Y
		stride := c.Image.Stride
		copy(c.Image.Pix[dst.Min.Y*stride:dst.Max.Y*stride], p.previous.Image.Pix[srcY*stride:])
		if c == p.previous {
			clear(c.Image.Pix[:dst.Min.Y*stride])
			clear(c.Image.Pix[dst.Max.Y*stride:])
		}
		for _, strip := range []image.Rectangle{
			image.Rect(region.Min.X, region.Min.Y, region.Max.X, overlap.Min.Y),
			image.Rect(region.Min.X, overlap.Max.Y, region.Max.X, region.Max.Y),
		} {
			if strip.Empty() {
				continue
			}
			pixels := image.Rectangle{Min: point(strip.Min), Max: point(strip.Max)}.Sub(origin)
			if !pixels.Empty() {
				p.paintTile(ctx, &Canvas{Image: c.Image.SubImage(pixels).(*image.RGBA)}, strip, origin, factor)
			}
		}
	} else {
		p.paintTile(ctx, c, region, origin, factor)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	p.previous = nil
	// Retain at most one 32 MiB frame per engine.
	if scroll && len(c.Image.Pix) <= 32<<20 {
		p.previous, p.previousRegion = c, region
	}
	return c, nil
}

// Repaint just the extra input needed by this tile or scroll strip.
func (p *Painter) paintTile(ctx context.Context, c *Canvas, region image.Rectangle, origin image.Point, factor float64) {
	if len(p.filters)+len(p.groups.inside) > 0 {
		// Only what is in a blurred group is painted beyond the tile, unless
		// something else takes the pixels behind it.
		expanded := region
		if p.nested {
			expanded = p.groups.region(region)
		}
		expanded = p.backdropRegion(expanded, factor)
		if expanded != region {
			start := scaledPoint(expanded.Min, factor)
			dimensions := scaledPoint(expanded.Max, factor).Sub(start)
			if fitsPixels(dimensions, 32<<20) {
				temp := &Canvas{p.expanded.surface(image.Rectangle{Max: dimensions})}
				p.replay(ctx, temp, expanded, start, factor)
				bounds := c.Image.Bounds()
				draw.Draw(c.Image, bounds, temp.Image, bounds.Min.Add(origin).Sub(start), draw.Src)
				return
			}
		}
	}
	p.replay(ctx, c, region, origin, factor)
}

func (p *Painter) replay(ctx context.Context, c *Canvas, region image.Rectangle, origin image.Point, factor float64) {
	list := p.list
	shown := region
	region = p.groups.region(shown)
	p.groups.mask = func(over *Canvas, i int) {
		p.place(ctx, over, &list.Commands[i], region, origin, factor)
	}
	p.groups.cut = func(over *Canvas, commands []*paint.Command) {
		over.cut(commands, origin, factor, func(l *paint.Letters) *image.RGBA {
			text := &Canvas{Image: p.letters.surface(over.Image.Rect)}
			for i := range l.Commands {
				p.place(ctx, text, &l.Commands[i], region, origin, factor)
			}
			return text.Image
		})
	}
	p.groups.round = func(over *Canvas, clip *paint.RoundClip) {
		for ; clip != nil; clip = clip.Outer {
			inside := p.masks.outer.round(clip, over.Image.Rect, origin, factor)
			for i, in := range inside.Pix {
				over.Image.Pix[4*i+3] = uint8((int(over.Image.Pix[4*i+3])*int(in) + 127) / 255)
			}
		}
	}
	p.groups.filter = func(over *Canvas, filters []paint.Filter, shown image.Rectangle) {
		over.filter(ctx, filters, shown, origin, factor)
	}
	defer p.groups.finish()
	indices, indexed := p.candidates(region)
	count := len(list.Commands)
	if indexed {
		count = len(indices)
	}
	start := 0
	cache := !indexed && region == shown && p.background.end > 0
	if cache {
		if bg := p.background.tiles[region]; bg != nil {
			copy(c.Image.Pix, bg)
			start = p.background.end
		}
	}
	for offset := range count - start {
		i := start + offset
		if cache && start == 0 && i == p.background.end && ctx.Err() == nil {
			p.background.save(region, c.Image.Pix)
		}
		if i%16 == 0 && ctx.Err() != nil {
			return
		}
		if indexed {
			i = indices[i]
		}
		cmd := &list.Commands[i]
		region := region
		if !p.groups.blurs(cmd.Group) {
			region = shown
		}
		// Reject before copying the command or opening a group. A box
		// outside the tile may still cast a shadow into it.
		if cmd.Transform == nil {
			if cmd.Box != nil {
				if !cmd.Bounds.Overlaps(region) && !inkBounds(cmd).Overlaps(region) {
					continue
				}
			} else if !cmd.Bounds.Inset(-reach(cmd)).Overlaps(region) {
				continue
			}
		}
		if cmd.Mask != nil || cmd.Cut != nil || cmd.Crop {
			continue // used when its group is finished
		}
		soft := p.soften(ctx, cmd.Group, factor)
		over := p.groups.enter(c, cmd.Group, origin, factor)
		if soft != nil && p.groups.open[len(p.groups.open)-1].under != over {
			continue // It is in the copy.
		}
		p.place(ctx, over, cmd, region, origin, factor)
	}
}

// place paints a command inside its clip.
func (p *Painter) place(ctx context.Context, target *Canvas, cmd *paint.Command, region image.Rectangle, origin image.Point, factor float64) {
	if cmd.Letters != nil {
		p.lettered(ctx, target, cmd, region, origin, factor)
		return
	}
	if cmd.Clip != nil {
		clip := cmd.Clip.Intersect(region)
		if clip.Empty() {
			return
		}
		pixels := image.Rectangle{Min: scaledPoint(clip.Min, factor), Max: scaledPoint(clip.Max, factor)}.Sub(origin)
		if !pixels.Overlaps(target.Image.Bounds()) {
			return
		}
		// Backdrop filters sample outside an ancestor clip. Only clip
		// the result, so pixels behind the edge can still contribute.
		if cmd.Backdrop != nil && cmd.Transform == nil && cmd.Rounds == nil {
			b := image.Rectangle{Min: scaledPoint(cmd.Bounds.Min, factor), Max: scaledPoint(cmd.Bounds.Max, factor)}.Sub(origin)
			target.backdrop(ctx, b, cmd.Backdrop, origin, factor, pixels)
			return
		}
		if !target.Image.Bounds().In(pixels) {
			target = &Canvas{Image: target.Image.SubImage(pixels).(*image.RGBA)}
		}
	}
	var parts []saved
	if cmd.Rounds != nil {
		parts = target.save(cmd, origin, factor)
	}
	if cmd.Transform != nil {
		p.transformed(ctx, target, cmd, region, origin, factor)
	} else {
		p.command(ctx, target, *cmd, region, origin, factor)
	}
	target.restore(parts, &p.masks.outer, origin, factor)
}

func (p *Painter) command(ctx context.Context, target *Canvas, cmd paint.Command, region image.Rectangle, origin image.Point, factor float64) {
	point := func(v image.Point) image.Point { return scaledPoint(v, factor) }
	dst := image.Rectangle{Min: point(cmd.Bounds.Min), Max: point(cmd.Bounds.Max)}.Sub(origin)
	rounded := func(area image.Rectangle) *image.Alpha {
		box := cmd.ImageClip.Bounds.Add(cmd.Bounds.Min)
		b := image.Rectangle{Min: point(box.Min), Max: point(box.Max)}.Sub(origin)
		var r corners
		for i, v := range cmd.ImageClip.Corners {
			r[i] = point(v)
		}
		return p.masks.outer.mask(r.fit(b), b, area)
	}
	if cmd.ImageClip != nil && (cmd.Pattern != nil || cmd.Gradient != nil || cmd.ImageSize != image.Point{}) {
		// A background is painted on its own, then through its round corners.
		area := dst.Intersect(target.Image.Bounds())
		if area.Empty() {
			return
		}
		layer := p.backgroundLayer.surface(area)
		mask := rounded(area)
		cmd.ImageClip = nil
		p.command(ctx, &Canvas{Image: layer}, cmd, region, origin, factor)
		draw.DrawMask(target.Image, area, layer, area.Min, mask, mask.Rect.Min, draw.Over)
		return
	}
	switch {
	case cmd.Backdrop != nil:
		target.backdrop(ctx, dst, cmd.Backdrop, origin, factor, dst)
	case cmd.Mask != nil:
		target.maskLayers(ctx, cmd, region, origin, factor, dst, &p.maskLayer, &p.nextMask)
	case cmd.Layers != nil:
		target.blendLayers(ctx, cmd, region, origin, factor, dst, p.list.ScrollTop, p.faces)
	case cmd.Scroller != nil:
		return
	case cmd.Pattern != nil:
		cmd.Image, _ = p.vectors.sample(cmd.Image, image.Rectangle{}, svg.Drawing{Dark: cmd.DarkImage, Pixels: point(cmd.ImageSize)})
		target.pattern(dst, cmd, point(cmd.Bounds.Min.Add(cmd.Pattern.Offset)).Sub(origin), point(cmd.ImageSize), point(cmd.Pattern.Gap))
	case cmd.Gradient != nil:
		target.gradient(dst, cmd.Gradient)
	case cmd.Box != nil:
		boxPainter{target, &p.masks}.paintBox(dst, cmd, factor)
	case cmd.Line != nil:
		target.gapped(dst, cmd.Line, cmd.Colour, factor)
	case cmd.Text != "":
		s := cmd.FontStyle()
		if s.Web != nil && s.Smoothing != "antialiased" {
			s.Ink = typography.Ink(cmd.Colour.R, cmd.Colour.G, cmd.Colour.B)
		}
		s.Size *= factor
		s.LetterSpacing *= factor
		s.WordSpacing *= factor
		dot := fixed.Point26_6{
			X: fixed.Int26_6(math.Round(float64(cmd.Dot.X) * factor)),
			Y: fixed.I(int(math.Round(float64(cmd.Dot.Y) * factor / 64))),
		}.Sub(fixed.P(origin.X, origin.Y))
		face := p.textFace(s)
		if cmd.Central && s.Web != nil && s.Web.Source != nil {
			dot.Y += typography.CentralOffset(s, face.Metrics())
		}
		d := font.Drawer{Dst: target.Image, Src: image.NewUniform(cmd.Colour), Face: face, Dot: dot}
		pens := d
		pens.Face = colouredFace{face, target.Image, cmd.Colour}
		for i := len(cmd.Shadows) - 1; i >= 0; i-- {
			target.textShadow(d, s, cmd.Shown(), cmd.RTL, dst, cmd.Shadows[i], factor)
		}
		typography.DrawString(&pens, s, cmd.Shown(), cmd.RTL)
	case cmd.Image != nil:
		if cmd.ImageSize != (image.Point{}) {
			if dst.Empty() {
				return
			}
			clip := Canvas{Image: target.Image.SubImage(dst).(*image.RGBA)}
			dst.Max = point(cmd.Bounds.Min.Add(cmd.ImageSize)).Sub(origin)
			img, _ := p.vectors.sample(cmd.Image, image.Rectangle{}, svg.Drawing{Dark: cmd.DarkImage, Pixels: dst.Size()})
			clip.drawImage(dst, img, img.Bounds(), nil, cmd.Pixelated)
		} else {
			var mask *image.Alpha
			if cmd.ImageClip != nil {
				area := dst.Intersect(target.Image.Bounds())
				if area.Empty() {
					return
				}
				mask = rounded(area)
			}
			img, source := p.vectors.sample(cmd.Image, cmd.ImageSource(), drawing(&cmd, dst.Size(), factor))
			target.drawImage(dst, img, source, mask, cmd.Pixelated)
		}
	default:
		target.Fill(dst, cmd.Colour)
	}
}
