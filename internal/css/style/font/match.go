// Package font selects CSS font faces and their fallbacks.
package font

import (
	"math"
	"slices"
	"strings"
	"unicode"

	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/lib/memo"
	"github.com/elsebrowser/else/internal/render/typography"

	"golang.org/x/net/html"
)

type Key struct {
	Family string
	Italic bool
}

// FaceStyle is which kind of letters a face has.
type FaceStyle uint8

const (
	NormalFace FaceStyle = iota
	ItalicFace
	ObliqueFace
)

// family returns the faces that a style can use of a family, which are all of
// the best kind that it has. Those of the system are for a family without any
// that the page brings.
func (fonts Faces) family(c Request, key Key) []FaceRange {
	own, other := fonts[key], fonts[Key{key.Family, !key.Italic}]
	if !slices.ContainsFunc(own, FaceRange.Author) && !slices.ContainsFunc(other, FaceRange.Author) {
		return nearestStretch(own, c.Stretch)
	}
	var all []FaceRange
	for _, f := range own {
		if f.Author() {
			all = append(all, f)
		}
	}
	for _, f := range other {
		if f.Author() {
			f.Upright = key.Italic && f.Style == NormalFace
			all = append(all, f)
		}
	}
	all = nearestStretch(all, c.Stretch)
	for _, style := range c.Styles {
		if slices.ContainsFunc(all, func(f FaceRange) bool { return f.Style == style }) {
			return slices.DeleteFunc(all, func(f FaceRange) bool { return f.Style != style })
		}
	}
	return all
}

type FaceRange struct {
	Coverage UnicodeRanges
	Min, Max int
	Stretch  [2]float64 // percentages, or zero for normal
	Upright  bool       // drawn at an angle for an italic style
	Font     *typography.WebFont
	Style    FaceStyle
	Complete bool // a bundled font with its full upstream character set
	Declared bool // selected by @font-face, even when sourced from the system
	local    bool // a bundled or installed face
}
type Faces map[Key][]FaceRange

// Author reports whether a page supplied the face through @font-face.
func (f FaceRange) Author() bool { return f.Font != nil && (f.Declared || !f.Font.System && !f.local) }

func (c Request) Keys(yield func(Key) bool) {
	for name := range strings.SplitSeq(syntax.ASCIILower(c.Families), ",") {
		name = strings.TrimSpace(name)
		family := strings.Trim(name, "'\"")
		switch family {
		case "sans-serif", "serif", "monospace", "system-ui", "ui-monospace", "ui-rounded":
			if local := genericFamily(family, c.Language); local != "" && !yield(Key{local, c.Italic}) {
				return
			}
			yield(Key{family, c.Italic})
			return
		case "go", "go mono":
			return
		}
		if name != "" && !yield(Key{family, c.Italic}) {
			return
		}
	}
	// As in Chrome, a page that names no font that is there gets the serif one.
	yield(Key{"serif", c.Italic})
}

// genericFamily is the family that Chrome gives a generic one in a language that
// uses Chinese characters, or empty for the same one as in any other.
func genericFamily(family, language string) string {
	switch {
	case family == "sans-serif" && language == "ja":
		return "hiragino kaku gothic pron"
	case family == "sans-serif" && language == "ko":
		return "apple sd gothic neo"
	case family == "sans-serif" && language == "zh":
		return "pingfang sc"
	case family == "serif" && language == "ja":
		return "hiragino mincho pron"
	}
	return ""
}

// CSS weight matching searches in one direction before trying the other.
// Between 400 and 500 the first search stops at 500, then tries lighter
// faces before any weight above 500.
func weightRank(want, weight int) int {
	// Each preference group spans at most 1000 CSS weights.
	distance := max(weight-want, want-weight)
	switch {
	case want < 400 && weight > want, want > 500 && weight < want:
		return 1000 + distance
	case want >= 400 && want <= 500:
		if weight > 500 {
			return 2000 + weight - want
		}
		if weight < want {
			return 1000 + want - weight
		}
	}
	return distance
}

// nearestStretch keeps the faces whose width is closest to the one asked for.
// Up to normal, narrower faces come before any wider one, and after it wider.
func nearestStretch(faces []FaceRange, want float64) []FaceRange {
	if !slices.ContainsFunc(faces, func(f FaceRange) bool { return f.Stretch != [2]float64{} }) {
		return faces
	}
	if want == 0 {
		want = 100
	}
	best := math.Inf(1)
	var near []FaceRange
	for _, f := range faces {
		low, high := f.Stretch[0], f.Stretch[1]
		if f.Stretch == [2]float64{} {
			low, high = 100, 100
		}
		got := max(low, min(want, high))
		distance := math.Abs(got - want)
		if want <= 100 && got > want || want > 100 && got < want {
			distance += 1e6
		}
		if distance < best {
			best, near = distance, nil
		}
		if distance == best {
			near = append(near, f)
		}
	}
	return near
}

// Rank compares a requested CSS weight to the nearest weight in this face.
func (f FaceRange) Rank(want int) int {
	return weightRank(want, max(f.Min, min(want, f.Max)))
}

// Request contains only the properties that affect face selection.
type Request struct {
	Families string
	Weight   int
	Stretch  float64
	Italic   bool
	Language string
	Styles   [3]FaceStyle
}

type Choice struct {
	Web, Next  *typography.WebFont
	Then       *typography.WebFont
	Before     *typography.WebFont
	Family     string // of Web
	ThenFamily string
	Weight     int
	Upright    bool
	Line       *typography.WebFont // nil for the same one
	LineWeight int
}

type Choices = memo.Cache[Request, Choice]

// Match selects fonts for a text run. Only choices independent of the
// sampled characters can be shared between elements.
func (fonts Faces) Match(c Request, choices *Choices, text func(UnicodeRanges, bool) rune) Choice {
	var choice Choice
	var ok bool
	if choices != nil {
		choice, ok = (*choices)[c]
	}
	if !ok {
		var sampled bool
		choice, sampled = fonts.choose(c, text)
		if sampled {
			main, _ := fonts.choose(c, SpaceSample)
			choice.Line, choice.LineWeight = main.Web, main.Weight
		}
		// A unicode-range match depends on the text of this particular element.
		if choices != nil && !sampled {
			choices.Put(c, choice, 256)
		}
	}
	return choice
}

func (fonts Faces) choose(c Request, text func(ranges UnicodeRanges, in bool) rune) (Choice, bool) {
	var choice Choice
	var sample rune
	var covered UnicodeRanges
	var before *typography.WebFont
	sampled := false
	for key := range c.Keys {
		best, bestBefore := 3000, 3000
		var some *typography.WebFont // for only some of the other characters
		for _, face := range fonts.family(c, key) {
			if len(face.Coverage) > 0 {
				if !sampled {
					sample = text(nil, false)
					sampled = true
				}
				if sample != 0 && !face.Coverage.Contains(sample) {
					if rank := face.Rank(c.Weight); before == nil && rank <= bestBefore && text(face.Coverage, true) != 0 {
						bestBefore, some = rank, face.Font
					}
					continue
				}
			}
			weight := max(face.Min, min(c.Weight, face.Max))
			rank := face.Rank(c.Weight)
			if rank <= best {
				best = rank
				choice = Choice{Web: face.Font, Family: key.Family, Weight: weight, Upright: face.Upright}
				covered = face.Coverage
			}
		}
		// A previous pass may have selected a later fallback family.
		if best == 3000 {
			if before == nil {
				before = some
			}
			continue
		}
		choice.Before = before
		choice.Next = fonts.next(c, key)
		if !choice.Web.System {
			var other rune
			if len(covered) > 0 {
				other = text(covered, false)
				if other == 0 && !covered.Contains(' ') {
					other = ' '
				}
			}
			choice.Then, choice.ThenFamily = fonts.then(c, key, choice.Web, other)
		}
		return choice, sampled
	}
	return choice, sampled
}

// then is the downloaded font that has the characters which the first choice
// lacks: the file of the same family that has a certain one, or else the next
// family's if that is not of the system.
func (fonts Faces) then(c Request, first Key, web *typography.WebFont, sample rune) (*typography.WebFont, string) {
	passed := false
	for key := range c.Keys {
		passed = passed || key == first
		if !passed || key == first && sample == 0 {
			continue
		}
		best := 3000
		var found *typography.WebFont
		for _, face := range fonts.family(c, key) {
			if face.Font == web || key == first && len(face.Coverage) == 0 || sample != 0 && len(face.Coverage) > 0 && !face.Coverage.Contains(sample) {
				continue
			}
			if rank := face.Rank(c.Weight); rank <= best {
				best, found = rank, face.Font
			}
		}
		if found != nil && found.System {
			return nil, ""
		}
		if found != nil {
			return found, key.Family
		}
	}
	return nil, ""
}

// next is the font of the first system family listed after one, which has the
// characters that the first choice lacks.
func (fonts Faces) next(c Request, after Key) (next *typography.WebFont) {
	passed := false
	for key := range c.Keys {
		if key == after {
			passed = true
			continue
		}
		best := 3000
		for _, face := range fonts.family(c, key) {
			if rank := face.Rank(c.Weight); passed && face.Font.System && rank <= best {
				best, next = rank, face.Font
			}
		}
		if next != nil {
			break
		}
	}
	return next
}

// SpaceSample stands for the text of an element to find the font whose
// metrics its lines have, which is the first with a space.
func SpaceSample(_ UnicodeRanges, in bool) rune {
	if in {
		return 0
	}
	return ' '
}

// Use the first letter or digit in the element's direct text that is outside
// some ranges, or else the first character that is no space. Inside them, any
// character will do but a plain space.
func Sample(n *html.Node, ranges UnicodeRanges, in bool) rune {
	var first rune
	for child := n.FirstChild; child != nil; child = child.NextSibling {
		if child.Type != html.TextNode {
			continue
		}
		for _, r := range child.Data {
			if in {
				if (r == '\u00a0' || !unicode.IsSpace(r)) && ranges.Contains(r) {
					return r
				}
				continue
			}
			if len(ranges) > 0 && ranges.Contains(r) {
				continue
			}
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				return r
			}
			if first == 0 && !unicode.IsSpace(r) {
				first = r
			}
		}
	}
	return first
}

type UnicodeRanges = typography.UnicodeRanges
