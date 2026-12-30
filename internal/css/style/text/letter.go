package text

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

const Collapsible = " \t\n\r\f"

// LeadingLetter includes the punctuation on both sides, with any spaces between
// that and the letter, and everything that combines into one symbol.
func LeadingLetter(s, language string) string {
	s = strings.TrimLeft(s, Collapsible)
	end := 0
	next := func() rune {
		r, _ := utf8.DecodeRuneInString(s[end:])
		return r
	}
	marks := func() {
		for end < len(s) && unicode.IsMark(next()) {
			end += utf8.RuneLen(next())
		}
	}
	for end < len(s) && unicode.IsPunct(next()) {
		end += utf8.RuneLen(next())
		marks()
		marked := end
		for end < len(s) && (strings.ContainsRune(Collapsible, next()) || unicode.Is(unicode.Zs, next()) && next() != ideographicSpace) {
			end += utf8.RuneLen(next())
		}
		if end == len(s) {
			return s[:marked] // nothing but punctuation
		}
	}
	if end == len(s) || unicode.IsSpace(next()) || next() == utf8.RuneError {
		return ""
	}
	regional := func(r rune) bool { return r >= 0x1f1e6 && r <= 0x1f1ff }
	first := next()
	end += utf8.RuneLen(first)
	// Dutch IJ is one initial when the two letters have matching case.
	if (first == 'I' && next() == 'J') || (first == 'i' && next() == 'j') {
		if lang, _, _ := strings.Cut(language, "-"); strings.EqualFold(lang, "nl") {
			end++
		}
	}
	if regional(first) && end < len(s) && regional(next()) {
		end += utf8.RuneLen(next())
	}
	const joiner = '\u200d'
	linked := false // to the next consonant, by a virama
	for previous := first; end < len(s); {
		r := next()
		if r == utf8.RuneError || !unicode.IsMark(r) && r != joiner && previous != joiner && (r < 0x1f3fb || r > 0x1f3ff) && !(linked && unicode.IsLetter(r)) {
			break
		}
		end += utf8.RuneLen(r)
		linked = strings.ContainsRune(viramas, r) || linked && (unicode.IsMark(r) || r == joiner)
		previous = r
	}
	for at := end; end < len(s); {
		for end < len(s) && unicode.Is(unicode.Zs, next()) && !strings.ContainsRune(" \u00a0\u3000", next()) {
			end += utf8.RuneLen(next())
		}
		if end == len(s) || !unicode.IsPunct(next()) || unicode.In(next(), unicode.Ps, unicode.Pd) {
			return s[:at]
		}
		end += utf8.RuneLen(next())
		marks()
		at = end
	}
	return s[:end]
}

const ideographicSpace = '\u3000'

// viramas join two consonants into one symbol, in the scripts where Unicode
// keeps the two together.
const viramas = "\u094d\u09cd\u0acd\u0b4d\u0c4d\u0d4d"
