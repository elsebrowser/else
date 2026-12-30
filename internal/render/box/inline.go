package box

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/render/typography"
	"github.com/elsebrowser/else/internal/render/typography/bidi"
	"github.com/elsebrowser/else/internal/render/typography/hyphenate"
	"github.com/elsebrowser/else/internal/render/typography/linebreak"

	"golang.org/x/image/font"
	"golang.org/x/text/width"
)

// Line is one line box. Left and Top are relative to the fragment's border box.
type Line struct {
	Left, Top, Height unit
	Ascent            unit // baseline below Top
	central           unit // shift from the alphabetic baseline to the vertical central baseline
	Items             []Item
	last              bool // last before a forced break or the end of the block
	Empty             bool // has only the edges of empty inline boxes, so no baseline
	// Elided ends the line with an ellipsis within Room of its left edge.
	Elided bool
	Room   unit
	// Clamped is set when line-clamp ends the block here, so the ellipsis
	// follows a whole word.
	Clamped bool
	beside  unit   // part of Left due to floats
	Dots    string // the text that ends it in place of an ellipsis
	// RTL is whether the line starts at its right. Room is then the least that
	// is left of what fits, so the line ends there.
	RTL bool
}

// Item is a word, an inline-block or the edge of an inline box on a line.
type Item struct {
	Text     string
	drawn    string // the forms of its letters, if they join, a character for each
	Box      *Box
	Frag     *Fragment // laid-out inline-block
	Chain    []*Box    // inline boxes this item is inside
	anchor   *Box      // box around it aligned with the line's top or bottom
	n        int32     // order among the block's items
	X, Width unit      // from the line's left edge
	part     float32   // what its exact width has over Width, which can be less than nothing
	extent             // room needed around its own baseline
	up       unit      // height of its baseline above the line's
	shift    unit      // part of up that came from the anchor
	moved    point     // by relative positioning of the inline boxes it is in
	vert     bool      // use vertical glyphs for upright text
	upright  bool      // paint horizontally inside one vertical advance
	space    bool
	soft     bool   // the line can break before it, with no space
	closing  bool   // the end of an inline box, or its margin
	lined    bool   // the edge of an inline box, with its style on the first line
	hollow   bool   // the edge of an inline box that adds nothing to the line's height
	hyphen   bool   // a hyphen is added if the line breaks after it
	final    bool   // it starts the last word of a block, which can be hyphenated
	swapped  bool   // a space that was a zero-width one
	cursive  bool   // suppress tracking inside cursive words
	thin     bool   // full-width punctuation made narrower by slim
	opens    bool   // punctuation that opens, which has its room on the left
	hangs    bool   // spaces that don't collapse, which take no room at the end of a line
	level    uint8  // of its text, which runs right to left if this is odd
	fragment uint16 // one plus the shared ancestor depth at a visual fragment boundary
	around   uint8  // the same for the paragraph
	slim     unit   // how much narrower it can be
	pull     unit   // how much its last letter moves the next word, which can be on another line
	kerned   unit   // how much its last letter moves the text after it, which its width has
	lead     unit   // space before it, but not at the start of a line
}

// InlineRect is the part of an inline box that falls on one line.
type InlineRect struct {
	noStart, noEnd bool // continued from or onto another line
	Box            *Box
	Line           int
	lined          bool // has its style on the first line
	firstItem      int  // first item covered by this background
	Rect           rect
}

// content is what a block has to put on its lines. Only inline-blocks depend on
// the space it was collected for.
type content struct {
	avail         unit
	height        unit // that percentages of it resolve against, or -1
	atomics       bool
	relativeEdges bool
	measuring     bool
	base          extent // of the block's own font
	tokens        []Item
	breaks        []lineBreak // in order
	held          []placeholder
	tracked       bool // has explicit letter spacing
	mixed         bool // not all of it runs left to right
}

// lineBreak is a forced line break.
type lineBreak struct {
	br            *Box // explicit break, nil for a newline in text
	parent        *Box
	at            int    // the token that starts the new line
	preserved     bool   // a preserved line break in text
	sameParagraph bool   // U+2028 breaks the line but keeps the bidi context
	clear         string // the floats that line goes under, from the br
}

// inline returns the content of a block, collected again only if the space
// matters to it. When only the content's width is being found, percentages have
// no space to be of.
func (e *engine) inline(b *Box, avail, height unit, measuring bool) *content {
	if c := e.contained[b]; c != nil && (!c.atomics && !c.relativeEdges || c.avail == avail && c.height == height && c.measuring == measuring) {
		return c
	}
	c := e.gather(b, avail, height, measuring, false)
	e.contained[b] = &c
	return &c
}

// gather collects the content of a block. With lined, text before the first
// forced break has the font of the block's ::first-line.
func (e *engine) gather(b *Box, avail, height unit, measuring, lined bool) content {
	// Collect into a buffer kept from the last block, for one that fits. An
	// inline-block inside collects its own content meanwhile.
	buffer := e.tokens
	e.tokens = nil
	br := breaker{e: e, spaced: true, parent: b, content: content{avail: avail, height: height, measuring: measuring, base: e.leading(&b.Style.Inherited), tokens: buffer[:0]}}
	if lined {
		br.lined = b.Style
	}
	br.vertical = b.verticalText() || b.Control && b.Style.Sideways
	br.sidewaysMode = b.Style.SidewaysMode
	br.mixed = b.Style.RTL
	br.points, br.final = divide(b.Children)
	br.collect(b.Children)
	e.tokens = br.tokens
	if br.mixed {
		br.order()
	}
	c := br.content
	c.tokens = slices.Clone(br.tokens)
	return c
}

type breaker struct {
	lined        *styles.Computed // the block, if text before a forced break has the font of its ::first-line
	vertical     bool
	sidewaysMode bool
	e            *engine
	content
	run      run
	spaced   bool // a collapsible space here would join one before it
	loose    int  // tokens there were when a space that wraps was dropped after one that does not
	parent   *Box // block or inline box being collected
	last     byte // what the content so far ends with
	prev     rune // the last character, if that is a word
	lettered bool // the last character is part of a word
	opened   int  // starts of inline boxes since then
	beside   neighbour
	lead     unit  // space to go before the next item
	points   []int // where a hyphen can divide a word, in the text of the block
	final    int   // where the last word of the block starts, if others come before it
	passed   int   // how much of that text has been collected
}

// What the content of a block ends with, for whether a line can break there.
const (
	atSpace  = iota // a space, a line break or nothing
	atText          // a word
	atJoiner        // a word that holds on to a picture after it
	atAtomic        // a picture or an inline-block
)

// run is a stretch of text in one style, with what its words have in common.
type run struct {
	widths *typography.Advances
	box    *Box
	face   font.Face
	extent extent
	up     unit
	anchor *Box
	rest   float64 // what rounding left out of the width of the last word
}

// placeholder is a positioned box written before the item numbered n.
type placeholder struct {
	box    *Box
	n      int
	breaks int // consecutive forced breaks immediately before it
}

// add places an item at the height its alignment gives it.
func (br *breaker) add(it Item) {
	var size *extent
	if it.Frag != nil {
		size = &it.extent
	}
	it.up, it.anchor = br.e.lift(it.Box, size)
	br.push(it)
}

func (br *breaker) push(it Item) {
	br.tracked = br.tracked || it.Box.Style.LetterSpacing != 0
	it.n = int32(len(br.tokens))
	br.tokens = append(br.tokens, it)
}

// text starts a run.
func (br *breaker) text(k *Box) {
	s := &k.Style.Inherited
	br.run = run{box: k, face: br.e.faces.Face(s.Style), extent: br.e.leading(s)}
	if widths := br.e.advances; widths != nil {
		br.run.widths = (*widths)[s.Style]
		if br.run.widths == nil {
			br.run.widths = new(typography.Advances)
			widths.Put(s.Style, br.run.widths, 64)
		}
	}
	br.run.up, br.run.anchor = br.e.lift(k, nil)
}

// end finishes a run, whose width Chrome rounds up to the next 1/64 of a pixel.
func (br *breaker) end() {
	if n := len(br.tokens); n > 0 && br.run.rest > 0.001 && br.tokens[n-1].Box == br.run.box {
		br.tokens[n-1].Width++
		br.tokens[n-1].part--
	}
}

func (br *breaker) newline(k *Box) {
	var clear string
	if k != nil {
		clear = k.Style.Clear
	}
	br.breaks = append(br.breaks, lineBreak{br: k, parent: br.parent, at: len(br.tokens), clear: clear})
	br.spaced, br.last, br.opened, br.beside = true, atSpace, 0, neighbour{}
	br.lettered = false
}

// part lets the line break before the item about to be added. The inline boxes
// that start just before it go with it.
func (br *breaker) part(soft *bool) {
	if br.opened > 0 {
		br.tokens[len(br.tokens)-br.opened].soft = true
	} else {
		*soft = true
	}
}

// edge adds the start or end of an inline box. The box gives its line its
// own line height even with no text in it.
func (br *breaker) edge(k *Box, inside []*Box, width unit, closing, hollow bool) {
	if width != 0 {
		br.beside = neighbour{}
	}
	lined := br.onFirst()
	br.add(Item{Box: k, Chain: inside, Width: width, extent: br.e.leading(&k.styled(lined).Style.Inherited), closing: closing, hollow: hollow, lined: lined})
}

// onFirst reports whether what comes next has the font of a ::first-line.
func (br *breaker) onFirst() bool { return br.lined != nil && len(br.breaks) == 0 }

// styled returns an inline box as it is styled on the first line of its block,
// if it is on one with a font of its own.
func (b *Box) styled(lined bool) *Box {
	if !lined || b.Style.OnFirstLine == nil {
		return b
	}
	look := *b
	look.Style = b.Style.OnFirstLine
	return &look
}

// hollow reports whether an inline box has no text of its own, which leaves
// it out of the height of a line where the doctype asks for that, if it has
// no border or padding at its sides either.
func hollow(k *Box) bool {
	for _, c := range k.Children {
		if c.Kind == Text && !collapses(c.Text) {
			return false
		}
	}
	return true
}

// collapses reports whether text is only white space that CSS can collapse,
// which leaves out the non-breaking space.
func collapses(text string) bool { return strings.Trim(text, " \t\n\r") == "" }

// folds reports whether runs of spaces in a style's text become one.
func folds(s *styles.Inherited) bool { return s.Space == styles.Normal || s.Space == styles.PreLine }

// piece adds one item. cut is whether it goes on from the last one without a
// place to break.
func (br *breaker) piece(text string, soft, cut bool) {
	k := br.run.box
	s := &k.Style.Inherited
	space := collapses(text)
	collapsible := space && folds(s)
	// A preserved break-spaces opportunity survives intervening inline
	// edges, including a second space in another element.
	if br.last == atSpace && !soft && !cut {
		if before := lastWord(br.tokens); before != nil && before.Box.Style.BreakSpaces && !before.Box.Style.NoWrap && before.Box != k {
			br.part(&soft)
		}
	}
	if collapsible && br.spaced {
		// A space that wraps still lets the line break after one that does not.
		if it := lastWord(br.tokens); !s.NoWrap && it != nil && it.space && it.Box.Style.NoWrap {
			br.loose = len(br.tokens)
		}
		return
	}
	if !br.mixed || strings.TrimFunc(text, bidi.Invisible) != "" {
		br.spaced = collapsible
	}
	raw := text
	text = br.transform(s, text)
	first, _ := utf8.DecodeRuneInString(text)
	end, _ := utf8.DecodeLastRuneInString(text)
	hyphen := strings.HasSuffix(raw, string(linebreak.SoftHyphen)) && s.Hyphens != "none"
	joined := br.last == atText
	last := br.prev
	// The characters that only set the order of text are not what it ends with.
	if end := strings.TrimRightFunc(raw, bidi.Invisible); end != "" || raw == "" {
		br.prev, _ = utf8.DecodeLastRuneInString(end)
	}
	if text = typography.Visible(text); text == "" {
		if br.prev == linebreak.ZeroSpace || hyphen {
			// The line can break here, whatever comes next.
			br.last = atText
			if hyphen {
				// A soft hyphen in its own inline takes the style of that
				// inline, even when the letters on either side join.
				if it := lastWord(br.tokens); it == nil {
					return
				} else if it.Box == k {
					it.hyphen = true
					return
				}
			}
			br.push(Item{Text: zeroText, hyphen: hyphen, Box: k, Chain: k.Chain, soft: soft, extent: br.run.extent, up: br.run.up, anchor: br.run.anchor})
			return
		}
		br.last, br.opened = atJoiner, 0
		return
	}
	carried := br.run.rest
	text, w := typography.MeasureCached(br.run.widths, s.Style, br.run.face, text, &br.run.rest)
	it := Item{Text: text, Box: k, Chain: k.Chain, Width: w, part: float32(br.run.rest - carried), space: space, soft: soft, extent: br.e.spread(s, text, br.run.extent), up: br.run.up, anchor: br.run.anchor, hyphen: hyphen}
	if n := len(br.tokens); n > 0 && br.tokens[n-1].Box == k && br.tokens[n-1].Text != "" {
		// Fonts can also bring a space closer to the letter beside it.
		if before := &br.tokens[n-1]; (soft || cut) && joined {
			before.pull = br.run.face.Kern(last, first)
			before.kern(before.pull)
		} else if space != before.space && s.FallbackTracking == 0 {
			end, _ := utf8.DecodeLastRuneInString(before.Text)
			adjust := br.run.face.Kern(end, first)
			// Drop the pair adjustment if the line trims this space.
			if collapsible {
				before.pull = adjust
			}
			before.kern(adjust)
		}
	} else if before := br.adjoining(); before != nil {
		// Browsers shape text through the edges of elements in the same font.
		end, _ := utf8.DecodeLastRuneInString(before.Text)
		before.kern(br.run.face.Kern(end, first))
	}
	if br.last == atAtomic && !space && !s.NoWrap && !strings.ContainsRune(holdsBefore, first) {
		br.part(&it.soft)
	}
	// A preserved run beginning with a space continues the gap.
	if n := br.loose; n > 0 && !space && first != ' ' && !slices.ContainsFunc(br.tokens[n:], func(t Item) bool { return t.Text != "" || t.Frag != nil }) {
		br.part(&it.soft)
	}
	br.loose = 0
	if br.lead != 0 {
		first := &it
		if br.opened > 0 {
			first = &br.tokens[len(br.tokens)-br.opened]
		}
		first.lead, br.lead = br.lead, 0
	}
	switch br.opened = 0; {
	case space:
		br.last = atSpace
	case s.LineBreak != "anywhere" && strings.ContainsRune(holdsAfter, end):
		br.last = atJoiner
	default:
		br.last = atText
	}
	if br.vertical && !br.sidewaysMode && !s.SidewaysText && !(space && unicode.Is(unicode.Mongolian, last)) && br.orient(it) {
		return
	}
	br.push(it)
}

// adjoining returns the text of another element that the run goes straight on
// from in the same font, or nil if something comes between them.
func (br *breaker) adjoining() *Item {
	for i := len(br.tokens) - 1; i >= 0; i-- {
		it := &br.tokens[i]
		switch {
		case it.Text != "":
			if it.Box == br.run.box || it.Text == zeroText || it.style() != br.run.box.Style.Style {
				return nil
			}
			return it
		case it.Frag != nil || it.Box.Kind != Inline || it.Width != 0 || it.Box.isolates():
			return nil
		}
	}
	return nil
}

// joins reports whether a line of the source that ends with one character goes on
// with the other on the next line, as Chinese and Japanese are written with no
// spaces. Korean has them.
func joins(a, b rune) bool {
	wide := func(ch rune) bool {
		switch width.LookupRune(ch).Kind() {
		case width.EastAsianWide, width.EastAsianFullwidth, width.EastAsianHalfwidth:
			return !unicode.Is(unicode.Hangul, ch)
		}
		return false
	}
	return a == linebreak.ZeroSpace || b == linebreak.ZeroSpace || wide(a) && wide(b)
}

// zeroText is the text of an item that only lets the line break after it.
const zeroText = string(linebreak.ZeroSpace)

// lastWord returns the last item, if that is a word, past the edges of inline boxes.
func lastWord(items []Item) *Item {
	for i := len(items) - 1; i >= 0; i-- {
		if it := &items[i]; it.Text != "" {
			return it
		} else if it.Frag != nil || it.Box.Kind != Inline {
			break
		}
	}
	return nil
}

// Characters that a line doesn't break before or after when a picture is next
// to them there.
const (
	joiners     = "\u00a0\u202f\u2007\u2011\u2060\ufeff\u200d\u034f\u180e\u0f08\u0f0c\u0f12"
	holdsBefore = joiners + ".,:;!?)]}/%\"'»”’…"
	holdsAfter  = joiners + "([{\"'«“‘"
)

// tabbed adds text that keeps its spaces, with each tab as an item of its own.
func (br *breaker) tabbed(text string) {
	first := true
	for part := range strings.SplitSeq(text, "\t") {
		if !first {
			br.word("\t", false)
		}
		if part != "" {
			br.word(part, first && br.last == atText && br.run.box.Style.Space == styles.Pre && br.follows(rulesOf(&br.run.box.Style.Inherited), part))
		}
		first = false
	}
}

// words adds text that can wrap at its spaces.
func (br *breaker) words(rest string) {
	whole := rest
	defer func() { br.passed += len(whole) }()
	k := br.run.box
	s := &k.Style.Inherited
	r := rulesOf(s)
	after := false // a kept space, which this can break after
	for rest != "" {
		trimmed := strings.TrimLeft(rest, " \t\n\r")
		gap := rest[:len(rest)-len(trimmed)]
		if n := len(gap) - 1; n >= 0 && gap[n] == ' ' && typography.Marked(trimmed) && (!folds(s) || br.last != atSpace) {
			// A mark on a space stays with it.
			if folds(s) {
				n = 0
			}
			gap, trimmed = gap[:n], rest[strings.LastIndexByte(rest[:len(rest)-len(trimmed)], ' '):]
		}
		if gap != "" {
			if folds(s) {
				if next, _ := utf8.DecodeRuneInString(trimmed); !strings.Contains(gap, "\n") || br.last == atSpace || !joins(br.prev, next) {
					br.word(" ", false)
				}
			} else if s.BreakSpaces && !s.NoWrap {
				for _, ch := range gap {
					br.word(string(ch), after || r.Anywhere && br.last == atText)
					after = true
				}
			} else {
				br.tabbed(gap)
			}
		}
		// It can start with a space that has a mark on it.
		end := strings.IndexAny(trimmed[min(len(trimmed), 1):], " \t\n\r") + 1
		if end == 0 {
			end = len(trimmed)
		}
		if word := trimmed[:end]; k.Style.NoWrap && end > 0 {
			soft := br.last == atText && br.follows(r, word)
			if body := strings.TrimRightFunc(word, linebreak.Separates); len(body) < len(word) {
				br.separators(body, word[len(body):], soft)
			} else {
				br.word(word, soft)
			}
		} else {
			auto := s.Hyphens == "auto" && !r.All && !r.Anywhere
			at := br.passed + len(whole) - len(trimmed)
			if _, ok := slices.BinarySearch(br.points, at); ok && auto && br.last == atText {
				// It divides between two elements.
				if it := lastWord(br.tokens); it != nil {
					it.hyphen, br.prev = true, linebreak.SoftHyphen
				}
			}
			var prior rune // what the word goes on from
			if br.last == atText {
				prior = br.prev
			}
			for start := 0; start < end; {
				size := r.Unbroken(prior, word[start:])
				prior = 0
				soft := start > 0 || after
				if !soft && br.last == atText {
					soft = br.follows(r, word)
				}
				part := word[start : start+size]
				start += size
				if body := strings.TrimRightFunc(part, linebreak.Separates); len(body) < len(part) && !s.BreakSpaces {
					br.separators(body, part[len(body):], soft)
					continue
				}
				if auto {
					br.hyphenated(part, at+start-size, soft)
					continue
				}
				br.word(part, soft)
			}
			after = after && end == 0
		}
		rest = trimmed[end:]
	}
}

// Keep non-ASCII space separators as distinct items so their advance
// can hang at a line edge without being removed from the inline box.
func (br *breaker) separators(body, tail string, soft bool) {
	if body != "" {
		br.word(body, soft)
	}
	n := len(br.tokens)
	br.word(tail, body == "" && soft)
	for i := n; i < len(br.tokens); i++ {
		br.tokens[i].hangs = true
	}
}

// follows lets the line break before a word that goes on from another element,
// if their characters allow it and what holds both elements wraps. It reports
// whether the break is before the word itself, and not before the inline boxes
// that start with it. Browsers put a control character at each end of an
// isolated element, so what is beside one isn't held together as ASCII is.
func (br *breaker) follows(r linebreak.Rules, word string) bool {
	k, isolated := br.run.box, false
	if it := lastWord(br.tokens); it != nil {
		held := map[*Box]bool{}
		for b := it.Box; b != nil; b = b.Parent {
			held[b] = true
		}
		shared := k
		for shared != nil && !held[shared] {
			isolated = isolated || shared.isolates()
			shared = shared.Parent
		}
		for b := it.Box; b != nil && b != shared; b = b.Parent {
			isolated = isolated || b.isolates()
		}
		if shared != nil {
			if shared.Style.NoWrap {
				return false
			}
			// At an inline boundary the nearest common ancestor supplies the
			// breaking rules, independent of either run's internal opportunities.
			r = rulesOf(&shared.Style.Inherited)
			if !it.Box.Style.NoWrap && !k.Style.NoWrap && (it.Box.Style.WordBreak == "break-all" || k.Style.WordBreak == "break-all") {
				r.All = true
			}
		}
	}
	first, _ := utf8.DecodeRuneInString(strings.TrimLeftFunc(word, bidi.Invisible))
	if !r.All && !r.Anywhere && !isolated && !linebreak.Hyphen(br.prev) && br.prev < utf8.RuneSelf && first < utf8.RuneSelf || !r.Between(br.prev, first) {
		return false
	}
	var soft bool
	br.part(&soft)
	return soft
}

// hyphenated adds a word in parts that a line can break between with a hyphen.
// It starts at an offset in the text of the whole block.
func (br *breaker) hyphenated(word string, at int, soft bool) {
	n, _ := slices.BinarySearch(br.points, at+1)
	from := 0
	begin := len(br.tokens)
	for ; n < len(br.points) && br.points[n] < at+len(word); n++ {
		to := br.points[n] - at
		br.word(word[from:to], soft)
		if it := lastWord(br.tokens); it != nil {
			it.hyphen = true
		}
		from, soft = to, true
	}
	br.word(word[from:], soft)
	if at == br.final {
		if it := lastWord(br.tokens[:min(len(br.tokens), begin+1)]); it != nil {
			it.final = true
		}
	}
}

// divide finds where words can be hyphenated automatically, as offsets in all
// the text of a block. A word can go on from one element into another. final is
// the start of the last word if there are others before it, or -1. As in Chrome,
// that is only divided when it starts a line.
func divide(kids []*Box) (points []int, final int) {
	type stretch struct {
		at    int
		s     *styles.Inherited // nil for a picture or line break
		solid bool              // a picture
	}
	var text strings.Builder
	var runs []stretch
	auto := false
	var gather func([]*Box)
	gather = func(kids []*Box) {
		for _, k := range kids {
			switch k.Kind {
			case Text:
				runs = append(runs, stretch{text.Len(), &k.Style.Inherited, false})
				auto = auto || k.Style.Hyphens == "auto"
				text.WriteString(k.Text)
			case Inline:
				gather(k.Children)
			case Block, Placeholder:
			default:
				// It ends a word, but takes no part in the offsets.
				runs = append(runs, stretch{text.Len(), nil, k.Kind != Break})
			}
		}
	}
	gather(kids)
	if !auto {
		return nil, -1
	}
	all := text.String()
	words, last := 0, -1
	for i := 0; i < len(runs); {
		// The text up to the next picture or line break.
		end := i + 1
		for end < len(runs) && runs[end].s != nil {
			end++
		}
		from, to := runs[i].at, len(all)
		if end < len(runs) {
			to = runs[end].at
		}
		for from < to {
			size := strings.IndexAny(all[from:to], " \t\n\r")
			if size < 0 {
				size = to - from
			}
			word := all[from : from+size]
			for start := 0; start < size; {
				for i+1 < end && runs[i+1].at <= from+start {
					i++
				}
				s := runs[i].s
				if s == nil {
					break
				}
				n := rulesOf(s).Unbroken(0, word[start:])
				words, last = words+1, from+start
				// Hyphens in the text say where to divide a word instead.
				if !strings.ContainsRune(word, linebreak.SoftHyphen) {
					for _, at := range hyphenate.WithLimits(s.Language, word[start:start+n], s.HyphenLimits) {
						points = append(points, from+start+at)
					}
				}
				start += n
			}
			from += size + 1
		}
		if i = end; end < len(runs) && runs[end].solid {
			words, last = words+1, -1
		}
	}
	if words < 2 {
		last = -1
	}
	return points, last
}

// collect flattens inline content into words, spaces, edges and atomics.
func (br *breaker) collect(kids []*Box) {
	for _, k := range kids {
		switch k.Kind {
		case Block:
			// Only a float is left among inline content.
			br.push(Item{Box: k})
			br.opened = 0
		case Break:
			br.newline(k)
		case Placeholder:
			n := len(br.tokens)
			start := len(br.breaks)
			for start > 0 && br.breaks[start-1].at == n {
				start--
			}
			br.held = append(br.held, placeholder{k.Held, n, len(br.breaks) - start})
		case Text:
			// With no soft wrapping, the first forced break is also the
			// end of ::first-line. Keep the block font for its ellipsis.
			base := k
			if s := k.Style; s.FirstLine != nil && s.NoWrap && len(br.breaks) == 0 && (s.FirstLine.Style != s.Style || len(s.FirstLine.Lines) != len(s.Lines)) {
				text, look := *k, *s
				look.Inherited = s.FirstLine.Inherited
				text.Style = &look
				k = &text
			} else if br.onFirst() {
				if look := s.FirstLined(br.lined); look != nil {
					text := *k
					text.Style = look
					k = &text
				}
			}
			br.text(k)
			next := br.passed + len(k.Text)
			br.mixed = br.mixed || bidi.Needed(k.Text)
			if br.vertical && !br.sidewaysMode && k.Style.Combine != 0 {
				br.combine(k.Text, k.Style.Combine)
			} else if icon := br.e.faces.Icon(k.Style.Inherited.Style, k.Style.Families, k.Text); icon != "" {
				br.word(icon, false)
			} else if k.Style.Space == styles.Discard {
				br.words(strings.Map(func(ch rune) rune {
					switch ch {
					case ' ', '\t', '\n', '\r':
						return -1
					}
					return ch
				}, k.Text))
			} else if k.Style.Space == styles.Normal {
				br.words(k.Text)
			} else {
				rest := k.Text
				for {
					i := strings.IndexAny(rest, "\n\u2028\u2029")
					part := rest
					if i >= 0 {
						part = rest[:i]
					}

					if k.Style.Space != styles.Pre {
						br.words(part)
					} else {
						br.tabbed(part)
					}
					if i < 0 {
						break
					}
					sep, n := utf8.DecodeRuneInString(rest[i:])
					rest = rest[i+n:]
					br.newline(nil)
					br.breaks[len(br.breaks)-1].preserved = true
					br.breaks[len(br.breaks)-1].sameParagraph = sep == '\u2028'
					if k != base {
						k = base
						br.text(k)
					}
					br.passed += n
				}
			}
			br.passed = next
			br.end()
		case Inline:
			styled := k.styled(br.onFirst())
			base := br.avail
			if br.measuring {
				base = 0
			}
			for i, m := range styled.Style.Margin {
				if m.Percent || styled.Style.Padding[i].Percent {
					br.relativeEdges = true
					break
				}
			}
			u := used(styled, base)
			inside := append(k.Chain[:len(k.Chain):len(k.Chain)], k)
			br.mixed = br.mixed || k.Style.RTL || k.Style.Bidi != ""
			first, last := k.ends()
			start, end := u.pad[first]+u.border[first], u.pad[last]+u.border[last]
			if k.noStart {
				start, u.margin[first] = 0, 0
			}
			if k.noEnd {
				end, u.margin[last] = 0, 0
			}
			bare := br.e.older && u.pad[first]+u.border[first] == 0 && u.pad[last]+u.border[last] == 0 && hollow(k)
			before := len(br.tokens)
			// The box's own rectangle leaves out its margins.
			if u.margin[first] != 0 {
				br.edge(k, k.Chain, u.margin[first], false, bare)
			}
			br.edge(k, inside, start, false, bare)
			br.opened += len(br.tokens) - before
			parent := br.parent
			br.parent = k
			br.collect(k.Children)
			br.parent, br.opened = parent, 0
			if n := len(br.breaks); n > 0 && br.breaks[n-1].at == len(br.tokens) {
				// A terminal preserved newline leaves closing decorations on the line it ends.
				if br.breaks[n-1].preserved && len(br.tokens) > before+1 {
					br.breaks[n-1].at++
				}
				br.breaks[n-1].clear = "" // Chrome ignores it at the end of an inline box.
			}
			br.edge(k, inside, end, true, bare)
			if u.margin[last] != 0 {
				br.edge(k, k.Chain, u.margin[last], true, bare)
			}
		case Atomic:
			br.atomics = true
			in := space(min(br.avail, unbounded))
			in.height = br.height
			if br.vertical {
				in.avail, in.height = br.height, br.avail
				if in.avail < 0 {
					in.avail = unbounded
				}
				if br.avail == unbounded {
					in.height = -1
				}
			} else if c := k.Style; br.measuring && !k.Replaced && (c.Width.DependsOnBase() || c.MinWidth.DependsOnBase() || c.MaxWidth.DependsOnBase()) {
				lo, hi := br.e.outer(k)
				if in.avail == 0 {
					hi = lo
				}
				u := used(k, 0)
				in.avail, in.forceW = 0, hi-u.margin[1]-u.margin[3]
			}
			f := br.e.layout(k, in)
			if k.base != nil {
				br.e.tuck(f)
			}
			total := f.Size.Y + f.Margin[0] + f.Margin[2]
			width := f.Margin[1] + f.Size.X + f.Margin[3]
			it := Item{Box: k, Frag: f, Chain: k.Chain, Width: width}
			if br.vertical {
				// Height advances along the line. Width straddles a central
				// baseline or sits above an alphabetic one.
				it.Width = total
				it.rise = br.e.verticalRise(f, br.parent.Style, width)
				it.drop = width - it.rise
			} else {
				it.rise = total
				if y, ok := f.seat(); ok {
					it.rise = f.Margin[0] + y
				}
				it.drop = total - it.rise
			}
			if (br.last == atText || br.last == atAtomic || br.parent.Style.LineBreak == "anywhere") && !br.parent.Style.NoWrap {
				br.part(&it.soft)
			}
			br.add(it)
			br.spaced, br.last, br.opened, br.beside = false, atAtomic, 0, neighbour{}
			br.lettered = false
		}
	}
}

func rulesOf(s *styles.Inherited) linebreak.Rules {
	return linebreak.New(s.Language, s.WordBreak, s.LineBreak, s.Hyphens, s.BreakSpaces)
}
