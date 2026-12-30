package parser

import (
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
)

// Imports returns what follows each leading @import. An invalid rule can come
// first, and valid reports whether a rule's selector is.
func Imports(src string, valid func(selector string) bool) []string {
	s := syntax.Scanner{Rest: strings.TrimPrefix(src, byteOrderMark)}
	var imports []string
	for s.Rest != "" && len(imports) < syntax.MaxListItems {
		statement, sep := s.Take("{;")
		statement = uncommented(statement)
		name, value := statement, ""
		if i := strings.IndexAny(statement, " \t\r\n\f\"'("); i > 0 {
			name, value = statement[:i], strings.TrimSpace(statement[i:])
		}
		name = syntax.ASCIILower(syntax.UnescapeNames(name))
		if name == "@import" && sep != '{' {
			if sep == 0 {
				value, _ = syntax.CloseValue(value)
			}
			imports = append(imports, value)
			continue
		}
		switch {
		case statement == "":
		case !atRule(statement):
			if sep != '{' || valid(statement) {
				return imports
			}
		case atRules[name] && (sep == '{' || name == "@namespace"):
			return imports
		}
		if sep == '{' {
			s.Take("}")
		}
	}
	return imports
}

// address reads a statement's only value, a string or url().
func address(raw string) (string, bool) {
	if len(raw) == 0 || raw[0] != '\'' && raw[0] != '"' && (len(raw) < 4 || !strings.EqualFold(raw[:4], "url(")) {
		return "", false
	}
	return syntax.Address(raw)
}

// ResourceURLs visits literal url() references, including those inside other
// functions and custom properties. Skip strings and comments just as the
// declaration parser does. A font src resolves separately from image values.
func ResourceURLs(src string, visit func(address string, font bool)) {
	s := syntax.Scanner{Rest: src}
	font := false
	for s.Rest != "" {
		prefix, sep := s.Take("({};:,")
		switch sep {
		case '{', '}', ';':
			font = false
		case ':':
			font = strings.EqualFold(prefix, "src")
		case '(':
			if len(prefix) < 3 || !strings.EqualFold(prefix[len(prefix)-3:], "url") {
				continue
			}
			if len(prefix) > 3 && !strings.ContainsAny(prefix[len(prefix)-4:len(prefix)-3], " \r\n\t\f") {
				continue
			}
			args := strings.TrimLeft(s.Rest, " \t\r\n\f")
			var value string
			if len(args) > 0 && args[0] != '\'' && args[0] != '"' {
				end := syntax.AddressEnd(s.Rest)
				if end == len(s.Rest) {
					return
				}
				value, s.Rest = s.Rest[:end], s.Rest[end+1:]
			} else {
				var end byte
				value, end = s.Take(")")
				if end != ')' {
					return
				}
			}
			if address, ok := syntax.Address("url(" + value + ")"); ok && address != "" {
				visit(address, font)
			}
		}
	}
}
