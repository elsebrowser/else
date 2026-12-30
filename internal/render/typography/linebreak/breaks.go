// Package linebreak finds CSS line break opportunities in text.
package linebreak

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// class says how a character behaves at the end of a line. The names are those
// of Unicode's line breaking algorithm (UAX #14), less the classes that no rule
// here tells apart.
type class byte

const (
	classAL class = iota // letters and symbols
	classNU              // digits
	classID              // ideographs, kana, Hangul and emoji
	classCJ              // small kana, which only strict text keeps with what is before
	classNS              // nothing breaks before these
	classOP              // opening punctuation
	classCL              // closing punctuation
	classCP              // the same, but joined to a letter after it
	classEX              // exclamation and question marks
	classIS              // separators within a number
	classSY              // a solidus
	classQU              // quotation marks
	classPi              // a quotation mark that opens
	classPf              // a quotation mark that closes
	classBA              // a line can break after these
	classBB              // and before these
	classB2              // and on both sides of these
	classHY              // a hyphen
	classGL              // glue
	classIN              // leaders
	classPR              // before a number
	classPO              // after a number
	classZW              // a zero-width space
	classSH              // a soft hyphen
	classCM              // part of the character before it
)

const (
	SoftHyphen = '\u00ad'
	ZeroSpace  = '\u200b'
)

// classes lists the characters whose class doesn't follow from their category.
var classes = func() map[rune]class {
	out := map[rune]class{}
	for c, text := range map[class]string{
		classOP: "([{\u00a1\u00bf\u201a\u201e\u301d\ufe17\ufe35\ufe37\ufe39\ufe3b\ufe3d\ufe3f\ufe41\ufe43\ufe47",
		classCL: "}\u3001\u3002\u301e\u301f\ufe11\ufe12\ufe18\ufe36\ufe38\ufe3a\ufe3c\ufe3e\ufe40\ufe42\ufe44\ufe48\ufe50\ufe52\uff0c\uff0e\uff61\uff64",
		classCP: ")]",
		classEX: "!?\u05c6\u061b\u061e\u061f\u06d4\u07f9\u0f0d\u0f0e\u0f0f\u0f10\u0f11\u0f14\u1802\u1803\u1808\u1809\u1944\u1945\u2762\u2763\u2cf9\u2cfe\ua60e\ua876\ua877\ufe15\ufe16\ufe56\ufe57\uff01\uff1f",
		classIS: ",.:;\u037e\u0589\u060c\u060d\u07f8\u2044\ufe10\ufe13\ufe14",
		classSY: "/",
		classQU: "\"'\u275b\u275c\u275d\u275e",
		classBA: "|\u1680\u2000\u2001\u2002\u2003\u2004\u2005\u2006\u2008\u2009\u200a\u205f\u3000\u058a\u05be\u0964\u0965\u0e5a\u0e5b\u0f0b\u0f34\u0f7f\u0f85\u0fbe\u0fbf\u0fd2\u104a\u104b\u1361\u1400\u16eb\u16ec\u16ed\u1735\u1736\u17d4\u17d5\u17d8\u17da\u1804\u1805\u1b5a\u1b5b\u1b5d\u1b5e\u1b5f\u1b60\u1c3b\u1c3c\u1c3d\u1c3e\u1c3f\u1c7e\u1c7f\u2010\u2012\u2013\u2027\u2056\u2058\u2059\u205a\u205b\u205d\u205e\u2cfa\u2cfb\u2cfc\u2cff\u2e0e\u2e0f\u2e10\u2e11\u2e12\u2e13\u2e14\u2e15\u2e17\u2e19\u2e2a\u2e2b\u2e2c\u2e2d\u2e30\ua4fe\ua4ff\ua8ce\ua8cf\ua92e\ua92f",
		classBB: "\u00b4\u02c8\u02cc\u02df\u0f01\u0f02\u0f03\u0f04\u0f06\u0f07\u0f09\u0f0a\u0fd0\u0fd1\u0fd3\u1806\ua874\ua875\u1ffd",
		classB2: "\u2014\u2e3a\u2e3b",
		classHY: "-",
		classGL: "\u00a0\u034f\u035c\u035d\u035e\u035f\u0360\u0361\u0362\u0f08\u0f0c\u0f12\u0fd9\u0fda\u180e\u2007\u2011\u202f\u2060\ufeff",
		classIN: "\u2024\u2025\u2026\u22ef\ufe19",
		classNS: "\u17d6\u203c\u203d\u2047\u2048\u2049\u3005\u301c\u303b\u303c\u309b\u309c\u309d\u309e\u30a0\u30fb\u30fd\u30fe\ua015\ufe54\ufe55\uff1a\uff1b\uff65\uff9e\uff9f",
		classCJ: "\u3041\u3043\u3045\u3047\u3049\u3063\u3083\u3085\u3087\u308e\u3095\u3096\u30a1\u30a3\u30a5\u30a7\u30a9\u30c3\u30e3\u30e5\u30e7\u30ee\u30f5\u30f6\u30fc\uff67\uff68\uff69\uff6a\uff6b\uff6c\uff6d\uff6e\uff6f\uff70",
		classPR: "+\\\u00b1\u2116\u2212\u2213",
		classPO: "%\u00a2\u00b0\u060b\u066a\u2030\u2031\u2032\u2033\u2034\u2035\u2036\u2037\u20a7\u20b6\u20bb\u20be\u2103\u2109\ufdfc\ufe6a\uff05\uffe0",
		classZW: string(ZeroSpace),
		classSH: string(SoftHyphen),
	} {
		for _, ch := range text {
			out[ch] = c
		}
	}
	for ch := rune(0x31f0); ch <= 0x31ff; ch++ {
		out[ch] = classCJ
	}
	// Word dividers and marks of old scripts, which a line may end after.
	for _, r := range [][2]rune{{0x10100, 0x10102}, {0x1039f, 0x1039f}, {0x103d0, 0x103d0}, {0x1091f, 0x1091f}, {0x12470, 0x12470},
		{0xaa5d, 0xaa5f}, {0x10a50, 0x10a57}, {0xa60d, 0xa60d}, {0xa60f, 0xa60f}} {
		for ch := r[0]; ch <= r[1]; ch++ {
			out[ch] = classBA
		}
	}
	return out
}()

func classOf(ch rune) class {
	if c, ok := classes[ch]; ok {
		return c
	}
	switch {
	case ch >= '0' && ch <= '9':
		return classNU
	case ch < 0x80 && ch != '$':
		return classAL
	case unicode.IsMark(ch), unicode.Is(unicode.Cf, ch), ch >= 0x1160 && ch <= 0x11ff, ch >= 0x1f3fb && ch <= 0x1f3ff:
		return classCM
	case unicode.Is(unicode.Ps, ch):
		return classOP
	case unicode.Is(unicode.Pe, ch):
		return classCL
	case unicode.Is(unicode.Pi, ch):
		return classPi
	case unicode.Is(unicode.Pf, ch):
		return classPf
	case unicode.Is(unicode.Sc, ch):
		return classPR
	case unicode.Is(unicode.Nd, ch) && ch < 0xff00:
		return classNU
	case ch >= 0x2e80 && ch <= 0xa4cf, ch >= 0xac00 && ch <= 0xd7a3, ch >= 0xf900 && ch <= 0xfaff,
		ch >= 0xfe30 && ch <= 0xfe6f, ch >= 0xff00 && ch <= 0xffef, ch >= 0x1f000 && ch <= 0x1faff, ch >= 0x1100 && ch <= 0x11ff,
		ch >= 0x1b000 && ch <= 0x1b2ff, ch >= 0x20000 && ch <= 0x3fffd:
		return classID
	}
	return classAL
}

// eastAsian reports whether a character is one of those quotation marks don't
// hold on to.
func eastAsian(ch rune) bool {
	return ch >= 0x2e80 && ch <= 0xa4cf || ch >= 0xac00 && ch <= 0xd7a3 || ch >= 0xf900 && ch <= 0xfaff || ch >= 0xfe30 && ch <= 0xfe6f || ch >= 0xff00 && ch <= 0xffef || ch >= 0x20000 && ch <= 0x3fffd
}

// separates reports whether a character is a space that CSS never collapses,
// other than the non-breaking one.
func Separates(ch rune) bool { return ch > '\u00a0' && unicode.Is(unicode.Zs, ch) }

func korean(ch rune) bool { return ch >= 0xac00 && ch <= 0xd7a3 || ch >= 0x1100 && ch <= 0x11ff }

// worded reports whether keep-all holds a character to others like it and to
// brackets, which leaves breaks around other punctuation as they are.
func worded(ch rune) bool { return unicode.IsLetter(ch) || unicode.IsNumber(ch) }

// bracket reports whether a character is one that letters stay beside.
func bracket(c class) bool { return c == classOP || c == classCP }

// Rules are the properties that change where words can break.
type Rules struct {
	All, keep, Anywhere, loose, strict bool
	hangul                             bool // keep only Korean words together
	manual                             bool // keep text that is written without spaces together
	asian                              bool // the text is Chinese or Japanese
	hyphens                            bool // a soft hyphen allows a break
	spaces                             bool // a line can break after any space
}

func New(language, wordBreak, lineBreak, hyphens string, spaces bool) Rules {
	lang, _, _ := strings.Cut(strings.ToLower(language), "-")
	return Rules{
		All: wordBreak == "break-all", keep: wordBreak == "keep-all", hangul: wordBreak == "keep-hangul", manual: wordBreak == "manual",
		Anywhere: lineBreak == "anywhere", loose: lineBreak == "loose", strict: lineBreak == "strict",
		asian: lang == "ja" || lang == "zh", hyphens: hyphens != "none", spaces: spaces,
	}
}

func widePrefix(ch rune) bool {
	return strings.ContainsRune("\u00b1\u20ac\u2116\ufe69\uff04\uffe1\uffe5\uffe6", ch)
}

// loosened lets a line start with some marks that it otherwise can't.
func (r Rules) loosened(ch rune, c class) class {
	switch {
	case c == classCJ && r.strict:
		return classNS
	case c == classCJ:
		return classID
	case r.strict:
	case strings.ContainsRune("\u301c\u30a0", ch) && r.asian:
		return classID
	case !r.loose:
	case strings.ContainsRune("\u3005\u303b\u309d\u309e\u30fd\u30fe", ch):
		return classID
	case !r.asian:
	case strings.ContainsRune("\u30fb\uff1a\uff1b\uff65\u203c\u2047\u2048\u2049\uff01\uff1f\u2010\u2013", ch):
		return classID
	case c == classPO && ch > 0x7f && ch != '\u20b6', c == classPR && widePrefix(ch):
		return classID
	}
	return c
}

// Between reports whether a line can break between two characters with no space
// between them. Neither is a mark.
func (r Rules) Between(a, b rune) bool {
	was, is := classOf(a), classOf(b)
	if is == classZW || is == classCM || is == classSH && !r.Anywhere {
		return false
	}
	if was == classZW || was == classSH || r.Anywhere || r.spaces && was == classBA && Separates(a) {
		return true
	}
	if a >= '\u1970' && a <= '\u1974' && b >= '\u1950' && b <= '\u1962' && !r.keep {
		// A Tai Le tone letter ends the syllable before the next initial.
		return true
	}
	// Loose breaking permits leaders at line start, and hyphens after
	// ideographs even outside a Chinese or Japanese language run.
	if r.loose && (is == classIN || (was == classID || r.All && (was == classAL || was == classNU)) && (b == '\u2010' || b == '\u2013')) {
		return true
	}
	was, is = r.loosened(a, was), r.loosened(b, is)
	letter := func(c class) bool { return c == classAL || c == classNU }
	if r.All {
		// Letters break as ideographs do.
		if letter(was) {
			was = classID
		}
		if letter(is) {
			is = classID
		}
	}
	if r.keep && (worded(a) || bracket(was) || unicode.Is(unicode.Pe, a)) && (worded(b) || bracket(is)) {
		return false
	}
	if !r.All && !r.manual && was == classAL && is == classAL {
		if n := unspaced(a); n != 0 && n == unspaced(b) {
			return !leads(a) && !trails(b)
		}
	}
	if r.hangul && korean(a) && korean(b) {
		if was == classID {
			was = classAL
		}
		if is == classID {
			is = classAL
		}
	}
	switch is {
	case classGL:
		return was == classBA || was == classHY
	case classCL, classCP, classEX, classIS, classSY, classNS, classQU, classPf, classBA, classHY, classIN:
		return false
	case classPi:
		return eastAsian(a)
	}
	switch was {
	case classGL, classOP, classQU, classPi, classBB:
		return false
	case classPf:
		return eastAsian(b)
	case classB2:
		return is != classB2
	case classHY:
		return is != classNU
	case classIS, classSY:
		return !letter(is)
	case classCP:
		return !letter(is) && is != classPR && is != classPO
	case classCL:
		return is != classPR && is != classPO || eastAsian(a)
	case classPR:
		return !letter(is) && is != classID && is != classOP && is != classPR
	case classPO:
		return !letter(is) && is != classOP
	case classAL:
		return !letter(is) && is != classPR && is != classPO && (is != classOP || eastAsian(b))
	case classNU:
		return !letter(is) && is != classPR && is != classPO && (is != classOP || eastAsian(b))
	case classID:
		return is != classPO
	}
	return true
}

// unspaced returns the first letter of the script of a character, if it is one
// that is written without spaces between its words, and otherwise zero. There
// are no word lists here, so a line breaks between groups of its letters.
func unspaced(ch rune) rune {
	switch {
	case ch < 0x0e00 || ch > 0x17ff:
	case ch <= 0x0e7f:
		return 0x0e00 // Thai
	case ch <= 0x0eff:
		return 0x0e80 // Lao
	case ch >= 0x1000 && ch <= 0x109f:
		return 0x1000 // Burmese
	case ch >= 0x1780:
		return 0x1780 // Khmer
	}
	return 0
}

// leads reports whether a character is a Thai or Lao vowel that is written
// before its consonant.
func leads(ch rune) bool { return ch >= 0x0e40 && ch <= 0x0e44 || ch >= 0x0ec0 && ch <= 0x0ec4 }

// trails reports whether a letter goes with what is before it: the Thai and Lao
// vowels written after a consonant, and signs that repeat or shorten a word.
func trails(ch rune) bool {
	switch ch {
	case '\u0e2f', '\u0e30', '\u0e32', '\u0e33', '\u0e45', '\u0e46',
		'\u0eaf', '\u0eb0', '\u0eb2', '\u0eb3', '\u0ebd', '\u0ec6', '\u17d7':
		return true
	}
	return false
}

// holds reports whether a mark needs the letter after the one it is on: signs
// that stack Khmer and Burmese consonants, and the short a of Thai and Lao.
func holds(mark rune) bool {
	return mark == '\u17d2' || mark == '\u1039' || mark == '\u0e31' || mark == '\u0eb1'
}

// ends reports whether text starts with a consonant that closes the syllable
// before it, as its marks silence it or stack another below it.
func ends(text string) bool {
	first, n := utf8.DecodeRuneInString(text)
	script := unspaced(first)
	if script == 0 {
		return false
	}
	for _, ch := range text[n:] {
		switch {
		case ch == '\u0e4c' || ch == '\u0ecc' || ch == '\u103a' || ch == '\u1039':
			return true
		case !unicode.IsMark(ch) || script == 0x1000 && ch != '\u1037':
			return false
		}
	}
	return false
}

// Conjunct reports whether an Indic linker keeps a following consonant
// in the same cluster, even at an emergency break opportunity.
func Conjunct(link, next rune) bool {
	switch link {
	case '\u094d', '\u09cd', '\u0acd', '\u0b4d', '\u0c4d', '\u0d4d':
		return next&^0x7f == link&^0x7f && unicode.IsLetter(next)
	}
	return false
}

// Unbroken returns the length of the start of a word that has to stay
// together. Between ASCII characters a line only breaks after a hyphen, as
// browsers have it: before anything but closing punctuation, and before a digit
// only if the hyphen follows an ASCII letter or digit, so a minus sign stays.
// The word goes on from the character prior, if that isn't zero.
func (r Rules) Unbroken(prior rune, word string) int {
	before, last := rune(0), prior // the characters so far, less any marks
	flags := 0
	var linker rune
	joined, held := false, false
	for i, ch := range word {
		if i > 0 && ch == SoftHyphen && !r.hyphens {
			continue
		}
		if ch >= 0x80 && classOf(ch) == classCM || joined {
			if ch != '\u200d' {
				linker = ch
				held = held || holds(ch)
			}
			// Anywhere may break after a joiner in ordinary text, but
			// never between the pictographs of a joined emoji.
			joined = ch == '\u200d' && (!r.Anywhere || last >= 0x1f000 || last >= 0x2600 && last <= 0x27ff)
			continue
		}
		conjunct := Conjunct(linker, ch)
		linker = 0
		kept := held
		held = false
		flag := ch >= 0x1f1e6 && ch <= 0x1f1ff
		if flag {
			flags++
		} else {
			flags = 0
		}
		switch {
		case i == 0 || conjunct || flag && flags%2 == 0:
		case r.All || r.Anywhere:
			if r.Between(last, ch) {
				return i
			}
		case last == '-':
			plain := before < utf8.RuneSelf && (unicode.IsLetter(before) || unicode.IsDigit(before))
			var breaks bool
			switch {
			case ch >= '0' && ch <= '9':
				breaks = plain
			case ch < utf8.RuneSelf:
				breaks = !strings.ContainsRune("!$),./:;?]}", ch)
			default:
				breaks = unicode.IsLetter(ch) && (plain || unicode.IsLetter(before))
			}
			if breaks {
				return i
			}
		case last < utf8.RuneSelf && ch < utf8.RuneSelf:
		case !r.manual && (kept && unspaced(last) == unspaced(ch) || ends(word[i:])) && unspaced(last) != 0:
		case r.Between(last, ch):
			return i
		}
		before, last = last, ch
	}
	return len(word)
}

func Glue(ch rune) bool   { return classOf(ch) == classGL }
func Hyphen(ch rune) bool { return classOf(ch) == classHY }
