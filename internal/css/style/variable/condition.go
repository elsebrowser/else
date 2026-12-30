package variable

import (
	"strings"

	"github.com/elsebrowser/else/internal/css/media"
	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"
)

// choose takes the value of the first branch of an if() that holds.
func (v *Scope) choose(args string, st *Substitution, active []binding) (string, bool) {
	for _, branch := range syntax.SplitTop(args, ';') {
		parts := syntax.SplitTop(branch, ':')
		if len(parts) < 2 {
			if strings.TrimSpace(branch) == "" {
				continue
			}
			return "", false
		}
		condition := strings.TrimSpace(parts[0])
		match := syntax.ASCIILower(condition) == "else"
		if !match {
			match, _ = media.Condition(condition, func(name, arg string) (bool, bool) {
				switch name {
				case "style":
					return v.style(arg, st, active, false)
				case "media":
					if v == nil {
						return false, false
					}
					if text, ok := v.substitute(arg, st, active); ok {
						if !strings.HasPrefix(text, "(") && strings.ContainsAny(text, ":<>=") {
							text = "(" + text + ")"
						}
						return media.MatchScheme(text, v.Width, v.Height, v.Prefers), true
					}
				case "supports":
					return parser.Supports(arg), true
				}
				return false, false
			})
			if st.broken(active) {
				return "", false
			}
		}
		if match {
			return v.substitute(strings.TrimLeft(branch[len(parts[0])+1:], " \t\r\n\f"), st, active)
		}
	}
	return "", false
}

// style evaluates a style query against the values in scope. In a container
// query, unlike in if(), a value that isn't valid matches a property with none,
// and random values never match.
func (v *Scope) style(query string, st *Substitution, active []binding, container bool) (match, known bool) {
	return media.Condition("("+query+")", func(name, arg string) (bool, bool) {
		if name != "" {
			return false, false
		}
		if feature, value, ok := StyleDeclaration(arg); ok {
			value, ok = queriedValue(value)
			return ok && v.equals(Name(feature), value, st, active, container), ok
		}
		if strings.HasPrefix(arg, "--") {
			if name, rest := syntax.Identifier(arg); name != "" && rest == "" {
				_, exists := v.property(name, st, active)
				return exists, true
			}
		}
		return v.ranges(arg, st, active)
	})
}

// StyleDeclaration splits a style feature that gives a custom property a
// value. The name is as it was written.
func StyleDeclaration(arg string) (name, value string, ok bool) {
	if !strings.HasPrefix(arg, "--") {
		return "", "", false
	}
	_, rest := syntax.Identifier(arg)
	name = strings.TrimSpace(arg[:len(arg)-len(rest)])
	value, ok = strings.CutPrefix(strings.TrimSpace(rest), ":")
	return name, strings.TrimSpace(value), ok
}

// queriedValue takes !important off a value, which a style query ignores, and
// reports whether what is left could be the value of a custom property.
func queriedValue(value string) (string, bool) {
	if at := strings.LastIndexByte(value, '!'); at >= 0 && strings.EqualFold(strings.TrimSpace(value[at+1:]), "important") {
		value = strings.TrimSpace(value[:at])
	}
	return value, len(syntax.SplitTop(value, ';')) < 2 && len(syntax.SplitTop(value, '!')) < 2
}

// StyleFeature reports whether a test in a style query is one that has an answer.
func StyleFeature(arg string) bool {
	if _, value, ok := StyleDeclaration(arg); ok {
		_, ok = queriedValue(value)
		return ok
	}
	if name, rest := syntax.Identifier(arg); strings.HasPrefix(name, "--") && rest == "" {
		return true
	}
	_, _, ok := SplitComparison(arg)
	return ok
}

func (v *Scope) equals(name, want string, st *Substitution, active []binding, container bool) bool {
	if container {
		st.random = false
	}
	got, exists := v.property(name, st, active)
	want, ok := v.substitute(want, st, active)
	if container && st.random {
		return false
	}
	if !ok {
		return container && !exists
	}
	if v == nil {
		return false
	}
	r := v.Registered[name]
	switch keyword := syntax.ASCIILower(want); keyword {
	case "revert", "revert-layer", "revert-rule":
		return false
	case "inherit", "unset", "initial":
		if keyword == "initial" || keyword == "unset" && r != nil && !r.Inherits {
			if r == nil {
				return !exists
			}
			return exists && got == r.initial
		}
		above, ok := v.Parent.property(name, st, active)
		if r != nil && v.Parent == nil {
			above, ok = r.initial, r.initial != ""
		}
		return ok == exists && strings.TrimSpace(got) == strings.TrimSpace(above)
	}
	if r != nil && r.Syntax != nil {
		if want, ok = r.Computed(want, v.Numbers, v.Dark); !ok {
			return false
		}
	}
	return exists && strings.TrimSpace(got) == strings.TrimSpace(want)
}

// SplitComparison splits a test such as --a > 3px or 1 < --b <= 4.
func SplitComparison(query string) (operands, operators []string, ok bool) {
	depth, start := 0, 0
	for i := 0; i < len(query); i++ {
		switch query[i] {
		case '(':
			depth++
		case ')':
			depth--
		case '<', '>', '=':
			if depth > 0 {
				continue
			}
			end := i + 1
			if query[i] != '=' && end < len(query) && query[end] == '=' {
				end++
			}
			operands = append(operands, strings.TrimSpace(query[start:i]))
			operators = append(operators, query[i:end])
			start, i = end, end-1
		}
	}
	operands = append(operands, strings.TrimSpace(query[start:]))
	if len(operators) == 0 || len(operators) > 2 || len(operators) == 2 && (operators[0][0] != operators[1][0] || operators[0] == "=") {
		return nil, nil, false
	}
	for _, text := range operands {
		if text == "" || len(syntax.SplitTop(text, ';')) > 1 || len(syntax.SplitTop(text, '!')) > 1 {
			return nil, nil, false
		}
	}
	return operands, operators, true
}

// ranges evaluates a comparison.
func (v *Scope) ranges(query string, st *Substitution, active []binding) (match, known bool) {
	operands, operators, ok := SplitComparison(query)
	if !ok {
		return false, false
	}
	var values []float64
	var kinds []int
	for _, text := range operands {
		ok := true
		if strings.HasPrefix(text, "--") {
			text, ok = v.property(Name(text), st, active)
		} else {
			text, ok = v.substitute(text, st, active)
		}
		if ok && v != nil && v.Numbers != nil {
			text, ok = v.Numbers(strings.TrimSpace(text))
		}
		if !ok {
			return false, true
		}
		x, kind, ok := value.ResolveDimension(text, nil)
		if !ok {
			return false, true
		}
		values, kinds = append(values, x), append(kinds, kind)
	}
	for i, operator := range operators {
		a, b := values[i], values[i+1]
		zero := kinds[i] == value.KindNumber && a == 0 && kinds[i+1] == value.KindLength || kinds[i+1] == value.KindNumber && b == 0 && kinds[i] == value.KindLength
		if kinds[i] != kinds[i+1] && !zero {
			return false, true
		}
		holds := false
		switch operator {
		case "<":
			holds = a < b
		case "<=":
			holds = a <= b
		case ">":
			holds = a > b
		case ">=":
			holds = a >= b
		case "=":
			holds = a == b
		}
		if !holds {
			return false, true
		}
	}
	return true, true
}
