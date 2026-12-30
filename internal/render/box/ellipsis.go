package box

import (
	"cmp"
	"slices"
	"strings"
	"unicode"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/formstate"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/render/typography"
	"github.com/elsebrowser/else/internal/render/typography/bidi"
)

// Floats can bring the edge of the line inside the block.
func (l *Line) markOverflow(b *Box, start, end unit) {
	b = b.block()
	if b.Style.Ellipsis == "" {
		return
	}
	// Text fields clip at their inner edge even with overflow:visible.
	// While editing, keep the text at the caret visible.
	field := b.Control && formstate.TextField(b.Node)
	if field {
		if at, _ := state.Scrolled(b.Node, b.Style.Magnified()); at.X != 0 || b.Style.Sideways && at.Y != 0 {
			return
		}
	}
	x, y := b.Style.Clips()
	if clipped := !b.Style.Sideways && x || b.Style.Sideways && y; !field && !clipped {
		return
	}
	if n := b.Node; n != nil {
		if _, focused := state.Attr(n, state.FocusMark); focused {
			editable, set := state.Attr(n, "contenteditable")
			if field || set && !strings.EqualFold(editable, "false") {
				return
			}
		}
	}
	l.Dots = b.Style.Ellipsis
	left, right := l.span()
	if l.RTL && left < start-l.Left {
		l.Elided, l.Room = true, start-l.Left
	} else if !l.RTL && right > end-l.Left {
		l.Elided, l.Room = true, end-l.Left
	}
}

// span returns the left and right of a line's items, from its own left.
func (l *Line) span() (left, right unit) {
	for _, it := range l.Items {
		left, right = min(left, it.X), max(right, it.X+it.Width)
	}
	return left, right
}

// clampLines ends the nth line inside a fragment with an ellipsis, given the left
// and right edges of its content. It returns how many lines are left to count.
// Fragments inside can be shared with the cache, so it changes copies. What
// comes after the line is dropped if hide is set, as line-clamp asks.
func (e *engine) clampLines(f *Fragment, n int, left, right unit, hide bool, by *styles.Computed) int {
	if n <= len(f.Lines) {
		f.Lines = slices.Clone(f.Lines)
		if f.Box.Style.Balance && n <= maxBalanced && !f.vertical && len(f.Children) == 0 && len(f.Pending) == 0 {
			e.balanceClamped(f, n, left, right, by.ClampText, by.ClampBare)
		}
		l := &f.Lines[n-1]
		l.Elided, l.Room = true, right-l.Left
		if l.RTL {
			l.Room = left - l.Left
		}
		l.Clamped = hide
		if hide {
			l.Elided, l.Dots = !by.ClampBare, by.ClampText
			f.Lines = f.Lines[:n]
		}
		return 0
	}
	n -= len(f.Lines)
	for i, k := range f.Children {
		if k.Box.Out || independent(k.Box) {
			continue
		}
		kid := *k
		end, _ := e.lineEnd(k, n)
		if n = e.clampLines(&kid, n, kid.Pad[3]+kid.Border[3], kid.Size.X-kid.Pad[1]-kid.Border[1], hide, by); n == 0 {
			f.Children = slices.Clone(f.Children)
			if hide && !kid.vertical {
				kid.Size.Y = end + kid.Border[2] + kid.Pad[2]
			}
			f.Children[i] = &kid
			// Ink from a following block (notably large glyphs on a
			// short line) must not bleed back into a clipped clamp.
			if hide || by.ClipY {
				rest := f.Children[i+1:]
				f.Children = f.Children[:i+1]
				for _, later := range rest {
					if later.Box.Out {
						f.Children = append(f.Children, later)
					}
				}
			}
			return 0
		}
	}
	return n
}

// A text-overflow marker occupies a single line. Consecutive forced
// breaks behave as a single segment break, including between CJK letters.
func markerText(text string) string {
	const breaks = "\n\r\v\f\u0085\u2028\u2029"
	if !strings.ContainsAny(text, breaks) {
		return text
	}
	var out strings.Builder
	var previous rune
	pending := false
	for _, ch := range text {
		if strings.ContainsRune(breaks, ch) {
			pending = true
			continue
		}
		if pending && (!joins(previous, ch) || unicode.Is(unicode.So, previous) || unicode.Is(unicode.So, ch)) {
			out.WriteByte(' ')
		}
		pending = false
		out.WriteRune(ch)
		previous = ch
	}
	if pending {
		out.WriteByte(' ')
	}
	return out.String()
}

// The marker is an independent bidi paragraph in the line's direction.
// Order it before cutting the line so we reserve its actual visual width.
func (e *engine) marker(line Line, b *Box) ([]Item, unit) {
	text := cmp.Or(line.Dots, "…")
	if !line.Clamped {
		text = markerText(text)
	}
	text, width := e.faces.Measure(b.Style.Style, text)
	box := &Box{Kind: Text, Node: b.Node, Parent: b, Style: unnamed(b)}
	items := []Item{{Width: width, Text: text, Box: box}}
	if bidi.Needed(text) {
		box.Style.RTL, box.Style.Bidi = line.RTL, "normal"
		br := breaker{e: e, parent: box}
		br.tokens = items
		br.order()
		items = br.tokens
		reorder(items, 0)
		_, width = (&Line{Items: items}).span()
	}
	return items, width
}

// elide returns the items of a line that fit before an ellipsis, and the
// ellipsis. Only painting needs it: boxes keep the places they had.
func (e *engine) elide(line Line, b *Box) []Item {
	marker, width := e.marker(line, b)
	order := make([]int, len(line.Items))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int {
		if line.RTL {
			a, b = b, a
		}
		return cmp.Compare(line.Items[a].X, line.Items[b].X)
	})
	// Go from the start of the line to the first item that doesn't fit.
	room := func(it Item) unit { return line.Room - width - it.X }
	x := unit(0)
	if line.RTL {
		room = func(it Item) unit { return it.X + it.Width - line.Room - width }
		_, x = line.span()
	}
	var kept []int
	var part Item
	first := !line.Clamped
	for _, i := range order {
		it := line.Items[i]
		if it.Width > 0 && it.Width > room(it) {
			// The block supplies the marker's font, but hits and selection
			// belong to the content it replaces, even if no character fits.
			if !line.Clamped && it.Box != nil && it.Box.Node != nil {
				for _, m := range marker {
					m.Box.Node = it.Box.Node
					m.Box.Selected = it.Box.Selected
					m.Box.Style.Untouchable = it.Box.Style.Untouchable
				}
			}
			// What is nearest to the start of the line stays.
			if first && it.Frag != nil {
				// The first atomic inline stays, even if it must be clipped.
				kept = append(kept, i)
				x = it.X
				if !line.RTL {
					x += it.Width
				}
				break
			}
			if it = e.cut(it, room(it), it.rtl() != line.RTL, first); it.Text == "" {
				break
			}
			// A line that is clamped ends after a whole word, as it would
			// if the ellipsis were a part of it.
			if whole := line.Items[i]; line.Clamped && !line.RTL && wraps(whole) && len(it.Text) < len(whole.Text) && whole.Text[len(it.Text)] != ' ' {
				if at := strings.LastIndexByte(it.Text, ' '); at >= 0 {
					it = e.slice(whole, 0, at)
				} else if len(kept) > 0 {
					break
				}
			}
			if line.RTL {
				it.X += line.Items[i].Width - it.Width
			}
			part = it
		}
		if it.Text != "" || it.Frag != nil {
			first = false
		}
		kept = append(kept, i)
		if x = it.X; !line.RTL {
			x += it.Width
		}
		if part.Text != "" {
			break
		}
	}
	// The spaces before the ellipsis of a clamped line are left out.
	for line.Clamped && !line.RTL && len(kept) > 0 {
		last := kept[len(kept)-1]
		it := line.Items[last]
		if !wraps(it) {
			break
		}
		if part.Text != "" {
			it = part
		}
		text := strings.TrimRight(it.Text, " ")
		if len(text) == len(it.Text) || it.Text == "" {
			break
		}
		if text == "" {
			kept, part = kept[:len(kept)-1], Item{}
			x = it.X
			continue
		}
		part = e.slice(line.Items[last], 0, len(text))
		x = part.X + part.Width
		break
	}
	if line.RTL {
		x -= width
	}
	out := make([]Item, 0, len(kept)+len(marker))
	last := -1
	if part.Text != "" {
		last = kept[len(kept)-1]
	}
	slices.Sort(kept)
	for _, i := range kept {
		if i == last {
			out = append(out, part)
		} else {
			out = append(out, line.Items[i])
		}
	}
	if !line.Clamped && ((!line.RTL && x >= line.Room) || (line.RTL && x+width <= line.Room)) {
		return out
	}
	for i := range marker {
		marker[i].X += x
	}
	return append(out, marker...)
}

// wraps reports whether a line can break at the spaces of an item's text.
func wraps(it Item) bool {
	return it.Box != nil && !it.Box.Style.NoWrap && it.Box.Style.Space != styles.Pre
}

// cut shortens an item's text to what fits in some room, from its first letter
// or its last.
func (e *engine) cut(it Item, room unit, last, keepFirst bool) Item {
	text, whole := it.Text, it
	it.Text = ""
	var starts []int
	for i, part := range typography.Clusters(text) {
		if last {
			starts = append(starts, i)
			continue
		}
		some := e.slice(whole, 0, i+len(part))
		if some.Width > room && (!keepFirst || it.Text != "") {
			break
		}
		it = some
	}
	for _, i := range slices.Backward(starts) {
		some := e.slice(whole, i, len(text))
		if some.Width > room && (!keepFirst || it.Text != "") {
			break
		}
		it = some
	}
	return it
}
