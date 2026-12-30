package syntax

import (
	"regexp"
	"strings"
)

// Address reads the address in a url() or a string.
func Address(raw string) (string, bool) {
	if len(raw) >= 4 && strings.EqualFold(raw[:4], "url(") {
		var arg, tail string
		if BareURL(raw, 3) {
			end := AddressEnd(raw)
			if end == len(raw) {
				return "", false
			}
			arg, tail = TrimSelector(raw[4:end]), raw[end+1:]
		} else {
			var ok bool
			if arg, tail, ok = FunctionArgs(raw[3:]); !ok {
				return "", false
			}
		}
		if strings.TrimSpace(tail) != "" {
			return "", false
		}
		raw = arg
	}
	if len(raw) > 0 && (raw[0] == '\'' || raw[0] == '"') {
		if len(raw) < 2 || raw[0] != raw[len(raw)-1] {
			return "", false
		}
		raw = raw[1 : len(raw)-1]
	} else if strings.ContainsAny(raw, "\"'( \t\r\n\f") && !strings.Contains(raw, "\\") {
		return "", false
	}
	if !strings.Contains(raw, "\\") {
		return raw, !strings.ContainsAny(raw, "\r\n\f")
	}
	var out strings.Builder
	for i := 0; i < len(raw); {
		if raw[i] != '\\' {
			out.WriteByte(raw[i])
			i++
			continue
		}
		r, tail, ok := ConsumeEscape(raw[i+1:])
		if !ok {
			i += 2 // a string goes on over an escaped line break
			continue
		}
		out.WriteRune(r)
		i = len(raw) - len(tail)
	}
	return out.String(), true
}

// CloseValue ends the strings and blocks left open at the end of a
// style sheet.
func CloseValue(value string) (string, bool) {
	var stack []byte
	for i := 0; i < len(value); i++ {
		switch c := value[i]; c {
		case '\\':
			i++
		case '"', '\'':
			end := 0
			for ; i+1+end < len(value) && value[i+1+end] != c; end++ {
				if value[i+1+end] == '\\' {
					end++
				}
			}
			if i+1+end >= len(value) {
				// A line break ends a string badly.
				if strings.ContainsAny(value[i+1:], "\n\r\f") {
					return "", false
				}
				value += string(c)
				end = len(value) - i - 2
			}
			i += end + 1
		case '/':
			if strings.HasPrefix(value[i:], "/*") {
				end := strings.Index(value[i+2:], "*/")
				if end < 0 {
					value = value[:i]
					break
				}
				i += end + 3
			}
		case '(':
			if BareURL(value, i) {
				end := i + 1 + AddressEnd(value[i+1:])
				if end == len(value) {
					value += ")"
				}
				if _, valid := Address(value[i-3 : end+1]); !valid {
					return "", false
				}
				i = end
				continue
			}
			kind := byte(')')
			if i >= 3 && strings.EqualFold(value[i-3:i], "var") {
				kind = 'v'
			}
			stack = append(stack, kind)
		case '[':
			stack = append(stack, ']')
		case '{':
			stack = append(stack, '}')
		case ')', ']', '}':
			if len(stack) == 0 || stack[len(stack)-1] != c && !(c == ')' && stack[len(stack)-1] == 'v') {
				return "", false
			}
			stack = stack[:len(stack)-1]
		case '<':
			if strings.HasPrefix(value[i:], "<!--") {
				i += 3
			}
		case ';', '!':
			if len(stack) == 0 || stack[len(stack)-1] == 'v' {
				return "", false
			}
		}
	}
	for i := len(stack) - 1; i >= 0; i-- {
		if stack[i] == 'v' {
			stack[i] = ')'
		}
		value += string(stack[i])
	}
	return value, true
}

var comment = regexp.MustCompile(`(?s)/\*.*?\*/`)

func WithoutComments(s string) string { return comment.ReplaceAllString(s, " ") }
