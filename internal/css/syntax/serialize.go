package syntax

import (
	"fmt"
	"strings"
)

// IdentText escapes a name as CSSOM serializes an identifier.
func IdentText(name string) string {
	var b strings.Builder
	runes := []rune(name)
	for i, r := range runes {
		digit := r >= '0' && r <= '9'
		switch {
		case r == 0:
			b.WriteRune('\ufffd')
		case r < 0x20 || r == 0x7f, digit && (i == 0 || i == 1 && runes[0] == '-'):
			fmt.Fprintf(&b, "\\%x ", r)
		case r == '-' && len(runes) == 1:
			b.WriteString("\\-")
		case r >= 0x80 || r == '-' || r == '_' || digit || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z':
			b.WriteRune(r)
		default:
			b.WriteByte('\\')
			b.WriteRune(r)
		}
	}
	return b.String()
}

// StringText serializes a CSS string including its quotes.
func StringText(value string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range value {
		switch {
		case r == 0:
			b.WriteRune('\ufffd')
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, "\\%x ", r)
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// JoinTokens separates token spellings with a single space.
func JoinTokens(t []Token) string {
	words := make([]string, len(t))
	for i := range t {
		words[i] = t[i].Text
	}
	return strings.Join(words, " ")
}
