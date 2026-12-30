package font

import (
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/grammar"
	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/syntax"
	cssvalue "github.com/elsebrowser/else/internal/css/value"

	"golang.org/x/net/html"
)

// Rule holds the descriptors and source of an @font-face rule.
type Rule struct {
	Node        *html.Node
	Descriptors []parser.Declaration
	Layer       int
}

func Weight(v string) (float64, bool) {
	switch v {
	case "normal":
		return 400, true
	case "bold":
		return 700, true
	}
	n, err := cssvalue.Number(v)
	if err != nil {
		var ok bool
		if n, ok = cssvalue.CalculatedNumber(v); !ok {
			return 0, false
		}
	}
	return n, n >= 1 && n <= 1000
}

// fontStretches are percentages of a font's normal width.
var fontStretches = cssvalue.Range{Low: 0.001, High: 1000}

// Stretch is the percentage of a font-width value, with 0 for normal and
// the smallest size for one that would read as normal.
func Stretch(value string) float64 {
	x := cssvalue.FontWidthPercent(value)
	if x == 0 {
		if n, kind, valid := cssvalue.ResolveDimension(value, nil); valid && (kind == cssvalue.KindPercent || kind == cssvalue.KindNumber) {
			x = n
		}
	}
	if x == 100 {
		return 0
	}
	return fontStretches.Clamp(x)
}

// Slope reads a font-style value: the angle that it asks for, in degrees, and
// the text of an oblique style.
func Slope(value string) (float64, string) {
	kind, angle, given := strings.Cut(value, " ")
	switch {
	case kind == "italic":
		return ItalicAngle, ""
	case kind != "oblique":
		return 0, ""
	case !given:
		return ItalicAngle, kind
	}
	x, ok := cssvalue.Degrees(angle)
	if x = max(-90, min(90, x)); !ok || x == 0 {
		return 0, ""
	}
	return x, "oblique " + cssvalue.FormatNumber(x) + "deg"
}

const ItalicAngle = 14

// StretchRange reads the font-stretch of an @font-face rule.
func StretchRange(value string) (r [2]float64) {
	tokens, ok := syntax.Tokens(value)
	if !ok || len(tokens) < 1 || len(tokens) > 2 {
		return r
	}
	for i := range tokens {
		text, ok, _ := grammar.FontWidth.Match(tokens[i : i+1])
		if !ok {
			return [2]float64{}
		}
		if r[i] = Stretch(text); r[i] == 0 {
			r[i] = 100
		}
	}
	if len(tokens) == 1 {
		r[1] = r[0]
	}
	return [2]float64{min(r[0], r[1]), max(r[0], r[1])}
}

// FaceStyleOf is the style that the font-style of an @font-face rule names.
func FaceStyleOf(value string) FaceStyle {
	switch words := strings.Fields(syntax.ASCIILower(value)); {
	case !slantedWords(words):
		return NormalFace
	case words[0] == "oblique":
		return ObliqueFace
	}
	return ItalicFace
}

// FaceSlopes are the degrees that the font-style of an @font-face rule keeps
// its font to, which is false for one that leaves them to the font.
func FaceSlopes(value string) (slopes [2]float64, ok bool) {
	words := strings.Fields(syntax.ASCIILower(value))
	switch {
	case len(words) == 1 && words[0] == "normal":
		return slopes, true
	case len(words) == 1 && words[0] == "oblique":
		return [2]float64{ItalicAngle, ItalicAngle}, true
	case len(words) < 2 || len(words) > 3 || words[0] != "oblique":
		return slopes, false
	}
	low, ok := cssvalue.Degrees(words[1])
	high, valid := cssvalue.Degrees(words[len(words)-1])
	return [2]float64{min(low, high), max(low, high)}, ok && valid
}

func slantedWords(words []string) bool {
	if len(words) == 0 {
		return false
	}
	if words[0] != "oblique" || len(words) == 1 {
		return len(words) == 1 && slices.Contains([]string{"italic", "oblique", "left", "right"}, words[0])
	}
	x, ok := cssvalue.Degrees(words[len(words)-1])
	return ok && x != 0
}
