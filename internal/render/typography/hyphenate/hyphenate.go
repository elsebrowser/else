// Package hyphenate finds where a word can be divided at the end of a line. It
// uses the patterns of the TeX hyphenation project and Liang's method: each
// pattern scores the places between some letters, the highest score at a place
// counts, and a word can be divided where that is odd.
package hyphenate

import (
	"cmp"
	_ "embed"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// The licences in the files ask for their notices to be kept with them.
var (
	//go:embed hyph-en-us.tex
	english string
	//go:embed hyph-de-1996.tex
	german string
)

// The fewest characters to leave before and after a hyphen, and to divide a word
// of, as in Chrome. The English file asks for three letters after one.
const (
	fewestBefore = 2
	fewestAfter  = 2
	fewest       = 5
)

type patterns struct {
	scores  map[string][]byte // by letters, for the places before, between and after them
	words   map[string][]byte // words that the patterns get wrong
	longest int
}

// Each is read when a page first needs it.
var languages = map[string]func() *patterns{
	"en": sync.OnceValue(func() *patterns { return parse(english) }),
	"de": sync.OnceValue(func() *patterns { return parse(german) }),
}

// Points returns the offsets at which a word can be divided, in a language given
// by its tag. The word has any punctuation and digits that are next to it. Only
// English and German have patterns, those of American and reformed spelling. As in
// Chrome, an English word is left whole if the first of its characters is a capital,
// which a quote before it is not.
func Points(language, word string) []int {
	return WithLimits(language, word, [3]int{})
}

// WithLimits applies CSS word, prefix and suffix minima to automatic points.
func WithLimits(language, word string, limits [3]int) []int {
	minimum, before, after := cmp.Or(limits[0], fewest), cmp.Or(limits[1], fewestBefore), cmp.Or(limits[2], fewestAfter)
	tag, _, _ := strings.Cut(language, "-")
	tag = strings.ToLower(tag)
	load := languages[tag]
	if load == nil || utf8.RuneCountInString(word) < minimum {
		return nil
	}
	if first, _ := utf8.DecodeRuneInString(word); tag == "en" && unicode.IsUpper(first) {
		return nil
	}
	// The patterns are for a word without the punctuation around it, but take a
	// digit as part of it.
	inside := func(ch rune) bool { return unicode.IsLetter(ch) || unicode.IsDigit(ch) }
	start := max(0, strings.IndexFunc(word, inside))
	letters, at := []rune{'.'}, []int{0}
	for i, ch := range strings.TrimRightFunc(word[start:], func(ch rune) bool { return !inside(ch) }) {
		if !unicode.IsLetter(ch) {
			ch = 0 // a full stop is the end of a word in the patterns
		}
		letters, at = append(letters, unicode.ToLower(ch)), append(at, start+i)
	}
	letters = append(letters, '.')
	n := len(letters) - 2
	if n < minimum || before >= n || after >= n {
		return nil
	}
	p := load()
	// scores[i] is for the place before letters[i].
	scores := make([]byte, len(letters)+1)
	if known, ok := p.words[string(letters[1:n+1])]; ok {
		copy(scores[1:], known)
	} else {
		for i := range letters {
			for end := i + 1; end <= min(len(letters), i+p.longest); end++ {
				for j, v := range p.scores[string(letters[i:end])] {
					scores[i+j] = max(scores[i+j], v)
				}
			}
		}
	}
	var out []int
	for i := before + 1; i <= n+1-after; i++ {
		if scores[i]%2 == 1 {
			out = append(out, at[i])
		}
	}
	return out
}

// parse reads the \patterns and \hyphenation lists of a TeX file.
func parse(source string) *patterns {
	p := &patterns{scores: map[string][]byte{}, words: map[string][]byte{}}
	list := ""
	for line := range strings.Lines(source) {
		line, _, _ = strings.Cut(line, "%")
		for field := range strings.FieldsSeq(line) {
			switch {
			case strings.HasPrefix(field, `\`):
				list = strings.TrimSuffix(field, "{")
			case field == "}":
				list = ""
			case list == `\patterns`:
				letters, scores := split(field, func(ch rune) byte {
					if ch >= '0' && ch <= '9' {
						return byte(ch - '0')
					}
					return 0
				}, "0123456789")
				p.scores[letters] = scores
				p.longest = max(p.longest, len([]rune(letters)))
			case list == `\hyphenation`:
				letters, scores := split(field, func(rune) byte { return 1 }, "-")
				p.words[letters] = scores
			}
		}
	}
	return p
}

// split takes the marks out of an entry, and returns the score of the place
// before each letter and after the last.
func split(entry string, score func(rune) byte, marks string) (string, []byte) {
	var letters strings.Builder
	scores := []byte{0}
	for _, ch := range entry {
		if strings.ContainsRune(marks, ch) {
			scores[len(scores)-1] = score(ch)
			continue
		}
		letters.WriteRune(ch)
		scores = append(scores, 0)
	}
	return letters.String(), scores
}
