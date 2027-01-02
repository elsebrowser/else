package box

import (
	"image"
	"math"
	"slices"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/affine"
	"github.com/elsebrowser/else/internal/render/paint"

	"golang.org/x/net/html"
)

// scene is a group of elements that share a space, so that the nearest is seen
// in front whatever their order. https://drafts.csswg.org/css-transforms-2/#3d-rendering-contexts
type scene struct{ parts []scenePart }

// scenePart is a run of what was painted, all in one plane.
type scenePart struct {
	plane    *styles.TransformSpace
	from, to sceneMark
}

// sceneMark is how much had been painted of each kind.
type sceneMark struct{ commands, hits, links, cursors int }

func (p *painter) mark() sceneMark {
	l := p.list
	return sceneMark{len(l.Commands), len(l.Hits), len(l.Links), len(l.Cursors)}
}

// element is the innermost box around another that is an element's.
func (b *Box) element() *Box {
	for b = b.Parent; b != nil && b.Node == nil; b = b.Parent {
	}
	return b
}

// childOf reports whether a box is that of a child of an element, or is an
// anonymous one around some.
func (b *Box) childOf(parent *Box, contents func(*html.Node) bool) bool {
	if b.Node == nil {
		return true
	}
	if b.element() != parent {
		return false
	}
	// A block in an inline is placed beside it, not in it.
	up := state.TreeParent(b.Node)
	for up != nil && up != parent.Node && contents(up) {
		up = state.TreeParent(up)
	}
	return up == nil || up == parent.Node
}

// enterPlane notes that a layer is painted from here on, until the function
// that it returns is called.
func (p *painter) enterPlane(l *layer) func() {
	var at spot
	switch {
	case l.grip != nil:
		at = l.grip.own
	case len(l.flow) > 0:
		at = l.flow[0].own
	}
	was, plane := p.scene, p.plane
	if l.front {
		p.scene, p.plane = nil, nil // painted in a list of its own
		return func() { p.scene, p.plane = was, plane }
	}
	if at.part == nil || at.part == was && at.plane == plane {
		return func() {}
	}
	p.trace = nil // The parts of a scene are put in another order.
	if at.part != was {
		start, outer := p.mark(), p.since
		p.scene, p.plane, p.since = at.part, at.plane, start
		return func() {
			p.leavePlane()
			p.arrange(p.scene, start, l)
			p.scene.parts = nil
			p.scene, p.plane, p.since = was, plane, outer
		}
	}
	p.leavePlane()
	p.plane = at.plane
	return func() {
		p.leavePlane()
		p.plane = plane
	}
}

func (p *painter) leavePlane() {
	if to := p.mark(); to != p.since {
		p.scene.parts = append(p.scene.parts, scenePart{p.plane, p.since, to})
		p.since = to
	}
}

// facet is a part of a scene as it is seen: how near each point of it is, which
// is a sum of shares of its place on the page, and the area that it covers.
type facet struct {
	index int
	depth [3]float64
	area  [][2]float64
	clip  [][2]float64 // the page around it, less what other planes cut off
	cut   bool
}

const (
	// closer is how much nearer one plane has to be to count as in front.
	closer = 0.02
	// mostFacets bounds the work of comparing each part with every other.
	mostFacets = 600
)

func (f *facet) at(p [2]float64) float64 { return f.depth[0]*p[0] + f.depth[1]*p[1] + f.depth[2] }

// against returns the least and the most that one facet is nearer than another
// at the corners of an area.
func (f *facet) against(g *facet, area [][2]float64) (low, high float64) {
	low, high = math.Inf(1), math.Inf(-1)
	for _, p := range area {
		d := f.at(p) - g.at(p)
		low, high = min(low, d), max(high, d)
	}
	return low, high
}

// split returns the parts of an area on either side of the line where one facet
// is as near as another: where it is nearer, then where it is not.
func (f *facet) split(g *facet, area [][2]float64) (near, far [][2]float64) {
	for i, p := range area {
		q := area[(i+1)%len(area)]
		a, b := f.at(p)-g.at(p), f.at(q)-g.at(q)
		if a >= 0 {
			near = append(near, p)
		}
		if a <= 0 {
			far = append(far, p)
		}
		if a > 0 && b < 0 || a < 0 && b > 0 {
			t := a / (a - b)
			on := [2]float64{p[0] + t*(q[0]-p[0]), p[1] + t*(q[1]-p[1])}
			near, far = append(near, on), append(far, on)
		}
	}
	return near, far
}

// facetOf measures a part of a scene, unless none of it can be seen.
func (p *painter) facetOf(index int, part scenePart) (facet, bool) {
	m := part.plane.Homography()
	back, ok := m.Inverse()
	if !ok {
		return facet{}, false
	}
	f := facet{index: index, depth: part.plane.Nearness(&back)}
	var points [][2]float64
	for i := part.from.commands; i < part.to.commands; i++ {
		cmd := &p.list.Commands[i]
		corners := affine.Corners(cmd.Bounds)
		if cmd.Transform != nil {
			from := cmd.Bounds.Min
			corners = measuredFrom(cmd.Transform.Polygon(measuredFrom(corners, from)), image.Point{}.Sub(from))
		}
		points = append(points, corners...)
	}
	for _, h := range p.list.Hits[part.from.hits:part.to.hits] {
		points = append(points, affine.Corners(h.Bounds)...)
	}
	f.area = hull(points)
	if len(f.area) < 3 {
		return f, false
	}
	f.clip = affine.Corners(affine.Around(f.area).Inset(-64))
	return f, true
}

// arrange puts what was painted of a scene in order, the furthest first.
func (p *painter) arrange(s *scene, start sceneMark, l *layer) {
	if len(s.parts) < 2 {
		return
	}
	var facets []facet
	for i, part := range s.parts {
		if f, ok := p.facetOf(i, part); ok {
			facets = append(facets, f)
		}
	}
	if len(facets) < 2 {
		return
	}
	order, ok := sorted(facets)
	if !ok {
		order = gathered(divided(facets))
	}
	if slices.IsSortedFunc(order, func(a, b facet) int { return a.index - b.index }) && !slices.ContainsFunc(order, func(f facet) bool { return f.cut }) {
		return
	}
	list := p.list
	commands, hits := slices.Clone(list.Commands[start.commands:]), slices.Clone(list.Hits[start.hits:])
	links, cursors := slices.Clone(list.Links[start.links:]), slices.Clone(list.Cursors[start.cursors:])
	list.Commands, list.Hits = list.Commands[:start.commands], list.Hits[:start.hits]
	list.Links, list.Cursors = list.Links[:start.links], list.Cursors[:start.cursors]
	outer := p.group(l.flow[0].f.Box.Node)
	seen := map[int]bool{}
	for _, f := range order {
		part := s.parts[f.index]
		again := seen[f.index]
		seen[f.index] = true
		groups := map[*paint.Group]*paint.Group{nil: nil, outer: outer}
		for _, cmd := range commands[part.from.commands-start.commands : part.to.commands-start.commands] {
			if again {
				cmd.Group = another(cmd.Group, groups)
			}
			if f.cut && cmd.Mask == nil && cmd.Cut == nil {
				cmd.Rounds = &paint.RoundClip{Lines: f.clip, Outer: cmd.Rounds}
			}
			list.Commands = append(list.Commands, cmd)
		}
		for _, h := range hits[part.from.hits-start.hits : part.to.hits-start.hits] {
			if f.cut {
				h.Cuts = append(slices.Clip(h.Cuts), &paint.Shape{Fill: true, Lines: [][][2]float64{measuredFrom(slices.Clone(f.clip), h.Bounds.Min)}})
			}
			list.Hits = append(list.Hits, h)
		}
		if !again {
			list.Links = append(list.Links, links[part.from.links-start.links:part.to.links-start.links]...)
			list.Cursors = append(list.Cursors, cursors[part.from.cursors-start.cursors:part.to.cursors-start.cursors]...)
		}
	}
}

// another copies a group, and those around it, for a second part of its picture.
func another(g *paint.Group, known map[*paint.Group]*paint.Group) *paint.Group {
	if to, ok := known[g]; ok {
		return to
	}
	to := *g
	to.Parent = another(g.Parent, known)
	known[g] = &to
	return &to
}

// sorted puts facets in order, if none go through each other or each cover part
// of the next in a circle.
func sorted(facets []facet) ([]facet, bool) {
	n := len(facets)
	if n > mostFacets {
		// Their middles are near enough to go by.
		middle := make(map[int]float64, n)
		for i := range facets {
			var c [2]float64
			for _, p := range facets[i].area {
				c[0] += p[0] / float64(len(facets[i].area))
				c[1] += p[1] / float64(len(facets[i].area))
			}
			middle[facets[i].index] = facets[i].at(c)
		}
		out := slices.Clone(facets)
		slices.SortStableFunc(out, func(a, b facet) int {
			switch d := middle[a.index] - middle[b.index]; {
			case d < -closer:
				return -1
			case d > closer:
				return 1
			}
			return 0
		})
		return out, true
	}
	under := make([][]int, n) // what comes after each one
	waits := make([]int, n)
	for i := range facets {
		for j := i + 1; j < n; j++ {
			common := overlap(facets[i].area, facets[j].area)
			if common == nil {
				continue
			}
			low, high := facets[j].against(&facets[i], common)
			switch {
			case low >= -closer:
				under[i] = append(under[i], j)
				waits[j]++
			case high <= closer:
				under[j] = append(under[j], i)
				waits[i]++
			default:
				return nil, false
			}
		}
	}
	out := make([]facet, 0, n)
	done := make([]bool, n)
	for len(out) < n {
		next := -1
		for i := range facets {
			if !done[i] && waits[i] == 0 {
				next = i
				break
			}
		}
		if next < 0 {
			return nil, false
		}
		done[next] = true
		out = append(out, facets[next])
		for _, j := range under[next] {
			waits[j]--
		}
	}
	return out, true
}

// divided cuts facets where they go through the planes of others, and returns
// the parts in order.
func divided(facets []facet) []facet {
	if len(facets) < 2 {
		return facets
	}
	first := facets[0]
	var far, near []facet
	same := []facet{first}
	for _, f := range facets[1:] {
		low, high := f.against(&first, f.area)
		switch {
		case low >= -closer && high <= closer:
			same = append(same, f)
		case low >= -closer:
			near = append(near, f)
		case high <= closer:
			far = append(far, f)
		default:
			a, b := f, f
			a.area, b.area = f.split(&first, f.area)
			a.clip, b.clip = f.split(&first, f.clip)
			a.cut, b.cut = true, true
			near, far = append(near, a), append(far, b)
		}
	}
	return slices.Concat(divided(far), same, divided(near))
}

// gathered joins the parts of a facet again when nothing goes between them, as
// their edges would show.
func gathered(parts []facet) []facet {
	for i := 0; i < len(parts); i++ {
		if !parts[i].cut {
			continue
		}
		var of []int
		for k := i; k < len(parts); k++ {
			if parts[k].index == parts[i].index {
				of = append(of, k)
			}
		}
		last := of[len(of)-1]
		apart := slices.ContainsFunc(parts[:i], func(f facet) bool { return f.index == parts[i].index })
		for _, k := range of[:len(of)-1] {
			for j := k + 1; j < last && !apart; j++ {
				apart = parts[j].index != parts[k].index && overlap(parts[k].area, parts[j].area) != nil
			}
		}
		if apart {
			continue
		}
		index := parts[i].index
		parts[last].cut = false
		for _, k := range of[:len(of)-1] {
			parts[last].area = hull(append(slices.Clone(parts[last].area), parts[k].area...))
		}
		at := 0
		parts = slices.DeleteFunc(parts, func(f facet) bool {
			at++
			return f.index == index && at-1 != last
		})
		i--
	}
	return parts
}

// hull returns the corners of the smallest area without dents around points.
func hull(points [][2]float64) [][2]float64 {
	points = slices.Clone(points)
	slices.SortFunc(points, func(a, b [2]float64) int {
		switch {
		case a[0] < b[0] || a[0] == b[0] && a[1] < b[1]:
			return -1
		case a == b:
			return 0
		}
		return 1
	})
	points = slices.Compact(points)
	if len(points) < 3 {
		return nil
	}
	var out [][2]float64
	half := func(all func(func(int, [2]float64) bool)) {
		from := len(out)
		for _, p := range all {
			for len(out) >= from+2 && bend(out[len(out)-2], out[len(out)-1], p) <= 0 {
				out = out[:len(out)-1]
			}
			out = append(out, p)
		}
		out = out[:len(out)-1]
	}
	half(slices.All(points))
	half(slices.Backward(points))
	return out
}

// bend is above zero if the way from a to b to c turns towards the y axis
// from the x axis.
func bend(a, b, c [2]float64) float64 {
	return (b[0]-a[0])*(c[1]-a[1]) - (b[1]-a[1])*(c[0]-a[0])
}

// overlap returns the area that two hulls share, unless they barely touch.
func overlap(a, b [][2]float64) [][2]float64 {
	for i, p := range b {
		q := b[(i+1)%len(b)]
		var kept [][2]float64
		for k, s := range a {
			e := a[(k+1)%len(a)]
			u, v := bend(p, q, s), bend(p, q, e)
			if u >= 0 {
				kept = append(kept, s)
			}
			if u > 0 && v < 0 || u < 0 && v > 0 {
				t := u / (u - v)
				kept = append(kept, [2]float64{s[0] + t*(e[0]-s[0]), s[1] + t*(e[1]-s[1])})
			}
		}
		if a = kept; len(a) < 3 {
			return nil
		}
	}
	size := 0.
	for i := 1; i+1 < len(a); i++ {
		size += bend(a[0], a[i], a[i+1])
	}
	if size < .5 {
		return nil
	}
	return a
}
