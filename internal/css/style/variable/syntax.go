package variable

import (
	"math"
	"regexp"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/colour"
	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/syntax"
	cssvalue "github.com/elsebrowser/else/internal/css/value"
)

// valueSyntax is what an @property rule or attr() says a value may be: any one of
// its components, or anything at all when it has none.
type valueSyntax []component

type component struct {
	Name string // a type such as <length>, or a keyword
	list byte   // '+' for a list with spaces, '#' for one with commas
}

var syntaxKinds = map[string]int{
	"<number>": cssvalue.KindNumber, "<integer>": cssvalue.KindNumber, "<length>": cssvalue.KindLength, "<percentage>": cssvalue.KindPercent, "<length-percentage>": cssvalue.KindLength,
	"<angle>": cssvalue.KindAngle, "<time>": cssvalue.KindTime, "<frequency>": cssvalue.KindFrequency, "<resolution>": cssvalue.KindResolution, "<flex>": cssvalue.KindFlex,
}

func parseSyntax(s string) (valueSyntax, bool) {
	s = strings.TrimSpace(s)
	if s == "*" {
		return nil, true
	}
	var out valueSyntax
	for _, part := range strings.Split(s, "|") {
		var c component
		c.Name = strings.TrimSpace(part)
		if n := len(c.Name); n > 1 && (c.Name[n-1] == '+' || c.Name[n-1] == '#') {
			c.Name, c.list = c.Name[:n-1], c.Name[n-1]
		}
		_, known := syntaxKinds[c.Name]
		switch c.Name {
		case "<string>", "<color>", "<url>", "<image>", "<custom-ident>", "<transform-function>":
		case "<transform-list>":
			if c.list != 0 {
				return nil, false
			}
			c = component{"<transform-function>", '+'}
		default:
			if !known && !syntax.CustomIdent(c.Name) {
				return nil, false
			}
		}
		out = append(out, c)
	}
	return out, true
}

// Match checks a value against the syntax, and gives it back with its
// numbers in their shortest form.
func (s valueSyntax) Match(value string) (string, bool) {
	value = strings.TrimSpace(value)
	if s == nil {
		return value, true
	}
	c, items, ok := s.Items(value)
	return c.Join(items), ok
}

// Items returns the component that a value matches, and the parts of the value.
func (s valueSyntax) Items(value string) (component, []string, bool) {
	for _, c := range s {
		items := []string{value}
		if c.list != 0 {
			items = syntax.SplitValues(value, c.list == '#')
		}
		ok := len(items) > 0
		for i := 0; i < len(items) && ok; i++ {
			items[i], ok = c.one(strings.TrimSpace(items[i]))
		}
		if ok {
			return c, items, true
		}
	}
	return component{}, nil, false
}

func (c component) Join(items []string) string {
	if c.list == '#' {
		return strings.Join(items, ", ")
	}
	return strings.Join(items, " ")
}

func (c component) one(value string) (string, bool) {
	if value == "" {
		return "", false
	}
	if want, numeric := syntaxKinds[c.Name]; numeric {
		text, kind, whole, ok := cssvalue.ReadNumber(value, c.Name == "<length-percentage>")
		switch {
		case !ok:
			return "", false
		case c.Name == "<length-percentage>" && kind == cssvalue.KindPercent:
			return text, true
		case want == cssvalue.KindLength && kind == cssvalue.KindNumber && strings.Trim(text, "+-0.") == "":
			return "0px", true
		case c.Name == "<integer>" && !whole:
			return "", false
		}
		return text, kind == want && (want != cssvalue.KindResolution || !strings.HasPrefix(text, "-"))
	}
	folded := syntax.ASCIILower(value)
	switch c.Name {
	case "<string>":
		if value[0] != '"' && value[0] != '\'' {
			return "", false
		}
		text, rest, ok := syntax.Quoted(value)
		return syntax.StringText(text), ok && rest == ""
	case "<color>":
		// Validate nested currentcolor without resolving the element's colour yet.
		_, ok := colour.Read(folded, colour.Context{Current: &colour.Colour{}})
		return value, ok
	case "<custom-ident>":
		return value, syntax.CustomIdent(value)
	case "<url>", "<image>", "<transform-function>":
		open := strings.IndexByte(folded, '(')
		if open <= 0 {
			return "", false
		}
		args, rest, ok := syntax.FunctionArgs(value[open:])
		if !ok || rest != "" {
			return "", false
		}
		name := folded[:open]
		switch c.Name {
		case "<url>":
			return value, name == "url" || name == "src"
		case "<image>":
			if name == "light-dark" {
				pair := syntax.SelectorList(args)
				if len(pair) != 2 {
					return "", false
				}
				for _, part := range pair {
					if strings.EqualFold(part, "none") {
						continue
					}
					if strings.HasPrefix(syntax.ASCIILower(part), "light-dark(") {
						return "", false
					}
					if _, valid := c.one(part); !valid {
						return "", false
					}
				}
				return value, true
			}
			return value, name == "url" || name == "src" || name == "image-set" || name == "cross-fade" || strings.HasSuffix(name, "-gradient")
		}
		for _, function := range []string{"matrix", "translate", "scale", "rotate", "skew", "perspective"} {
			if strings.HasPrefix(name, function) {
				return value, parser.Supports("(transform:" + value + ")")
			}
		}
		return "", false
	}
	if strings.Contains(value+c.Name, "\\") {
		got, rest := syntax.Identifier(value)
		want, _ := syntax.Identifier(c.Name)
		// Keep the token escaped for the computed-value syntax check.
		return value, got == want && rest == ""
	}
	return value, value == c.Name
}

// A length like these depends on the font of an element.
var FontUnit = regexp.MustCompile(`(?i)(^|[\s(,])[-+]?[0-9.]+(em|ex|ch|ic|cap|lh|rem|rex|rch|ric|rcap|rlh|cqw|cqh|cqi|cqb|cqmin|cqmax)([\s),]|$)`)

// registration is a checked @property rule.
type Registration struct {
	Syntax   valueSyntax
	Inherits bool
	initial  string
}

func Register(width, height int, rules map[string]parser.Registration) map[string]*Registration {
	var out map[string]*Registration
	for name, rule := range rules {
		if !rule.Scripted && !ValidPropertySyntax(rule.Syntax) {
			rule.Syntax = "*"
		}
		r, ok := readRegistration(rule)
		if !ok {
			continue
		}
		if out == nil {
			out = map[string]*Registration{}
		}
		if r.Syntax != nil && r.initial != "" {
			units := cssvalue.Units{Length: func(unit string) (float64, bool) { return cssvalue.RelativeLength(unit, 0, 0, width, height) }}
			if resolved, valid := cssvalue.ResolveNumbers(r.initial, &units, cssvalue.Numeric{}); valid {
				r.initial = resolved
			}
		}
		out[name] = r
	}
	return out
}

// ValidPropertySyntax reports whether a syntax descriptor can be used.
func ValidPropertySyntax(text string) bool { _, ok := parseSyntax(text); return ok }

// CheckRegistration reports whether a script can register a property like this.
func CheckRegistration(rule parser.Registration) bool {
	_, ok := readRegistration(rule)
	return ok
}

func readRegistration(rule parser.Registration) (*Registration, bool) {
	spec, ok := parseSyntax(rule.Syntax)
	if !ok {
		return nil, false
	}
	r := &Registration{Syntax: spec, Inherits: rule.Inherits, initial: rule.Initial}
	if spec != nil && rule.Initial != "" {
		if r.initial, ok = spec.Match(syntax.WithoutComments(rule.Initial)); !ok {
			return nil, false
		}
		// The initial value may not depend on an element.
		if r.initial, ok = r.Computed(r.initial, func(s string) (string, bool) { return cssvalue.ResolveNumbers(s, nil, cssvalue.Numeric{}) }, false); !ok || FontUnit.MatchString(r.initial) {
			return nil, false
		}
	}
	return r, true
}

// Computed gives the value that a typed property computes to. Colours take the
// dark one of a light-dark() pair if dark is set.
func (r *Registration) Computed(value string, numbers func(string) (string, bool), dark bool) (string, bool) {
	if r.Syntax == nil {
		return value, true
	}
	if numbers != nil && strings.Contains(value, "sibling-") {
		var valid bool
		if value, valid = numbers(value); !valid {
			return "", false
		}
		numbers = nil
	}
	value, ok := r.Syntax.Match(value)
	if !ok {
		return "", false
	}
	if numbers != nil {
		if value, ok = numbers(value); !ok {
			return "", false
		}
	}
	if slices.ContainsFunc(r.Syntax, func(c component) bool { return c.Name == "<integer>" }) && strings.Contains(value, ".") {
		// Mathematics can give an integer a fraction.
		parts := strings.FieldsFunc(value, func(c rune) bool { return c == ' ' || c == ',' })
		for i, part := range parts {
			v, err := cssvalue.Number(part)
			if err != nil {
				return value, true
			}
			parts[i] = cssvalue.Plain(math.Floor(v + .5))
		}
		separator := " "
		if strings.Contains(value, ",") {
			separator = ", "
		}
		value = strings.Join(parts, separator)
	}
	if slices.ContainsFunc(r.Syntax, func(c component) bool { return c.Name == "<color>" }) {
		if c, items, ok := r.Syntax.Items(value); ok && c.Name == "<color>" {
			for i, item := range items {
				item = colour.LightDark(item, dark)
				items[i] = item
				// Keep references to the element's text colour until the value is used.
				if ink, ok := colour.Read(item, colour.Context{Dark: dark}); ok && !strings.Contains(syntax.ASCIILower(item), "currentcolor") {
					items[i] = ink.Text()
				}
			}
			return c.Join(items), true
		}
	}
	return value, true
}
