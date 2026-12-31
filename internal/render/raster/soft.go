package raster

import (
	"context"
	"image"
	"slices"

	"github.com/elsebrowser/else/internal/lib/blur"
	"github.com/elsebrowser/else/internal/render/paint"
)

const (
	maxSoftSource = 16 << 20 // pixels of a group that are painted to blur it once
	maxSoftIdle   = 64       // lists that can go by without a use of it
)

// softCopy is what is left of a group after a wide blur. It is small enough
// to keep for the other tiles, and for later frames in which the group is the same.
type softCopy struct {
	commands []paint.Command
	inside   image.Rectangle
	sigma    float64
	factor   float64
	n        int // pixels of the page to each one of the copy
	small    *image.RGBA
	used     int // the painter's count of lists at the time
}

// softGroups finds the commands of each group that only has a blur, and
// nothing in it that depends on what is outside it.
func (g *groups) softGroups(list *paint.List) map[*paint.Group][]int {
	found := map[*paint.Group][]int{}
	for group := range g.inside {
		if f := group.Filters; len(f) == 1 && f[0].Colours == nil && f[0].Shadow == nil && !group.Through {
			found[group] = nil
		}
	}
	for i := 0; i < len(list.Commands) && len(found) > 0; i++ {
		cmd := &list.Commands[i]
		if cmd.Group == nil {
			continue
		}
		for outer := cmd.Group.Parent; outer != nil; outer = outer.Parent {
			delete(found, outer)
		}
		if members, ok := found[cmd.Group]; !ok || cmd.Mask != nil || cmd.Cut != nil || cmd.Crop {
			continue
		} else if cmd.Backdrop != nil || cmd.Layers != nil {
			delete(found, cmd.Group)
		} else {
			found[cmd.Group] = append(members, i)
		}
	}
	return found
}

// soften returns the blurred copy of a group, or nil if it has to be blurred for each tile.
func (p *Painter) soften(ctx context.Context, group *paint.Group, factor float64) *softCopy {
	if kept := p.groups.soft[group]; kept != nil && kept.factor == factor {
		return kept
	}
	members := p.softMembers[group]
	if len(members) == 0 {
		return nil
	}
	s := &softCopy{inside: p.groups.inside[group], sigma: group.Filters[0].Blur * factor, factor: factor}
	s.n = blur.CellSize(s.sigma)
	area := image.Rectangle{Min: scaledPoint(s.inside.Min, factor), Max: scaledPoint(s.inside.Max, factor)}
	if s.n == 1 || area.Empty() || !fitsPixels(area.Size(), maxSoftSource) {
		return nil
	}
	for _, i := range members {
		cmd := p.list.Commands[i]
		cmd.Group = nil // It may move or fade as a whole.
		s.commands = append(s.commands, cmd)
	}
	var c comparison
	at := slices.IndexFunc(p.soft, func(old *softCopy) bool {
		return old.inside == s.inside && old.sigma == s.sigma && old.factor == factor &&
			slices.EqualFunc(old.commands, s.commands, func(a, b paint.Command) bool { return c.equal(&a, &b) })
	})
	if at >= 0 {
		s = p.soft[at]
	} else {
		// Paint a band at a time, as the group can be larger than the tiles.
		s.small = image.NewRGBA(blur.Bounds(area, s.n))
		var band rgbaBuffer
		height := max(s.n, 256)
		for y := blur.Floor(area.Min.Y, height) * height; y < area.Max.Y; y += height {
			part := image.Rect(area.Min.X, y, area.Max.X, y+height).Intersect(area)
			over := &Canvas{band.surface(part)}
			for i := range s.commands {
				if ctx.Err() != nil {
					return nil
				}
				p.place(ctx, over, &s.commands[i], s.inside, image.Point{}, factor)
			}
			blur.Shrink(s.small, over.Image, s.n, image.Point{})
		}
		blur.RGBA(ctx, s.small, s.sigma/float64(s.n))
		if ctx.Err() != nil {
			return nil
		}
		p.soft = append(p.soft, s)
	}
	s.used = p.lists
	if p.groups.soft == nil {
		p.groups.soft = map[*paint.Group]*softCopy{}
	}
	p.groups.soft[group] = s
	return s
}
