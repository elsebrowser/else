package syntax

import "strings"

// SelectorList splits only at top-level commas, preserving quoted values.
func SelectorList(src string) []string {
	s := Scanner{Rest: src}
	var parts []string
	for {
		part, sep := s.Take(",")
		parts = append(parts, part)
		if sep == 0 || len(parts) > MaxListItems {
			return parts
		}
	}
}

// FunctionArgs consumes one parenthesized argument, respecting nested groups and strings.
func FunctionArgs(src string) (string, string, bool) {
	rest, ok := strings.CutPrefix(src, "(")
	if !ok {
		return "", "", false
	}
	s := Scanner{Rest: rest}
	args, end := s.Take(")")
	return args, s.Rest, end == ')'
}

// SplitTop splits outside brackets and strings.
func SplitTop(s string, separator byte) []string {
	var out []string
	depth, start := 0, 0
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '"' || c == '\'':
			for i++; i < len(s) && s[i] != c; i++ {
				if s[i] == '\\' {
					i++
				}
			}
		case c == '\\':
			i++
		case c == '(' || c == '[' || c == '{':
			depth++
		case c == ')' || c == ']' || c == '}':
			depth--
		case c == separator && depth == 0:
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return append(out, s[start:])
}

// SplitValues splits shorthand fields or function arguments without splitting
// nested calls. A field can follow the end of a call with no space between.
func SplitValues(s string, comma bool) []string {
	depth, start := 0, 0
	var parts []string
	var quote rune
	escaped := false
	for i, r := range s {
		if escaped {
			escaped = false
			continue
		}
		if r == '\\' {
			escaped = true
			continue
		}
		if quote != 0 {
			if r == quote {
				quote = 0
			}
			continue
		}
		switch r {
		case '"', '\'':
			quote = r
		case '(':
			depth++
		case ')':
			depth--
			if depth < 0 {
				return nil
			}
			if next := s[i+1:]; depth == 0 && !comma && next != "" && !strings.ContainsRune(" \t\r\n\f/,)", rune(next[0])) {
				parts = append(parts, s[start:i+1])
				start = i + 1
			}
		default:
			if depth == 0 && (comma && r == ',' || !comma && strings.ContainsRune(" \t\r\n\f", r)) {
				if i > start || comma {
					parts = append(parts, strings.TrimSpace(s[start:i]))
				}
				start = i + 1
			}
		}
	}
	if depth != 0 {
		return nil
	}
	if start < len(s) || comma {
		parts = append(parts, strings.TrimSpace(s[start:]))
	}
	return parts
}
