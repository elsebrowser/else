package selector

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
)

// Text gives a selector list the form CSSOM serializes it in, which
// scripts read as a rule's selectorText. It fails for a list no rule may use.
// The namespaces are those the sheet declares, by prefix.
func Text(list string, namespaces map[string]string) (string, bool) {
	var out []string
	for _, part := range syntax.SelectorList(list) {
		if _, ok := parseSelector(part, namespaces); !ok {
			return "", false
		}
		out = append(out, complexText(part, selectorParser{namespaces: namespaces}))
	}
	return strings.Join(out, ", "), true
}

// NestedText is the form of a selector in a style rule, which names
// its parent with an ampersand, or in an @scope rule, which need not.
func NestedText(list string, scoped bool, namespaces map[string]string) (string, bool) {
	parts := syntax.SelectorList(list)
	for i, part := range parts {
		relative := part != "" && strings.IndexByte(">+~", part[0]) >= 0
		if part != "" && (relative || !scoped && !strings.Contains(part, "&")) {
			parts[i] = "& " + part
		}
	}
	text, ok := Text(strings.Join(parts, ","), namespaces)
	if !ok || !scoped {
		return text, ok
	}
	for i, part := range syntax.SelectorList(list) {
		parts[i] = complexText(part, selectorParser{namespaces: namespaces})
	}
	return strings.Join(parts, ", "), true
}

// complexText assumes a selector that parsed.
func complexText(s string, within selectorParser) string {
	var b strings.Builder
	s = syntax.TrimSelector(s)
	if s != "" && strings.ContainsAny(s[:1], ">+~") {
		b.WriteString(s[:1] + " ")
		s = syntax.TrimSelector(s[1:])
	}
	for s != "" {
		rest := compoundText(&b, s, within)
		if len(rest) == len(s) {
			break
		}
		s = syntax.TrimSelector(rest)
		if s == "" {
			break
		}
		if strings.ContainsAny(s[:1], ">+~") {
			b.WriteString(" " + s[:1] + " ")
			s = syntax.TrimSelector(s[1:])
		} else {
			b.WriteByte(' ')
		}
	}
	return b.String()
}

func compoundText(b *strings.Builder, s string, within selectorParser) string {
	var simple []string
	// A prefix that restricts no more than none would is left out.
	address, restricted := within.namespaces[""]
	space := ""
	if _, rest, explicit, _ := within.prefix(s); explicit {
		name, _ := syntax.Identifier(s)
		switch {
		case strings.HasPrefix(s, "*"):
			if restricted {
				space = "*|"
			}
		case name == "":
			space = "|"
		case !restricted || within.namespaces[name] != address:
			space = syntax.IdentText(name) + "|"
		}
		s = rest
	}
	if strings.HasPrefix(s, "*") {
		simple, s = append(simple, space+"*"), s[1:]
	} else if name, rest := syntax.Identifier(s); name != "" {
		simple, s = append(simple, space+syntax.IdentText(name)), rest
	}
	for s != "" {
		switch s[0] {
		case '&':
			simple, s = append(simple, "&"), s[1:]
			continue
		case '#', '.':
			name, rest := syntax.Identifier(s[1:])
			text := s[:1] + syntax.IdentText(name)
			if s[0] == '.' && strings.HasSuffix(name, "-") && strings.HasPrefix(rest, "*") {
				text, rest = text+"*", rest[1:]
			}
			simple, s = append(simple, text), rest
			continue
		case '[':
			text, rest := attributeText(s[1:])
			simple, s = append(simple, text), rest
			continue
		case ':':
			text, rest := pseudoText(s, selectorParser{namespaces: within.namespaces, inHas: within.inHas, simple: within.simple, partOnly: slices.ContainsFunc(simple, func(s string) bool { return strings.HasPrefix(s, "::part(") })})
			simple, s = append(simple, text), rest
			continue
		}
		break
	}
	// The universal selector is written only when it stands alone.
	if len(simple) > 1 && simple[0] == "*" {
		simple = simple[1:]
	}
	b.WriteString(strings.Join(simple, ""))
	return s
}

func attributeText(s string) (string, string) {
	var b strings.Builder
	b.WriteByte('[')
	s = strings.TrimSpace(s)
	if tail, any := strings.CutPrefix(s, "*|"); any && !strings.HasPrefix(tail, "=") {
		b.WriteString("*|")
		s = tail
	} else if tail, none := strings.CutPrefix(s, "|"); none && !strings.HasPrefix(tail, "=") {
		s = tail
	} else if name, tail := syntax.Identifier(s); name != "" && strings.HasPrefix(tail, "|") && !strings.HasPrefix(tail, "|=") {
		b.WriteString(syntax.IdentText(name) + "|")
		s = tail[1:]
	}
	name, s := syntax.Identifier(s)
	b.WriteString(syntax.IdentText(name))
	s = strings.TrimSpace(s)
	operator := ""
	if strings.HasPrefix(s, "=") {
		operator = "="
	} else if len(s) >= 2 && s[1] == '=' {
		operator = s[:2]
	}
	if operator != "" {
		s = strings.TrimSpace(s[len(operator):])
		var value string
		if s != "" && (s[0] == '"' || s[0] == '\'') {
			value, s, _ = syntax.Quoted(s)
		} else {
			value, s = syntax.Identifier(s)
		}
		b.WriteString(operator + syntax.StringText(value))
		s = strings.TrimSpace(s)
		if s != "" && strings.ContainsAny(s[:1], "iIsS") {
			b.WriteString(" " + syntax.ASCIILower(s[:1]))
			s = s[1:]
		}
	}
	b.WriteByte(']')
	return b.String(), strings.TrimPrefix(strings.TrimSpace(s), "]")
}

func pseudoText(s string, within selectorParser) (string, string) {
	colons := ":"
	if strings.HasPrefix(s, "::") {
		colons = "::"
	}
	name, rest := syntax.Identifier(s[len(colons):])
	name = syntax.ASCIILower(name)
	switch name {
	case "before", "after", "first-line", "first-letter":
		colons = "::"
	}
	if !strings.HasPrefix(rest, "(") {
		return colons + syntax.IdentText(name), rest
	}
	args, tail, _ := syntax.FunctionArgs(rest)
	var out string
	switch name {
	case "is", "where", "not", "has", "host", "host-context", "slotted", "has-slotted":
		within.inHas = within.inHas || name == "has"
		within.simple = within.simple || strings.HasPrefix(name, "host") || name == "slotted"
		out = selectorListText(args, name == "is" || name == "where", within)
	case "nth-child", "nth-last-child", "nth-of-type", "nth-last-of-type":
		formula, list, filtered := nthList(args)
		var test positionTest
		test.parse(formula)
		switch {
		case test.step == 0:
			out = strconv.Itoa(test.base)
		case test.step == 1:
			out = "n"
		case test.step == -1:
			out = "-n"
		default:
			out = strconv.Itoa(test.step) + "n"
		}
		if test.step != 0 && test.base != 0 {
			out += fmt.Sprintf("%+d", test.base)
		}
		if filtered {
			out += " of " + selectorListText(list, false, selectorParser{namespaces: within.namespaces})
		}
	case "part":
		var names []string
		for args = syntax.TrimSelector(args); args != ""; args = syntax.TrimSelector(args) {
			var part string
			if part, args = syntax.Identifier(args); part == "" {
				break
			}
			names = append(names, syntax.IdentText(part))
		}
		out = strings.Join(names, " ")
	case "highlight":
		if syntax.TrimSelector(args) == "*" {
			out = "*"
			break
		}
		value, _ := syntax.Identifier(syntax.TrimSelector(args))
		out = syntax.IdentText(value)
	case "lang":
		var ranges []string
		for _, arg := range syntax.SelectorList(args) {
			if arg != "" && (arg[0] == '"' || arg[0] == '\'') {
				value, _, _ := syntax.Quoted(arg)
				ranges = append(ranges, syntax.StringText(value))
			} else {
				value, _ := syntax.Identifier(arg)
				ranges = append(ranges, syntax.IdentText(value))
			}
		}
		out = strings.Join(ranges, ", ")
	default:
		out = strings.Join(syntax.SelectorList(args), ", ")
	}
	return colons + name + "(" + out + ")", tail
}

// A forgiving list keeps the selectors that do not parse as they were written.
func selectorListText(list string, forgiving bool, within selectorParser) string {
	var out []string
	for _, part := range syntax.SelectorList(list) {
		if forgiving {
			p := within
			p.remaining = maxComponents
			if _, ok := p.argument(part, within.inHas, true); !ok {
				out = append(out, syntax.TrimSelector(part))
				continue
			}
		}
		out = append(out, complexText(part, within))
	}
	return strings.Join(out, ", ")
}
