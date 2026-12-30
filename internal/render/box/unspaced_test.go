package box_test

import (
	"fmt"
	"testing"
)

// The lines of a paragraph, by where each word starts.
func TestWrapsWithoutSpaces(t *testing.T) {
	const style = `<body style="margin:0;font:16px/20px monospace"><div id=a style="width:%s;%s">%s</div>`
	// Allow two and a half glyphs per line with the available fallback font.
	_, ref := lay(t, fmt.Sprintf(style, "auto", "", `<span id=ref>中</span>`), 390)
	width := fmt.Sprintf("%gpx", 2.5*float64(ref["ref"].Bounds.Dx()))
	for _, tc := range []struct {
		width, css, text string
		lines            int
	}{
		{width, "", "中文字中文字", 3},
		{width, "word-break:keep-all", "中文字中文字", 1},
		{"30px", "word-break:break-all", "aaaaaa", 2},
		{"60px", "", "aaaa<wbr>aaaa", 2},
		{"60px", "", "aaaa&shy;aaaa", 2},
		{"60px", "hyphens:none", "aaaa&shy;aaaa", 1},
		{"60px", "", "<nobr>aaa aaa</nobr>", 1},
		{"30px", "white-space:break-spaces", "a     a", 3},
	} {
		_, g := lay(t, fmt.Sprintf(style, tc.width, tc.css, tc.text), 390)
		if got := g["a"].Bounds.Dy() / 20; got != tc.lines {
			t.Errorf("%s in %s: %d lines, want %d", tc.text, tc.css, got, tc.lines)
		}
	}
}
