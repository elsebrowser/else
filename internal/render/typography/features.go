package typography

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/elsebrowser/else/internal/css/value"
	ot "github.com/elsebrowser/else/internal/render/typography/opentype"
)

// Features stores CSS OpenType settings. Parsing a tag does not grant the
// font permission to substitute glyphs.
type Features map[string]int

// FeatureSettings reads a font-feature-settings value.
func FeatureSettings(v string) (Features, bool) {
	if v == "" || v == "normal" {
		return nil, true
	}
	values := Features{}
	for part := range strings.SplitSeq(v, ",") {
		part = strings.TrimSpace(part)
		if len(part) < 6 || part[0] != '\'' && part[0] != '"' || part[5] != part[0] {
			return nil, false
		}
		n := 1
		switch rest := strings.ToLower(strings.TrimSpace(part[6:])); rest {
		case "", "on":
		case "off":
			n = 0
		default:
			var err error
			if n, err = value.WholeNumber(rest); err != nil || n < 0 {
				return nil, false
			}
		}
		values[part[1:5]] = n
	}
	return values, true
}

// String is the same for equal features, so that it can be part of a Style.
func (f Features) String() string {
	var out []string
	for _, tag := range slices.Sorted(maps.Keys(f)) {
		out = append(out, strconv.Quote(tag)+" "+strconv.Itoa(f[tag]))
	}
	return strings.Join(out, ",")
}

// variants are copies of a font whose characters map to other glyphs.
type variants struct {
	sync.Mutex
	fonts map[string]*WebFont
	bytes int

	described map[Descriptors]*WebFont
	widths    map[string]*widths // by the features and the values of the axes
}

const maxVariantBytes = 16 << 20

// featured is the font with its features applied to the glyph that each
// character has. The outlines, advances and kerning of those glyphs then
// follow without any other change.
func (w *WebFont) featured(s Style) *WebFont {
	if !RelaxedWPTFonts || w.Source == nil || w.variants == nil {
		return w
	}
	settings := s.Features
	set, varied := w.varied(s)
	key := settings + strings.Repeat("+", set)
	kern := 1
	if s.Kerning == "none" {
		key, kern = key+"-", 0
	}
	language := languageSystems[s.Language]
	key += language
	w.variants.Lock()
	defer w.variants.Unlock()
	if f := w.variants.fonts[key]; f != nil {
		return f
	}
	result := w
	features := Features{"calt": 1, "liga": 1, "clig": 1, "rlig": 1, "rvrn": 1, "kern": kern}
	for _, layer := range []string{w.Features, settings} {
		set, _ := FeatureSettings(layer)
		maps.Copy(features, set)
	}
	if glyphs, joined := w.substituted(features, language, varied); glyphs != nil && w.variants.bytes+w.Source.DataSize() <= maxVariantBytes {
		source := w.Source.Clone()
		if source.SetCharacterMap(glyphs) == nil {
			copied := *w
			copied.Source, copied.variants, copied.halves, copied.ligatures = source, nil, new(halves), joined
			if w.pairs != nil {
				copied.pairs = fontPairs(source)
			}
			if w.marks != nil {
				copied.marks = fontMarks(source)
			}
			w.variants.bytes += source.DataSize()
			result = &copied
		}
	}
	if w.variants.fonts == nil {
		w.variants.fonts = map[string]*WebFont{}
	}
	if len(w.variants.fonts) < 256 {
		w.variants.fonts[key] = result
	}
	return result
}

// varied finds the features that a font swaps for others at the weight, size
// and other axes of a style, by their number. set tells which swap that is, and
// is 0 for none.
func (w *WebFont) varied(s Style) (set int, swapped map[int]ot.Table) {
	sets := w.featureSets
	if len(sets) == 0 {
		return 0, nil
	}
	coords, err := w.Source.NormalizeCoordinates(w.coordinates(s))
	if err != nil {
		return 0, nil
	}
	for i := range min(sets.U16(6), 128) {
		if !sets.Offset32(8 + 8*i).Within(coords) {
			continue
		}
		swaps := sets.Offset32(12 + 8*i)
		swapped = map[int]ot.Table{}
		for j := range swaps.U16(4) {
			if p := 6 + 6*j; p+6 <= len(swaps) {
				swapped[swaps.U16(p)] = swaps.Offset32(p + 2)
			}
		}
		return i + 1, swapped
	}
	return 0, nil
}

// has reports whether the font can apply a feature.
func (w *WebFont) has(tag string) bool {
	if !RelaxedWPTFonts || w == nil || w.Source == nil {
		return false
	}
	data, _ := w.Source.Table("GSUB")
	return len(substitutions(ot.Table(data), Features{tag: 1}, nil, nil)) > 0
}

// substituted is the glyphs of the characters after substitution, with those of
// the ligatures, or nil when they are all the same.
func (w *WebFont) substituted(features Features, language string, swapped map[int]ot.Table) (map[rune]uint16, *ligatures) {
	data, _ := w.Source.Table("GSUB")
	steps := substitutions(ot.Table(data), features, nil, swapped)
	joins := hasJoiningForms(ot.Table(data))
	found := findLigatures(ot.Table(data), features, language, swapped)
	if len(steps) == 0 && !joins && len(found) == 0 {
		return nil, nil
	}
	glyphs, err := w.Source.CharacterMap()
	if err != nil {
		return nil, nil
	}
	count, changed := w.Source.GlyphCount(), false
	if joins {
		changed = join(ot.Table(data), glyphs, features, count)
	}
	for r, glyph := range glyphs {
		if r >= firstForm {
			continue
		}
		now := int(glyph)
		for _, step := range steps {
			now = step.apply(now)
		}
		if now != int(glyph) && now > 0 && now < count {
			glyphs[r], changed = uint16(now), true
		}
	}
	joined := newLigatures(found, glyphs, count)
	if !changed && joined == nil {
		return nil, nil
	}
	return glyphs, joined
}

type substitution struct {
	subtables []ot.Table
	alternate bool
	value     int
}

// chosen returns the values of the lookups of the features, by their number. Only
// the features numbered in some are used, if that is not nil. swapped holds those
// that the font has others for.
func chosen(g ot.Table, features Features, some []bool, swapped map[int]ot.Table) map[int]int {
	list := g.At(g.U16(6))
	values, seen := map[int]int{}, map[string]bool{}
	for i := range list.U16(0) {
		p := 2 + i*6
		if p+6 > len(list) {
			break
		}
		if some != nil && !some[i] {
			continue
		}
		tag := string(list[p : p+4])
		value := features[tag]
		if value == 0 || seen[tag] {
			continue
		}
		seen[tag] = true
		feature := list.At(list.U16(p + 4))
		if other, ok := swapped[i]; ok {
			feature = other
		}
		if tag == "calt" && !plain(g, feature) {
			continue
		}
		for j := range min(feature.U16(2), 128) {
			values[feature.U16(4+2*j)] = value
		}
	}
	return values
}

// plain reports whether all the lookups of a feature swap one glyph for another,
// with no regard to its neighbours.
func plain(g, feature ot.Table) bool {
	for j := range min(feature.U16(2), 128) {
		for kind := range g.Subtables(feature.U16(4 + 2*j)) {
			if kind != 1 {
				return false
			}
		}
	}
	return true
}

// substitutions lists the lookups of the features in the order of the font.
func substitutions(g ot.Table, features Features, some []bool, swapped map[int]ot.Table) []substitution {
	values := chosen(g, features, some, swapped)
	var out []substitution
	for _, index := range slices.Sorted(maps.Keys(values)) {
		var single, alternate []ot.Table
		for kind, sub := range g.Subtables(index) {
			switch kind {
			case 1:
				single = append(single, sub)
			case 3:
				alternate = append(alternate, sub)
			}
		}
		if single != nil {
			out = append(out, substitution{subtables: single})
		}
		if alternate != nil {
			out = append(out, substitution{alternate, true, values[index]})
		}
	}
	return out
}

func (s substitution) apply(glyph int) int {
	for _, t := range s.subtables {
		at := t.At(t.U16(2)).Index(glyph, true)
		if at < 0 {
			continue
		}
		switch {
		case s.alternate:
			if set := t.At(t.U16(6 + 2*at)); at < t.U16(4) && s.value <= set.U16(0) {
				return set.U16(2 * s.value)
			}
		case t.U16(0) == 1:
			return (glyph + t.U16(4)) & 0xffff
		case t.U16(0) == 2 && at < t.U16(4):
			return t.U16(6 + 2*at)
		}
		return glyph
	}
	return glyph
}
