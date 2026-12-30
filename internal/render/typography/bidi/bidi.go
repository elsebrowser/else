// Package bidi orders text that runs in both directions, by the Unicode
// bidirectional algorithm (UAX #9).
package bidi

import (
	"slices"

	"golang.org/x/text/unicode/bidi"
)

// The control characters that start and end a stretch of text with a direction
// of its own.
const (
	LRE, RLE, PDF, LRO, RLO = '\u202a', '\u202b', '\u202c', '\u202d', '\u202e'
	LRI, RLI, FSI, PDI      = '\u2066', '\u2067', '\u2068', '\u2069'
)

const deepest = 125

func class(r rune) bidi.Class {
	p, _ := bidi.LookupRune(r)
	return p.Class()
}

// Needed reports whether text has anything in it that doesn't run left to right.
func Needed(text string) bool {
	for i := range len(text) {
		// The first right-to-left character is U+0590, which starts with this byte.
		if text[i] < 0xd6 {
			continue
		}
		for _, r := range text[i:] {
			switch {
			case r < 0x590 || r > 0x8ff && r < 0x200e || r > 0x2069 && r < 0xfb1d || r > 0xfeff && r < 0x10800:
				continue
			}
			switch class(r) {
			case bidi.R, bidi.AL, bidi.AN, bidi.LRE, bidi.RLE, bidi.LRO, bidi.RLO, bidi.PDF, bidi.LRI, bidi.RLI, bidi.FSI, bidi.PDI:
				return true
			}
			if r == '\u200e' {
				return true
			}
		}
		return false
	}
	return false
}

// Invisible reports whether a character only changes the order of others.
func Invisible(r rune) bool {
	return r >= LRE && r <= RLO || r >= LRI && r <= PDI || r == '\u200e' || r == '\u200f' || r == '\u061c'
}

// Base returns the level of a paragraph that takes its direction from its first
// letter: 1 for right to left, and otherwise 0. found is false if it has none.
func Base(text []rune) (level uint8, found bool) {
	depth := 0
	for _, r := range text {
		switch class(r) {
		case bidi.LRI, bidi.RLI, bidi.FSI:
			depth++
		case bidi.PDI:
			if depth == 0 {
				return 0, false // the end of the isolate that this is the start of
			}
			depth--
		case bidi.L:
			if depth == 0 {
				return 0, true
			}
		case bidi.R, bidi.AL:
			if depth == 0 {
				return 1, true
			}
		}
	}
	return 0, false
}

// Levels returns the level of each character in a paragraph. Those with an odd
// one run right to left.
func Levels(text []rune, base uint8) []uint8 {
	p := paragraph{text: text, base: base, types: make([]bidi.Class, len(text)), levels: make([]uint8, len(text)), match: make([]int, len(text))}
	for i, r := range text {
		p.types[i] = class(r)
	}
	written := slices.Clone(p.types)
	p.pair()
	p.embed()
	for _, s := range p.sequences(written) {
		p.resolve(s)
	}
	// What was left out goes with the character before it. White space at the
	// end, or before a tab, keeps to the paragraph.
	trailing := true
	for i := range text {
		if removed(written[i]) {
			p.levels[i] = base
			if i > 0 {
				p.levels[i] = p.levels[i-1]
			}
		}
	}
	for i := len(text) - 1; i >= 0; i-- {
		switch t := written[i]; {
		case t == bidi.B || t == bidi.S:
			p.levels[i], trailing = base, true
		case t == bidi.WS || t == bidi.LRI || t == bidi.RLI || t == bidi.FSI || t == bidi.PDI || removed(t):
			if trailing {
				p.levels[i] = base
			}
		default:
			trailing = false
		}
	}
	return p.levels
}

// Order returns the order from left to right of pieces with the given levels.
func Order(levels []uint8) []int {
	order := make([]int, len(levels))
	highest, lowest := uint8(0), uint8(255)
	for i, l := range levels {
		order[i] = i
		highest = max(highest, l)
		if l&1 == 1 {
			lowest = min(lowest, l)
		}
	}
	for level := highest; level >= lowest && level > 0; level-- {
		for i := 0; i < len(levels); i++ {
			if levels[i] < level {
				continue
			}
			end := i + 1
			for end < len(levels) && levels[end] >= level {
				end++
			}
			slices.Reverse(order[i:end])
			i = end
		}
	}
	return order
}

type paragraph struct {
	text   []rune
	base   uint8
	types  []bidi.Class
	levels []uint8
	match  []int // the other end of an isolate, or -1
}

// removed reports whether a character takes no part once embeddings are known.
func removed(c bidi.Class) bool {
	switch c {
	case bidi.LRE, bidi.RLE, bidi.LRO, bidi.RLO, bidi.PDF, bidi.BN:
		return true
	}
	return false
}

func opens(c bidi.Class) bool { return c == bidi.LRI || c == bidi.RLI || c == bidi.FSI }

// pair matches the starts and ends of isolates (BD9).
func (p *paragraph) pair() {
	var open []int
	for i, t := range p.types {
		p.match[i] = -1
		if opens(t) {
			open = append(open, i)
		} else if t == bidi.PDI && len(open) > 0 {
			start := open[len(open)-1]
			open = open[:len(open)-1]
			p.match[i], p.match[start] = start, i
		}
	}
}

// isolateRTL finds the first strong letter outside nested isolates.
// The matching positions let us skip each nested isolate in one step.
func (p *paragraph) isolateRTL(start int) bool {
	for i := start + 1; i < len(p.types); i++ {
		switch p.types[i] {
		case bidi.R, bidi.AL:
			return true
		case bidi.L, bidi.PDI:
			return false
		case bidi.LRI, bidi.RLI, bidi.FSI:
			if p.match[i] < 0 {
				return false
			}
			i = p.match[i]
		}
	}
	return false
}

// embed finds the level of each embedding (X1 to X8).
func (p *paragraph) embed() {
	type entry struct {
		level    uint8
		override bidi.Class // ON for none
		isolate  bool
	}
	stack := []entry{{p.base, bidi.ON, false}}
	badIsolates, badEmbeddings, isolates := 0, 0, 0
	for i, t := range p.types {
		top := stack[len(stack)-1]
		next := func(rtl bool) uint8 {
			if rtl {
				return (top.level + 1) | 1
			}
			return (top.level + 2) &^ 1
		}
		switch t {
		case bidi.LRE, bidi.RLE, bidi.LRO, bidi.RLO:
			level := next(t == bidi.RLE || t == bidi.RLO)
			if level <= deepest && badIsolates == 0 && badEmbeddings == 0 {
				override := bidi.ON
				switch t {
				case bidi.LRO:
					override = bidi.L
				case bidi.RLO:
					override = bidi.R
				}
				stack = append(stack, entry{level, override, false})
			} else if badIsolates == 0 {
				badEmbeddings++
			}
		case bidi.LRI, bidi.RLI, bidi.FSI:
			p.levels[i] = top.level
			if top.override != bidi.ON {
				p.types[i] = top.override
			}
			rtl := t == bidi.RLI
			if t == bidi.FSI && badIsolates == 0 && badEmbeddings == 0 && min(next(true), next(false)) <= deepest {
				rtl = p.isolateRTL(i)
			}
			if level := next(rtl); level <= deepest && badIsolates == 0 && badEmbeddings == 0 {
				isolates++
				stack = append(stack, entry{level, bidi.ON, true})
			} else {
				badIsolates++
			}
		case bidi.PDI:
			if badIsolates > 0 {
				badIsolates--
			} else if isolates > 0 {
				badEmbeddings = 0
				for !stack[len(stack)-1].isolate {
					stack = stack[:len(stack)-1]
				}
				stack = stack[:len(stack)-1]
				isolates--
			}
			top = stack[len(stack)-1]
			p.levels[i] = top.level
			if top.override != bidi.ON {
				p.types[i] = top.override
			}
		case bidi.PDF:
			if badIsolates > 0 {
				continue
			}
			if badEmbeddings > 0 {
				badEmbeddings--
			} else if !top.isolate && len(stack) > 1 {
				stack = stack[:len(stack)-1]
			}
		case bidi.B:
			p.levels[i] = p.base
		case bidi.BN:
		default:
			p.levels[i] = top.level
			if top.override != bidi.ON {
				p.types[i] = top.override
			}
		}
	}
}

// sequence is a stretch of text at one level, which goes on past any isolates
// in it, with the directions of what is on either side.
type sequence struct {
	at         []int
	start, end bidi.Class
}

// sequences splits the paragraph into isolating run sequences (X10).
func (p *paragraph) sequences(written []bidi.Class) []sequence {
	runs, run := [][]int{}, map[int]int{} // run has the number of the run each one starts
	for i, t := range written {
		if removed(t) {
			continue
		}
		if len(runs) == 0 || p.levels[runs[len(runs)-1][0]] != p.levels[i] {
			run[i] = len(runs)
			runs = append(runs, nil)
		}
		runs[len(runs)-1] = append(runs[len(runs)-1], i)
	}
	// The nearest kept character on each side is in the adjacent run.
	side := func(k int, level uint8) bidi.Class {
		near := p.base
		if k >= 0 && k < len(runs) {
			near = p.levels[runs[k][0]]
		}
		if max(near, level)&1 == 1 {
			return bidi.R
		}
		return bidi.L
	}
	var out []sequence
	for first, r := range runs {
		if written[r[0]] == bidi.PDI && p.match[r[0]] >= 0 {
			continue // it goes on from an earlier run
		}
		at := r
		end := first
		last := at[len(at)-1]
		for opens(written[last]) && p.match[last] >= 0 {
			n, ok := run[p.match[last]]
			if !ok {
				break
			}
			end = n
			at = append(at, runs[n]...)
			last = at[len(at)-1]
		}
		level := p.levels[at[0]]
		s := sequence{at: at, start: side(first-1, level), end: side(end+1, level)}
		if opens(written[last]) {
			s.end = side(-1, level)
		}
		out = append(out, s)
	}
	return out
}

// strong is the direction that a neutral character sees in another.
func strong(c bidi.Class) bidi.Class {
	switch c {
	case bidi.L:
		return bidi.L
	case bidi.R, bidi.EN, bidi.AN, bidi.AL:
		return bidi.R
	}
	return bidi.ON
}

// resolve settles the weak and neutral characters of a sequence, and then the
// levels (W1 to W7, N0 to N2, I1 and I2).
func (p *paragraph) resolve(s sequence) {
	n := len(s.at)
	t := make([]bidi.Class, n)
	for i, at := range s.at {
		t[i] = p.types[at]
	}
	before, letter := s.start, s.start
	for i := range t {
		if t[i] == bidi.NSM {
			t[i] = before
			if opens(before) || before == bidi.PDI {
				t[i] = bidi.ON
			}
		}
		before = t[i]
		switch t[i] {
		case bidi.L, bidi.R, bidi.AL:
			letter = t[i]
		case bidi.EN:
			if letter == bidi.AL {
				t[i] = bidi.AN
			}
		}
	}
	for i := range t {
		if t[i] == bidi.AL {
			t[i] = bidi.R
		}
	}
	for i := 1; i < n-1; i++ {
		if (t[i] == bidi.ES || t[i] == bidi.CS) && t[i-1] == bidi.EN && t[i+1] == bidi.EN {
			t[i] = bidi.EN
		} else if t[i] == bidi.CS && t[i-1] == bidi.AN && t[i+1] == bidi.AN {
			t[i] = bidi.AN
		}
	}
	for i := 0; i < n; i++ {
		if t[i] != bidi.ET {
			continue
		}
		end := i
		for end < n && t[end] == bidi.ET {
			end++
		}
		if i > 0 && t[i-1] == bidi.EN || end < n && t[end] == bidi.EN {
			for k := i; k < end; k++ {
				t[k] = bidi.EN
			}
		}
		i = end - 1
	}
	letter = s.start
	for i := range t {
		switch t[i] {
		case bidi.ES, bidi.ET, bidi.CS:
			t[i] = bidi.ON
		case bidi.L, bidi.R:
			letter = t[i]
		case bidi.EN:
			if letter == bidi.L {
				t[i] = bidi.L
			}
		}
	}
	level := p.levels[s.at[0]]
	own := bidi.L
	if level&1 == 1 {
		own = bidi.R
	}
	p.brackets(s, t, own)
	for i := 0; i < n; i++ {
		if strong(t[i]) != bidi.ON {
			continue
		}
		end := i
		for end < n && strong(t[end]) == bidi.ON {
			end++
		}
		left, right := s.start, s.end
		if i > 0 {
			left = strong(t[i-1])
		}
		if end < n {
			right = strong(t[end])
		}
		if left != right {
			left = own
		}
		for k := i; k < end; k++ {
			t[k] = left
		}
		i = end - 1
	}
	for i, at := range s.at {
		switch {
		case level&1 == 0 && t[i] == bidi.R:
			p.levels[at] = level + 1
		case level&1 == 0 && (t[i] == bidi.AN || t[i] == bidi.EN):
			p.levels[at] = level + 2
		case level&1 == 1 && t[i] != bidi.R:
			p.levels[at] = level + 1
		}
	}
}

// bracket returns the bracket that closes a pair, and which end of it r is.
func bracket(r rune) (close rune, opening, ok bool) {
	c, _ := bidi.LookupRune(r)
	if !c.IsBracket() {
		return 0, false, false
	}
	if close = r; c.IsOpeningBracket() {
		close, opening = Mirror(r), true
	}
	if close == '\u232a' {
		close = '\u3009' // the same character
	}
	return close, opening, true
}

// brackets gives both ends of a pair of brackets the direction of what is
// inside them, or around them (N0).
func (p *paragraph) brackets(s sequence, t []bidi.Class, own bidi.Class) {
	type opened struct {
		at    int
		close rune
	}
	var open []opened
	var pairs [][2]int
	for i, at := range s.at {
		if t[i] != bidi.ON {
			continue
		}
		close, opening, ok := bracket(p.text[at])
		if !ok {
			continue
		}
		if opening {
			if len(open) == 63 {
				break
			}
			open = append(open, opened{i, close})
			continue
		}
		for k := len(open) - 1; k >= 0; k-- {
			if open[k].close == close {
				pairs = append(pairs, [2]int{open[k].at, i})
				open = open[:k]
				break
			}
		}
	}
	slices.SortFunc(pairs, func(a, b [2]int) int { return a[0] - b[0] })
	for _, pair := range pairs {
		found, other := false, false
		for _, c := range t[pair[0]+1 : pair[1]] {
			if d := strong(c); d == own {
				found = true
				break
			} else if d != bidi.ON {
				other = true
			}
		}
		set := own
		if !found {
			if !other {
				continue
			}
			around := s.start
			for k := pair[0] - 1; k >= 0; k-- {
				if d := strong(t[k]); d != bidi.ON {
					around = d
					break
				}
			}
			if around != own {
				set = around
			}
		}
		for _, k := range pair {
			t[k] = set
			// Marks on a bracket go with it.
			for k++; k < len(t) && class(p.text[s.at[k]]) == bidi.NSM; k++ {
				t[k] = set
			}
		}
	}
}

// pairs are the other characters that turn round, in twos.
var mirrors = func() map[rune]rune {
	out := map[rune]rune{}
	pairs := []rune("<>«»‹›≤≥≦≧≨≩≪≫≮≯≰≱≲≳≴≵≶≷≸≹≺≻≼≽≾≿⊀⊁⊂⊃⊄⊅⊆⊇⊈⊉⊊⊋⊏⊐⊑⊒⊢⊣⊰⊱⊲⊳⊴⊵⊶⊷⋉⋊⋋⋌⋐⋑⋖⋗⋘⋙⋚⋛⋜⋝⋞⋟⋠⋡⋢⋣⋤⋥⋦⋧⋨⋩⋪⋫⋬⋭⋰⋱∈∋∉∌∊∍∼∽≃⋍≔≕≒≓⟨⟩⟪⟫⩽⩾⪯⪰")
	for i := 0; i < len(pairs); i += 2 {
		out[pairs[i]], out[pairs[i+1]] = pairs[i+1], pairs[i]
	}
	return out
}()

// Mirror returns the character that is drawn for one in right-to-left text.
func Mirror(r rune) rune {
	if r < '(' {
		return r
	}
	if m, ok := mirrors[r]; ok {
		return m
	}
	if p, _ := bidi.LookupRune(r); p.IsBracket() {
		for _, m := range bidi.ReverseString(string(r)) {
			return m
		}
	}
	return r
}

// RightToLeft reports whether a letter is of a script written right to left.
func RightToLeft(r rune) bool {
	c := class(r)
	return c == bidi.R || c == bidi.AL
}
