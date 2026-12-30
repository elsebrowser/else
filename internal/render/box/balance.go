package box

import "math"

// maxBalanced is the most lines that text-wrap: balance evens out.
const maxBalanced = 6

// spotted is a place where a line can start: the item there, and where its
// word would start and end if everything were on one line.
type spotted struct {
	n          int
	from, to   unit
	firstExtra unit // additional advance through this word in ::first-line
	forced     bool // a line has to start here
	line       int  // the line it is on when each takes all that fits
}

// breakBalanced breaks a block's lines, evening out short text that asks for
// it, or its last lines if it asks to be pretty, without adding any.
func (e *engine) breakBalanced(b *Box, w unit, room *shape) text {
	before := len(room.ctx.floats.list)
	out := e.breakLines(b, w, room)
	if n := b.Style.Clamped(); n > 0 && n < len(out.lines) {
		return out
	}
	pretty := b.Style.WrapStyle == "pretty" && (b.Style.LineClamp == 0 || len(out.lines) <= b.Style.LineClamp)
	if n := len(out.lines); !pretty && !b.Style.Balance || n < 2 || out.widest > w || pretty && len(room.ctx.floats.list) > 0 {
		return out
	}
	even := *room
	if pretty {
		even.starts = lastLines(out.spots, w, b.Style.Size)
	} else {
		widths := make([]unit, len(out.lines))
		for i, line := range out.lines {
			_, widths[i] = room.at(line.Top, line.Height)
		}
		even.starts = balanceParagraphs(out.spots, widths, w, b.Style.OverflowWrap == "anywhere")
	}
	if even.starts == nil {
		return out
	}
	// Inline floats are placed again when replaying the chosen breaks.
	room.ctx.floats.list = room.ctx.floats.list[:before]
	return e.breakLines(b, w, &even)
}

// Forced breaks separate paragraphs. Keep the original line count of
// each, including those too long to balance, on the second pass.
func balanceParagraphs(spots []spotted, widths []unit, width unit, anywhere bool) []int {
	var starts []int
	changed := false
	for len(spots) > 0 {
		end := 1
		for end < len(spots) && !spots[end].forced {
			end++
		}
		first, last := spots[0].line, len(widths)-1
		// The first pass stops collecting after maxBalanced lines.
		if end < len(spots) {
			last = spots[end].line - 1
		}
		if last >= len(widths) || last-first >= maxBalanced {
			return nil
		}
		if last > first {
			part := spots[:end]
			breaks := balanceWords(part, widths[first:last+1], width, anywhere)
			if breaks == nil {
				return nil
			}
			starts = append(starts, breaks...)
			changed = true
		}
		spots = spots[end:]
	}
	if !changed {
		return nil
	}
	return starts
}

// balance chooses where the lines of some text start, as Chrome does: it
// makes the squares of the space left on each line add up to the least, at a
// high cost for leaving the last word alone. A paragraph with too few places to
// break keeps the lines it has.
func balance(spots []spotted, widths []unit, width unit) []int {
	return balanceWords(spots, widths, width, false)
}

func balanceWords(spots []spotted, widths []unit, width unit, anywhere bool) []int {
	lines := len(widths)
	type choice struct {
		cost float64
		from int // the spot that starts the last line
	}
	never := math.Inf(1)
	// best[i][k] puts the first i spots on k lines.
	best := make([][]choice, len(spots)+1)
	for i := range best {
		best[i] = make([]choice, lines+1)
		for k := range best[i] {
			best[i][k].cost = never
		}
	}
	best[0][0].cost = 0
	short := make([]bool, len(spots)) // in a paragraph that is left as it is
	for first := 0; first < len(spots); {
		end := first + 1
		for end < len(spots) && !spots[end].forced {
			end++
		}
		for i := first; i < end; i++ {
			short[i] = !anywhere && end-first < minPlaces
		}
		first = end
	}
	for end := 1; end <= len(spots); end++ {
		last := end == len(spots) || spots[end].forced
		for from := end - 1; from >= 0; from-- {
			left := width - (spots[end-1].to - spots[from].from)
			if from == 0 {
				left = width - spots[end-1].to - spots[end-1].firstExtra // with any indent
			}
			if left < 0 {
				break
			}
			if short[from] && from > 0 && !spots[from].forced && spots[from].line == spots[from-1].line {
				continue
			}
			for k := range lines {
				remaining := left - (width - widths[k])
				if remaining < 0 {
					continue
				}
				// When ::first-line has different spacing the total width
				// changes with the break. Compare the two lines directly.
				cost := pixels(remaining) * pixels(remaining)
				if lines == 2 && k == 1 && from > 0 && spots[len(spots)-1].firstExtra != 0 {
					first := widths[0] - spots[from-1].to - spots[from-1].firstExtra
					delta := pixels(remaining - first)
					cost = delta*delta/2 - pixels(first)*pixels(first)
				}
				if (last || widths[k] < width) && from == end-1 && from > 0 && !spots[from].forced {
					cost += orphan
				}
				if c := best[from][k].cost + cost; c < best[end][k+1].cost {
					best[end][k+1] = choice{c, from}
				}
			}
			if spots[from].forced {
				break
			}
		}
	}
	if math.IsInf(best[len(spots)][lines].cost, 1) {
		return nil
	}
	starts := make([]int, 0, lines)
	for end, k := len(spots), lines; k > 0; k-- {
		end = best[end][k].from
		starts = append(starts, spots[end].n)
	}
	return starts
}

// Chrome's cost for leaving the last word of a paragraph alone, and the fewest
// words that it breaks again.
const (
	orphan    = 10000
	minPlaces = 4
)

// maxPretty is the most lines at the end of a paragraph that text-wrap: pretty
// breaks again.
const maxPretty = 4

// lastLines chooses where lines start for text-wrap: pretty, as Chrome does.
// Only a paragraph that ends with a word on its own, under a third of the
// width, is changed. Its last lines are broken where the squares of the space
// left on them add up to the least, at a high cost for leaving the word alone.
// It returns nil if nothing changes.
func lastLines(spots []spotted, width unit, size float64) []int {
	var starts []int // of every line, as indices of spots
	changed := false
	for first := 0; first < len(spots); {
		from, end := len(starts), first
		for ; end < len(spots) && (end == first || !spots[end].forced); end++ {
			if spots[end].to-spots[end].from > width {
				return nil // a word broken over several lines
			}
			if end == first || spots[end].line != spots[end-1].line {
				starts = append(starts, end)
			}
		}
		first = end
		last := starts[len(starts)-1]
		if len(starts)-from < 2 || last != end-1 || spots[last].to-spots[last].from >= width/3 {
			continue
		}
		from = max(from, len(starts)-maxPretty)
		begin := starts[from]
		if end-begin < minPlaces {
			continue
		}
		type choice struct {
			cost        float64
			from, lines int
		}
		best := make([]choice, end-begin+1)
		for i := 1; i < len(best); i++ {
			best[i].cost = math.Inf(1)
			for k := i - 1; k >= 0; k-- {
				left := width - (spots[begin+i-1].to - spots[begin+k].from)
				if begin+k == 0 {
					left = width - spots[i-1].to // with any indent
				}
				if left < 0 {
					break
				}
				cost := best[k].cost + 4*pixels(width)*size
				if begin+i < end {
					cost += pixels(left) * pixels(left)
				} else if k == i-1 {
					cost += 5 * orphan // it counts this five times over
				}
				if cost < best[i].cost {
					best[i] = choice{cost, k, best[k].lines + 1}
				}
			}
		}
		if best[len(best)-1].lines != len(starts)-from {
			continue
		}
		for i, k := best[len(best)-1].from, len(starts)-1; k > from; i, k = best[i].from, k-1 {
			changed = changed || starts[k] != begin+i
			starts[k] = begin + i
		}
	}
	if !changed {
		return nil
	}
	for i, n := range starts {
		starts[i] = spots[n].n
	}
	return starts
}

// balanceClamped chooses breaks for just the visible words, reserving the
// marker on the last line. Only the ancestor doing the clamping knows the
// remaining line count when the paragraph follows another block.
func (e *engine) balanceClamped(f *Fragment, n int, left, right unit, dots string, bare bool) {
	b, w := f.Box, right-left
	room := shape{ctx: context{floats: &floats{}}, width: w, height: -1, rtl: b.Style.RTL}
	out := e.breakLines(b, w, &room)
	if len(out.lines) < n || len(out.spots) == 0 || len(out.floats) != 0 {
		return
	}
	var marker unit
	if !bare {
		_, marker = e.marker(Line{Dots: dots, Clamped: true}, b)
	}
	widths := make([]unit, n)
	for i := range widths {
		widths[i] = w
	}
	widths[n-1] -= marker
	spots := out.spots
	for len(spots) > 0 && spots[len(spots)-1].line >= n {
		spots = spots[:len(spots)-1]
	}
	count := len(spots)
	for count > 0 && spots[count-1].line == n-1 {
		count--
	}
	if count == len(spots) {
		return
	}
	for len(spots) > count && spots[len(spots)-1].to-spots[count].from > widths[n-1] {
		spots = spots[:len(spots)-1]
	}
	room.starts = balance(spots, widths, w)
	if room.starts == nil {
		// An unbreakable word can leave only the ellipsis on the last line.
		if len(spots) == count {
			out.lines[n-1].Items = nil
		}
	} else {
		if len(spots) < len(out.spots) {
			room.starts = append(room.starts, out.spots[len(spots)].n)
		}
		out = e.breakLines(b, w, &room)
	}
	if len(out.lines) < n {
		return
	}
	for i := range n {
		if out.lines[i].Height != f.Lines[i].Height {
			return
		}
		out.lines[i].Left += left
		out.lines[i].Top = f.Lines[i].Top
	}
	copy(f.Lines, out.lines[:n])
	f.Inlines = e.inlineRects(f.Lines, w, -1, false)
}
