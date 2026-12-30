package typography

import (
	"github.com/elsebrowser/else/internal/render/typography/linebreak"
	"iter"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Clusters splits text into the parts that breaking a word must keep whole,
// each with its offset. Marks, emoji modifiers, joined emoji and flag pairs
// stay together. The text should already be normalized.
func Clusters(text string) iter.Seq2[int, string] {
	return func(yield func(int, string) bool) {
		start, flags := 0, 0
		var prev rune
		for i, ch := range text {
			flag := ch >= 0x1f1e6 && ch <= 0x1f1ff
			joined := linebreak.Conjunct(prev, ch) || prev == '\u200d' || ch == '\u200d' || unicode.IsMark(ch) ||
				ch == 0x0e33 || ch == 0x0eb3 || // Thai and Lao spacing vowels
				ch >= 0x1f3fb && ch <= 0x1f3ff || flag && flags%2 == 1
			if i > 0 && !joined {
				if !yield(start, text[start:i]) {
					return
				}
				start = i
			}
			if flag {
				flags++
			} else {
				flags = 0
			}
			prev = ch
		}
		if start < len(text) {
			yield(start, text[start:])
		}
	}
}

// Marked reports whether text starts with a mark, which goes on what is before it.
func Marked(text string) bool {
	r, _ := utf8.DecodeRuneInString(text)
	return combining(r)
}

// Show C0 controls as control pictures, except for CSS whitespace.
// Formatting characters that only affect line breaking draw nothing.
func visibleRune(r rune) rune {
	switch r {
	case '\ufeff', '\u2060', '\u200b', '\u00ad':
		return -1
	case '\t', '\n', '\r':
		return r
	}
	if r >= 0 && r < 0x20 {
		return 0x2400 + r
	}
	if r == 0x7f {
		return 0x2421
	}
	return r
}

// Visible returns the characters to measure and paint.
func Visible(text string) string {
	for _, r := range text {
		if visibleRune(r) != r {
			return strings.Map(visibleRune, text)
		}
	}
	return text
}
