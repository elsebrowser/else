package raster

import (
	"image"
	"reflect"

	"github.com/elsebrowser/else/internal/render/paint"
)

// maxChanged limits the areas that Changed returns.
const maxChanged = 16

// Changed returns the areas that look different from one list to another of the
// same page. Only its commands are compared, not those of its layers.
func Changed(old, now *paint.List) []image.Rectangle {
	c := comparison{same: map[[2]*paint.Group]bool{}}
	if edits, ok := now.Edits(old); ok {
		for _, e := range edits {
			c.compare(old.Commands[e.From:e.To], now.Commands[e.Start:e.End], old.Bounds, now.Bounds)
		}
	} else {
		c.compare(old.Commands, now.Commands, old.Bounds, now.Bounds)
	}
	if len(c.areas) == 0 {
		return nil
	}
	// What is filtered through an element shows changes behind it further away.
	for i := range now.Commands {
		cmd := &now.Commands[i]
		if cmd.Backdrop == nil && (cmd.Group == nil || !cmd.Group.Through) {
			continue
		}
		area := reaches(cmd).Intersect(now.Bounds)
		for _, r := range c.areas {
			if r.Overlaps(area) {
				c.add(area)
				break
			}
		}
	}
	return c.areas
}

// reaches is the area of the page that a command may paint once the groups it
// is in have been filtered.
func reaches(cmd *paint.Command) image.Rectangle {
	b := pageBounds(cmd)
	if cmd.Mask != nil || cmd.Cut != nil || cmd.Crop {
		b = b.Union(cmd.Bounds)
	}
	for g := cmd.Group; g != nil && !b.Empty(); g = g.Parent {
		b = b.Inset(-paint.Reach(g.Filters))
	}
	return b
}

type comparison struct {
	same  map[[2]*paint.Group]bool
	areas []image.Rectangle
}

// compare adds the areas that differ between two runs of commands, from pages
// with the given bounds.
func (c *comparison) compare(a, b []paint.Command, was, now image.Rectangle) {
	for len(a) > 0 && len(b) > 0 && c.equal(&a[0], &b[0]) {
		a, b = a[1:], b[1:]
	}
	for len(a) > 0 && len(b) > 0 && c.equal(&a[len(a)-1], &b[len(b)-1]) {
		a, b = a[:len(a)-1], b[:len(b)-1]
	}
	// An underline can disappear from one link and appear on another.
	// Match up again after a single insertion or removal, so the commands
	// between those links do not dirty every tile in between.
	for len(a) > 0 && len(b) > 0 {
		switch {
		case c.equal(&a[0], &b[0]):
		case len(a) > 1 && c.equal(&a[1], &b[0]):
			c.add(reaches(&a[0]).Intersect(was))
			a = a[1:]
		case len(b) > 1 && c.equal(&a[0], &b[1]):
			c.add(reaches(&b[0]).Intersect(now))
			b = b[1:]
		default:
			c.add(reaches(&a[0]).Intersect(was))
			c.add(reaches(&b[0]).Intersect(now))
		}
		a, b = a[1:], b[1:]
	}
	for i := range a {
		c.add(reaches(&a[i]).Intersect(was))
	}
	for i := range b {
		c.add(reaches(&b[i]).Intersect(now))
	}
}

func (c *comparison) add(r image.Rectangle) {
	if r.Empty() {
		return
	}
	kept := c.areas[:0]
	for _, other := range c.areas {
		if r.In(other) {
			return
		}
		if other.Overlaps(r) {
			r = r.Union(other)
		} else {
			kept = append(kept, other)
		}
	}
	if c.areas = append(kept, r); len(c.areas) > maxChanged {
		last := len(c.areas) - 1
		c.areas[last-1] = c.areas[last-1].Union(c.areas[last])
		c.areas = c.areas[:last]
	}
}

func (c *comparison) group(a, b *paint.Group) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	key := [2]*paint.Group{a, b}
	same, ok := c.same[key]
	if !ok {
		same = c.group(a.Parent, b.Parent) && a.Alpha == b.Alpha && a.Blend == b.Blend && a.Through == b.Through && deep(a.Filters, b.Filters)
		c.same[key] = same
	}
	return same
}

// equal compares the simple fields first, as that is enough for most commands.
func (c *comparison) equal(a, b *paint.Command) bool {
	return a.Node == b.Node && a.Bounds == b.Bounds && a.Colour == b.Colour && a.Text == b.Text && a.Drawn == b.Drawn &&
		a.Dot == b.Dot && a.Crop == b.Crop && a.RTL == b.RTL && a.Central == b.Central && same(a.Source, b.Source) && a.DarkImage == b.DarkImage && a.Pixelated == b.Pixelated && a.ImageSize == b.ImageSize && same(a.Exact, b.Exact) && a.Joined == b.Joined &&
		c.group(a.Group, b.Group) && same(a.Style, b.Style) && same(a.Clip, b.Clip) && same(a.Transform, b.Transform) && deep(a.Backdrop, b.Backdrop) &&
		same(a.Scroller, b.Scroller) && same(a.Pattern, b.Pattern) && same(a.ImageClip, b.ImageClip) &&
		deep(a.Image, b.Image) && deep(a.Layers, b.Layers) && deep(a.Mask, b.Mask) && deep(a.Letters, b.Letters) && deep(a.Shadows, b.Shadows) &&
		deep(a.Cut, b.Cut) && deep(a.Gradient, b.Gradient) && deep(a.Rounds, b.Rounds) && deep(a.Box, b.Box) && deep(a.Line, b.Line)
}

func same[T comparable](a, b *T) bool { return a == b || a != nil && b != nil && *a == *b }

func deep[T any](a, b T) bool { return reflect.DeepEqual(a, b) }
