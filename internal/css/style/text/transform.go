// Package text handles CSS text transformations and Unicode word boundaries.
package text

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
	"golang.org/x/text/unicode/norm"
	"golang.org/x/text/width"
)

// TransformRun applies text-transform and tracks whether the next run
// starts in the same word, including across inline element boundaries.
func TransformRun(transform, lang, text string, inside bool) (string, bool) {
	next := inside
	if text != "" {
		next = EndsWordRun(text)
	}
	if transform == "" || transform == "none" {
		return text, next
	}
	for change := range strings.FieldsSeq(transform) {
		switch change {
		case "uppercase":
			text = recase(lang, text, true)
		case "lowercase":
			text = recase(lang, text, false)
		case "capitalize":
			text = capitalize(text, inside, lang)
		case "math-auto":
			if r, n := utf8.DecodeRuneInString(text); n == len(text) && n > 0 {
				text = string(mathItalic(r))
			}
		}
	}
	// CSS applies casing before character-width transformations.
	for change := range strings.FieldsSeq(transform) {
		switch change {
		case "full-size-kana":
			text = strings.Map(fullSizeKana, text)
		case "full-width":
			text = width.Widen.String(text)
		}
	}
	return text, next
}

func casingLanguage(tag string) string {
	lang, rest, _ := strings.Cut(strings.ToLower(tag), "-")
	script, _, _ := strings.Cut(rest, "-")
	if len(script) == 4 {
		switch lang {
		case "el":
			if script != "grek" {
				return ""
			}
		case "lt", "tr", "az", "nl":
			if script != "latn" {
				return ""
			}
		}
	}
	return lang
}

// Greek capitals lose stress marks. Keep the accent on disjunctive eta
// and mark hiatus explicitly when the preceding vowel loses its accent.
func greekUpper(text string) string {
	chars := []rune(norm.NFD.String(cases.Upper(language.Und).String(text)))
	var out strings.Builder
	hiatus := false
	for i := 0; i < len(chars); {
		base := chars[i]
		start := i
		i++
		out.WriteRune(base)
		if !unicode.Is(unicode.Greek, base) {
			hiatus = false
			continue
		}
		diaeresis := hiatus && (base == 'Ι' || base == 'Υ')
		hiatus = false
		for i < len(chars) && unicode.IsMark(chars[i]) {
			switch chars[i] {
			case '\u0301', '\u0300', '\u0342':
				hiatus = strings.ContainsRune("ΑΕΗΟΩ", base)
				if base == 'Η' && (start == 0 || !lettered(chars[start-1])) && (i+1 == len(chars) || !lettered(chars[i+1])) {
					out.WriteRune(chars[i])
				}
			case '\u0308':
				diaeresis = true
			case '\u0313', '\u0314', '\u0304', '\u0306':
			default:
				out.WriteRune(chars[i])
			}
			i++
		}
		if diaeresis {
			out.WriteRune('\u0308')
		}
	}
	return norm.NFC.String(out.String())
}

func recase(languageTag string, text string, upper bool) string {
	lang := casingLanguage(languageTag)
	special := lang == "tr" || lang == "az" || lang == "lt" || lang == "el" || lang == "nl"
	if plain := strings.IndexFunc(text, func(ch rune) bool { return ch >= utf8.RuneSelf }) < 0; plain && !special {
		if upper {
			return strings.ToUpper(text)
		}
		return strings.ToLower(text)
	}
	tag := language.Und
	if special {
		tag = language.Make(lang)
	}
	if upper {
		if lang == "el" {
			return greekUpper(text)
		}
		return cases.Upper(tag).String(text)
	}
	return cases.Lower(tag).String(text)
}

// capitalize puts the first letter of each word in title case.
func capitalize(text string, inside bool, lang string) string {
	lang = casingLanguage(lang)
	// Dutch treats IJ as a single initial, even in mixed-case text.
	dutchI := false
	var out strings.Builder
	for _, ch := range text {
		initial := !inside && (unicode.IsLetter(ch) || unicode.IsNumber(ch))
		if initial {
			if (lang == "tr" || lang == "az") && ch == 'i' {
				ch = 'İ'
			} else if ch >= utf8.RuneSelf {
				out.WriteString(cases.Title(language.Und, cases.NoLower).String(string(ch)))
				inside = true
				dutchI = false
				continue
			} else {
				ch = unicode.ToTitle(ch)
			}
		} else if dutchI && ch == 'j' {
			ch = 'J'
		}
		dutchI = initial && lang == "nl" && ch == 'I'
		inside = lettered(ch)
		out.WriteRune(ch)
	}
	return out.String()
}

// EndsWordRun reports whether a following inline continues the last word.
func EndsWordRun(text string) bool {
	end, _ := utf8.DecodeLastRuneInString(text)
	return lettered(end)
}

// lettered reports whether a word goes on after a character.
func lettered(ch rune) bool {
	return unicode.IsLetter(ch) || unicode.IsNumber(ch) || unicode.IsMark(ch) || strings.ContainsRune("'\u2019_·\u00ad\u200d", ch)
}

// CSS Text small kana mappings preserve the script and character width.
var largeKana = map[rune]rune{
	'ぁ': 'あ', 'ぃ': 'い', 'ぅ': 'う', 'ぇ': 'え', 'ぉ': 'お', 'っ': 'つ', 'ゃ': 'や', 'ゅ': 'ゆ', 'ょ': 'よ', 'ゎ': 'わ', 'ゕ': 'か', 'ゖ': 'け',
	'ァ': 'ア', 'ィ': 'イ', 'ゥ': 'ウ', 'ェ': 'エ', 'ォ': 'オ', 'ッ': 'ツ', 'ャ': 'ヤ', 'ュ': 'ユ', 'ョ': 'ヨ', 'ヮ': 'ワ', 'ヵ': 'カ', 'ヶ': 'ケ',
	'ㇰ': 'ク', 'ㇱ': 'シ', 'ㇲ': 'ス', 'ㇳ': 'ト', 'ㇴ': 'ヌ', 'ㇵ': 'ハ', 'ㇶ': 'ヒ', 'ㇷ': 'フ', 'ㇸ': 'ヘ', 'ㇹ': 'ホ', 'ㇺ': 'ム', 'ㇻ': 'ラ', 'ㇼ': 'リ', 'ㇽ': 'ル', 'ㇾ': 'レ', 'ㇿ': 'ロ',
	0x1b132: 'こ', 0x1b150: 'ゐ', 0x1b151: 'ゑ', 0x1b152: 'を', 0x1b155: 'コ', 0x1b164: 'ヰ', 0x1b165: 'ヱ', 0x1b166: 'ヲ', 0x1b167: 'ン',
	'ｧ': 'ｱ', 'ｨ': 'ｲ', 'ｩ': 'ｳ', 'ｪ': 'ｴ', 'ｫ': 'ｵ', 'ｬ': 'ﾔ', 'ｭ': 'ﾕ', 'ｮ': 'ﾖ', 'ｯ': 'ﾂ',
}

func fullSizeKana(r rune) rune {
	if large, ok := largeKana[r]; ok {
		return large
	}
	return r
}

// MathML Core italic mappings. The mathematical italic h is Planck's
// constant, and the uppercase Greek range has a theta symbol before sigma.
func mathItalic(r rune) rune {
	switch {
	case r == 'h':
		return 'ℎ'
	case r >= 'A' && r <= 'Z':
		return 0x1d434 + (r - 'A')
	case r >= 'a' && r <= 'z':
		return 0x1d44e + (r - 'a')
	case r >= 'Α' && r <= 'Ω' && r != 0x3a2:
		return 0x1d6e2 + (r - 'Α')
	case r >= 'α' && r <= 'ω':
		return 0x1d6fc + (r - 'α')
	}
	switch r {
	case 'ı':
		return 0x1d6a4
	case 'ȷ':
		return 0x1d6a5
	case 'ϴ':
		return 0x1d6f3
	case '∇':
		return 0x1d6fb
	case '∂':
		return 0x1d715
	case 'ϵ':
		return 0x1d716
	case 'ϑ':
		return 0x1d717
	case 'ϰ':
		return 0x1d718
	case 'ϕ':
		return 0x1d719
	case 'ϱ':
		return 0x1d71a
	case 'ϖ':
		return 0x1d71b
	}
	return r
}
