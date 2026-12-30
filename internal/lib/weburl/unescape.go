package weburl

import "strings"

// Unescape decodes the percent signs of what a data address holds. One that
// isn't followed by two hexadecimal digits is left as it is.
func Unescape(s string) string {
	if !strings.Contains(s, "%") {
		return s
	}
	digit := func(c byte) (byte, bool) {
		switch {
		case '0' <= c && c <= '9':
			return c - '0', true
		case 'a' <= c|0x20 && c|0x20 <= 'f':
			return c | 0x20 - 'a' + 10, true
		}
		return 0, false
	}
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) {
			high, ok := digit(s[i+1])
			low, too := digit(s[i+2])
			if ok && too {
				out = append(out, high<<4|low)
				i += 2
				continue
			}
		}
		out = append(out, s[i])
	}
	return string(out)
}
