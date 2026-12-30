package syntax

// ASCIILower folds ASCII letters without changing byte offsets, even in invalid UTF-8.
func ASCIILower(s string) string {
	for i := 0; i < len(s); i++ {
		if s[i] >= 'A' && s[i] <= 'Z' {
			out := []byte(s)
			for ; i < len(out); i++ {
				if out[i] >= 'A' && out[i] <= 'Z' {
					out[i] += 'a' - 'A'
				}
			}
			return string(out)
		}
	}
	return s
}

// NameStart reports whether a byte starts a name without a hyphen or escape.
func NameStart(c byte) bool {
	return c == '_' || c > 127 || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}
