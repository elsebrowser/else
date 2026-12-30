// Package media evaluates CSS media and container queries.
package media

import (
	"strings"
	"sync/atomic"

	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"
)

// InitialFontUnit measures font-relative media lengths in the initial style.
var InitialFontUnit func(string) (float64, bool)

// Match reports whether a media query list matches a screen of the given
// width. A negative width checks eligibility before layout knows the
// viewport, when every size condition may yet hold.
func Match(query string, width int) bool { return MatchSize(query, width, 0) }

// MatchSize also takes the viewport height. Without one the viewport is
// assumed to be a landscape window.
func MatchSize(query string, width, height int) bool {
	return MatchScheme(query, width, height, false)
}

// MatchScheme also takes whether the page prefers a dark colour scheme.
func MatchScheme(query string, width, height int, dark bool) bool {
	if strings.TrimSpace(query) == "" {
		return true
	}
	if height <= 0 {
		height = width * 3 / 4
	}
	m := media{dark: dark, length: func(unit string) (float64, bool) {
		if InitialFontUnit != nil {
			if size, ok := InitialFontUnit(unit); ok {
				return size, true
			}
		}
		return value.RelativeLength(unit, 16, 16, width, height)
	}, width: float64(width), height: float64(height), unsized: width < 0}
	for _, option := range syntax.SplitValues(syntax.ASCIILower(query), true) {
		if m.query(syntax.Words(option)) >= mediaMaybe {
			return true
		}
	}
	return false
}

// Results in rising order of truth. An unknown feature stays unknown when
// negated, and a size is only possibly matched before the viewport is known.
const (
	mediaInvalid = iota - 1
	mediaFalse
	mediaUnknown
	mediaMaybe
	mediaTrue
)

type media struct {
	width, height float64
	unsized, dark bool
	length        func(unit string) (float64, bool) // units in pixels, if not the usual ones
}

func enclosed(token string) bool { return strings.HasPrefix(token, "(") }

func mediaNot(v int) int {
	switch v {
	case mediaTrue:
		return mediaFalse
	case mediaFalse:
		return mediaTrue
	}
	return v
}

func (m media) query(tokens []string) int {
	if len(tokens) == 0 {
		return mediaInvalid
	}
	if enclosed(tokens[0]) || tokens[0] == "not" && len(tokens) > 1 && enclosed(tokens[1]) {
		return m.condition(tokens, true)
	}
	negate := tokens[0] == "not"
	if negate || tokens[0] == "only" {
		tokens = tokens[1:]
	}
	if len(tokens) == 0 {
		return mediaInvalid
	}
	kind := tokens[0]
	if name, rest := syntax.ConditionName(kind); name == "" || rest != "" {
		return mediaInvalid
	}
	switch kind {
	case "not", "only", "and", "or", "layer":
		return mediaInvalid
	}
	result := mediaFalse
	if kind == "all" || kind == "screen" {
		result = mediaTrue
	}
	if len(tokens) > 1 {
		if tokens[1] != "and" || len(tokens) < 3 {
			return mediaInvalid
		}
		v := m.condition(tokens[2:], false)
		if v == mediaInvalid {
			return v
		}
		result = min(result, v)
	}
	if negate {
		result = mediaNot(result)
	}
	return result
}

func (m media) condition(tokens []string, either bool) int {
	return condition(tokens, either, m.group)
}

// Condition evaluates a boolean combination of tests, each a function or a
// bracketed feature, which has no name. An unknown test stays unknown when it
// is negated.
func Condition(s string, test func(name, arg string) (match, known bool)) (match, ok bool) {
	var group func(token string) int
	group = func(token string) int {
		open := strings.IndexByte(token, '(')
		if open < 0 || !strings.HasSuffix(token, ")") {
			return mediaInvalid
		}
		name, arg := syntax.ASCIILower(token[:open]), strings.TrimSpace(token[open+1:len(token)-1])
		if inner := syntax.Words(arg); name == "" && len(inner) > 0 && (syntax.ASCIILower(inner[0]) == "not" || strings.Contains(inner[0], "(") && !strings.HasPrefix(inner[0], "--") && (len(inner) == 1 || strings.EqualFold(inner[1], "and") || strings.EqualFold(inner[1], "or"))) {
			if v := condition(inner, true, group); v != mediaInvalid {
				return v
			}
		}
		match, known := test(name, arg)
		if !known {
			return mediaUnknown
		}
		if match {
			return mediaTrue
		}
		return mediaFalse
	}
	tokens := syntax.Words(s)
	if len(tokens) == 0 {
		return false, false
	}
	for i, token := range tokens {
		if word := syntax.ASCIILower(token); word == "not" || word == "and" || word == "or" {
			tokens[i] = word
		}
	}
	result := condition(tokens, true, group)
	return result == mediaTrue, result != mediaInvalid
}

func condition(tokens []string, either bool, group func(string) int) int {
	if tokens[0] == "not" {
		if len(tokens) != 2 {
			return mediaInvalid
		}
		if v := group(tokens[1]); v != mediaInvalid {
			return mediaNot(v)
		}
		return mediaInvalid
	}
	result := group(tokens[0])
	if len(tokens)%2 == 0 || len(tokens) > 1 && tokens[1] == "or" && !either {
		return mediaInvalid
	}
	for i := 1; i < len(tokens) && result != mediaInvalid; i += 2 {
		v := group(tokens[i+1])
		switch {
		case tokens[i] != tokens[1] || v == mediaInvalid:
			return mediaInvalid
		case tokens[i] == "and":
			result = min(result, v)
		case tokens[i] == "or":
			result = max(result, v)
		default:
			return mediaInvalid
		}
	}
	return result
}

// A group that is neither a condition nor a known feature is unknown, as
// later syntax may give it a meaning.
func (m media) group(token string) int {
	if !enclosed(token) {
		if strings.HasSuffix(token, ")") {
			return mediaUnknown
		}
		return mediaInvalid
	}
	inner := syntax.Words(token[1 : len(token)-1])
	if len(inner) == 0 {
		return mediaUnknown
	}
	if enclosed(inner[0]) || inner[0] == "not" {
		if v := m.condition(inner, true); v != mediaInvalid {
			return v
		}
		return mediaUnknown
	}
	return m.feature(strings.TrimSpace(token[1 : len(token)-1]))
}

// lessMotion is the reader's choice, which goes for every page in the process.
var lessMotion atomic.Bool

// ReduceMotion sets what prefers-reduced-motion matches in the sheets that are
// read from now on.
func ReduceMotion(on bool) { lessMotion.Store(on) }

// ReducedMotion is the media preference used when selecting active rules.
func ReducedMotion() bool { return lessMotion.Load() }

// scripted is whether the page being read runs its scripts.
var scripted atomic.Bool

// SetScripting sets what the scripting feature matches in the sheets that are
// read from now on: enabled for a page whose scripts run, none for the rest.
func SetScripting(on bool) { scripted.Store(on) }

// Scripting reports whether scripts are enabled for media queries.
func Scripting() bool { return scripted.Load() }
