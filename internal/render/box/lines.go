package box

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"unicode/utf8"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/render/typography"
	"github.com/elsebrowser/else/internal/render/typography/linebreak"

	"golang.org/x/image/font"
)

// text is a block's inline content broken into lines.
type text struct {
	initialLift unit // space above the first line occupied by a raised initial

	lines   []Line
	widest  unit
	pending []pending // where the positioned boxes in it were written
	floats  []*Fragment
	spots   []spotted // where lines can start
	cleared unit      // the bottom of the floats that a br went under
}

// liner builds the lines of a block one at a time. Items collect in word
// until the line can break, and then go on the current line together.
type liner struct {
	e         *engine
	b         *Box
	avail     unit
	room      shape
	looseCell bool
	base      extent // of the block's own font, which every line is at least
	strut     unit   // the height of the same
	text

	tabSpace float64 // exact advance in layout units for numeric tab-size
	// The current line.
	y           unit
	left, width unit // where it is beside the floats
	tall        unit // the height it is known to need, if more than the strut
	indent      unit // where the first line starts
	items       []Item
	x           unit

	word      []Item
	wordWidth unit
	next      *Item // what the line after this one starts with, when it isn't the word
	at        int   // the token that comes after the word
	cloned    int   // edges at the start of the line that open boxes from the line before
	gap       *Item // a space before the word, dropped if the line breaks there

	// tokens is all of the block's content, and along is its length so far
	// if it were on one line.
	tokens     []Item
	breaks     []lineBreak // the forced breaks from the word on
	along      unit
	tracked    bool
	tracking   unit // adjustment between runs already on this line
	mixed      bool // some of it runs right to left
	wrapped    bool // the current line starts where the last one ran out of room
	firstExtra unit
	paragraph  int  // first line after the last forced break
	fresh      bool // a line break was forced since the last spot
	ending     bool // no content is left after the current line

	later *content // what the lines after the first are made of, if that has a font of its own

	inside  []*Box   // floats in the word, if it cannot break beside them
	waiting []adrift // floats with no room on this line
	beside  unit     // width of the floats on this line, when measuring
}

// slack is how far text can pass the end of a line without wrapping, as in
// Chrome. It makes up for widths that were rounded. Floats get none.
const slack unit = 1

// breakLines breaks a block's inline content at the given width and reports
// the widest line. Width 0 gives the min-content width and an unbounded width
// gives the max-content width, so measuring and layout cannot disagree. It
// also places the floats among the content.
func (e *engine) breakLines(b *Box, avail unit, room *shape) text {
	height := e.given(b)
	if room != nil {
		height = room.height
	}
	c := e.inline(b, avail, height, room == nil)
	var later *content
	if b.Style.FirstLine != nil {
		if first := e.firstLined(c, b, avail, height, room == nil); first != c {
			c, later = first, c
		}
	}
	base := c.base
	l := &liner{e: e, b: b, tracked: c.tracked || b.Style.LetterSpacing != 0, mixed: c.mixed, avail: avail, room: shape{width: avail}, base: base, strut: base.rise + base.drop, items: e.items[:0], word: e.word[:0], tokens: c.tokens, later: later}
	l.looseCell = e.implicit && b.inCell()
	e.items, e.word = nil, nil // a float on a line lays out lines of its own
	if room != nil {
		l.room = *room
		if len(l.room.starts) > maxBalanced {
			slices.Sort(l.room.starts)
		}
	}
	l.indent = l.firstIndent()
	l.x, l.along = l.indent, l.indent
	l.fit()
	breaks := c.breaks
	for i := range c.tokens {
		l.at, l.breaks = i, breaks
		for ; len(breaks) > 0 && breaks[0].at == i; breaks = breaks[1:] {
			l.place()
			l.finishBreak(breaks[0])
		}
		l.add(&l.tokens[i])
	}
	l.breaks = breaks
	l.place()
	l.at, l.ending = len(c.tokens), true
	if len(l.items) > 0 && len(breaks) == 0 {
		l.finish(false)
	}
	for _, end := range breaks {
		l.finishBreak(end)
	}
	e.items, e.word = l.items, l.word
	l.widest = max(l.widest, l.beside)
	l.settle()
	if l.measuring() {
		return l.text
	}
	for _, m := range c.held {
		left, width := l.room.at(l.y, l.strut)
		at, rtl := m.place(b, l.lines, box(left, l.y, left+width, l.y))
		if len(l.lines) == 0 && m.box.onLine() {
			if rtl {
				at.X -= l.firstIndent()
			} else {
				at.X += l.firstIndent()
			}
		}
		if b.Style.VerticalRL && !l.room.ctx.floats.vertical && len(l.lines) == 0 {
			at.X, rtl = left+width, true // lines start from the right
		}
		l.pending = append(l.pending, pending{box: m.box, at: at, rtl: rtl, staticWidth: width})
	}
	return l.text
}

// firstLined gives a block's content the font of its ::first-line, up to the
// first forced break, if it divides into the same items as in its own.
func (e *engine) firstLined(c *content, b *Box, avail, height unit, measuring bool) *content {
	line := b.Style.FirstLine
	if b.Style.NoWrap || line.Style == b.Style.Style && line.Line == b.Style.Line && len(line.Lines) == len(b.Style.Lines) || c.atomics || !b.first() {
		return c
	}
	first := e.gather(b, avail, height, measuring, true)
	if len(first.tokens) != len(c.tokens) {
		return c
	}
	for i := range first.tokens {
		if first.tokens[i].Text != c.tokens[i].Text {
			return c
		}
	}
	first.base = e.leading(&line.Inherited)
	return &first
}

// first reports whether a box has the first line of the block it is part of.
func (b *Box) first() bool {
	return b.Node != nil || b.Parent == nil || b.leads()
}

// restyle gives what comes after a first line the font of the block again.
func (l *liner) restyle() {
	if l.later == nil {
		return
	}
	l.tokens, l.base = l.later.tokens, l.later.base
	l.strut, l.later = l.base.rise+l.base.drop, nil
	l.wordWidth = 0
	for i := range l.word {
		l.word[i] = l.tokens[l.word[i].n]
		l.wordWidth += l.word[i].lead + l.word[i].Width
	}
}

// clear moves the line about to start under the floats on a side.
func (l *liner) clear(side string) {
	if l.measuring() || side != "left" && side != "right" && side != "both" {
		return
	}
	y := l.room.ctx.floats.clear(side) - l.room.ctx.y
	// End trimming can shorten the last line past a cleared float.
	l.cleared = max(l.cleared, y)
	if y > l.y {
		l.y = y
		l.fit()
	}
}

// firstIndent returns the text-indent of the block, if the first of these
// lines is also the first of the block that asks for it. A percentage counts
// for nothing towards a width that is still being found.
func (l *liner) firstIndent() unit {
	b := l.b
	if b.Node == nil && b.Parent != nil && b.Parent.Format == Flow && !b.leads() {
		return l.laterIndent(true)
	}
	base := l.avail
	if l.measuring() {
		base = 0
	}
	if b.Style.IndentHanging {
		return 0
	}
	v, _ := b.Style.TextIndent.Used(pixels(base))
	return units(v)
}

// laterIndent returns the text-indent of a line after the first, which has
// one if it follows a forced break or hangs.
func (l *liner) laterIndent(forced bool) unit {
	s := &l.b.Style.Inherited
	if !s.IndentHanging && !s.IndentEachLine || (forced && s.IndentEachLine) == s.IndentHanging {
		return 0
	}
	base := l.avail
	if l.measuring() {
		base = 0
	}
	v, _ := s.TextIndent.Used(pixels(base))
	return units(v)
}

// leads reports whether nothing in the flow comes before a box in its parent.
func (b *Box) leads() bool {
	for _, k := range b.Parent.Children {
		if k == b {
			return true
		}
		if !floated(k) && k.Kind != Placeholder {
			return false
		}
	}
	return true
}

// fit finds the room the current line has beside the floats.
func (l *liner) fit() {
	l.left, l.width = l.room.at(l.y, max(l.strut, l.tall))
}

// grow makes the line as tall as the word about to go on it, which can bring
// it beside floats that start lower down. It reports whether the line grew.
func (l *liner) grow() bool {
	if l.measuring() {
		return false
	}
	tall := unit(0)
	for _, it := range l.word {
		tall = max(tall, it.rise+it.drop)
	}
	if tall <= max(l.strut, l.tall) {
		return false
	}
	l.tall = tall
	l.fit()
	return true
}

// measuring reports whether the lines are only for finding a width.
func (l *liner) measuring() bool { return l.room.ctx.floats == nil }

func (l *liner) putWithGap(t *Item) {
	if l.gap != nil {
		l.along += l.gap.Width
		l.put(*l.gap)
		l.gap = nil
	}
	l.along += t.Width
	l.put(*t)
}

// Glue normally stays with the following text. At the end of a
// run or before an explicit break opportunity it may hang as well.
func (l *liner) canHang(t *Item) bool {
	last, _ := utf8.DecodeLastRuneInString(t.Text)
	if !linebreak.Glue(last) {
		return true
	}
	for i := int(t.n) + 1; i < len(l.tokens); i++ {
		next := &l.tokens[i]
		if next.Text != "" || next.Frag != nil {
			return next.soft || next.Text == zeroText || next.hangs || next.space
		}
	}
	return true
}

// add takes the next item of the block's content.
func (l *liner) add(t *Item) {
	if t.Box.Kind == Block {
		l.float(t.Box)
		return
	}
	if t.soft {
		l.place()
		t = &l.tokens[t.n] // whose font is another after the first line
	}
	if t.swapped && !t.Box.Style.NoWrap && t.Box.Style.Space != styles.Pre {
		l.place()
		t = &l.tokens[t.n] // whose font is another after the first line
		if !filled(l.items) {
			return
		}
		l.putWithGap(t)
		return
	}
	if t.swapped && !filled(l.items) && !filled(l.word) {
		return
	}
	// The end of an inline box stays with the text before it, even with a
	// space between them. The space takes no room if the line ends here.
	if t.closing && l.gap != nil && l.wordWidth == 0 && len(l.word) > 0 && !filled(l.word) {
		// A span whose only space collapsed into the preceding gap
		// stays on the line containing that gap.
		l.place()
	}
	if t.closing && len(l.word) == 0 && len(l.items) > 0 {
		l.putWithGap(t)
		return
	}
	if t.hangs && !t.Box.Style.NoWrap && l.canHang(t) {
		// A collapsible gap can end a full line before the next run
		// of separators. Keep consecutive hanging separators together.
		if l.gap != nil && len(l.items) > 0 && !l.items[len(l.items)-1].hangs && l.x+l.gap.Width > l.width+slack && !l.measuring() {
			l.finish(false)
		}
		if !filled(l.word) && len(l.items) > 0 {
			// A span beginning in a run of hanging spaces must not start
			// a new line merely because the preceding spaces overflow.
			for _, edge := range l.word {
				l.putWithGap(&edge)
			}
			l.word, l.wordWidth = l.word[:0], 0
		} else {
			l.place()
		}
		t = &l.tokens[t.n] // whose font is another after the first line
		l.putWithGap(t)
		return
	}
	// A collapsible space ends the word unless the space run continues
	// into preformatted text that forbids a break.
	if t.space && !t.swapped && !t.Box.Style.NoWrap && t.Box.Style.Space != styles.Pre && !t.Box.Style.BreakSpaces && !l.continuesSpace(t) {
		l.place()
		t = &l.tokens[t.n] // whose font is another after the first line
		if !folds(&t.Box.Style.Inherited) {
			// A zero-width space explicitly allows a break before a
			// preserved gap. Don't hang the next gap on an already full line.
			if l.x+t.Width > l.width+slack && !l.measuring() {
				for j := len(l.items) - 1; j >= 0; j-- {
					prev := l.items[j]
					if prev.Text == zeroText {
						l.finish(false)
						break
					}
					if prev.Text != "" || prev.Frag != nil || prev.Width != 0 {
						break
					}
				}
			}
			l.put(*t)
		} else if len(l.items) > 0 {
			// A zero-width joiner can separate two collapsible spaces.
			if l.gap != nil {
				l.along += l.gap.Width
				l.put(*l.gap)
			}
			l.gap = t
		}
		return
	}
	it := *t
	if it.Text == "\t" {
		at := l.x + l.wordWidth
		if l.gap != nil {
			at += l.gap.Width
		}
		it.Width = l.tab(it, at)
	}
	l.word = append(l.word, it)
	l.wordWidth += it.lead + it.Width
}

func (l *liner) continuesSpace(t *Item) bool {
	if !folds(&t.Box.Style.Inherited) {
		return false
	}
	for i := int(t.n) + 1; i < len(l.tokens); i++ {
		if len(l.breaks) > 0 && i >= l.breaks[0].at {
			break
		}
		next := &l.tokens[i]
		if edge, _ := next.edges(); edge && next.Width == 0 {
			continue
		}
		return next.Box.Style.Space == styles.Pre && strings.HasPrefix(next.Text, " ")
	}
	return false
}

// wraps reports whether a line has to break before the word, which would pass
// its end by so much after the items before it. The width of each word is rounded
// to the nearest 64th, but Chrome rounds up that of all the text of a box so far.
func (l *liner) wraps(over unit, before []Item) bool {
	last := lastWord(l.word)
	if over != slack || last == nil {
		return over > slack
	}
	rest := float64(0)
	add := func(items []Item) bool {
		for _, it := range slices.Backward(items) {
			if it.Text != "" && it.Box != last.Box {
				return false
			}
			rest += float64(it.part)
		}
		return true
	}
	if add(l.word) && len(before) > 0 && (l.gap == nil || add([]Item{*l.gap})) {
		add(before)
	}
	return rest > 0.001
}

// place puts the word on the current line, or on a new one if it is too wide.
func (l *liner) place() {
	if len(l.word) == 0 {
		return
	}
	l.head()
	lead := unit(0)
	if l.gap != nil && len(l.items) > 0 {
		lead = l.gap.Width
	}
	tail := l.tail()
	if last := lastWord(l.word); last != nil && int(last.n)+1 < len(l.tokens) {
		if last.final {
			// The rest of the last word of a block stays with its start.
			for _, it := range l.tokens[last.n+1:] {
				if it.space {
					break
				}
				tail += it.Width
			}
		} else if last.hyphen {
			_, w := l.e.faces.Measure(last.Box.Style.Inherited.Style, last.Box.Style.Hyphen())
			tail += w
		}
	}
	// Only the first layout pass of balanced or pretty text consumes break
	// candidates.
	spots := l.b.Style.WrapStyle == "pretty" || l.b.Style.Balance && len(l.lines)-l.paragraph < maxBalanced
	if spots = spots && !l.measuring() && l.room.starts == nil; spots {
		if l.gap != nil {
			gap := l.gap.Width
			if l.later != nil {
				normal := l.later.tokens[l.gap.n].Width
				l.firstExtra += gap - normal
				gap = normal
			}
			l.along += gap
		}
		// Store advances in the ordinary style, so moving a word off
		// ::first-line also changes the size of its surrounding gaps.
		word := l.wordWidth
		if l.later != nil {
			for _, it := range l.word {
				normal := l.later.tokens[it.n]
				diff := it.Width + it.lead - normal.Width - normal.lead
				word -= diff
				l.firstExtra += diff
			}
		}
		l.spots = append(l.spots, spotted{n: int(l.word[0].n), from: l.along, to: l.along + word + tail, firstExtra: l.firstExtra, forced: l.fresh})
		l.along += word
		l.fresh = false
	}
	left, width, tall := l.left, l.width, l.tall
	grew := l.grow()
	over := l.x + lead + l.wordWidth + tail - l.width
	if !filled(l.word) {
		over -= lead + l.swaps()
	}
	if it := lastWord(l.word); it != nil {
		over -= it.pull + endSpacing(it)
	}
	if l.tracked {
		l.tracking = l.wordTracking(true)
		over += l.tracking
	}
	// Zero-width inline edges do not introduce a wrap after a hanging gap.
	full := (l.wordWidth != 0 || filled(l.word)) && l.wraps(over, l.items) && !l.foot(over)
	if l.room.starts != nil {
		if len(l.room.starts) > maxBalanced {
			_, full = slices.BinarySearch(l.room.starts, int(l.word[0].n))
		} else {
			full = slices.Contains(l.room.starts, int(l.word[0].n))
		}
	}
	if len(l.items) > l.cloned && full {
		// What is on the line already stays where it was.
		if grew {
			l.left, l.width, l.tall = left, width, tall
		}
		// An out-of-flow child before the first word can stay on the
		// current line even when the word itself has to wrap.
		for len(l.word) > 0 {
			it := l.word[0]
			if it.Box.Kind != Inline || it.Width != 0 || it.closing {
				break
			}
			first := slices.IndexFunc(it.Box.Children, func(b *Box) bool { return b.Kind != Text || !blank(b) })
			if first < 0 || it.Box.Children[first].Kind != Placeholder {
				break
			}
			l.put(it)
			l.word = l.word[1:]
		}
		l.finish(false)
		if l.tracked {
			l.tracking = l.wordTracking(false)
		}
		l.head()
		lead = 0
		l.grow()
	}
	if spots {
		l.spots[len(l.spots)-1].line = len(l.lines)
	}
	// A word too wide for the gap beside a float moves below it.
	// A non-wrapping line can overflow beside the float instead.
	for len(l.items) == 0 && l.wraps(l.x+l.wordWidth+tail-l.width, nil) && !l.b.Style.NoWrap {
		next, ok := l.room.below(l.y)
		if !ok {
			break
		}
		l.y = next
		l.fit()
	}
	if lead > 0 {
		l.gap.X = l.x
		l.items = append(l.items, *l.gap)
		l.x += lead
	}
	l.gap = nil
	wide := l.wraps(l.wordWidth-l.width, nil)
	boundary := len(l.word)
	if wide && len(l.word) > 1 {
		boundary = l.nextEmergency(0)
	}
	for i, it := range l.word {
		if i == boundary {
			end := l.nextEmergency(i)
			var width unit
			for _, part := range l.word[i:end] {
				width += part.Width + part.lead
			}
			if l.x+width > l.width+slack && filled(l.items) {
				l.finish(false)
			}
			boundary = end
		}
		if wide && it.breaksAnywhere(l.measuring()) {
			l.split(it)
		} else {
			l.put(it)
		}
	}
	l.word, l.wordWidth = l.word[:0], 0
	for _, k := range l.inside {
		l.drift(k)
	}
	l.inside = l.inside[:0]
}

// tail returns the width of the ends of inline boxes that follow the word
// after the last space of a block or before a forced break. That space is
// dropped, so they have to fit on the line. After any other space the line can
// break, and the ends stay on it whether they fit or not.
func (l *liner) tail() (width unit) {
	end := len(l.tokens)
	if len(l.breaks) > 0 {
		end = l.breaks[0].at
	}
	from := int(l.word[len(l.word)-1].n) + 1
	if from >= end || !l.tokens[from].space {
		return 0
	}
	rest := l.tokens[from:end]
	if filled(rest[1:]) {
		return 0
	}
	for _, it := range rest[1:] {
		if !it.closing {
			break
		}
		width += it.Width
	}
	return width
}

// put adds an item to the end of the current line.
func (l *liner) put(it Item) {
	l.x += it.lead
	it.X = l.x
	if it.Text == "\t" {
		it.Width = l.tab(it, l.x)
	}
	l.x += it.Width
	l.items = append(l.items, it)
}

// nextEmergency finds the next boundary where an overflowing word can
// break between otherwise unbreakable inline runs. A normal wrap is
// preferred, so these are consulted only for a word wider than a line.
func (l *liner) nextEmergency(start int) int {
	var prev *Item
	for i := start; i < len(l.word); i++ {
		it := &l.word[i]
		if it.Text == "" {
			continue
		}
		if prev != nil && it.Box != prev.Box && !prev.space && !it.space && (prev.Box.Style.NoWrap || it.Box.Style.NoWrap) {
			parent := l.b
			for j, k := range it.Chain {
				if j >= len(prev.Chain) || prev.Chain[j] != k {
					break
				}
				parent = k
			}
			c := parent.Style
			if !c.NoWrap && (c.OverflowWrap == "anywhere" || c.WordBreak == "break-word" || c.OverflowWrap == "break-word" && !l.measuring()) {
				for i > start && l.word[i-1].Box.Kind == Inline && !l.word[i-1].closing {
					i--
				}
				return i
			}
		}
		prev = it
	}
	return len(l.word)
}

// split puts as much of an item's text on each line as fits.
func (l *liner) split(it Item) {
	style := it.style()
	face := l.e.faces.Face(style)
	lead := it.lead
	it.lead = 0
	l.next = &l.tokens[it.n] // clone only needs the original chain.
	var widths *typography.Advances
	if l.e.advances != nil {
		widths = (*l.e.advances)[style]
	}
	part := func(from, to int) {
		p := it.slice(from, to, style, face, widths)
		p.lead, lead = lead, 0
		l.put(p)
	}
	start := 0
	var width unit
	var before rune
	for i, cluster := range typography.Clusters(it.Text) {
		advance := font.MeasureString(face, it.shown(i, i+len(cluster)))
		next := width + advance
		if i > start {
			first, _ := utf8.DecodeRuneInString(cluster)
			next += face.Kern(before, first)
		}
		// A line always takes something, and the edge of an inline
		// box alone doesn't count.
		if l.x+lead+next > l.width+slack && (i > start || slices.ContainsFunc(l.items, func(it Item) bool { return it.Text != "" || it.Frag != nil })) {
			if i > start {
				part(start, i)
			}
			styled := l.later != nil
			l.finish(false)
			if styled {
				l.split(l.e.slice(l.tokens[it.n], start, len(it.Text)))
				return
			}
			start, next, lead = i, advance, 0
		}
		width = next
		before, _ = utf8.DecodeLastRuneInString(cluster)
	}
	part(start, len(it.Text))
	l.next = nil
}

// trim takes the space off the end of the current line. It takes no room
// even when only the closing edges of inline boxes follow it.
// broken is whether a forced break or the end of the block follows.
func (l *liner) trim(broken bool) {
	hanging := false
	for i := len(l.items) - 1; i >= 0; i-- {
		it := l.items[i]
		switch {
		case it.swapped:
			l.drop(i)
		case !it.space && !it.hangs && (it.Text != "" || it.Frag != nil):
			return
		case (it.hangs || hanging && it.space) && folds(&it.Box.Style.Inherited):
			// ASCII spaces between hanging separators stay visible.
			hanging = true
			l.x -= it.Width
		case !it.space && !it.hangs:
		case folds(&it.Box.Style.Inherited):
			l.drop(i)
		case it.Box.Style.Space == styles.Pre || it.Box.Style.BreakSpaces:
			return
		case it.Box.Style.Space == styles.PreWrap && !broken:
			l.x -= it.Width
		case it.Box.Style.Space == styles.PreWrap:
			// Before a forced break only what doesn't fit hangs.
			l.x = min(l.x, max(l.width, l.x-it.Width))
		}
	}
}

// drop takes an item off the current line, and closes up what follows it.
func (l *liner) drop(i int) {
	l.shift(i, -l.items[i].Width)
	l.items = slices.Delete(l.items, i, i+1)
}

// shift moves what follows an item on the current line.
func (l *liner) shift(i int, by unit) {
	for j := i + 1; j < len(l.items); j++ {
		l.items[j].X += by
	}
	l.x += by
}

// An inline that continues through a forced break contributes its line
// height and baseline even when there is no text between two breaks.
func (l *liner) finishBreak(end lineBreak) {
	base := l.base
	if l.e.older && end.br != nil {
		// A BR on an otherwise empty quirks line supplies its own line height.
		l.base = l.e.leading(&end.br.Style.Inherited)
	} else if b := end.parent; b.Kind == Inline {
		if up, anchor := l.e.lift(b, nil); anchor == nil {
			l.base = base.join(l.e.leading(&b.Style.Inherited).shift(up))
		}
	}
	styled := l.later != nil
	l.finish(true)
	l.paragraph = len(l.lines)
	l.along, l.firstExtra = l.indent, 0
	if !styled {
		l.base = base
	}
	l.clear(end.clear)
}

// Tracking separates adjacent typographic units. The advance after
// the last unit is not part of the line, even in intrinsic measurement.
func endSpacing(it *Item) unit {
	combined := it.upright && !it.vert // letters set side by side, which have no tracking
	if combined || it.cursive || it.Text == "" || it.Text == "\t" || it.Text == zeroText {
		return 0
	}
	return units(it.Box.Style.LetterSpacing)
}

// The spacing between visual neighbors comes from the closest common
// inline ancestor. Atomic boxes do not space each other, except ruby
// and emphasis pairs that stand for their base characters.
func spacingChange(block *Box, it, next *Item) unit {
	if it == nil || it.cursive || it.Text == "\t" {
		return 0
	}
	old := endSpacing(it)
	if next == nil {
		return -old
	}
	limit := 0
	if it.level != next.level {
		limit = int(next.fragment)
	}
	if it.Box == next.Box && limit == 0 || it.Text == "" && next.Text == "" && it.Box.base == nil && next.Box.base == nil {
		return 0
	}
	parent := block
	for k, b := range it.Chain {
		if k+1 == limit || k >= len(next.Chain) || next.Chain[k] != b {
			break
		}
		parent = b
	}
	return units(parent.Style.LetterSpacing) - old
}

func trackedUnit(it *Item) bool { return it.Frag != nil || it.Text != "" && it.Text != zeroText }

// trackLine uses logical order for plain lines and visual order before
// positioning bidi runs. In the latter case reorder sets all positions.
func trackLine(items []Item, block *Box, order []int, left []unit) unit {
	var change unit
	var prev *Item
	n := len(items)
	if order != nil {
		n = len(order)
	}
	for j := 0; j < n; j++ {
		i := j
		if order != nil {
			i = order[j]
		}
		it := &items[i]
		if trackedUnit(it) {
			if prev != nil {
				// Keep the gap outside the preceding run's background.
				d := spacingChange(block, prev, it)
				if order != nil {
					left[i] += d + endSpacing(prev)
				}
				change += d
				if order == nil {
					// An opening edge follows the gap, but intervening
					// empty boxes stay with the preceding character.
					for k := i - 1; k >= 0 && items[k].Text == "" && items[k].Frag == nil && !items[k].closing && slices.Contains(it.Chain, items[k].Box); k-- {
						items[k].X += d + endSpacing(prev)
					}
				}
			}
			it.Width -= endSpacing(it)
			prev = it
		} else if order == nil && prev != nil {
			// Closing edges belong before the next inter-character gap.
			it.X -= endSpacing(prev)
		}
		if order == nil {
			it.X += change
		}
	}
	return change + spacingChange(block, prev, nil)
}

// Project the change in spacing if the next word fits. Keep this separate
// from item widths until the visual order of the line is known.
func (l *liner) wordTracking(join bool) unit {
	var prev *Item
	var delta unit
	if join {
		delta = l.tracking
		for i := len(l.items) - 1; i >= 0; i-- {
			if trackedUnit(&l.items[i]) {
				prev = &l.items[i]
				break
			}
		}
		if l.gap != nil {
			delta += spacingChange(l.b, prev, l.gap)
			prev = l.gap
		}
	}
	for i := range l.word {
		if it := &l.word[i]; trackedUnit(it) {
			delta += spacingChange(l.b, prev, it)
			prev = it
		}
	}
	return delta
}

func (b *Box) inCell() bool {
	for ; b != nil; b = b.Parent {
		if b.Part == TableCell {
			return true
		}
	}
	return false
}

// finish ends the current line and starts the next. A line that ends with a
// forced break has a height even when it is empty.
func (l *liner) finish(broken bool) {
	l.tracking = 0
	l.fresh = l.fresh || broken
	l.trim(broken || l.ending)
	if it := lastWord(l.items); it != nil && it.slim > 0 && !it.opens && !it.thin && it.Box.Style.SpacingTrim == "trim-both" {
		it.halve(true)
		for j := len(l.items) - 1; &l.items[j] != it; j-- {
			l.items[j].X -= it.slim
		}
		l.x -= it.slim
	}
	if it := lastWord(l.items); it != nil && it.pull != 0 {
		it.Width -= it.pull
		for j := len(l.items) - 1; &l.items[j] != it; j-- {
			l.items[j].X -= it.pull
		}
		l.x -= it.pull
		it.pull = 0
	}
	if !broken && !l.ending {
		l.hyphenate()
	}
	if l.tracked && (!l.mixed || l.measuring()) {
		l.x += trackLine(l.items, l.b, nil, nil)
	}
	again := l.clone()
	strut := l.base
	// In tables without a document doctype, small inline text can set the
	// height of the line. Keep the usual minimum for image-only lines.
	if (l.e.older || l.looseCell) && slices.ContainsFunc(l.items, func(it Item) bool { return it.Text != "" || l.e.older && it.Frag != nil }) {
		strut = extent{} // what is on the line gives it its height
	}
	// The first line is at least as tall as ::first-line makes it.
	if c := l.b.Style; l.later == nil && l.y == 0 && c.FirstLine != nil && c.FirstLine.Line != c.Line && l.b.first() {
		if first := l.e.leading(&c.FirstLine.Inherited); first.rise+first.drop > strut.rise+strut.drop {
			strut = first
		}
	}
	size := align(l.items, strut)
	if len(l.lines) == 0 && len(l.floats) > 0 && size.rise > strut.rise {
		l.alignInitial(size.rise - strut.rise)
	}
	// A line holding only the edges of empty inline boxes has no height.
	solid := func(it Item) bool { return it.Text != "" || it.Frag != nil || it.Width != 0 }
	empty := !broken && len(l.items) > 0 && !slices.ContainsFunc(l.items, solid)
	if empty {
		size = extent{}
	}
	height := size.rise + size.drop
	if !l.measuring() {
		line := Line{Left: l.left, Top: l.y, Height: height, Ascent: size.rise, Items: joined(l.items), Empty: empty}
		if centralBaseline(l.b.Style) {
			line.central = (l.base.rise - l.base.drop) / 2
		}
		line.last = broken || l.ending
		if how := l.b.alignment(line.last); l.mixed {
			l.turn(&line, how)
		} else {
			switch how {
			case "justify":
				if line.last && !filled(line.Items) {
					line.Left += max(0, (l.width-l.x)/2)
				} else if method := l.b.Style.TextJustify; method == "inter-character" {
					if !l.spreadCharacters(&line) {
						l.justify(&line, l.width)
					}
				} else if method == "inter-word" || !justifyIdeographs(&line, l.items, l.width-l.x) {
					l.justify(&line, l.width)
				}
			case "center":
				line.Left += max(0, (l.width-l.x)/2)
			case "right", "end":
				line.Left += max(0, l.width-l.x)
			}
		}
		if l.left != 0 || l.width != l.avail {
			line.beside = line.floatShift(l.b, l.left, l.avail-l.width-l.left)
		}
		line.markOverflow(l.b, l.left, l.left+l.width)
		l.lines = append(l.lines, line)
	}
	l.widest = max(l.widest, l.x+l.beside)
	l.y += height
	// An annotation below the base can use the half-leading above the
	// next line, just as it uses the half-leading below its own line.
	if broken && !l.ending && size.drop > strut.drop {
		for _, it := range l.items {
			if f := it.Frag; f != nil && it.Box.base != nil && len(f.Children) == 2 && f.Children[0].Box == it.Box.base {
				l.y -= min(size.drop-strut.drop, max(0, strut.rise-l.e.glyphs(&l.b.Style.Inherited).rise))
				break
			}
		}
	}
	l.items, l.x, l.indent, l.gap, l.beside, l.tall = l.items[:0], 0, 0, nil, 0, 0
	if indent := l.laterIndent(broken); indent != 0 {
		l.indent, l.x, l.along = indent, indent, indent
	}
	l.wrapped = !broken
	l.restyle()
	l.settle()
	for _, edge := range again {
		l.put(edge)
	}
	l.cloned = len(again)
}

// clone closes each box that goes on to the next line at the end of this one,
// if its box-decoration-break is clone, and returns the edges that open those
// boxes again.
func (l *liner) clone() (again []Item) {
	next := l.next
	if next == nil && len(l.word) > 0 {
		next = &l.word[0]
	}
	if next == nil && l.at < len(l.tokens) {
		next = &l.tokens[l.at]
	}
	if l.ending || next == nil || len(l.items) == 0 {
		return nil
	}
	chain := l.items[len(l.items)-1].Chain
	for i := len(chain) - 1; i >= 0; i-- {
		b := chain[i]
		if !b.Style.Cloned || !slices.Contains(next.Chain, b) {
			continue
		}
		u := used(b, 0)
		first, last := b.ends()
		edge := Item{Box: b, Chain: chain[: i+1 : i+1], extent: l.e.leading(&b.Style.Inherited)}
		end := edge
		end.Width, end.closing = u.pad[last]+u.border[last], true
		l.put(end)
		edge.Width = u.pad[first] + u.border[first]
		again = append([]Item{edge}, again...)
	}
	return again
}

// turn aligns a line that doesn't all run left to right, and puts what is on it
// in the order that is seen. One that is right to left overflows on the left.
func (l *liner) turn(line *Line, how string) {
	line.RTL = l.b.Style.RTL
	if len(line.Items) > 0 {
		line.RTL = line.Items[0].around == 1
	}
	// A line with nothing that runs right to left keeps the widths it has, which
	// are rounded up at the end of each element as Chrome does.
	if !slices.ContainsFunc(line.Items, func(it Item) bool { return it.rtl() || it.around == 1 }) {
		for i := range line.Items {
			line.Items[i].part = 0
		}
	}
	end := func() unit {
		x, rest := l.indent, float64(0)
		for _, it := range line.Items {
			x += it.lead + it.Width
			rest += float64(it.part)
		}
		return x + roundRest(rest)
	}
	// What rounding left out of the words that aren't spaces past the end.
	rest, seen := float64(0), float64(0)
	for _, it := range line.Items {
		if rest += float64(it.part); !it.space && !it.hangs {
			seen = rest
		}
	}
	taken := l.x + roundRest(seen)
	hung := end() - taken // the spaces past the end
	if how == "justify" {
		width := l.width
		if l.tracked {
			if it := lastWord(line.Items); it != nil {
				width += endSpacing(it)
			}
		}
		if l.b.Style.TextJustify == "inter-word" || !justifyIdeographs(line, l.items, l.width-l.x) {
			l.justify(line, width)
		}
	}
	room := l.width - max(taken, end()-hung)
	at := l.indent
	if line.RTL {
		at = -hung
		line.Left += min(0, room)
	}
	var change unit
	if l.tracked {
		change = reorderTracked(line.Items, at, l.b)
	} else {
		reorder(line.Items, at)
	}
	room -= change
	if line.RTL {
		line.Left += min(0, room) - min(0, room+change)
	}
	l.x += change
	room = max(0, room)
	switch {
	case how == "center":
		line.Left += room / 2
	case how == "right", how == "end" && !line.RTL, how != "left" && how != "end" && line.RTL:
		line.Left += room
	}
}

// hyphenate ends a line that breaks at a soft hyphen.
func (l *liner) hyphenate() {
	it := lastWord(l.items)
	if it == nil || !it.hyphen {
		return
	}
	hyphen := it.Box.Style.Hyphen()
	_, w := l.e.faces.Measure(it.Box.Style.Inherited.Style, hyphen)
	parts, widths := []string{hyphen}, []unit{w}
	if it.vert {
		// Each character of it stands by itself after an upright letter.
		parts, widths, w = nil, nil, 0
		for _, part := range typography.Clusters(hyphen) {
			parts = append(parts, part)
			r, _ := utf8.DecodeRuneInString(part)
			widths = append(widths, l.e.uprightWidth(&it.Box.Style.Inherited, it.Box.Style.VerticalAdvance(r)))
			w += widths[len(widths)-1]
		}
	}
	if l.x+w-endSpacing(it) > l.width+slack && it.breaksAnywhere(l.measuring()) {
		return // the line breaks here as it could anywhere
	}
	if it.vert {
		// Each upright hyphen glyph occupies a separate item.
		n := slices.IndexFunc(l.items, func(other Item) bool { return other.n == it.n }) + 1
		for n < len(l.items) && l.items[n].n == it.n {
			n++
		}
		end := *it
		end.X, end.level, end.soft = it.X+it.Width, it.around, false
		end.lead, end.thin, end.slim = 0, false, 0
		for j := n; j < len(l.items); j++ {
			l.items[j].X += w
		}
		for i, part := range parts {
			end.Text, end.Width = part, widths[i]
			l.items = slices.Insert(l.items, n+i, end)
			end.X += widths[i]
		}
		l.x += w
		return
	}
	if it.Text == zeroText {
		it.Text = hyphen
	} else {
		it.Text += hyphen
	}
	if it.drawn != "" {
		it.drawn += hyphen
	}
	it.Width += w
	for j := len(l.items) - 1; &l.items[j] != it; j-- {
		l.items[j].X += w
	}
	l.x += w
}

// joined returns a copy of a line's items with the parts of words that didn't
// break put back together.
func joined(items []Item) []Item {
	// Most lines have no adjacent pieces to combine. Copy those in bulk.
	joins := func(a, b *Item) bool {
		return b.soft && a.Text != zeroText && b.Text != zeroText && !a.upright && !b.upright && !a.thin && !b.thin && b.Text != "" && !b.space && a.Box == b.Box && a.Text != "" && !a.space && a.X+a.Width == b.X && a.level == b.level
	}
	n := len(items)
	for i := 1; i < len(items); i++ {
		if joins(&items[i-1], &items[i]) {
			n--
		}
	}
	if n == len(items) {
		return slices.Clone(items)
	}
	out := make([]Item, 0, n)
	for len(items) > 0 {
		first := items[0]
		end, size := 1, len(first.Text)
		for end < len(items) && joins(&items[end-1], &items[end]) {
			first.Width += items[end].Width
			first.part += items[end].part
			size += len(items[end].Text)
			end++
		}
		if end > 1 {
			var text, drawn strings.Builder
			text.Grow(size)
			for i := range end {
				text.WriteString(items[i].Text)
				if items[i].drawn != "" {
					first.drawn = items[i].drawn
				}
			}
			if first.drawn != "" {
				for i := range end {
					drawn.WriteString(items[i].shown(0, len(items[i].Text)))
				}
			}
			first.Text, first.drawn = text.String(), drawn.String()
		}
		out = append(out, first)
		items = items[end:]
	}
	return out
}

// alignment returns the text-align of the current line, given whether it is
// the last before a forced break or the end of the block.
func (b *Box) alignment(last bool) string {
	how := b.lineAlignment(last)
	if how == "justify" && b.Style.TextJustify == "none" {
		return "start"
	}
	return how
}

func (b *Box) lineAlignment(last bool) string {
	s := b.Style
	if !last {
		return s.Align
	}
	if s.AlignLast != "" {
		return s.AlignLast
	}
	if s.Align == "justify" {
		return "start"
	}
	return s.Align
}

// Inter-character justification separates grapheme clusters, so optional
// ligatures cannot span a gap. Keep the original line if the individual
// clusters would overflow it. Tabs and hanging spaces keep their positions.
func (l *liner) spreadCharacters(line *Line) bool {
	if l.width <= l.x || len(line.Items) == 0 || line.Items[len(line.Items)-1].space {
		return false
	}
	var parts []Item
	var total unit
	for _, it := range line.Items {
		if it.Frag != nil || it.Text == "" || it.Text == zeroText || it.Text == "\t" || it.upright || it.Box.Style.TextJustify != "inter-character" {
			return false
		}
		for start, cluster := range typography.Clusters(it.Text) {
			part := it
			if len(cluster) != len(it.Text) {
				part = l.e.slice(it, start, start+len(cluster))
				if start+len(cluster) == len(it.Text) {
					part.Width -= endSpacing(&part)
				}
			}
			parts = append(parts, part)
			total += part.Width
		}
	}
	at := line.Items[0].X
	room := l.width - at - total
	if len(parts) < 2 || room <= 0 {
		return false
	}
	for i := range parts {
		parts[i].X = at + unit(int64(room)*int64(i)/int64(len(parts)-1))
		at += parts[i].Width
	}
	line.Items = parts
	return true
}

// Preserve the soft boundaries between ideographs when there are
// no word separators to stretch. joined normally coalesces these runs.
func justifyIdeographs(line *Line, items []Item, room unit) bool {
	if room <= 0 || len(items) < 2 {
		return false
	}
	for i, it := range items {
		ch, _ := utf8.DecodeRuneInString(it.Text)
		if !ideograph(ch) || i > 0 && !it.soft {
			return false
		}
	}
	line.Items = slices.Clone(items)
	moved := unit(0)
	for i := range line.Items {
		line.Items[i].X += moved
		if i < len(items)-1 {
			// The room is part of each, for a line that is put in another order.
			wider := unit(int64(room)*int64(i+1)/int64(len(items)-1)) - moved
			line.Items[i].Width += wider
			moved += wider
		}
	}
	return true
}

// justify widens the spaces of a line, and first makes each no-break space the
// end of an item, as only those can be widened.
func (l *liner) justify(line *Line, width unit) {
	const space = "\u00a0"
	var parts []Item
	for i, it := range line.Items {
		inside := !it.upright && it.Frag == nil && strings.Contains(strings.TrimRight(it.Text, space), space)
		if inside && parts == nil {
			parts = slices.Clone(line.Items[:i])
		}
		if !inside {
			if parts != nil {
				parts = append(parts, it)
			}
			continue
		}
		at, left := it.X, it.Width
		for start := 0; start < len(it.Text); {
			end := len(it.Text)
			if n := strings.Index(it.Text[start:], space); n >= 0 {
				end = start + n + len(space)
			}
			part := l.e.slice(it, start, end)
			if part.X = at; start > 0 {
				part.lead = 0
			}
			if end == len(it.Text) {
				part.Width = left
			}
			at, left, start = at+part.Width, left-part.Width, end
			parts = append(parts, part)
		}
	}
	if parts != nil {
		line.Items = parts
	}
	justify(line.Items, width)
}

// justify widens the spaces between a line's words to make it as wide as width.
func justify(items []Item, width unit) {
	// A hanging tab still fixes the positions of all preceding words.
	if len(items) > 0 && items[len(items)-1].Text == "\t" {
		return
	}
	for len(items) > 0 && (items[len(items)-1].space || items[len(items)-1].hangs || items[len(items)-1].closing && items[len(items)-1].Width == 0) {
		items = items[:len(items)-1] // these hang past the end
	}
	if len(items) == 0 {
		return
	}
	end := items[len(items)-1]
	room := width - end.X - end.Width
	first := 0
	for i, it := range items {
		if it.Text == "\t" {
			first = i + 1 // what follows a tab has a place to keep
		}
	}
	// Each preserved space shares the available room. Nonbreaking
	// spaces at a run boundary stretch without permitting a wrap.
	opportunities := func(it *Item) unit {
		if it.Box.Style.TextJustify == "none" {
			return 0
		}
		if it.space {
			return unit(len(it.Text))
		}
		return unit((len(it.Text) - len(strings.TrimRight(it.Text, "\u00a0"))) / len("\u00a0"))
	}
	var gaps unit
	for i := first; i < len(items); i++ {
		gaps += opportunities(&items[i])
	}
	if gaps == 0 || room <= 0 {
		return
	}
	moved, n := unit(0), unit(0)
	for i := first; i < len(items); i++ {
		it := &items[i]
		it.X += moved
		if count := opportunities(it); count > 0 {
			n += count
			wider := room*n/gaps - moved
			it.Width += wider
			moved += wider
		}
	}
}

// float places a float beside what is on the line already if there is room,
// and at the top of the next line if not.
func (l *liner) float(k *Box) {
	if l.measuring() {
		lo, hi := l.e.outer(k)
		if l.b.verticalText() {
			lo = l.e.float(k, 0, -1).size.Y
			hi = lo
		}
		if l.avail == 0 {
			l.widest = max(l.widest, lo)
		} else {
			l.beside += hi
		}
		return
	}
	if n := len(l.word); n > 0 && l.word[n-1].Box.Style.NoWrap && slices.ContainsFunc(l.word, func(it Item) bool { return it.Text != "" || it.Frag != nil }) {
		l.inside = append(l.inside, k)
		return
	}
	l.drift(k)
	if k.initialLetter() {
		l.initialLift = unit(max(0, k.Style.InitialSize-k.Style.InitialSink) * float64(l.strut))
		l.y += l.initialLift
		l.fit()
	}
}

// drift places a float that is not inside a word, or is in the one just ended.
func (l *liner) drift(k *Box) {
	var a adrift
	if l.room.ctx.floats.vertical {
		w := max(0, l.room.height)
		if !k.Style.Sideways && automatic(k.Style.Width) && automatic(l.b.Style.Width) && l.e.viewport.X > 0 {
			w = px(l.e.viewport.X)
		}
		a = l.e.float(k, w, l.room.width).turned()
	} else {
		a = l.e.float(k, l.room.width, l.room.height)
	}
	if k.initialLetter() {
		l.placeInitial(k, &a)
	}
	taken := l.x + l.wordWidth
	if l.gap != nil && len(l.word) > 0 {
		taken += l.gap.Width
	}
	full := taken > l.indent && (len(l.waiting) > 0 || taken+a.size.X > l.width)
	l.waiting = append(l.waiting, a)
	if !full {
		l.settle()
	}
}

// settle places the waiting floats at the top of the current line, which
// gets the room they leave.
func (l *liner) settle() {
	for _, a := range l.waiting {
		l.floats = append(l.floats, a.settle(l.room.ctx, l.room.width, l.y))
	}
	l.waiting = nil
	l.fit()
}

// breaksAnywhere reports whether overflow-wrap lets a line break anywhere in an
// item. Only "anywhere" also makes the min-content width smaller.
func (it Item) breaksAnywhere(measuring bool) bool {
	s := &it.Box.Style.Inherited
	return !it.upright && it.Text != "" && (!it.space || s.BreakSpaces) && !s.NoWrap && s.Space != styles.Pre && (s.OverflowWrap == "anywhere" || s.WordBreak == "break-word" || s.OverflowWrap != "" && !measuring)
}

// tab returns the width of a tab at x, which takes the line to its next stop.
func (l *liner) tab(it Item, x unit) unit {
	// The element around a tab says how many spaces apart its stops are, and
	// the font and spacing of the block how wide each space is.
	e, s, size := l.e, &l.b.Style.Inherited, &it.Box.Style.Inherited
	if l.tabSpace == 0 && size.TabSize > 0 {
		fontStyle := s.Style
		// Choose the face providing the space before measuring its fractional
		// advance. Rounding a fallback glyph first magnifies the error per stop.
		if fontStyle.Web != nil && fontStyle.Then != nil && !fontStyle.Web.Has(' ') && fontStyle.Then.Has(' ') {
			fontStyle.Web, fontStyle.Then = fontStyle.Then, nil
		}
		var fraction float64
		_, space := typography.MeasureFace(fontStyle, e.faces.Face(fontStyle), " ", &fraction)
		l.tabSpace = float64(space) + fraction
	}
	stop := min(float64(unbounded), size.TabSize*l.tabSpace)
	if size.TabSize < 0 {
		stop = float64(units(size.TabLength))
	}
	if stop < 0.5 {
		return 0
	}
	// Stops are measured from the content edge, even beside a float.
	if l.b.Style.RTL {
		x += l.avail - l.width - l.left
	} else {
		x += l.left
	}
	// Round the position of the chosen stop once, like a run of
	// spaces. Rounding the interval first compounds error across tabs.
	target := (math.Floor(float64(x)/stop) + 1) * stop
	width := unit(math.Ceil(target)) - x
	// Too narrow a gap to notice, under half the width of a 0, goes on to the
	// stop after.
	_, zero := e.faces.Measure(s.Style, "0")
	if l.b.Style.Sideways && l.b.Style.UprightText {
		zero = units(s.Size)
	}
	if width < zero/2 {
		width = unit(math.Ceil(target+stop)) - x
	}
	return width
}

// start returns where a positioned box starts if it was written where there is
// no line, in the given room. That is its right edge in right-to-left content.
func (b *Box) start(out *Box, left, width unit) unit {
	align, rtl := "", b.Style.RTL
	if out.onLine() {
		align = b.Style.Align
	}
	switch {
	case align == "center":
		return left + width/2
	case align == "right", align == "end" && !rtl, align != "left" && align != "end" && rtl:
		return left + width
	}
	return left
}

// place returns where a positioned box would go. One that is inline-level
// follows the item before it, and any other starts below its line. end is
// the room after the last line. rtl is whether the box ends there instead.
func (m placeholder) place(b *Box, lines []Line, end rect) (at point, rtl bool) {
	var before, after *Item
	var earlier, later *Item // the same, without the edges of inline boxes
	var above, below *Line
	previous := 0
	for i := range lines {
		for j := range lines[i].Items {
			it := &lines[i].Items[j]
			edge := it.Text == "" && it.Frag == nil
			if int(it.n) < m.n {
				if before, above, previous = it, &lines[i], i; !edge {
					earlier = it
				}
				continue
			}
			if after == nil {
				after, below = it, &lines[i]
			}
			if later == nil && !edge {
				later = it
			}
		}
	}
	// A space dropped where the line wrapped leaves the box on the next one.
	// It goes the way of the text on both sides, or else of the paragraph.
	if first, last := cmp.Or(earlier, later), cmp.Or(later, earlier); first != nil {
		if rtl = first.rtl(); first.level != last.level {
			rtl = first.around == 1
		}
	} else if before != nil {
		rtl = before.around == 1
	}
	line, x, under := above, unit(0), false
	switch {
	// Consecutive breaks can leave a line with no items. The next
	// item then belongs to a later line than the positioned box.
	case m.breaks > 0 && previous+m.breaks < len(lines) && len(lines[previous+m.breaks].Items) == 0:
		line = &lines[previous+m.breaks]
		rtl = line.RTL
	case before != nil && m.breaks == 0 && (int(before.n) == m.n-1 || after == nil):
		// At the end of a bidi run the static position belongs to
		// the surrounding paragraph, even after a run of digits.
		if (line.RTL || b.Style.Sideways || m.box.Style.Sideways) && after == nil && rtl != line.RTL {
			rtl = line.RTL
			start, end := line.span()
			x = end
			if rtl {
				x = start
			}
		} else if x = before.X; !rtl {
			x += before.Width
		}
		under = x > 0 || line.RTL
	case after != nil:
		line, x = below, after.X
		if before == nil && line.RTL {
			rtl = true
		}
		if under = x > 0 && !line.RTL; rtl {
			x += after.Width
		}
	default:
		return pt(b.start(m.box, end.Min.X, end.Max.X-end.Min.X), end.Min.Y), b.Style.RTL
	}
	if m.box.onLine() {
		return pt(line.Left+x, line.Top), rtl
	}
	at = pt(b.start(m.box, 0, end.Max.X), line.Top)
	if under {
		at.Y += line.Height
	}
	return at, b.Style.RTL
}
