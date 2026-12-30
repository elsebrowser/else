// Package syntax scans CSS text without interpreting rules or property values.
package syntax

import "strings"

const (
	MaxListItems = 4096
	maxTokens    = 400_000
	MaxDepth     = 32
	MaxRuleDepth = 128 // stylesheet blocks, scanned iteratively
)

// Scanner consumes CSS from Rest, counting punctuation across successive calls.
type Scanner struct {
	Rest   string
	tokens int
}

// Take consumes through the first delimiter outside strings, comments and nested groups.
// It returns a zero delimiter at the end of the input or on a limit violation.
func (s *Scanner) Take(delims string) (string, byte) {
	var buf strings.Builder
	var quote byte
	var stack []byte
	limit := MaxDepth
	if delims == "}" {
		limit = MaxRuleDepth
	}
	start := 0
	broken := 0 // end of the last string cut short by a line break
	for i := 0; i < len(s.Rest); i++ {
		c := s.Rest[i]
		if c == '\\' {
			i++
			continue
		}
		if quote != 0 {
			if c == '\n' {
				broken = i + 1
			}
			if c == quote || c == '\n' {
				quote = 0
			}
			continue
		}
		if c == '"' || c == '\'' {
			quote = c
			continue
		}
		if c == '(' && strings.IndexByte(delims, c) < 0 && BareURL(s.Rest, i) {
			// Nothing in an address without quotes means anything else.
			i += AddressEnd(s.Rest[i:])
			continue
		}
		if c == '/' && strings.HasPrefix(s.Rest[i:], "/*") {
			buf.WriteString(s.Rest[start:i])
			buf.WriteByte(' ')
			end := strings.Index(s.Rest[i+2:], "*/")
			if end < 0 {
				s.Rest = ""
				return TrimSelector(buf.String()), 0
			}
			i += end + 3
			start = i + 1
			continue
		}
		// Only CSS punctuation can delimit a token or change nesting.
		switch c {
		case '{', '}', '[', ']', '(', ')', ';', ':', ',', '!':
			s.tokens++
		default:
			continue
		}
		if s.tokens > maxTokens {
			s.Rest = ""
			return "", 0
		}
		if len(stack) == 0 && strings.IndexByte(delims, c) >= 0 {
			part := s.Rest[start:i]
			s.Rest = s.Rest[i+1:]
			if start == 0 {
				return TrimSelector(part), c
			}
			buf.WriteString(part)
			return TrimSelector(buf.String()), c
		}
		if j := strings.IndexByte("([{", c); j >= 0 {
			if len(stack) >= limit {
				s.Rest = ""
				return "", 0
			}
			stack = append(stack, ")]}"[j])
		} else if len(stack) > 0 && c == stack[len(stack)-1] {
			stack = stack[:len(stack)-1]
		}
	}
	part := s.Rest[start:]
	if start != 0 {
		buf.WriteString(part)
		part = buf.String()
	}
	// Keep the line break that ended a string at the end of the input, so
	// the value is not mistaken for one whose string the input left open.
	tail := ""
	if broken > 0 && strings.TrimSpace(s.Rest[broken:]) == "" {
		tail = "\n"
	}
	s.Rest = ""
	return TrimSelector(part) + tail, 0
}

// BareURL reports whether the bracket at i starts a url() without quotes.
func BareURL(src string, i int) bool {
	if i < 3 || !strings.EqualFold(src[i-3:i], "url") {
		return false
	}
	if i > 3 {
		if c := src[i-4]; NameStart(c) || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '\\' || c >= 0x80 {
			return false
		}
	}
	rest := strings.TrimLeft(src[i+1:], " \t\r\n\f")
	return rest == "" || rest[0] != '"' && rest[0] != '\''
}

// AddressEnd returns the index of the next closing bracket that has no
// backslash before it, or the length of src.
func AddressEnd(src string) int {
	for i := 0; i < len(src); i++ {
		switch src[i] {
		case '\\':
			i++
		case ')':
			return i
		}
	}
	return len(src)
}

// TrimSelector preserves a final escaped space in a CSS token.
func TrimSelector(s string) string {
	s = strings.TrimLeft(s, " \n\r\f\t")
	t := strings.TrimRight(s, " \n\r\f\t")
	if len(t) < len(s) && (len(t)-len(strings.TrimRight(t, "\\")))%2 == 1 {
		return s[:len(t)+1]
	}
	return t
}
