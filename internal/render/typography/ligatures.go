package typography

import (
	"maps"
	"slices"
	"strings"

	ot "github.com/elsebrowser/else/internal/render/typography/opentype"
)

// findLigatures are the single glyphs that a font draws some letters in a row with,
// such as f and i. Each has a private character that stands for it, which is
// only for measuring and drawing. The text itself never changes.
type ligatures struct {
	glyphs map[rune]uint16
	first  map[uint16][]ligature
}

type ligature struct {
	rest  []uint16 // the glyphs after the first
	glyph uint16
	r     rune
}

// firstLigature starts the private characters, after those for letters that
// join. Icon fonts have thousands, as they name each icon with one.
const (
	firstLigature = 0x108000
	maxLigatures  = 0x4000
	maxComponents = 64
)

type found struct {
	first uint16
	ligature
}

// findLigatures lists those of the features, in the order that the font tries them.
func findLigatures(g ot.Table, features Features, language string, swapped map[int]ot.Table) (out []found) {
	some := g.Script("latn", language)
	if some == nil {
		some = g.Script("DFLT", language)
	}
	for _, index := range slices.Sorted(maps.Keys(chosen(g, features, some, swapped))) {
		for kind, sub := range g.Subtables(index) {
			if kind != 4 {
				continue
			}
			for glyph, at := range sub.At(sub.U16(2)).Covered() {
				if at >= sub.U16(4) {
					break
				}
				set := sub.At(sub.U16(6 + 2*at))
				for j := range set.U16(0) {
					l := set.At(set.U16(2 + 2*j))
					n := l.U16(2)
					if n < 2 || n > maxComponents || 2+2*n > len(l) {
						continue
					}
					if len(out) == maxLigatures {
						return out
					}
					f := found{first: uint16(glyph)}
					f.glyph = uint16(l.U16(0))
					for k := range n - 1 {
						f.rest = append(f.rest, uint16(l.U16(4+2*k)))
					}
					out = append(out, f)
				}
			}
		}
	}
	return out
}

// newLigatures gives each ligature its character, and adds that to the glyphs of
// a font. It returns nil if there are none.
func newLigatures(all []found, glyphs map[rune]uint16, count int) *ligatures {
	l := &ligatures{glyphs: glyphs, first: map[uint16][]ligature{}}
	for i, f := range all {
		if f.glyph == 0 || int(f.glyph) >= count {
			continue
		}
		f.r = firstLigature + rune(i)
		glyphs[f.r] = f.glyph
		l.first[f.first] = append(l.first[f.first], f.ligature)
	}
	if len(l.first) == 0 {
		return nil
	}
	return l
}

// At returns the ligature that some text starts with, and its number of letters.
func (l *ligatures) at(text []rune) (rune, int) {
	glyph := func(r rune) uint16 {
		if r >= firstForm {
			return 0
		}
		return l.glyphs[r]
	}
	first := glyph(text[0])
	if first == 0 {
		return 0, 0
	}
next:
	for _, c := range l.first[first] {
		if len(c.rest) >= len(text) {
			continue
		}
		for i, want := range c.rest {
			if glyph(text[i+1]) != want {
				continue next
			}
		}
		return c.r, len(c.rest) + 1
	}
	return 0, 0
}

// Ligated returns text with the ligatures of its font in the place of their
// letters, to measure or draw, and how many letters each character of it stands
// for. That is nil when the text has none.
func Ligated(s Style, text string) (string, []int) {
	// Small capitals and raised letters can be drawn from other sizes.
	if !RelaxedWPTFonts || s.Web == nil || s.Caps != "" || s.Raised != "" || len(text) < 2 {
		return text, nil
	}
	l := s.Web.featured(s).ligatures
	if l != nil && s.Web.Static != nil {
		// Its features are not applied to its glyphs, so this looks for them.
		if set, _ := FeatureSettings(s.Features); set != nil {
			if on, ok := set["liga"]; ok && on == 0 {
				l = nil
			}
		}
	}
	if l == nil {
		return text, nil
	}
	runes := []rune(text)
	var out strings.Builder
	var letters []int
	done := 0 // letters written
	write := func(to int) {
		for ; done < to; done++ {
			out.WriteRune(runes[done])
			letters = append(letters, 1)
		}
	}
	for i := 0; i < len(runes); {
		r, n := l.at(runes[i:])
		if n == 0 {
			i++
			continue
		}
		write(i)
		out.WriteRune(r)
		letters = append(letters, n)
		i += n
		done = i
	}
	if letters == nil {
		return text, nil
	}
	write(len(runes))
	return out.String(), letters
}
