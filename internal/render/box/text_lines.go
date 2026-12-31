package box

import (
	"cmp"
	"image"
	"image/color"
	"math"
	"slices"
	"strings"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/render/decoration"
	"github.com/elsebrowser/else/internal/render/paint"
)

// ruler draws the lines of text-decoration on what is on one line of a block.
// Each is drawn in one piece for all of the text that is together, whatever
// boxes inside the one that asks for it the text is in.
type ruler struct {
	p         *painter
	f         *Fragment
	at        int // the line's number
	line      *Line
	items     []Item
	left, top unit
	spot      spot
	first     *firstLine
	vertical  bool
	shown     func(*Box) bool // whether a box's text is painted now
	queue     *queue
}

// decorator returns the outermost box, in the block that has the lines, whose
// text has a line of text-decoration that another box in it has at a place in
// its list. The block itself stands for whatever is around it.
func (r *ruler) decorator(b *Box, at int) *Box {
	for b != r.f.Box && b.Parent != nil && len(b.Parent.Style.Lines) > at && (b.Kind == Text || !b.Style.OwnLinesOnly()) {
		b = b.Parent
	}
	return b
}

// asker is the element that asks for a line that decorator found the box of.
func asker(b *Box, at int) *Box {
	for b.Parent != nil && len(b.Parent.Style.Lines) > at && (b.Kind == Text || !b.Style.OwnLinesOnly()) {
		b = b.Parent
	}
	return b
}

// nothing reports whether an item takes no room, so text on its two sides is together.
func (it *Item) nothing() bool {
	return it.Frag == nil && it.Width == 0 && (it.Text == "" || it.Text == zeroText)
}

func (it *Item) spaces() bool { return it.space || strings.TrimSpace(it.Text) == "" }

// ruled reports whether lines are drawn on an item.
func (r *ruler) ruled(k int) bool {
	it := &r.items[k]
	s := &it.Box.Style.Inherited
	return it.Text != "" && it.Text != zeroText && !s.Invisible && r.shown(it.Box) && (s.SkipSpaces != "all" || !it.spaces())
}

// next is the item on one side of another, without any that take no room, or -1.
func (r *ruler) next(k, step int) int {
	for k += step; k >= 0 && k < len(r.items); k += step {
		if !r.items[k].nothing() {
			return k
		}
	}
	return -1
}

// rule draws the lines on an item that go under its text, or those that go
// through it, if it is where a piece of one starts or ends.
func (r *ruler) rule(n int, through bool) {
	if !r.ruled(n) {
		return
	}
	it := &r.items[n]
	s := &it.Box.Style.Inherited
	for j, l := range s.Lines {
		if through != (l.Kind == "line-through") {
			continue
		}
		d := r.decorator(it.Box, j)
		shade := func(b *Box) color.RGBA {
			if look := r.over(b); look != nil && !l.ExplicitColour {
				return look.Colour
			}
			return l.Colour
		}
		// A descendant background is painted with its own text. Start a
		// fresh piece over it, keeping ink gaps local to that background.
		surface := func(b *Box) *Box {
			for b = b.Parent; b != nil && b != d; b = b.Parent {
				if b.Style.Background.A != 0 || len(b.Style.Backgrounds.Images) > 0 {
					return b
				}
			}
			return d
		}
		behind := surface(it.Box)
		ink := shade(it.Box)
		r.piece(n, l, d, j, func(k int) bool {
			o := &r.items[k]
			c := &o.Box.Style.Inherited
			return len(c.Lines) > j && o.moved == it.moved && (!through || o.up == it.up && c.Size == s.Size && c.Families == s.Families) && r.decorator(o.Box, j) == d && surface(o.Box) == behind && shade(o.Box) == ink
		})
	}
	looks := it.Box.Highlights
	if look := r.p.selection(it.Box); look != nil {
		looks = append(looks[:len(looks):len(looks)], look)
	}
	for _, look := range looks {
		for _, l := range look.Lines {
			if through == (l.Kind == "line-through") {
				r.piece(n, l, it.Box, -1, func(k int) bool { return r.items[k].Box == it.Box })
			}
		}
	}
}

// Snap the ascent on the same grid as the zoomed font metrics. Leave the
// line origin fractional until rasterisation. Moved text rounds only once.
func (p *painter) textRise(rise unit, moved point) unit {
	if moved != (point{}) {
		return rise
	}
	if p.e.zoom == 1 {
		return px(rise.Round())
	}
	snapped := math.Floor(pixels(rise)*p.e.zoom + 0.5)
	return unit(math.Round(snapped * 64 / p.e.zoom))
}

// piece draws one line on an item and those that are together with it.
func (r *ruler) piece(n int, l styles.TextLine, d *Box, at int, same func(int) bool) {
	p, items, it := r.p, r.items, &r.items[n]
	through := l.Kind == "line-through"
	step := -1
	if through {
		step = 1
	}
	if k := r.next(n, step); k >= 0 && r.ruled(k) && same(k) {
		return // it is drawn with that one
	}
	ink := l.Colour
	if r.at == 0 && r.first != nil && ink == r.first.from {
		ink = r.first.to
	}
	s := &d.Style.Inherited
	if d == r.f.Box && r.at == 0 && r.first != nil {
		s = &r.first.style.Inherited
	}
	if look := r.over(it.Box); look != nil && at >= 0 && !l.ExplicitColour {
		ink = look.Colour
	}
	if ink.A == 0 && len(p.letters) == 0 && len(s.TextShadows) == 0 {
		return
	}
	end := n
	for k := r.next(n, -step); k >= 0 && r.ruled(k) && same(k); k = r.next(k, -step) {
		end = k
	}
	lo, hi := min(n, end), max(n, end)+1
	from, to := it.X, it.X+it.Width
	for _, part := range items[lo:hi] {
		from, to = min(from, part.X), max(to, part.X+part.Width)
	}
	if s.SkipSpaces != "none" {
		empty := func(it Item) bool { return it.Width == 0 && it.Text == "" && it.Frag == nil }
		first, last := !slices.ContainsFunc(items[:lo], func(it Item) bool { return !empty(it) }), !slices.ContainsFunc(items[hi:], func(it Item) bool { return !empty(it) })
		from, to = p.trimDecoration(s, items[lo:hi], first, last, from, to)
	}
	if l.Inset != nil || l.Apart {
		start, end := r.insets(l, d, at, lo, hi, to-from)
		if s.RTL {
			start, end = end, start
		}
		from, to = from+start, to-end
	}
	if to <= from {
		return
	}
	left, top := r.left+it.moved.X, r.top+it.moved.Y
	// A line through text goes through the text itself, and any other is level
	// with the box that asks for it.
	up := it.up
	if through {
		s = &it.Box.Style.Inherited
	} else if d == r.f.Box {
		up = 0
	} else if d.Kind != Text {
		var anchor *Box
		if up, anchor = p.e.lift(d, nil); anchor != nil {
			up += it.shift
		}
	}
	rise := func(up unit) unit { return p.textRise(r.line.Ascent-up, it.moved) }
	baseline := top + rise(up)
	if l.Auto && d == r.f.Box {
		// It suits the text of the block, whatever is around the block.
		l.Thickness = styles.LineThicknesses.Clamp(d.Style.Size / 10)
	}
	upright := r.vertical && centralBaseline(r.f.Box.Style)
	if upright {
		l = turned(l, s.Language)
	}
	y, thick := p.rule(l, s, baseline)
	across := snap(box(left+from, top, left+to, top+r.line.Height))
	cmd := paint.Command{Bounds: image.Rect(across.Min.X, y, across.Max.X, y+thick), Colour: ink, Node: it.Box.Node}
	line := &paint.Line{Style: l.Style, Side: map[string]int{"underline": 1, "overline": -1}[l.Kind]}
	skipAll := s.SkipSpaces == "all"
	for k := lo; k < hi; k++ {
		part := &items[k]
		c := &part.Box.Style.Inherited
		if skipAll && part.Text != "" {
			p.spaceGaps(line, c, part, left, from, across.Min.X)
		}
		skip := c.SkipInk
		for _, look := range part.Box.Highlights {
			if len(look.Lines) > 0 {
				skip = look.SkipInk
			}
		}
		if !through && skip != "none" && !part.space && part.Text != "" && part.Frag == nil {
			start := pixels(left+part.X) - float64(across.Min.X)
			line.Gaps = p.gaps(line, c, part.shown(0, len(part.Text)), part.rtl(), start, y-(top+rise(part.up)).Round(), thick)
		}
	}
	slices.SortFunc(line.Gaps, func(a, b [2]float64) int { return cmp.Compare(a[0], b[0]) })
	if l.Style != "" || line.Gaps != nil {
		cmd.Line = line
	}
	r.shade(cmd, lo, hi, left)
	p.lettered(r.spot, cmd, it.Box)
	if ink.A != 0 {
		r.queue.add(r.spot, cmd)
	}
}

// shade draws the shadows of a line, which are those of the text at each part of it.
func (r *ruler) shade(cmd paint.Command, lo, hi int, left unit) {
	for k := lo; k < hi; {
		c := &r.items[k].Box.Style.Inherited
		end := k + 1
		for end < hi && slices.Equal(r.items[end].Box.Style.TextShadows, c.TextShadows) && r.items[end].Box.Style.Colour == c.Colour {
			end++
		}
		shadows := decoration.Shadows(c.TextShadows, c.Colour)
		if r.vertical {
			turnShadows(shadows, r.f.Box.Style.BottomUp)
		}
		part := cmd
		if k > lo || end < hi {
			from, to := r.items[k].X, r.items[k].X+r.items[k].Width
			for _, it := range r.items[k:end] {
				from, to = min(from, it.X), max(to, it.X+it.Width)
			}
			part.Bounds.Min.X = max(cmd.Bounds.Min.X, (left + from).Round())
			part.Bounds.Max.X = min(cmd.Bounds.Max.X, (left + to).Round())
			if cmd.Line != nil {
				line := *cmd.Line
				line.Gaps = slices.Clone(line.Gaps)
				for i := range line.Gaps {
					by := float64(part.Bounds.Min.X - cmd.Bounds.Min.X)
					line.Gaps[i] = [2]float64{max(0, line.Gaps[i][0]-by), max(0, line.Gaps[i][1]-by)}
				}
				part.Line = &line
			}
		}
		for i, sh := range shadows {
			shade := part
			if sh.Blur > 0 {
				shade.Colour, shade.Line = color.RGBA{}, nil
				shade.Box = &paint.Box{Shadows: []paint.Shadow{sh}}
			} else {
				shade.Colour, shade.Bounds = sh.Colour, part.Bounds.Add(sh.Offset)
			}
			r.queue.shadow(i, r.spot, shade)
		}
		k = end
	}
}

// over is the topmost highlight that has a colour for some text, which the lines
// that are on the text already then have too.
func (r *ruler) over(b *Box) *styles.Computed {
	if look := r.p.selection(b); look != nil {
		return look
	}
	for _, look := range slices.Backward(b.Highlights) {
		if look.Colour != b.Style.Colour {
			return look
		}
	}
	return nil
}

// insets are how much text-decoration-inset takes off the two ends of a piece of
// a line. A box in several pieces has its first on one and its last on another,
// as measured from all of them, unless box-decoration-break is clone.
func (r *ruler) insets(l styles.TextLine, d *Box, at, lo, hi int, width unit) (start, end unit) {
	gap := func(total unit, i int) unit {
		if l.Apart {
			return units(l.Size / 16)
		}
		return units(l.Inset[i].Evaluate(pixels(total)))
	}
	if at < 0 || asker(d, at).Style.Cloned {
		return gap(width, 0), gap(width, 1)
	}
	before, after := d.noStart, d.noEnd
	total := width
	for i := range r.f.Lines {
		items := r.f.Lines[i].Items
		if i == r.at {
			items = r.items
		}
		for k := range items {
			o := &items[k]
			if i == r.at && k >= lo && k < hi || len(o.Box.Style.Lines) <= at || r.decorator(o.Box, at) != d {
				continue
			}
			if total += o.Width; o.Text == "" || o.Text == zeroText {
				continue // the edge of a box
			}
			if i < r.at || i == r.at && k < lo {
				before = true
			} else {
				after = true
			}
		}
	}
	if !before {
		start = gap(total, 0)
	}
	if !after {
		end = gap(total, 1)
	}
	return start, end
}

// turned puts a line on the side of vertical text that text-underline-position
// says. An underline is on the left unless the text is Japanese, Korean or
// Mongolian, and
// an overline is on the other side from where an underline goes.
func turned(l styles.TextLine, language string) styles.TextLine {
	if l.Kind == "line-through" {
		return l
	}
	lang, _, _ := strings.Cut(strings.ToLower(language), "-")
	right := l.Beside == "right" || l.Beside == "" && l.Position == "" && (lang == "ja" || lang == "ko" || lang == "mn")
	switch {
	case l.Kind == "overline" && right:
		l.Kind, l.Position = "underline", "under"
	case l.Kind == "underline" && right:
		l.Kind = "overline"
	case l.Kind == "underline" && l.Position == "":
		l.Position = "under"
	}
	return l
}

// rule returns where a line on some text starts and how thick it is, as in
// Chrome. An overline stands on top of the text, and a line through it is
// centred two thirds of the way down to the baseline.
func (p *painter) rule(l styles.TextLine, s *styles.Inherited, baseline unit) (y, thick int) {
	font := s.Style
	font.Size = l.Size
	size := l.Thickness
	if l.FromFont {
		if t, ok := p.e.faces.UnderlineThickness(font); ok {
			size = t // the font's own, which a page's font may make any size
		}
	}
	thick = int(styles.LineThicknesses.Clamp(size))
	rise := p.e.glyphs(s).rise
	switch l.Kind {
	case "overline":
		return (baseline - rise).Round() - thick - int(math.Round(l.Offset)), thick
	case "line-through":
		ascent := float64(p.e.faces.Face(s.Style).Metrics().Ascent) / 64
		return (baseline - rise).Round() + int(math.Floor(ascent*2/3)) - thick/2, thick
	}
	y = baseline.Round()
	switch l.Position {
	case "under":
		return y + int(math.Floor(p.e.faces.EmDescent(font)+l.Offset)) + 1, thick
	case "from-font":
		if below, ok := p.e.faces.UnderlinePosition(font); ok {
			return y + int(math.Round(below+l.Offset)), thick
		}
	}
	if l.Placed {
		return y + int(math.Round(l.Offset)), thick
	}
	return y + int(math.Ceil(size/2)), thick
}

// queue holds back the text of a line and what is drawn on it, so that all of
// their shadows are below them. It passes them straight on if there are none.
type queue struct {
	p     *painter
	holds bool
	above []held
	below [][]held // of the first shadow in each list, and so on
}

type held struct {
	at  spot
	cmd paint.Command
}

func (q *queue) add(at spot, cmd paint.Command) {
	if !q.holds {
		q.p.emit(at, cmd)
		return
	}
	for i, sh := range cmd.Shadows {
		shade := cmd
		shade.Colour, shade.Shadows = color.RGBA{}, []paint.Shadow{sh}
		q.shadow(i, at, shade)
	}
	cmd.Shadows = nil
	q.above = append(q.above, held{at, cmd})
}

func (q *queue) shadow(i int, at spot, cmd paint.Command) {
	for len(q.below) <= i {
		q.below = append(q.below, nil)
	}
	q.below[i] = append(q.below[i], held{at, cmd})
}

func (q *queue) flush() {
	for i := len(q.below) - 1; i >= 0; i-- {
		for _, d := range q.below[i] {
			q.p.emit(d.at, d.cmd)
		}
	}
	for _, d := range q.above {
		q.p.emit(d.at, d.cmd)
	}
	q.above, q.below = nil, nil
}

// turnShadows gives the shadows of vertical text the offsets that have the same
// directions on the page once the line is turned.
func turnShadows(shadows []paint.Shadow, up bool) {
	for i, sh := range shadows {
		if shadows[i].Offset = image.Pt(sh.Offset.Y, -sh.Offset.X); up {
			shadows[i].Offset = image.Pt(-sh.Offset.Y, sh.Offset.X)
		}
	}
}
