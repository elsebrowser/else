package property

import (
	"math"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/colour"
	"github.com/elsebrowser/else/internal/css/grammar"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"
)

func (readers Readers) functionRule(names ...string) *grammar.Rule {
	return grammar.Token(func(t syntax.Token) (string, bool) {
		if !t.Function || !slices.Contains(names, t.Folded) {
			return "", false
		}
		if t.Folded == "image-set" || t.Folded == "-webkit-image-set" {
			return readers.ImageSet(t.Text)
		}
		return value.ResolveNumbers(t.Text, nil, value.Numeric{Specified: true})
	})
}

func (r *grammarRules) values(readers Readers) {
	low, high := math.Inf(-1), math.Inf(1)
	r.angle = grammar.Numeric(low, high, value.KindAngle)
	r.tiltAngle = grammar.Numeric(-90, 90, value.KindAngle)
	r.anglePercentage = grammar.Numeric(low, high, value.KindAngle, value.KindPercent)
	r.nonnegativeFlex = grammar.Numeric(0, high, value.KindFlex)
	r.length = grammar.Numeric(low, high, value.KindLength)
	r.nonnegativeLength = grammar.Numeric(0, high, value.KindLength)
	r.lengthPercentage = grammar.Numeric(low, high, value.KindLength, value.KindPercent)
	r.size = grammar.Numeric(0, high, value.KindLength, value.KindPercent)
	r.number = grammar.Numeric(low, high, value.KindNumber)
	r.unitNumber = grammar.Numeric(0, 1, value.KindNumber)
	r.nonnegativeNumber = grammar.Numeric(0, high, value.KindNumber)
	r.weightNumber = grammar.Numeric(1, 1000, value.KindNumber)
	r.percentage = grammar.Numeric(low, high, value.KindPercent)
	r.boundedPercent = grammar.Numeric(0, 100, value.KindPercent)
	r.nonnegativePercentage = grammar.Numeric(0, high, value.KindPercent)
	r.nonnegativeResolution = grammar.Numeric(0, high, value.KindResolution)
	r.time = grammar.Numeric(low, high, value.KindTime)
	r.nonnegativeTime = grammar.Numeric(0, high, value.KindTime)

	r.integer = grammar.Integer(low, high)
	r.negativeInteger = grammar.Integer(low, -1)
	r.nonnegativeInteger = grammar.Integer(0, high)
	r.positiveInteger = grammar.Integer(1, high)
	r.digitCount = grammar.Integer(2, 4)
	r.stepCount = grammar.StepCount(1)
	r.multipleSteps = grammar.StepCount(2)

	r.identifierRules()
	r.specialValues()
	r.stringRules(readers)
	r.tokenLists()
	r.functionRules(readers)
}

func (r *grammarRules) identifierRules() {
	r.customIdent = grammar.Ident()
	r.lineName = grammar.Ident("span", "auto")
	r.named = grammar.Ident("none")
	r.containerIdent = grammar.Ident("none", "and", "or", "not")
	r.changing = grammar.Ident("auto", "none", "all", "will-change")
	r.anchorMath = grammar.AnchorMath(r.anchorSizeFunction, r.anchorFunction)
	r.anchorSizeMath = grammar.AnchorMath(r.anchorSizeFunction, nil)
}

func (r *grammarRules) specialValues() {
	low, high := math.Inf(-1), math.Inf(1)
	// Commands in shape() are checked when the value is tidied.
	r.commands = grammar.Reader(func(tokens []syntax.Token, i int) (int, string) {
		var words []string
		for _, t := range tokens[i:] {
			words = append(words, t.Text)
		}
		return len(tokens), grammar.Join(words)
	})

	unbounded := grammar.Bounds{Low: low, High: high}
	r.numberPercentage = grammar.Token(func(t syntax.Token) (string, bool) {
		text, ok := unbounded.Number(t, []int{value.KindNumber, value.KindPercent})
		if x, unit, valid := value.Dimension(text); ok && valid && unit == "%" {
			return value.FormatNumber(x / 100), true
		}
		return text, ok
	})

	r.angleZero = grammar.Token(func(t syntax.Token) (string, bool) {
		if x, err := value.Number(t.Text); err == nil && x == 0 {
			return "0deg", true
		}
		return unbounded.Number(t, []int{value.KindAngle})
	})

	r.zeroAngle = grammar.Token(func(t syntax.Token) (string, bool) {
		text, ok := unbounded.Number(t, []int{value.KindAngle})
		return text, ok && strings.HasPrefix(text, "0") && strings.Trim(text, "0abcdefghijklmnopqrstuvwxyz") == ""
	})

	nonnegative := grammar.Bounds{High: high}
	r.unitSize = grammar.Token(func(t syntax.Token) (string, bool) {

		if x, err := value.Number(t.Text); err == nil && x == 0 {
			return "", false // it reads as a flex factor
		}
		return nonnegative.Number(t, []int{value.KindLength, value.KindPercent})
	})

	r.share = grammar.Token(func(t syntax.Token) (string, bool) {

		text, ok := nonnegative.Number(t, []int{value.KindNumber, value.KindPercent})
		if x, unit, valid := value.Dimension(text); ok && valid {
			if unit == "%" {
				return value.FormatNumber(min(x, 100)) + "%", true
			}
			return value.FormatNumber(min(x, 1)), true
		}
		return text, ok
	})

}

func (r *grammarRules) stringRules(readers Readers) {
	r.color = grammar.Token(standardColour)

	r.quotedString = grammar.Token(func(t syntax.Token) (string, bool) {
		if t.Text[0] != '"' && t.Text[0] != '\'' {
			return "", false
		}
		text, _, ok := syntax.Quoted(t.Text)
		return syntax.StringText(text), ok
	})

	// A name reads back without quotes when it means the same.
	r.familyString = grammar.Token(func(t syntax.Token) (string, bool) {
		if t.Text[0] != '"' && t.Text[0] != '\'' {
			return "", false
		}
		text, _, ok := syntax.Quoted(t.Text)
		words := strings.Split(text, " ")
		plain := !slices.Contains(genericFamilies, syntax.ASCIILower(text)) && !strings.HasPrefix(syntax.ASCIILower(text), "-webkit-")
		for _, word := range words {
			plain = plain && word != "" && syntax.IdentText(word) == word && (len(words) > 1 || syntax.CustomIdent(word))
		}
		if plain && !slices.Contains(genericFamilies, syntax.ASCIILower(words[0])) {
			return text, ok
		}
		return syntax.StringText(text), ok
	})

	r.tag = grammar.Token(func(t syntax.Token) (string, bool) {
		if t.Text[0] != '"' && t.Text[0] != '\'' {
			return "", false
		}
		text, _, ok := syntax.Quoted(t.Text)
		return syntax.StringText(text), ok && len(text) == 4 && strings.IndexFunc(text, func(r rune) bool { return r < ' ' || r > '~' }) < 0
	})

	r.languageTag = grammar.Token(func(t syntax.Token) (string, bool) {
		if t.Text[0] != '"' && t.Text[0] != '\'' {
			return "", false
		}
		text, _, ok := syntax.Quoted(t.Text)
		ok = ok && len(text) > 0 && len(text) <= 4 && strings.IndexFunc(text, func(r rune) bool { return r < ' ' || r > '~' }) < 0
		text = strings.TrimRight(text, " ")
		return syntax.StringText(text), ok && text != ""
	})

	r.dashedIdent = grammar.Token(func(t syntax.Token) (string, bool) {
		return t.Text, !t.Function && strings.HasPrefix(t.Text, "--")
	})

	r.keyframes = grammar.Token(func(t syntax.Token) (string, bool) {
		if t.Text[0] != '"' && t.Text[0] != '\'' {
			return t.Text, !t.Function && syntax.CustomIdent(t.Text)
		}
		text, _, ok := syntax.Quoted(t.Text)
		if strings.EqualFold(text, "none") || syntax.WideKeyword(text) || strings.EqualFold(text, "default") {
			return syntax.StringText(text), ok
		}
		return syntax.IdentText(text), ok && text != ""
	})

	r.counterStyle = grammar.Token(func(t syntax.Token) (string, bool) {
		if t.Function || t.Folded == "" || t.Folded == "none" || !syntax.CustomIdent(t.Text) {
			return "", false
		}
		if readers.PredefinedCounter(t.Folded) || t.Folded == "nko-ordinal" || t.Folded == "simp-chinese" {
			return t.Folded, true
		}
		return t.Text, true
	})

	easings := []string{"none", "linear", "ease", "ease-in", "ease-out", "ease-in-out", "step-start", "step-end", "normal", "allow-discrete"}
	r.transitionName = grammar.Token(func(t syntax.Token) (string, bool) {
		return t.Text, !t.Function && syntax.CustomIdent(t.Text) && !slices.Contains(easings, t.Folded)
	})

}

func (r *grammarRules) tokenLists() {
	generic := []string{"serif", "sans-serif", "cursive", "fantasy", "monospace", "system-ui"}
	r.familyName = grammar.Reader(func(tokens []syntax.Token, i int) (int, string) {
		var words []string
		for ; i < len(tokens); i++ {
			t := tokens[i]
			if t.Function || t.Folded == "" || t.Text == "," {
				break
			}
			if name, rest := syntax.Identifier(t.Text); name == "" || rest != "" || len(words) == 0 && slices.Contains(generic, t.Folded) {
				return 0, ""
			}
			words = append(words, t.Text)
		}
		if len(words) == 0 || len(words) == 1 && !syntax.CustomIdent(words[0]) {
			return 0, ""
		}
		return i, strings.Join(words, " ")
	})

	r.colorSchemes = grammar.Reader(func(tokens []syntax.Token, i int) (int, string) {
		var words []string
		only := false
		for ; i < len(tokens); i++ {
			t := tokens[i]
			switch {
			case t.Function || t.Folded == "normal" || !syntax.CustomIdent(t.Text):
				return 0, ""
			case t.Folded == "only":
				if only || i > 0 && i < len(tokens)-1 {
					return 0, ""
				}
				only = true
			case t.Folded == "light" || t.Folded == "dark":
				words = append(words, t.Folded)
			default:
				words = append(words, t.Text)
			}
		}
		if len(words) == 0 {
			return 0, ""
		}
		if only {
			words = append(words, "only")
		}
		return i, strings.Join(words, " ")
	})

	r.lineNames = grammar.Token(func(t syntax.Token) (string, bool) {
		if t.Text[0] != '[' {
			return "", false
		}
		names := strings.Fields(t.Text[1 : len(t.Text)-1])
		for _, n := range names {
			if !syntax.CustomIdent(n) || strings.EqualFold(n, "span") || strings.EqualFold(n, "auto") {
				return "", false
			}
		}
		if len(names) == 0 {
			return "", true
		}
		return "[" + strings.Join(names, " ") + "]", true
	})

	r.subgridNames = grammar.Reader(func(tokens []syntax.Token, i int) (int, string) {
		var names []string
		for _, t := range tokens[i:] {
			names = append(names, t.Text)
		}
		return len(tokens), strings.Join(names, " ")
	})

}

func (r *grammarRules) functionRules(readers Readers) {
	r.url = grammar.Token(func(t syntax.Token) (string, bool) {
		if !t.Function || t.Folded != "url" && t.Folded != "src" {
			return "", false
		}
		address := strings.Trim(t.Text[len(t.Folded)+1:len(t.Text)-1], " \t\r\n\f")
		if address != "" && (address[0] == '"' || address[0] == '\'') {
			text, rest, ok := syntax.Quoted(address)
			return "url(" + syntax.StringText(text) + ")", ok && rest == ""
		}
		if t.Folded == "src" || strings.ContainsAny(address, " \t\r\n\f\"'(") {
			return "", false
		}
		if strings.Contains(address, "\\") {
			return t.Text, true
		}
		return "url(" + syntax.StringText(address) + ")", true
	})

	r.otherImage = readers.functionRule("image-set", "-webkit-image-set", "-webkit-cross-fade", "element", "-moz-element", "paint", "-webkit-gradient", "-webkit-linear-gradient", "-webkit-radial-gradient", "-webkit-repeating-linear-gradient", "-webkit-repeating-radial-gradient")

	r.calcSize = readers.functionRule("calc-size")

	r.imageSet = readers.functionRule("image-set", "-webkit-image-set")

	r.linearEasing = grammar.Token(readers.LinearEasing)
}

// standardColour gives a colour the form that scripts read back.
func standardColour(t syntax.Token) (string, bool) {
	if t.Folded == "" {
		return "", false
	}
	text := t.Text
	if t.Function {
		var ok bool
		if text, ok = value.ResolveNumbers(t.Text, nil, value.Numeric{Specified: true}); !ok || !slices.Contains(colourFunctions, t.Folded) {
			return "", false
		}
	}
	return colour.Specified(syntax.ASCIILower(text))
}
