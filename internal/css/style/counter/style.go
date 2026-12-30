// Package counter formats CSS counters using built-in and author-defined styles.
// The cascade supplies the lookup for each document or shadow tree.
package counter

import (
	"slices"
	"strconv"
	"strings"

	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/render/typography"

	"golang.org/x/net/html"
)

// Style is a predefined counter style or an @counter-style rule.
// https://drafts.csswg.org/css-counter-styles-3/
type Style struct {
	Tree       *html.Node
	system     string // numeric if empty
	extends    string
	first      int // of a fixed system
	symbols    []string
	additive   []weighted
	negative   [2]string
	prefix     string
	suffix     string
	ranges     [][2]int // the system's own if nil
	pad        int
	padding    string
	fallback   string
	write      func(int) string // for a style no system describes
	described  map[string]bool  // the descriptors a rule has, for extends
	Layer      int
	predefined bool
}

type weighted struct {
	weight int
	symbol string
}

const (
	// Longer counters than this are written in the fallback style.
	maxCounterSymbols = 200
	// A longer symbol is cut to this many bytes.
	maxCounterSymbol = 64
	MaxSymbolsBytes  = maxCounterSymbols * maxCounterSymbol
)

var fixedStyles = []string{"decimal", "disc", "square", "circle", "disclosure-open", "disclosure-closed"}

func Fixed(name string) bool        { return slices.Contains(fixedStyles, name) }
func Predefined(name string) *Style { return predefinedStyles[name] }

// Lookup resolves names in the scope that declared a counter style.
type Lookup func(name string, tree *html.Node) *Style

// Direction determines the orientation of disclosure markers.
type Direction struct{ Sideways, RTL, BottomUp, VerticalRL bool }

// Format writes a number in the style a counter() or a marker names, with
// what goes before and after it in a marker.
func (lookup Lookup) Format(v int, kind string, tree *html.Node, flow Direction) (text, prefix, suffix string) {
	if syntax.ASCIILower(kind) == "none" {
		return "", "", ""
	}
	var s *Style
	if args, ok := strings.CutPrefix(syntax.ASCIILower(kind), "symbols("); ok {
		s = symbolsStyle(kind[len(kind)-len(args) : len(kind)-1])
	} else {
		s = lookup(kind, tree)
	}
	if s == nil {
		s = predefinedStyles["decimal"]
	}
	s = lookup.extended(s, 0)
	prefix, suffix = s.prefix, s.suffix
	for range 20 { // styles can fall back to each other
		if text, ok := s.represent(v); ok {
			if s.predefined && s.system == "cyclic" && len(s.symbols) == 1 {
				if s.symbols[0] == "▸" {
					if flow.Sideways {
						text = "▾"
						if flow.RTL != flow.BottomUp {
							text = "▴"
						}
					} else if flow.RTL {
						text = "◂"
					}
				} else if s.symbols[0] == "▾" && flow.Sideways {
					text = "▸"
					if flow.VerticalRL {
						text = "◂"
					}
				}
			}
			return text, prefix, suffix
		}
		next := lookup(s.fallback, s.Tree)
		if next == nil {
			break
		}
		s = lookup.extended(next, 0)
	}
	return strconv.Itoa(v), prefix, suffix
}

// extended fills in a style from the one that it extends.
func (lookup Lookup) extended(s *Style, depth int) *Style {
	if s.system != "extends" {
		return s
	}
	base := lookup(s.extends, s.Tree)
	// Styles that extend each other in a circle all extend decimal.
	for next, steps := base, 0; next != nil && next.system == "extends" && steps < 20; steps++ {
		if next == s {
			base = nil
			break
		}
		next = lookup(next.extends, next.Tree)
	}
	if base == nil || depth > 20 {
		base = predefinedStyles["decimal"]
	}
	out := *lookup.extended(base, depth+1)
	if s.described["fallback"] {
		out.Tree = s.Tree
	}
	for name, set := range map[string]func(){
		"negative": func() { out.negative = s.negative },
		"prefix":   func() { out.prefix = s.prefix },
		"suffix":   func() { out.suffix = s.suffix },
		"range": func() {
			if out.ranges = s.ranges; s.ranges == nil {
				out.ranges = [][2]int{out.reach()}
			}
		},
		"pad":      func() { out.pad, out.padding = s.pad, s.padding },
		"fallback": func() { out.fallback = s.fallback },
	} {
		if s.described[name] {
			set()
		}
	}
	return &out
}

const endless = 1<<31 - 1

// reach is the range of numbers that a system can write.
func (s *Style) reach() [2]int {
	switch s.system {
	case "alphabetic", "symbolic":
		return [2]int{1, endless}
	case "additive":
		if s.write == nil {
			return [2]int{0, endless}
		}
	}
	return [2]int{-endless - 1, endless}
}

// represent writes a number, if it is in the range of the style.
func (s *Style) represent(v int) (string, bool) {
	ranges := s.ranges
	if ranges == nil {
		ranges = [][2]int{s.reach()}
	}
	if !slices.ContainsFunc(ranges, func(r [2]int) bool { return v >= r[0] && v <= r[1] }) {
		return "", false
	}
	signed := v < 0 && s.system != "cyclic" && s.system != "fixed"
	if signed {
		v = -v
	}
	text, ok := s.digits(v)
	if !ok {
		return "", false
	}
	if s.pad > 0 {
		long := 0
		for range typography.Clusters(text) {
			long++
		}
		if signed {
			for range typography.Clusters(s.negative[0] + s.negative[1]) {
				long++
			}
		}
		if s.pad > maxCounterSymbols {
			return "", false
		}
		text = strings.Repeat(s.padding, max(0, s.pad-long)) + text
	}
	if signed {
		text = s.negative[0] + text + s.negative[1]
	}
	return text, true
}

func (s *Style) digits(v int) (string, bool) {
	if s.write != nil {
		return s.write(v), true
	}
	count := len(s.symbols)
	switch s.system {
	case "cyclic":
		return s.symbols[((v-1)%count+count)%count], true
	case "fixed":
		if at := v - s.first; at >= 0 && at < count {
			return s.symbols[at], true
		}
		return "", false
	case "symbolic":
		times := (v + count - 1) / count
		if v == 0 || times > maxCounterSymbols {
			return "", v == 0
		}
		return strings.Repeat(s.symbols[(v-1)%count], times), true
	case "alphabetic":
		text := ""
		for ; v > 0; v = (v - 1) / count {
			text = s.symbols[(v-1)%count] + text
		}
		return text, true
	case "additive":
		var out strings.Builder
		for _, w := range s.additive {
			if w.weight == 0 {
				if v == 0 && out.Len() == 0 {
					return w.symbol, true
				}
				continue
			}
			times := v / w.weight
			if times < 0 || times > maxCounterSymbols {
				return "", false
			}
			out.WriteString(strings.Repeat(w.symbol, times))
			v -= times * w.weight
		}
		return out.String(), v == 0 && out.Len() > 0
	}
	text := ""
	for first := true; v > 0 || first; v, first = v/count, false {
		text = s.symbols[v%count] + text
	}
	return text, true
}

// Parse reads an @counter-style rule, or returns nil for one that
// is not valid.
func Parse(declarations []parser.Declaration, descriptor func(rule, name, value string) (string, bool), wholeNumber func(string) (int, bool)) *Style {
	s := &Style{system: "symbolic", negative: [2]string{"-", ""}, suffix: ". ", fallback: "decimal", described: map[string]bool{}}
	for _, d := range declarations {
		value, ok := descriptor("@counter-style", d.Name, d.Value)
		if !ok {
			continue
		}
		words := syntax.SplitValues(value, false)
		s.described[d.Name] = true
		switch d.Name {
		case "system":
			s.system, s.first, s.extends = words[0], 1, ""
			if len(words) > 1 {
				if s.system == "extends" {
					s.extends, _ = syntax.IdentPrefix(words[1])
				} else {
					s.first, _ = wholeNumber(words[1])
				}
			}
		case "symbols":
			s.symbols = s.symbols[:0]
			for _, w := range words {
				s.symbols = append(s.symbols, symbolText(w))
			}
		case "additive-symbols":
			s.additive = s.additive[:0]
			for _, pair := range syntax.SelectorList(value) {
				if two := syntax.SplitValues(pair, false); len(two) == 2 {
					// A weight counts how often its symbol is written, so is never negative.
					if weight, _ := wholeNumber(two[0]); weight >= 0 {
						s.additive = append(s.additive, weighted{weight, symbolText(two[1])})
					}
				}
			}
		case "negative":
			s.negative = [2]string{symbolText(words[0])}
			if len(words) > 1 {
				s.negative[1] = symbolText(words[1])
			}
		case "prefix":
			s.prefix = symbolText(value)
		case "suffix":
			s.suffix = symbolText(value)
		case "range":
			s.ranges = nil
			for _, part := range syntax.SelectorList(value) {
				ends := syntax.SplitValues(part, false)
				if len(ends) != 2 {
					break // auto
				}
				reach := [2]int{-endless - 1, endless}
				for i, end := range ends {
					if n, ok := wholeNumber(end); ok {
						reach[i] = n
					}
				}
				s.ranges = append(s.ranges, reach)
			}
		case "pad":
			s.pad, _ = wholeNumber(words[0])
			s.padding = symbolText(words[1])
		case "fallback":
			s.fallback, _ = syntax.IdentPrefix(value)
		}
	}
	valid := false
	switch s.system {
	case "alphabetic", "numeric":
		valid = len(s.symbols) >= 2
	case "additive":
		valid = len(s.additive) > 0
	case "extends":
		valid = !s.described["symbols"] && !s.described["additive-symbols"]
	default:
		valid = len(s.symbols) > 0
	}
	if !valid {
		return nil
	}
	return s
}

// symbolText reads a symbol, which is a string or a name.
func symbolText(w string) string {
	text, _ := syntax.IdentPrefix(w)
	if w != "" && (w[0] == '"' || w[0] == '\'') {
		text, _, _ = syntax.Quoted(w)
	}
	// A symbol is a letter or a few, and a counter may write it many times.
	if len(text) > maxCounterSymbol {
		text = strings.ToValidUTF8(text[:maxCounterSymbol], "")
	}
	return text
}

// symbolsStyle reads the arguments of symbols().
func symbolsStyle(args string) *Style {
	// Every element that uses the style reads it again.
	if len(args) > MaxSymbolsBytes {
		return nil
	}
	s := &Style{system: "symbolic", first: 1, suffix: " ", negative: [2]string{"-", ""}, fallback: "decimal"}
	for i, w := range syntax.SplitValues(args, false) {
		if i == 0 && w[0] != '"' && w[0] != '\'' {
			s.system = syntax.ASCIILower(w)
			continue
		}
		s.symbols = append(s.symbols, symbolText(w))
	}
	if len(s.symbols) == 0 {
		return nil
	}
	return s
}
