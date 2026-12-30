package grammar

import (
	"math"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"
)

// Numeric limits apply to literals. The calculation evaluator handles
// clamping when a value contains math functions.
func Numeric(low, high float64, kinds ...int) *Rule {
	g := Bounds{low, high}
	return Token(func(t syntax.Token) (string, bool) { return g.Number(t, kinds) })
}

// Reader consumes tokens starting at i, returning the next index and output.
// A reader that cannot match returns an index no greater than i.
func Reader(read func([]syntax.Token, int) (int, string)) *Rule {
	return &Rule{kind: ruleType, read: read}
}

func Token(read func(syntax.Token) (string, bool)) *Rule {
	return Reader(func(tokens []syntax.Token, i int) (int, string) {
		if i < len(tokens) {
			if text, ok := read(tokens[i]); ok {
				return i + 1, text
			}
		}
		return i, ""
	})
}

type Bounds struct{ Low, High float64 }

func AnchorMath(size, side *Rule) *Rule {
	return Token(func(t syntax.Token) (string, bool) {
		if !t.Function || t.Folded == "anchor" || t.Folded == "anchor-size" || !strings.Contains(t.Text, "anchor") {
			return "", false
		}
		return value.AnchorMath(t.Text, func(text string) (string, bool) {
			g := size
			if strings.HasPrefix(text, "anchor(") {
				g = side
			}
			if g == nil {
				return "", false
			}
			ts, ok := syntax.Tokens(text)
			if !ok {
				return "", false
			}
			m := matcher{tokens: ts}
			return m.whole(g)
		})
	})
}

func Integer(low, high float64) *Rule {
	g := Bounds{low, high}

	return Token(func(t syntax.Token) (string, bool) {
		if _, _, whole, ok := value.ReadNumber(t.Text, false); !ok || !whole {
			return "", false
		}
		return g.Number(t, []int{value.KindNumber})
	})
}

func StepCount(minimum float64) *Rule {
	g := Bounds{minimum, math.Inf(1)}

	// A count of steps can be a sum that is rounded when it is used, but
	// not one that comes to no number at all.
	return Token(func(t syntax.Token) (string, bool) {
		if text, kind, whole, ok := value.ReadNumber(t.Text, false); !ok || kind != value.KindNumber || !whole && !t.Function || strings.Contains(text, "NaN") {
			return "", false
		}
		return g.Number(t, []int{value.KindNumber})
	})
}

func Ident(reserved ...string) *Rule {
	return Token(func(t syntax.Token) (string, bool) {
		return t.Text, !t.Function && t.Folded != "" && syntax.CustomIdent(t.Text) && !slices.Contains(reserved, t.Folded)
	})
}

// Number reads a number of one of the kinds, which a calculation always
// keeps within the limits.
func (g Bounds) Number(t syntax.Token, kinds []int) (string, bool) {
	if t.Function && slices.Contains(kinds, value.KindPercent) && slices.Contains(kinds, value.KindAngle) {
		return value.AnglePercentage(t.Text, true)
	}
	text, kind, _, ok := value.ReadNumber(t.Text, len(kinds) == 2 && slices.Contains(kinds, value.KindLength))
	if !ok {
		return "", false
	}
	if t.Function {
		// Check before simplification: sign() can eliminate a percentage
		// even where the property has no percentage basis.
		return text, slices.Contains(kinds, kind) && (slices.Contains(kinds, value.KindPercent) || !strings.Contains(t.Text, "%"))
	}
	x, unit, ok := value.Dimension(text)
	if !ok {
		return "", false
	}
	if kind == value.KindNumber && x == 0 && !slices.Contains(kinds, kind) && slices.Contains(kinds, value.KindLength) {
		kind, unit = value.KindLength, "px"
	}
	return value.FormatNumber(x) + unit, slices.Contains(kinds, kind) && x >= g.Low && x <= g.High
}

// FontStretch is the keyword form allowed by the font shorthand.
var FontStretch = Token(func(t syntax.Token) (string, bool) {
	return t.Folded, !t.Function && value.FontWidthPercent(t.Folded) != 0
})

// FontWidth is shared by the longhand and each end of an @font-face range.
var FontWidth = Choice(FontStretch, Numeric(0, math.Inf(1), value.KindPercent))
