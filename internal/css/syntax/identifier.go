package syntax

import "strings"

// IdentPrefix reads the unescaped name prefix, including a possible leading hyphen.
func IdentPrefix(s string) (string, string) {
	i := 0
	for ; i < len(s); i++ {
		c := s[i]
		if c == '-' || NameStart(c) || i > 0 && c >= '0' && c <= '9' {
			continue
		}
		break
	}
	return s[:i], s[i:]
}

// Identifier reads a CSS identifier, decoding escapes and rejecting a lone hyphen.
func Identifier(s string) (string, string) {
	if s == "-" || len(s) > 1 && s[0] == '-' && s[1] >= '0' && s[1] <= '9' {
		return "", s
	}
	name, rest := IdentPrefix(s)
	if !strings.HasPrefix(rest, "\\") {
		if name == "-" {
			return "", s
		}
		return name, rest
	}
	var out strings.Builder
	out.WriteString(name)
	for len(rest) > 0 {
		if rest[0] == '\\' {
			r, tail, ok := ConsumeEscape(rest[1:])
			if !ok {
				return "", s
			}
			out.WriteRune(r)
			rest = tail
		} else if rest[0] >= '0' && rest[0] <= '9' {
			out.WriteByte(rest[0])
			rest = rest[1:]
		} else {
			part, tail := IdentPrefix(rest)
			if part == "" {
				break
			}
			out.WriteString(part)
			rest = tail
		}
	}
	return out.String(), rest
}
