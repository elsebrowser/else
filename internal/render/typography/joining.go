package typography

import (
	"image"
	"maps"
	"slices"
	"unicode"

	ot "github.com/elsebrowser/else/internal/render/typography/opentype"

	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
)

// The letters of Arabic and scripts like it change shape to join the ones
// beside them. Join gives each letter that does a private character that stands
// for its form. That is only for measuring and drawing, and is never the text
// that is copied or searched. A joinFace draws it with whatever its font has.

// The forms of a letter that joins others. One that joins none is as it was.
const (
	final = iota
	initial
	medial
	forms
)

// firstForm starts the private characters, and noForm draws nothing.
const (
	firstForm = 0x100000
	noForm    = 0x10fffd
)

// blocks hold every letter that joins.
var blocks = [][2]rune{{0x600, 0x8ff}, {0x10800, 0x10fff}, {0x1e800, 0x1efff}}

func formed(r rune, form int) rune {
	n := rune(0)
	for _, b := range blocks {
		if r <= b[1] {
			n += r - b[0]
			break
		}
		n += b[1] - b[0] + 1
	}
	return firstForm + n*forms + rune(form)
}

// letter returns the letter that a private character is a form of.
func letter(r rune) (rune, int) {
	n, form := (r-firstForm)/forms, int((r-firstForm)%forms)
	for _, b := range blocks {
		size := b[1] - b[0] + 1
		if n < size {
			return b[0] + n, form
		}
		n -= size
	}
	return unicode.ReplacementChar, form
}

func inRanges(table [][2]rune, r rune) bool {
	_, ok := slices.BinarySearchFunc(table, r, func(t [2]rune, r rune) int {
		switch {
		case t[1] < r:
			return -1
		case t[0] > r:
			return 1
		}
		return 0
	})
	return ok
}

// joining reports the sides that a character joins on, and whether it is a mark
// that others join across.
func joining(r rune) (before, after, across bool) {
	switch {
	case r == '\u200d' || r == '\u0640' || r == '\u07fa':
		return true, true, false
	case r < 0x300 || r == '\u200c' || r >= 0x2066 && r <= 0x2069 || r >= 0x600 && r <= 0x605 || r == 0x6dd || r == 0x8e2:
		return false, false, false
	case inRanges(joinsBoth, r):
		return true, true, false
	case inRanges(joinsBefore, r):
		return true, false, false
	case inRanges(joinsAfter, r):
		return false, true, false
	}
	return false, false, r == 0x1e94b || unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf)
}

// Join returns text with the forms its letters are drawn in, a character for
// each, or nil if none joins another. parted reports whether something keeps a
// character from joining the one before it.
func Join(text []rune, parted func(i int) bool) []rune {
	var form []int8 // 1 if it joins the one before, and 2 if the one after
	last := -1      // the last character, if that joins the next
	for i, r := range text {
		if last >= 0 && parted(i) {
			last = -1
		}
		before, after, across := joining(r)
		if across {
			continue
		}
		if last >= 0 && before {
			if form == nil {
				form = make([]int8, len(text))
			}
			form[last] |= 2
			form[i] |= 1
		}
		if last = -1; after {
			last = i
		}
	}
	if form == nil {
		return nil
	}
	out := slices.Clone(text)
	for i, r := range text {
		if form[i] != 0 && r != '\u200d' {
			out[i] = formed(r, int(form[i])-1)
		}
	}
	return out
}

// lamAlef has the ligatures of lam with each alef after it, alone. The form that
// hasJoiningForms the letter before comes next.
var lamAlef = map[rune]rune{0x622: 0xfef5, 0x623: 0xfef7, 0x625: 0xfef9, 0x627: 0xfefb}

// Ligate puts the ligature of lam and alef, which Arabic is always written with,
// in the place of the lam where a face has it, and nothing in that of the alef.
// face returns that of two characters, or nil if they are drawn apart.
func Ligate(text []rune, face func(lam, alef int) font.Face) {
	for i, r := range text {
		if r != formed(0x644, initial) && r != formed(0x644, medial) {
			continue
		}
		n := i + 1
		for n < len(text) && unicode.Is(unicode.Mn, text[n]) {
			n++
		}
		if n == len(text) || text[n] < firstForm {
			continue
		}
		alef, form := letter(text[n])
		ligature := lamAlef[alef]
		if ligature == 0 || form != final {
			continue
		}
		if r == formed(0x644, medial) {
			ligature++
		}
		if f := face(i, n); f != nil {
			if _, ok := f.GlyphAdvance(ligature); ok {
				text[i], text[n] = ligature, noForm
			}
		}
	}
}

// Unligated reports whether a style turns off even the ligatures that a script
// is always written with.
func (s Style) Unligated() bool {
	if s.Features == "" {
		return false
	}
	set, _ := FeatureSettings(s.Features)
	on, ok := set["rlig"]
	return ok && on == 0
}

// joinFace draws the forms of letters that join. A font has them as
// substitutions, which its character map was given, or as the characters that
// Unicode has for them. Failing those the letter is as it is alone.
type joinFace struct{ font.Face }

func (f joinFace) known(r rune) rune {
	if r < firstForm || r == noForm {
		return r
	}
	if _, ok := f.Face.GlyphAdvance(r); ok {
		return r
	}
	base, form := letter(r)
	if p := presentation[base][form]; p != 0 {
		if _, ok := f.Face.GlyphAdvance(p); ok {
			return p
		}
	}
	return base
}

func (f joinFace) GlyphAdvance(r rune) (fixed.Int26_6, bool) {
	if r == noForm {
		return 0, true
	}
	return f.Face.GlyphAdvance(f.known(r))
}

func (f joinFace) GlyphBounds(r rune) (fixed.Rectangle26_6, fixed.Int26_6, bool) {
	if r == noForm {
		return fixed.Rectangle26_6{}, 0, true
	}
	return f.Face.GlyphBounds(f.known(r))
}

func (f joinFace) Glyph(dot fixed.Point26_6, r rune) (image.Rectangle, image.Image, image.Point, fixed.Int26_6, bool) {
	if r == noForm {
		return image.Rectangle{}, image.Transparent, image.Point{}, 0, true
	}
	return f.Face.Glyph(dot, f.known(r))
}

func (f joinFace) Kern(a, b rune) fixed.Int26_6 { return f.Face.Kern(f.known(a), f.known(b)) }

// scripts are the OpenType tags of the scripts whose letters join.
var scripts = []struct {
	table *unicode.RangeTable
	tag   string
}{
	{unicode.Arabic, "arab"}, {unicode.Syriac, "syrc"}, {unicode.Nko, "nko "}, {unicode.Mandaic, "mand"}, {unicode.Adlam, "adlm"},
	{unicode.Manichaean, "mani"}, {unicode.Psalter_Pahlavi, "phlp"}, {unicode.Hanifi_Rohingya, "rohg"}, {unicode.Sogdian, "sogd"}, {unicode.Chorasmian, "chrs"},
}

// hasJoiningForms reports whether a font has substitutions for letters that join.
func hasJoiningForms(g ot.Table) bool {
	list := g.At(g.U16(6))
	for i := range list.U16(0) {
		if p := 2 + i*6; p+6 <= len(list) && string(list[p:p+4]) == "fina" {
			return true
		}
	}
	return false
}

// join adds the forms of a font's letters to its character map, and reports
// whether it has any.
func join(g ot.Table, glyphs map[rune]uint16, features Features, count int) (changed bool) {
	formFeatures := [forms]string{final: "fina", initial: "init", medial: "medi"}
	made := map[rune]uint16{}
	for _, script := range scripts {
		some := g.Script(script.tag, "")
		if some == nil {
			some = g.Script("DFLT", "")
		}
		with := func(tag string) []substitution {
			f := maps.Clone(features)
			f[tag] = 1
			return substitutions(g, f, some, nil)
		}
		alone := with("isol")
		var steps [forms][]substitution
		for form, tag := range formFeatures {
			steps[form] = with(tag)
		}
		apply := func(r rune, glyph uint16, steps []substitution) {
			now := int(glyph)
			for _, step := range steps {
				now = step.apply(now)
			}
			if now != int(glyph) && now > 0 && now < count {
				made[r] = uint16(now)
			}
		}
		for r, glyph := range glyphs {
			if before, after, _ := joining(r); r == '\u200d' || !before && !after || !unicode.Is(script.table, r) {
				continue
			}
			apply(r, glyph, alone)
			for form := range steps {
				apply(formed(r, form), glyph, steps[form])
			}
		}
	}
	maps.Copy(glyphs, made)
	for alef, ligature := range lamAlef {
		for i, form := range []int{initial, medial} {
			if glyphs[ligature+rune(i)] != 0 {
				continue
			}
			if glyph := pairLigature(g, int(glyphs[formed(0x644, form)]), int(glyphs[formed(alef, final)])); glyph > 0 && glyph < count {
				glyphs[ligature+rune(i)] = uint16(glyph)
			}
		}
	}
	return len(made) > 0
}

// pairLigature returns the glyph that stands for two others, or 0.
func pairLigature(g ot.Table, a, b int) int {
	if a == 0 || b == 0 {
		return 0
	}
	lookups := g.At(g.U16(8))
	for i := range lookups.U16(0) {
		for kind, sub := range g.Subtables(i) {
			if kind != 4 {
				continue
			}
			at := sub.At(sub.U16(2)).Index(a, true)
			if at < 0 || at >= sub.U16(4) {
				continue
			}
			set := sub.At(sub.U16(6 + 2*at))
			for j := range set.U16(0) {
				if l := set.At(set.U16(2 + 2*j)); l.U16(2) == 2 && l.U16(4) == b {
					return l.U16(0)
				}
			}
		}
	}
	return 0
}
