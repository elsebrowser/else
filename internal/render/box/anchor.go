package box

import (
	"slices"
	"strings"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/affine"
	"github.com/elsebrowser/else/internal/render/paint"

	"golang.org/x/net/html"
)

type anchorBox struct {
	box           *Box
	bounds        rect
	hidden        bool
	external      func(*html.Node)
	viewportShift point
	scrollShift   point
}
type anchors map[string][]anchorBox

// A target inside an outer column resolves anchors in the continuous
// strip. Nested multicolumn boxes, however, restart their columns after
// each outer break. Measure those pieces at the available height before
// taking the union, without moving the original layout fragments.
func (e *engine) anchorStrip(f *Fragment, top unit) *Fragment {
	if f.Box.columned() {
		return f
	}
	for parent := f.Box.Parent; parent != nil; parent = parent.Parent {
		if parent.columned() {
			if h := e.given(parent); h > 0 && parent.Style.FillAuto && !parent.Style.Sideways {
				return f.anchorColumns(top, h)
			}
			break
		}
		if independent(parent) {
			break
		}
	}
	return f
}

func (f *Fragment) anchorColumns(top, height unit) *Fragment {
	var result *Fragment
	split := func(i int) {
		if result == nil {
			c := *f
			c.Children = slices.Clone(f.Children[:i])
			result = &c
		}
	}
	for i, k := range f.Children {
		y := top + k.Pos.Y
		room := height - max(0, y)%height
		if k.cols != nil && k.Size.Y > room {
			split(i)
			at := k.Pos
			for piece, j := k, 0; piece != nil && j < mostColumns; j++ {
				head, tail := piece.recolumn(room, true)
				if head == nil {
					break
				}
				part := *head
				part.Pos = at
				result.Children = append(result.Children, &part)
				at.Y += room
				room = height
				piece = tail
			}
			continue
		}
		child := k
		if k.cols == nil && !k.Box.Out && k.Box.Format == Flow && !k.Box.columned() {
			child = k.anchorColumns(y, height)
		}
		if child != k {
			split(i)
		}
		if result != nil {
			result.Children = append(result.Children, child)
		}
	}
	if result != nil {
		return result
	}
	return f
}

// Collect the in-flow descendants and the positioned boxes already laid out
// in this containing block. Later positioned siblings cannot be anchors.
func (a anchors) collect(f *Fragment, at point, page *Page, root bool) {
	a.collectIn(f, at, box(-endless, -endless, endless, endless), false, page, root, nil, nil, nil, point{}, rect{})
}

func (a anchors) collectIn(f *Fragment, at point, clip rect, hidden bool, page *Page, root bool, port *rect, m *affine.Matrix, depth *styles.TransformSpace, scrollShift point, parentHold rect) {
	// Use the same transform origins and translations as painting. The
	// containing block's own transform also applies to the target.
	if !root && (f.Box.Style.Transform != nil || f.Box.Style.Deep() || depth != nil) {
		p := (spot{at: at, m: m, depth: depth}).turn(f).view(f)
		at, m, depth = p.at, p.m, p.depth
	}
	hidden = hidden || f.anchorHidden
	add := func(b *Box, r rect) {
		item := anchorBox{b, r, hidden || b.Style.Invisible || r.Max.X <= clip.Min.X || r.Min.X >= clip.Max.X || r.Max.Y <= clip.Min.Y || r.Min.Y >= clip.Max.Y, page.ExternalAnchor, point{}, scrollShift}
		// Keep the originating box available to its generated children
		// even if it has no declared anchor name.
		if b.Style.Before != nil || b.Style.After != nil {
			a[""] = append(a[""], item)
		}
		if b.Node != nil {
			if id, ok := state.Attr(b.Node, state.InvokerMark); ok {
				a[id] = append(a[id], item)
			}
		}
		if spec := b.Style.Anchor; spec != nil && b.Text == "" {
			for _, name := range spec.Names {
				a[name] = append(a[name], item)
			}
		}
	}
	r := anchorBounds(f.bounds(at), m)
	add(f.Box, r)
	if x, y := f.Box.Style.Clips(); !root && (x || y) {
		if x {
			clip.Min.X = max(clip.Min.X, r.Min.X+f.Border[3])
			clip.Max.X = min(clip.Max.X, r.Max.X-f.Border[1])
		}
		if y {
			clip.Min.Y = max(clip.Min.Y, r.Min.Y+f.Border[0])
			clip.Max.Y = min(clip.Max.Y, r.Max.Y-f.Border[2])
		}
	}
	// Use the same scrollport and sticky constraints as painting.
	// The containing scroller moves the target too, so keep its
	// coordinates in content space and move only the port there.
	inside := box(f.Border[3]+f.Pad[3], f.Border[0]+f.Pad[0], f.Size.X-f.Border[1]-f.Pad[1], f.Size.Y-f.Border[2]-f.Pad[2])
	hold := inside
	if documentElement(f.Box.Node) {
		view := box(0, 0, px(page.Width), px(page.Height)).Add(whole(page.Scroll[f.Box.Node].Offset))
		port = &view
	} else if x, y := f.Box.Style.Moves(); x || y {
		view := inside.Add(at)
		if scroll, ok := page.Scroll[f.Box.Node]; ok && scroll.Placed {
			low, high := f.scrolls()
			delta := pt(px(max(low.X, min(scroll.Offset.X, high.X))), px(max(low.Y, min(scroll.Offset.Y, high.Y))))
			hold.Min = hold.Min.Add(whole(low))
			hold.Max = hold.Max.Add(whole(high))
			if root {
				view = view.Add(delta)
			} else {
				at = at.Sub(delta)
				if m != nil {
					dx, dy := pixels(delta.X), pixels(delta.Y)
					delta = pt(units(m[0]*dx+m[1]*dy), units(m[3]*dx+m[4]*dy))
				}
				scrollShift = scrollShift.Add(delta)
			}
		}
		port = &view
	}
	hold = hold.Add(at)
	if !root && !f.holds() {
		hold = parentHold
	}
	for _, in := range f.Inlines {
		add(in.Box, anchorBounds(in.Rect.Add(at), m))
	}
	f.each(func(k *Fragment, pos point) {
		// A spanner belongs directly to the multicolumn container.
		// Wait for column layout to move it there.
		if !f.Box.columned() && k.Box.spans() {
			return
		}
		// A block inside a split inline contributes the anonymous
		// block fragment spanning the line's available width.
		for _, inline := range k.Box.splitAnchors {
			piece := k.bounds(at.Add(pos))
			if f.Box.Style.Sideways {
				piece.Min.Y, piece.Max.Y = hold.Min.Y, hold.Max.Y
			} else {
				piece.Min.X, piece.Max.X = hold.Min.X, hold.Max.X
			}
			add(inline, anchorBounds(piece, m))
		}
		origin := at.Add(pos)
		if k.Box.Style.Position == "sticky" && port != nil {
			p := spot{at: origin, port: port, hold: hold}
			origin = origin.Add(p.stick(k))
		}
		a.collectIn(k, origin, clip, hidden, page, false, port, m, depth, scrollShift, hold)
	})
}

// Project each corner before taking the bounding rectangle so nested
// rotations can cancel and fractional anchor edges survive layout.
func anchorBounds(r rect, m *affine.Matrix) rect {
	if m == nil {
		return r
	}
	out := rect{Min: pt(endless, endless), Max: pt(-endless, -endless)}
	for _, q := range [...]point{r.Min, r.Max, pt(r.Min.X, r.Max.Y), pt(r.Max.X, r.Min.Y)} {
		x, y := move(*m, [2]float64{pixels(q.X), pixels(q.Y)})
		out.Min.X = min(out.Min.X, units(x))
		out.Min.Y = min(out.Min.Y, units(y))
		out.Max.X = max(out.Max.X, units(x))
		out.Max.Y = max(out.Max.Y, units(y))
	}
	return out
}

// The scrollable containing block includes the in-flow layout
// extent with padding, before relative offsets and transforms.
func (f *Fragment) anchorPaddingBox(area rect) rect {
	for _, k := range f.Children {
		if k.Box.Out {
			continue
		}
		area.Min.X = min(area.Min.X, k.Pos.X-max(0, k.Margin[3])-f.Pad[3])
		area.Min.Y = min(area.Min.Y, k.Pos.Y-max(0, k.Margin[0])-f.Pad[0])
		area.Max.X = max(area.Max.X, k.Pos.X+k.Size.X+max(0, k.Margin[1])+f.Pad[1])
		area.Max.Y = max(area.Max.Y, k.Pos.Y+k.Size.Y+max(0, k.Margin[2])+f.Pad[2])
	}
	return area
}

func documentElement(n *html.Node) bool {
	return n != nil && n.Parent != nil && n.Parent.Type == html.DocumentNode
}

// Translate between document and viewport coordinates only when the
// anchor and its target are on opposite sides of the root scroller.
func (e *engine) viewportAnchors(names anchors, targetFixed bool) anchors {
	for node, scroll := range e.page.Scroll {
		if !documentElement(node) {
			continue
		}
		delta := whole(scroll.Offset)
		if delta == (point{}) {
			break
		}
		moved := make(anchors, len(names))
		for name, list := range names {
			for _, item := range list {
				fixed := false
				for b := item.box; b != nil; b = b.Parent {
					if b.Style.Position == "fixed" {
						fixed = true
						break
					}
				}
				if fixed && !targetFixed {
					item.bounds = item.bounds.Add(delta)
					item.viewportShift = delta
				} else if !fixed && targetFixed {
					item.bounds = item.bounds.Sub(delta)
				}
				moved[name] = append(moved[name], item)
			}
		}
		return moved
	}
	return names
}

func anchorScope(b *Box, name string, tree *html.Node) *Box {
	for ; b != nil; b = b.scopeParent {
		if spec := b.Style.Anchor; spec != nil && spec.ScopeTree == tree && (slices.Contains(spec.Scope, "all") || slices.Contains(spec.Scope, name)) {
			return b
		}
	}
	return nil
}

func (a anchors) find(target *Box, name string, tree *html.Node) (anchorBox, bool) {
	// Resolve the parent’s target in the child’s containing block.
	// The parent’s anchor may be outside the child’s scope.
	for name == "match-parent" {
		target = target.Parent
		for target != nil && target.Node == nil {
			target = target.Parent
		}
		if target == nil || !target.Style.Detached() {
			return anchorBox{}, false
		}
		name, tree = "", nil
		if parent := target.Style.Anchor; parent != nil {
			name, tree = parent.Target, parent.TargetTree
		}
	}
	if name == "none" {
		return anchorBox{}, false
	}
	// Normal only selects the originating element with a position area.
	if name == "" && target.Node != nil && strings.HasPrefix(target.Node.Data, "::") && (target.Style.Anchor == nil || target.Style.Anchor.Area[0] == "") {
		return anchorBox{}, false
	}
	if name == "auto" {
		name = ""
	}
	if name == "" && target.Node != nil && state.Flagged(target.Node, "popover-open") {
		name, _ = state.Attr(target.Node, state.PopoverSourceMark)
	}
	if name == "" && (target.Node == nil || !strings.HasPrefix(target.Node.Data, "::")) {
		return anchorBox{}, false
	}
	// Start in the referencing rule's tree. A name in an enclosing
	// tree is visible only if no suitable anchor exists in this tree.
	for {
		if item, ok := a.findInTree(target, name, tree); ok || tree == nil || tree.Parent == nil || !strings.HasPrefix(name, "--") {
			return item, ok
		}
		tree = state.TreeRoot(tree.Parent)
	}
}

func (a anchors) findInTree(target *Box, name string, tree *html.Node) (anchorBox, bool) {
	scope := anchorScope(target, name, tree)
	inline := pending{box: target}.inlineBlock()
	var best anchorBox
	for _, candidate := range a[name] {
		if name == "" && candidate.box.Style.Before != target.Node && candidate.box.Style.After != target.Node {
			continue
		}
		if strings.HasPrefix(name, "--") && candidate.box.Style.Anchor.NamesTree != tree {
			continue
		}
		if inline != nil {
			// Inline containing blocks share a line fragment with their
			// siblings, whose anchors are outside the target's scope.
			if !insideInlineAnchor(candidate.box, inline) {
				continue
			}
		}
		same := best.box != nil && (candidate.box == best.box || candidate.box.Node != nil && candidate.box.Node == best.box.Node)
		if candidate.box == target || !same && best.box != nil && candidate.box.seq < best.box.seq || anchorScope(candidate.box, name, tree) != scope {
			continue
		}
		if crossesSkipped(candidate.box, target) {
			continue
		}
		if same {
			// Keep empty fragments too. A line break can have zero width.
			best.hidden = best.hidden && candidate.hidden
			r := candidate.bounds
			best.bounds.Min.X = min(best.bounds.Min.X, r.Min.X)
			best.bounds.Min.Y = min(best.bounds.Min.Y, r.Min.Y)
			best.bounds.Max.X = max(best.bounds.Max.X, r.Max.X)
			best.bounds.Max.Y = max(best.bounds.Max.Y, r.Max.Y)
		} else {
			best = candidate
		}
	}
	if best.box != nil && best.external != nil {
		for a := best.box.Parent; a != nil; a = a.Parent {
			if insideAnchorTree(target, a) {
				break
			}
			if a.Node != nil {
				best.external(a.Node)
			}
		}
	}
	return best, best.box != nil
}

// An anchor inside skipped content can only serve a target in the same subtree.
func crossesSkipped(anchor, target *Box) bool {
	for a := anchor.Parent; a != nil; a = a.Parent {
		if a.Style.Skipped && !insideAnchorTree(target, a) {
			return true
		}
	}
	return false
}

// A block splits an inline into separate boxes for the same element.
// The intervening block carries its original inline containing block.
func insideInlineAnchor(b, inline *Box) bool {
	for ; b != nil; b = b.Parent {
		if b == inline || inline.Node != nil && b.Node == inline.Node {
			return true
		}
		for _, carried := range b.carried {
			if carried == inline || inline.Node != nil && carried.Node == inline.Node {
				return true
			}
		}
	}
	return false
}

func insideAnchorTree(target, ancestor *Box) bool {
	for t := target; t != nil; t = t.Parent {
		if t == ancestor {
			return true
		}
	}
	return false
}

func nearestAnchorScroller(b *Box, x bool) *Box {
	for p := b.Parent; p != nil; p = p.Parent {
		if x && p.Style.ScrollsX() || !x && p.Style.ScrollsY() {
			return p
		}
	}
	return nil
}

func (a anchors) resolve(target *Box, block rect, axes *styles.Computed) bool {
	c := target.Style
	return c.ResolveAnchors(func(property, name, side string, size bool, tree *html.Node) (float64, bool) {
		anchor, ok := a.find(target, name, tree)
		bounds := anchor.bounds
		if !ok {
			return 0, false
		}
		x := strings.HasSuffix(property, "width") || strings.HasSuffix(property, "left") || strings.HasSuffix(property, "right")
		if size {
			switch side {
			case "width":
				x = true
			case "height":
				x = false
			case "inline", "block":
				x = (side == "inline") != axes.Sideways
			case "self-inline", "self-block":
				x = (side == "self-inline") != c.Sideways
			case "":
			default:
				return 0, false
			}
			if x {
				return pixels(bounds.Max.X - bounds.Min.X), true
			}
			return pixels(bounds.Max.Y - bounds.Min.Y), true
		}
		switch property {
		case "left", "right", "top", "bottom":
		default:
			return 0, false
		}
		// An explicit anchor only follows scrolling on axes where it
		// shares the default anchor's nearest scroll container.
		if anchor.scrollShift != (point{}) && name != c.Anchor.Target {
			def, ok := a.find(target, c.Anchor.Target, c.Anchor.TargetTree)
			if !ok || nearestAnchorScroller(def.box, x) != nearestAnchorScroller(anchor.box, x) {
				bounds = bounds.Add(anchor.scrollShift)
			}
		}
		end := property == "right" || property == "bottom"
		low, high, from, to := bounds.Min.Y, bounds.Max.Y, block.Min.Y, block.Max.Y
		if x {
			low, high, from, to = bounds.Min.X, bounds.Max.X, block.Min.X, block.Max.X
		}
		reverse := func(flow *styles.Computed) bool {
			if x {
				return startsRight(flow)
			}
			return startsBottom(flow)
		}
		var fraction float64
		switch side {
		case "left", "right", "top", "bottom":
			if x != (side == "left" || side == "right") {
				return 0, false
			}
			if side == "right" || side == "bottom" {
				fraction = 1
			}
		case "center":
			fraction = .5
		case "inside", "outside":
			if end == (side == "inside") {
				fraction = 1
			}
		case "start", "end", "self-start", "self-end":
			flow := axes
			if strings.HasPrefix(side, "self-") {
				flow = c
			}
			if strings.HasSuffix(side, "end") != reverse(flow) {
				fraction = 1
			}
		default:
			v, u, ok := value.Dimension(side)
			if !ok || u != "%" {
				return 0, false
			}
			fraction = v / 100
			if reverse(axes) {
				fraction = 1 - fraction
			}
		}
		at := pixels(low) + fraction*pixels(high-low)
		if end {
			return pixels(to) - at, true
		}
		return at - pixels(from), true
	})
}

func (e *engine) positioned(p pending, area rect, container *Box, names anchors) *Fragment {
	old := p.box.Style
	if !old.Anchor.Queries() {
		return e.absolute(p, area, container)
	}
	defer func() { p.box.Style = old }()
	if container == e.view {
		names = e.viewportAnchors(names, old.Position == "fixed")
	}
	k, choice := e.choosePosition(p, area, container, names)
	if v := k.anchorValues; v != nil && e.page.AnchorMotion != nil {
		after := *old
		if choice > 0 {
			after.ApplyPositionTry(old.Anchor.Tries[choice-1], e.positionAxes(container))
		}
		if e.page.AnchorMotion.AnchorTransition(p.box.Node, &after, v.Computed) {
			k, _, _ = e.tryPosition(p, area, container, names, after)
		}
	}
	if v := k.anchorValues; v != nil && old.AnchorContainer {
		axes := e.positionAxes(container)
		v.Fallback = max(0, choice)
		v.AnchorAxes = axes.AnchorAxes()
	}
	return k
}

func (e *engine) choosePosition(p pending, area rect, container *Box, names anchors) (*Fragment, int) {
	old := p.box.Style
	a := old.Anchor
	preferred := 0
	if e.page.PreferredPosition != nil && len(a.Tries) > 0 {
		preferred = e.page.PreferredPosition(p.box.Node, a)
		if preferred > 0 && preferred <= len(a.Tries) && e.positionTrials < 4096 {
			e.positionTrials++
			alt := *old
			alt.ApplyPositionTry(a.Tries[preferred-1], e.positionAxes(container))
			if k, _, fit := e.tryPosition(p, area, container, names, alt); fit {
				// The original anchor still influences the choice of fallback
				// even when a scroll reuses the last fitting position.
				if e.page.ExternalAnchor != nil {
					base := *old
					p.box.Style = &base
					names.resolve(p.box, area, e.positionAxes(container))
				}
				if e.page.PositionChoice != nil {
					e.page.PositionChoice(p.box.Node, a, preferred)
				}
				return k, preferred
			}
		}
	}
	best, space, fits := e.tryPosition(p, area, container, names, *old)
	if len(a.Tries) == 0 {
		return best, 0
	}
	choice := 0
	if fits && a.Order == "" {
		if e.page.PositionChoice != nil {
			e.page.PositionChoice(p.box.Node, a, 0)
		}
		return best, 0
	}
	// Bound repeated subtree layout across nested fallback lists.
	for i, option := range a.Tries {
		if i+1 == preferred {
			continue
		}
		if e.positionTrials >= 4096 {
			break
		}
		e.positionTrials++
		alternative := *old
		alternative.ApplyPositionTry(option, e.positionAxes(container))
		k, room, ok := e.tryPosition(p, area, container, names, alternative)
		if ok && (!fits || room > space) {
			choice = i + 1
			best, space, fits = k, room, true
			if a.Order == "" {
				break
			}
		}
	}
	if remember := e.page.PositionChoice; remember != nil {
		if !fits {
			choice = -1
		}
		if last := remember(p.box.Node, a, choice); !fits && last > 0 && last <= len(a.Tries) {
			// Use the remembered rule with today's anchor geometry.
			choice = last
			previous := *old
			previous.ApplyPositionTry(a.Tries[last-1], e.positionAxes(container))
			best, _, _ = e.tryPosition(p, area, container, names, previous)
		}
	}
	return best, choice
}

// Each position try may give the parent different computed lengths.
func inheritAnchors(parent *Box, restore map[*Box]*styles.Computed) map[*Box]*styles.Computed {
	for _, child := range parent.Children {
		if child.Node == nil || child.Style == nil || child.Text != "" {
			continue
		}
		if next := child.Style.WithInheritedAnchors(parent.Style); next != child.Style {
			if restore == nil {
				restore = make(map[*Box]*styles.Computed)
			}
			restore[child] = child.Style
			child.Style = next
			restore = inheritAnchors(child, restore)
		}
	}
	return restore
}

func (e *engine) tryPosition(p pending, area rect, container *Box, names anchors, resolved styles.Computed) (*Fragment, unit, bool) {
	p.box.Style = &resolved
	axes := e.positionAxes(container)
	rtl, up := startsRight(axes), startsBottom(axes)
	horizontal, vertical := &resolved.JustifySelf, &resolved.AlignSelf
	if axes.Sideways {
		horizontal, vertical = vertical, horizontal
	}
	a := resolved.Anchor
	anchor, found := names.find(p.box, a.Target, a.TargetTree)
	bounds := anchor.bounds
	// Resolve the area and its overflow limits in the same scrolled
	// coordinate system as the fixed anchor.
	if found && a.Area[0] != "" {
		area = area.Add(anchor.viewportShift)
	}
	original := area
	block := area
	if found && a.Area[0] != "" {
		block.Min.X = min(block.Min.X, bounds.Min.X)
		block.Min.Y = min(block.Min.Y, bounds.Min.Y)
		block.Max.X = max(block.Max.X, bounds.Max.X)
		block.Max.Y = max(block.Max.Y, bounds.Max.Y)
	}
	justify, align := *horizontal, *vertical
	regions := a.Area
	if found && a.Area[0] != "" {
		regions = axes.AnchorAxes().Layout(regions, resolved.AnchorAxes())
		area.Min.X, area.Max.X, *horizontal = anchorRegion(regions[0], area.Min.X, area.Max.X, bounds.Min.X, bounds.Max.X, rtl, *horizontal)
		area.Min.Y, area.Max.Y, *vertical = anchorRegion(regions[1], area.Min.Y, area.Max.Y, bounds.Min.Y, bounds.Max.Y, up, *vertical)
	}
	usesDefault := names.resolve(p.box, area, axes) || a.Area[0] != "" || a.Center[0] || a.Center[1]
	if found && a.Area[0] != "" {
		*horizontal = areaAlignment(justify, *horizontal, resolved.Left, resolved.Right, rtl)
		*vertical = areaAlignment(align, *vertical, resolved.Top, resolved.Bottom, up)
	}
	// Percentage padding and margins use the area inline size, even
	// for an orthogonal child. Freeze that base before subtracting insets.
	if found && a.Area[0] != "" {
		base := area.Max.X - area.Min.X
		if axes.Sideways {
			base = area.Max.Y - area.Min.Y
		}
		for i := range resolved.Padding {
			for _, l := range []*styles.Length{&resolved.Padding[i], &resolved.Margin[i]} {
				if l.DependsOnBase() {
					*l = styles.Length{Set: true, Value: pixels(resolve(*l, base))}
				}
			}
		}
	}
	if restore := inheritAnchors(p.box, nil); restore != nil {
		defer func() {
			for child, old := range restore {
				child.Style = old
			}
		}()
	}
	cx, cy := a.Center[0], a.Center[1]
	if axes.Sideways {
		cx, cy = cy, cx
	}
	centerX := found && (cx || *horizontal == "anchor-center")
	centerY := found && (cy || *vertical == "anchor-center")

	insets := [2]bool{found && a.Area[0] != "" || centerX, found && a.Area[1] != "" || centerY}
	var values *paint.AnchorValues
	if a.HasQueries() || len(a.Tries) > 0 || found && a.Area[0] != "" {
		values = &paint.AnchorValues{Computed: [6]string{resolved.Top.CSS(), resolved.Right.CSS(), resolved.Bottom.CSS(), resolved.Left.CSS(), resolved.Width.CSS(), resolved.Height.CSS()}}
	}
	if insets[0] {
		resolved.Margin[1].Auto, resolved.Margin[3].Auto = false, false
		fillInsets(&resolved.Left, &resolved.Right)
	}
	if insets[1] {
		resolved.Margin[0].Auto, resolved.Margin[2].Auto = false, false
		fillInsets(&resolved.Top, &resolved.Bottom)
	}
	k := e.absolute(p, area, container)
	k.anchorInsets = insets
	if v := values; v != nil {
		w, h := pixels(area.Max.X-area.Min.X), pixels(area.Max.Y-area.Min.Y)
		for i, inset := range [...]styles.Offset{resolved.Top, resolved.Right, resolved.Bottom, resolved.Left} {
			base := h
			if i%2 == 1 {
				base = w
			}
			v.Insets[i], v.Definite[i] = inset.Used(base)
		}
		if a.QueriesProperty("min-width") {
			v.MinWidth = resolved.MinWidth.CSS()
		}
		if a.QueriesProperty("min-height") {
			v.MinHeight = resolved.MinHeight.CSS()
		}
		if a.QueriesProperty("max-width") {
			v.MaxWidth = resolved.MaxWidth.CSS()
		}
		if a.QueriesProperty("max-height") {
			v.MaxHeight = resolved.MaxHeight.CSS()
		}
		if found && resolved.Position == "fixed" && anchor.box.Style.Position != "fixed" {
			if centerX || regions[0] != "" && regions[0] != "span-all" || a.QueriesProperty("left") || a.QueriesProperty("right") {
				v.ScrollAxes |= 1
			}
			if centerY || regions[1] != "" && regions[1] != "span-all" || a.QueriesProperty("top") || a.QueriesProperty("bottom") {
				v.ScrollAxes |= 2
			}
		}
		k.anchorValues = v
	}
	if centerX && k.Size.X+k.Margin[3]+k.Margin[1] <= area.Max.X-area.Min.X {
		k.Pos.X = anchorCenter(area.Min.X, area.Max.X, bounds.Min.X, bounds.Max.X, resolved.Left, resolved.Right, k.Margin[3], k.Margin[1], k.Size.X)
	}
	if centerY && k.Size.Y+k.Margin[0]+k.Margin[2] <= area.Max.Y-area.Min.Y {
		k.Pos.Y = anchorCenter(area.Min.Y, area.Max.Y, bounds.Min.Y, bounds.Max.Y, resolved.Top, resolved.Bottom, k.Margin[0], k.Margin[2], k.Size.Y)
	}
	k.anchorHidden = usesDefault && (a.AnchorValid && !found || !a.IgnoreAnchorVisibility && anchor.hidden)
	w, h := area.Max.X-area.Min.X, area.Max.Y-area.Min.Y
	left, _ := offset(resolved.Left, w)
	right, _ := offset(resolved.Right, w)
	top, _ := offset(resolved.Top, h)
	bottom, _ := offset(resolved.Bottom, h)
	room := w - left - right
	verticalOrder := axes.Sideways
	if a.Order == "most-height" || a.Order == "most-block-size" && !verticalOrder || a.Order == "most-inline-size" && verticalOrder {
		room = h - top - bottom
	}
	// In a shared scroller, both boxes use content coordinates. The
	// scrollport still moves relative to them when testing fallback fit.
	limit := area
	if found && container != e.view && len(a.Tries) > 0 {
		if scroll, ok := e.page.Scroll[container.Node]; ok && scroll.Placed {
			limit = limit.Add(whole(scroll.Offset))
			if resolved.Left.Set && !resolved.Left.Auto {
				limit.Min.X = area.Min.X
			}
			if resolved.Right.Set && !resolved.Right.Auto {
				limit.Max.X = area.Max.X
			}
			if resolved.Top.Set && !resolved.Top.Auto {
				limit.Min.Y = area.Min.Y
			}
			if resolved.Bottom.Set && !resolved.Bottom.Auto {
				limit.Max.Y = area.Max.Y
			}
		}
	}
	fits := k.Pos.X-k.Margin[3] >= limit.Min.X+left && k.Pos.X+k.Size.X+k.Margin[1] <= limit.Max.X-right &&
		k.Pos.Y-k.Margin[0] >= limit.Min.Y+top && k.Pos.Y+k.Size.Y+k.Margin[2] <= limit.Max.Y-bottom
	if a.NoOverflow && !fits {
		k.anchorHidden = true
	}
	// When the chosen region is too small, default safe alignment can
	// still use the original containing block. Test fit before this shift.
	if found && a.Area[0] != "" && !fits {
		// At the viewport, overflow on the scrollable end side remains reachable.
		if container == e.view {
			if rtl {
				block.Min.X = -endless
			} else {
				block.Max.X = endless
			}
			if up {
				block.Min.Y = -endless
			} else {
				block.Max.Y = endless
			}
		}
		if !container.Style.ClipX && k.Size.X > w && !strings.HasPrefix(justify, "unsafe ") && (w > 0 || bounds.Min.X < original.Max.X && bounds.Max.X > original.Min.X) {
			k.Pos.X = max(block.Min.X, min(k.Pos.X, block.Max.X-k.Size.X))
		}
		if !container.Style.ClipY && k.Size.Y > h && !strings.HasPrefix(align, "unsafe ") && (h > 0 || bounds.Min.Y < original.Max.Y && bounds.Max.Y > original.Min.Y) {
			k.Pos.Y = max(block.Min.Y, min(k.Pos.Y, block.Max.Y-k.Size.Y))
		}
	}
	return k, room, fits
}

// A single non-auto inset takes precedence over the area's default
// alignment and pins the box to that edge, even when it overflows.
func areaAlignment(specified, fallback string, before, after styles.Offset, reverse bool) string {
	if specified != "" && specified != "normal" && specified != "auto" {
		return fallback
	}
	first, last := before.Set && !before.Auto, after.Set && !after.Auto
	if first == last {
		// Align in the chosen region first. Overflow safety is applied
		// afterwards against the original containing block.
		if fallback == "center" || fallback == "start" || fallback == "end" {
			return "unsafe " + fallback
		}
		return fallback
	}
	if first != reverse {
		return "unsafe start"
	}
	return "unsafe end"
}

func fillInsets(before, after *styles.Offset) {
	for _, d := range []*styles.Offset{before, after} {
		if !d.Set || d.Auto {
			*d = styles.Offset{Length: styles.Length{Set: true}}
		}
	}
}

func anchorCenter(lo, hi, start, end unit, before, after styles.Offset, m1, m2, size unit) unit {
	low, _ := offset(before, hi-lo)
	high, _ := offset(after, hi-lo)
	// If the margin box fits only by overflowing the insets, use the
	// containing block as the alignment boundary.
	if size+m1+m2 > hi-lo-low-high {
		low, high = min(low, 0), min(high, 0)
	}
	return max(lo+low+m1, min((start+end-size)/2, hi-high-m2-size))
}

// Extend the grid to include anchors outside the containing block.
func anchorRegion(region string, lo, hi, start, end unit, rtl bool, align string) (unit, unit, string) {
	lo, hi = min(lo, start), max(hi, end)
	mode := "center"
	switch region {
	case "center":
		lo, hi = start, end
	case "span-all":
		mode = "anchor-center"
	default:
		side, span := strings.CutPrefix(region, "span-")
		high := side == "right" || side == "bottom"
		if high {
			lo = end
			if span {
				lo = start
			}
		} else {
			hi = start
			if span {
				hi = end
			}
		}
		mode = "start"
		if high == rtl {
			mode = "end"
		}
	}
	if align == "unsafe normal" {
		align = "unsafe " + mode
	}
	if align == "safe normal" {
		align = "safe " + mode
	}
	if align == "" || align == "normal" || align == "auto" {
		align = mode
	}
	return lo, hi, align
}
