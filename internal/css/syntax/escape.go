package syntax

import (
	"strings"
	"unicode/utf8"
)

// escaped reads what follows a backslash: a character, or its number in hex
// and the space that can end that.
func escaped(s string) (rune, int) {
	i, code := 0, rune(0)
	for i < len(s) && i < 6 {
		d := strings.IndexByte("0123456789abcdef", s[i]|0x20)
		if d < 0 || s[i] < '0' {
			break
		}
		code = code<<4 | rune(d)
		i++
	}
	if i == 0 {
		if s == "" {
			return utf8.RuneError, 0
		}
		return utf8.DecodeRuneInString(s)
	}
	if code == 0 || !utf8.ValidRune(code) {
		code = utf8.RuneError
	}
	if strings.HasPrefix(s[i:], "\r\n") {
		i += 2
	} else if i < len(s) && strings.IndexByte(" \t\n\f\r", s[i]) >= 0 {
		i++
	}
	return code, i
}

// UnescapeNames writes the escaped letters of names as themselves, so that a value
// can be compared with keywords. Strings and addresses are left as they are,
// and so is a character that would not be part of a name without its escape.
func UnescapeNames(s string) string {
	var out strings.Builder
	named := false // the last character was part of a name
	for i := 0; i < len(s); {
		c := s[i]
		if c == '"' || c == '\'' {
			j := i + 1
			for ; j < len(s) && s[j] != c; j++ {
				if s[j] == '\\' {
					j++
				}
			}
			j = min(j+1, len(s))
			out.WriteString(s[i:j])
			i, named = j, false
			continue
		}
		if c == '\\' {
			r, size := escaped(s[i+1:])
			if r > 127 && r != utf8.RuneError || r < 128 && (NameStart(byte(r)) || named && (r == '-' || r >= '0' && r <= '9')) {
				out.WriteRune(r)
				named = true
			} else {
				out.WriteString(s[i : i+1+size])
				named = true
			}
			i += 1 + size
			continue
		}
		out.WriteByte(c)
		i++
		if c == '(' && named && out.Len() >= 4 && strings.EqualFold(out.String()[out.Len()-4:], "url(") {
			if rest := strings.TrimLeft(s[i:], " \t\r\n\f"); rest != "" && rest[0] != '"' && rest[0] != '\'' {
				j := i
				for ; j < len(s) && s[j] != ')'; j++ {
					if s[j] == '\\' {
						j++
					}
				}
				j = min(j, len(s))
				out.WriteString(s[i:j])
				i = j
			}
		}
		named = NameStart(c) || c == '-' || named && c >= '0' && c <= '9'
	}
	return out.String()
}

// ConsumeEscape reads the bytes after a backslash in a name. A line break
// cannot be escaped here. Quoted strings handle continuations separately.
func ConsumeEscape(s string) (rune, string, bool) {
	if len(s) > 0 && strings.IndexByte("\r\n\f", s[0]) >= 0 {
		return 0, s, false
	}
	r, n := escaped(s)
	return r, s[n:], true
}

// Quoted reads a string starting at its opening quote and returns the remaining input.
func Quoted(s string) (string, string, bool) {
	if len(s) == 0 || s[0] != '\'' && s[0] != '"' {
		return "", s, false
	}
	var out strings.Builder
	for rest := s[1:]; len(rest) > 0; {
		switch rest[0] {
		case s[0]:
			return out.String(), rest[1:], true
		case '\r', '\n', '\f':
			return "", "", false
		case '\\':
			// A string continues over an escaped line break.
			if tail, ok := strings.CutPrefix(rest[1:], "\r\n"); ok {
				rest = tail
				continue
			}
			if len(rest) > 1 && strings.IndexByte("\r\n\f", rest[1]) >= 0 {
				rest = rest[2:]
				continue
			}
			r, tail, ok := ConsumeEscape(rest[1:])
			if !ok {
				return "", "", false
			}
			out.WriteRune(r)
			rest = tail
		default:
			out.WriteByte(rest[0])
			rest = rest[1:]
		}
	}
	return "", "", false
}
