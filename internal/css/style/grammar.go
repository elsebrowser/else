package style

import (
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/elsebrowser/else/internal/css/grammar"
	"github.com/elsebrowser/else/internal/css/media"
	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/selector"
	"github.com/elsebrowser/else/internal/css/style/variable"
	"github.com/elsebrowser/else/internal/css/syntax"
	cssvalue "github.com/elsebrowser/else/internal/css/value"
)

// standardValue checks a value against its property's grammar. Known is
// false when there is none, or the value is too long to say.
func standardValue(name, value string) (text string, valid, known bool) {
	g := properties[name].Rule
	if strings.HasPrefix(name, "@") {
		g = descriptorGrammars[name]
	}
	if g == nil {
		return value, true, false
	}
	if len(value) > 32 {
		return checkValue(g, name, value)
	}
	// Pages repeat the same few short values on most elements.
	key := [2]string{name, value}
	standards.Lock()
	s, ok := standards.known[key]
	standards.Unlock()
	if !ok {
		s.text, s.valid, s.known = checkValue(g, name, value)
		s.text = strings.Clone(s.text)
		standards.Lock()
		if len(standards.known) >= 4096 {
			clear(standards.known)
		}
		standards.known[[2]string{strings.Clone(name), strings.Clone(value)}] = s
		standards.Unlock()
	}
	return s.text, s.valid, s.known
}

type standard struct {
	text         string
	valid, known bool
}

var standards = struct {
	sync.Mutex
	known map[[2]string]standard
}{known: map[[2]string]standard{}}

func checkValue(g *grammar.Rule, name, value string) (text string, valid, known bool) {
	t, ok := syntax.Tokens(value)
	if !ok || len(t) == 0 {
		return "", false, true
	}
	if len(t) == 1 && syntax.WideKeyword(t[0].Folded) {
		return t[0].Folded, true, true
	}
	if name == "text-combine-upright" && len(t) == 2 && t[1].Function && !cssvalue.IntegerMath(t[1].Text) {
		return "", false, true
	}
	if name == "offset-path" || name == "offset" {
		for _, part := range t {
			// Motion follows a line, so path() has no fill rule.
			if part.Folded == "path" && part.Function && len(part.Args) != 1 {
				return "", false, true
			}
		}
	}
	text, ok, known = g.Match(t)
	if !known {
		return value, true, false
	}
	if tidy := properties[name].Specified; ok && tidy != nil {
		text = tidy(text)
		ok = text != ""
	}
	return text, ok, true
}

func init() {
	parser.SupportsDeclaration = supportsDeclaration
	parser.SupportsSelector = selector.Supports
	ex := sync.OnceValue(func() float64 {
		a := resolver{useSystem: true}
		defer func() { a.faces.Close() }()
		c := Computed{Inherited: Initial()}
		c.Families = "serif"
		return a.metric("ex", c)
	})
	media.InitialFontUnit = func(unit string) (float64, bool) {
		if unit == "ex" {
			return ex(), true
		}
		return 0, false
	}
}

// knownProperty reports whether scripts can store a canonical property name.
func knownProperty(name string) bool {
	if strings.HasPrefix(name, "--") {
		return len(name) > 2
	}
	_, ok := properties[name]
	return ok
}

// Check the declared syntax directly. A valid value can leave a style
// unchanged, particularly for initial values and inherited properties.
func supportsDeclaration(name, value string) bool {
	value = parser.OldValue(syntax.ASCIILower(name), value)
	name = standardName(name)
	if !knownProperty(name) || name == "-moz-tab-size" {
		return false
	}
	text, ok := Specified(name, value)
	return ok && !slices.Contains(properties[name].Unsupported, text)
}

// Specified gives the text of a declaration's value as a script reads it
// back, in its standard form. It reports false for a value that the property
// does not take.
func Specified(name, value string) (string, bool) {
	if strings.HasPrefix(name, "--") {
		if value == "" {
			return " ", true
		}
		return value, true
	}
	name = standardName(name)
	original := value
	// A sign starts a number token even without whitespace after digits.
	if name == "text-combine-upright" && strings.HasPrefix(syntax.ASCIILower(value), "digits+") {
		value = "digits " + value[len("digits"):]
	}
	value = Closed(value)
	if (name == "all" || name == "border-image" || name == "grid-lanes") && !undetermined(value) {
		t, ok := syntax.Tokens(value)
		if !ok || len(t) == 0 {
			return "", false
		}
		if len(t) == 1 && syntax.WideKeyword(t[0].Folded) {
			return t[0].Folded, true
		}
		switch name {
		case "all":
			return "", false
		case "grid-lanes":
			_, ok := shorthandNames[name].Split(t)
			return value, ok
		}
		sh := shorthandNames["border-image"]
		parts, ok := sh.Split(t)
		if !ok {
			return "", false
		}
		return sh.Join(parts, false), true
	}
	if !strings.Contains(value, "(") {
		value, ok, _ := standardValue(name, value)
		return value, ok
	}
	folded := syntax.ASCIILower(value)
	if !validSubstitutions(folded) || !bracesAlone(value) {
		return "", false
	}
	if undetermined(value) {
		if strings.Contains(original, "var(") {
			return original, true
		}
		return value, true
	}
	if text, ok, known := standardValue(name, value); known {
		return text, ok
	}
	how := numeric(name)
	how.Specified = true
	return cssvalue.ResolveNumbers(value, nil, how)
}

// bracesAlone reports whether a value has no block in braces, or is nothing
// but one. A block beside anything else is not a value.
func bracesAlone(value string) bool {
	if !strings.Contains(value, "{") {
		return true
	}
	value = strings.TrimSpace(value)
	// Braces inside a function are for the function to judge.
	round, curly := 0, 0
	for i := 0; i < len(value); i++ {
		switch c := value[i]; {
		case c == '(':
			round++
		case c == ')':
			round--
		case round > 0:
		case c == '{':
			if curly++; curly == 1 && i > 0 {
				return false
			}
		case c == '}':
			if curly--; curly == 0 && i != len(value)-1 {
				return false
			}
		}
	}
	return true
}

// validSubstitutions checks the arguments that can be judged before a value
// is computed.
func validSubstitutions(value string) bool {
	ok := true
	variable.EachFunction(value, func(name string, at int) bool {
		if name != "var" && name != "inherit" && name != "attr" && name != "ident" && name != "env" {
			return true
		}
		args, _, closed := syntax.FunctionArgs(value[at+len(name):])
		if !closed {
			return true
		}
		parts := syntax.SplitTop(args, ',')
		first := ""
		if len(parts) > 0 {
			first = strings.TrimSpace(parts[0])
		}
		switch {
		case name == "var":
			// The name is a declaration value until substitutions finish.
			ok = bracesAlone(first) && variable.Unbrace(first) != ""
		case name == "ident":
			ok = first != "" && len(parts) == 1
		case name == "env":
			// Which variable of the environment it is has to be named, and plainly.
			ok = first != "" && !strings.ContainsAny(first, "{}")
		case name == "inherit":
			ok = parser.Substitutes(first) || strings.HasPrefix(first, "--") && variable.Name(first) != "--"
		}
		if ok && name != "ident" && len(parts) > 1 {
			// A fallback in braces stands alone.
			fallback := strings.TrimSpace(args[len(parts[0])+1:])
			ok = bracesAlone(fallback)
		}
		return ok
	})
	return ok
}

// Closed adds the brackets and the quote left open at the end of a value,
// which CSS closes.
func Closed(value string) string {
	var open []byte
	for i := 0; i < len(value); i++ {
		switch c := value[i]; c {
		case '\\':
			i++
		case '"', '\'':
			_, rest, ok := syntax.Quoted(value[i:])
			if !ok {
				// One that runs to the end of the sheet ends there, and one
				// that runs to the end of its line is not a string.
				for k := i + 1; k < len(value); k++ {
					switch value[k] {
					case '\n', '\r', '\f':
						return value
					case '\\':
						if k++; k == len(value) {
							value = value[:k-1] // an escape of nothing
						}
					}
				}
				value += string(c)
				rest = ""
			}
			i = len(value) - len(rest) - 1
		case '(':
			open = append(open, ')')
		case '[':
			open = append(open, ']')
		case ')', ']':
			if len(open) == 0 || open[len(open)-1] != c {
				return value
			}
			open = open[:len(open)-1]
		}
	}
	slices.Reverse(open)
	return value + string(open)
}

// undetermined is whether a value is not known until it is computed.
func undetermined(value string) bool {
	if !strings.Contains(value, "(") {
		return false
	}
	folded := syntax.ASCIILower(value)
	for _, substitution := range []string{"var(", "attr(", "env(", "if(", "inherit(", "ident(", "random"} {
		if strings.Contains(folded, substitution) {
			return true
		}
	}
	return customCall.MatchString(value)
}

// customCall is where a function that a page defines is used, and not just the
// name of a custom property.
var customCall = regexp.MustCompile(`--[^\s,()]*\(`)
