package text

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/elsebrowser/else/internal/dom/document"
)

// Plain preserves literal markup and line breaks without terminal controls.
func Plain(body []byte) string {
	return sanitize(document.PlainText(body), true)
}

// Diagnostic keeps untrusted error messages on a single line.
func Diagnostic(message string) string {
	return sanitize(message, false)
}

// Sanitize after HTML entity decoding and formatting. Preserve ordinary
// right-to-left text, but show explicit direction changes as code points.
func sanitize(s string, multiline bool) string {
	var out strings.Builder
	out.Grow(len(s))
	for _, r := range strings.ToValidUTF8(s, "\uFFFD") {
		switch {
		case multiline && r == '\n':
			out.WriteByte('\n')
		case multiline && r == '\t':
			out.WriteString("    ")
		case unicode.Is(unicode.Bidi_Control, r):
			fmt.Fprintf(&out, "<%U>", r)
		case unicode.IsControl(r) || r == '\u2028' || r == '\u2029':
			if !multiline {
				fmt.Fprintf(&out, "<%U>", r)
			}
		default:
			out.WriteRune(r)
		}
	}
	return out.String()
}
