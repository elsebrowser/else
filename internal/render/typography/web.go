package typography

import (
	"encoding/binary"
	"image"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/value"
	ot "github.com/elsebrowser/else/internal/render/typography/opentype"

	"github.com/coalaura/fonts"
	"github.com/coalaura/fonts/render"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// WebFont keeps the decoded font immutable across layouts and paint scales.
type WebFont struct {
	apple     applePairs
	em        [2]int16 // the typographic ascent and descent of a static font
	pairs     *pairData
	marks     *markData
	track     tracking
	halves    *halves // shared by copies of the font
	vertical  *verticalMetrics
	baselines *baselineSet
	System    bool
	Heavy     bool // bold as it is, whatever weight its rule gives
	Tall      bool // Helvetica, Times or Courier, which Chrome makes 15% taller to match Arial, Times New Roman and Courier New
	Static    *opentype.Font
	Descriptors
	variants  *variants
	ligatures *ligatures
	covered   UnicodeRanges // empty for every character
	Source    *fonts.Font
	Axes      []fonts.Axis
	colours   *colourTables // nil for a font of one colour

	featureSets ot.Table // GSUB feature variations, shared across styles
	wholeWidths bool     // variable font without horizontal advance variations
}

// Descriptors are what an @font-face rule says of how its font is drawn.
type Descriptors struct {
	Features             string     // a font-feature-settings value
	Settings             string     // a font-variation-settings value
	Ranges               string     // a unicode-range value, or empty for every character
	Slopes               [2]float64 // the least and most degrees that its font-style allows
	Sloped               bool       // whether that sets any
	Width                [2]float64 // the percentages of its font-width, or zero for any
	Scale                float64
	Ascent, Descent, Gap Metric // in ems of the scaled size
}

// Metric is a line metric that replaces the font's own when it is set.
type Metric struct {
	Value float64
	Set   bool
}

// Described is the same font as another @font-face rule uses it. Equal rules
// share a font, so that a new layout keeps the faces of the last one.
func (w *WebFont) Described(d Descriptors) *WebFont {
	if d == (Descriptors{}) || w.variants == nil {
		return w
	}
	if !w.varies("slnt") && !w.varies("ital") {
		d.Slopes, d.Sloped = [2]float64{}, false
		if d == (Descriptors{}) {
			return w
		}
	}
	v := w.variants
	v.Lock()
	defer v.Unlock()
	if f := v.described[d]; f != nil {
		return f
	}
	described := *w
	described.Descriptors, described.variants = d, new(variants)
	described.covered = ParseUnicodeRanges(d.Ranges)
	if v.described == nil {
		v.described = map[Descriptors]*WebFont{}
	}
	if len(v.described) < 64 {
		v.described[d] = &described
	}
	return &described
}

// NewWebFont shares horizontal pair adjustments across layout and paint.
func NewWebFont(src *fonts.Font, axes []fonts.Axis) *WebFont {
	w := &WebFont{Source: src, Axes: axes, pairs: fontPairs(src), marks: fontMarks(src), variants: new(variants), halves: new(halves), colours: colourTablesOf(src)}
	if src.HasTable("BASE") {
		base, _ := src.Table("BASE")
		w.baselines = readBaselines(base, int(src.UnitsPerEm()))
	}
	// Table returns a copy. Read the variation data once per font.
	var gsub ot.Table
	if RelaxedWPTFonts && src.HasTable("GSUB") {
		gsub, _ = src.Table("GSUB")
	}
	if len(axes) != 0 {
		if gsub.U16(2) != 0 {
			w.featureSets = gsub.Offset32(10)
		}
		hvar, _ := src.Table("HVAR")
		w.wholeWidths = len(hvar) == 0
	}
	if src.HasTable("vmtx") || len(gsub) != 0 {
		vhea, _ := src.Table("vhea")
		vmtx, _ := src.Table("vmtx")
		w.setVertical(vhea, vmtx, gsub, int(src.UnitsPerEm()))
	}
	return w
}

type verticalMetrics struct {
	steps  []substitution
	long   ot.Table
	em     int
	glyphs map[rune]uint16
}

func (w *WebFont) setVertical(header, metrics, gsub ot.Table, em int) {
	n := header.U16(34)
	var steps []substitution
	if RelaxedWPTFonts {
		steps = substitutions(gsub, Features{"vert": 1, "vkrn": 1}, nil, nil)
	}
	if em <= 0 || n == 0 || n > len(metrics)/4 {
		if len(steps) > 0 {
			w.vertical = &verticalMetrics{steps: steps}
		}
		return
	}
	w.vertical = &verticalMetrics{long: metrics[:4*n], em: em, steps: steps}
	if w.Source != nil {
		w.vertical.glyphs, _ = w.Source.CharacterMap()
	}
}

// VerticalForm enables the font's vertical alternates for upright clusters, and
// its vertical kerning in place of the horizontal.
// Horizontal compositions keep their ordinary glyphs.
func (s Style) VerticalForm() Style {
	if w := s.Web; w != nil && w.vertical != nil && len(w.vertical.steps) > 0 {
		on := Features{"vert": 1, "vkrn": 1, "kern": 0}
		if s.Kerning == "none" {
			on["vkrn"] = 0
		}
		set, _ := FeatureSettings(s.Features)
		maps.Copy(on, set)
		s.Features = on.String()
	}
	return s
}

func (v *verticalMetrics) form(i, count int) int {
	g := i
	for _, step := range v.steps {
		g = step.apply(g)
	}
	if g > 0 && g < count {
		return g
	}
	return i
}

// VerticalAdvance returns the upright advance in em, or zero if unavailable.
func (s Style) VerticalAdvance(r rune) float64 {
	w := s.Web
	if w == nil || w.vertical == nil || len(w.vertical.long) == 0 {
		return 0
	}
	v := w.vertical
	i := int(v.glyphs[r])
	if w.Static != nil {
		g, err := w.Static.GlyphIndex(nil, r)
		if err != nil {
			return 0
		}
		i = int(g)
	}
	if i == 0 {
		return 0
	}
	if len(v.steps) > 0 {
		settings, _ := FeatureSettings(s.Features)
		if val, set := settings["vert"]; !set || val != 0 {
			if w.Static != nil {
				i = v.form(i, w.Static.NumGlyphs())
			} else {
				i = v.form(i, w.Source.GlyphCount())
			}
		}
	}
	// The last long metric supplies the advance for the remaining glyphs.
	return float64(v.long.U16(min(4*i, len(v.long)-4))) / float64(v.em)
}

// tracking is the spacing in pixels that a system font asks for between letters.
// It is chosen at the CSS size, and scaled with the glyphs.
func (s Style) tracking() float64 {
	if s.Web == nil || !s.Web.System {
		return 0
	}
	return s.Web.track.at(s.OpticalSize) * s.Size
}

func (w *WebFont) face(s Style) (font.Face, error) {
	if w.Scale > 0 {
		s.Size = Sizes.Clamp(s.Size * w.Scale)
		s.OpticalSize *= w.Scale
	}
	v := w.variants
	w = w.featured(s)
	var face font.Face
	var err error
	if w.Static != nil {
		face, err = staticFaceWithPairs(w.Static, s.Size, w.apple)
		if err == nil && w.System {
			size, ink, plain, slant := s.Size, s.Ink, s.Smoothing == "antialiased", w.slant(s)
			face = &outlineFace{face, func(base font.Face) font.Face {
				thick := &thickFace{Face: base, load: slanted(staticOutlines(w.Static, size), slant), ink: ink, plain: plain, fit: fitted(staticHeights(w.Static, size), size)}
				if !plain {
					thick.grow = thickening(size)
				}
				return thick
			}}
		}
		if err == nil && w.vertical != nil && len(w.vertical.steps) > 0 {
			if settings, _ := FeatureSettings(s.Features); settings["vert"] != 0 {
				v := &verticalFace{Face: face, web: w, scale: fixed.Int26_6(math.Round(s.Size * 64))}
				face = &thickFace{Face: v, load: v.load, plain: true}
			}
		}
	} else {
		coords := w.coordinates(s)
		face, err = w.instance(s.Size, coords)
		if err == nil {
			face = lineFace{w.whole(face, v, s, coords), w.Source, s.Size / float64(w.Source.UnitsPerEm())}
			face = &outlineFace{face, func(base font.Face) font.Face { return w.outlined(base, s, coords) }}
		}
		if err == nil && w.pairs != nil && s.Kerning != "none" {
			normalized, _ := w.Source.NormalizeCoordinates(coords)
			face = &pairFace{
				Face: face, pairData: w.pairs,
				scale:   s.Size * 64 / float64(w.Source.UnitsPerEm()),
				scalars: w.pairs.store.Scalars(normalized),
				auto:    s.Kerning == "",
			}
		}
	}
	if err == nil {
		face = w.halved(face, s)
	}
	if err == nil && (w.Ascent.Set || w.Descent.Set || w.Gap.Set) {
		face = describedFace{face, w.Descriptors, s.Size}
	}
	if slant := w.slant(s); err == nil && slant != 0 {
		face = &slantedFace{Face: face, slant: slant, drawn: w.Static == nil || w.System}
	}
	if err == nil && (w.Static != nil || w.System || s.Next == nil && s.Then == nil) {
		face = &scriptFace{Face: face, source: w.Static, style: s}
	}
	if err == nil && w.Static == nil && (w.System || s.Next == nil && s.Then == nil) {
		face = withFallback(face, s.Size)
	}
	if err == nil && w.System {
		if track := s.tracking(); track != 0 {
			face = spacedFace{Face: face, spacing: fixed.Int26_6(math.Round(track * 64))}
		}
	}
	if err == nil && w.colours != nil {
		face = w.coloured(face, s)
	}
	if err == nil {
		face = joinFace{face}
	}
	return face, err
}

// Layout needs advances and metrics, but only painting needs outline
// fitting and the extra character map. Faces belong to one pass.
type outlineFace struct {
	font.Face
	prepare func(font.Face) font.Face
}

func (f *outlineFace) Glyph(dot fixed.Point26_6, r rune) (image.Rectangle, image.Image, image.Point, fixed.Int26_6, bool) {
	if f.prepare != nil {
		f.Face = f.prepare(f.Face)
		f.prepare = nil
	}
	return f.Face.Glyph(dot, r)
}

// slant is how far the letters of an upright font lean to stand in for an
// italic one, for each pixel of their height.
func (w *WebFont) slant(s Style) float64 {
	upright := w.Sloped && w.Slopes == [2]float64{}
	if !s.Slant || !upright && (w.varies("slnt") || w.varies("ital")) {
		return 0
	}
	return math.Tan(s.Slope * math.Pi / 180)
}

// Upright gives the slant of a style apart, for letters that stand upright on a
// vertical line. Those lean along the line instead of across it.
func (s Style) Upright() (Style, float64) {
	if s.Web == nil {
		return s, 0
	}
	slant := s.Web.slant(s)
	if slant != 0 {
		s.Slant = false
	}
	return s, slant
}

// slanted leans the outlines that load returns.
func slanted(load func(rune) (sfnt.Segments, bool), slant float64) func(rune) (sfnt.Segments, bool) {
	if slant == 0 {
		return load
	}
	return func(r rune) (sfnt.Segments, bool) {
		path, ok := load(r)
		path = slices.Clone(path)
		for i := range path {
			for j := range path[i].Args {
				p := &path[i].Args[j]
				p.X -= fixed.Int26_6(math.Round(float64(p.Y) * slant))
			}
		}
		return path, ok
	}
}

// outlined draws the letters of a downloaded or variable font as macOS does.
func (w *WebFont) outlined(face font.Face, s Style, coords map[fonts.Tag]float64) font.Face {
	chars, err := w.Source.CharacterMap()
	if err != nil {
		return face
	}
	outline := func(r rune) *fonts.Outline {
		i := chars[r]
		if i == 0 {
			return nil
		}
		o, err := w.Source.Outline(i, coords)
		if err != nil {
			return nil
		}
		return o
	}
	scale := s.Size / float64(w.Source.UnitsPerEm())
	load := func(r rune) (sfnt.Segments, bool) {
		o := outline(r)
		if o == nil {
			return nil, false
		}
		return segments(o, scale)
	}
	bounds := func(r rune) (low, high float64) {
		o := outline(r)
		if o == nil {
			return 0, 0
		}
		b := o.Bounds()
		return b.MinY * scale, b.MaxY * scale
	}
	thick := &thickFace{Face: face, load: cachedOutlines(slanted(load, w.slant(s))), ink: s.Ink}
	if s.emboldened() {
		thick.bold = emboldening(s.Size)
	}
	if s.Smoothing == "antialiased" {
		thick.plain = true
	} else {
		thick.grow = thickening(s.Size)
	}
	if w.System || w.Source.Flavor() == fonts.CFF || w.named() {
		thick.fit = fitted(bounds, s.Size)
	}
	return thick
}

// named reports whether a TrueType font names its glyphs. Chrome's pixels show
// macOS fitting only those that do to whole pixels.
func (w *WebFont) named() bool {
	post, _ := w.Source.Table("post")
	return len(post) >= 4 && post[1] < 3
}

// A variable face can draw the same character at many fractional positions.
// Keep its immutable, scaled path before fitting it to the pixel grid. Both
// the number of entries and their backing storage are bounded per face.
func cachedOutlines(load func(rune) (sfnt.Segments, bool)) func(rune) (sfnt.Segments, bool) {
	paths := make(map[rune]sfnt.Segments)
	remaining := 2048
	return func(r rune) (sfnt.Segments, bool) {
		if path, ok := paths[r]; ok {
			return path, true
		}
		path, ok := load(r)
		if ok && len(paths) < 128 && cap(path) <= remaining {
			paths[r] = path
			remaining -= cap(path)
		}
		return path, ok
	}
}

// segments scales an outline to pixels, with y going down.
func segments(o *fonts.Outline, scale float64) (sfnt.Segments, bool) {
	out := make(sfnt.Segments, 0, len(o.Segments))
	for _, s := range o.Segments {
		if s.Op == fonts.ClosePath {
			continue
		}
		to := sfnt.Segment{Op: sfnt.SegmentOpMoveTo}
		count := 1
		switch s.Op {
		case fonts.LineTo:
			to.Op = sfnt.SegmentOpLineTo
		case fonts.CurveTo:
			to.Op, count = sfnt.SegmentOpCubeTo, 3
		}
		for i, p := range s.Points[:count] {
			x, y := math.Round(p.X*scale*64), math.Round(-p.Y*scale*64)
			if !(math.Abs(x) < 1<<20 && math.Abs(y) < 1<<20) {
				return nil, false
			}
			to.Args[i] = fixed.Point26_6{X: fixed.Int26_6(x), Y: fixed.Int26_6(y)}
		}
		out = append(out, to)
	}
	return out, true
}

// AxisRange is the least and most of one of the font's axes, if it has it.
func (w *WebFont) AxisRange(tag string) (low, high float64, ok bool) {
	for _, a := range w.Axes {
		if string(a.Tag) == tag {
			return a.Minimum, a.Maximum, true
		}
	}
	return 0, 0, false
}

func (w *WebFont) varies(tag fonts.Tag) bool {
	return slices.ContainsFunc(w.Axes, func(a fonts.Axis) bool { return a.Tag == tag })
}

func (w *WebFont) coordinates(s Style) map[fonts.Tag]float64 {
	values, _ := VariationSettings(s.Settings)
	described, _ := VariationSettings(w.Settings)
	if w.Sloped {
		s.Slope = max(w.Slopes[0], min(s.Slope, w.Slopes[1]))
	}
	coords := map[fonts.Tag]float64{}
	for _, axis := range w.Axes {
		value := axis.Default
		switch axis.Tag {
		case "wght":
			value = float64(s.WebWeight)
		case "wdth":
			value = 100
			if s.Stretch != 0 {
				value = s.Stretch
			}
			if w.Width != [2]float64{} {
				value = max(w.Width[0], min(value, w.Width[1]))
			}
		case "slnt":
			if s.Slope != 0 {
				value = -s.Slope
			}
		case "ital":
			if s.Slope != 0 {
				value = 1
			}
		case "opsz":
			if s.OpticalSize > 0 {
				value = s.OpticalSize
			}
		}
		if explicit, ok := values[axis.Tag]; ok {
			value = explicit
		} else if explicit, ok := described[axis.Tag]; ok {
			value = explicit
		}
		coords[axis.Tag] = max(axis.Minimum, min(axis.Maximum, value))
	}
	return coords
}

// VariationSettings accepts quoted, case-sensitive OpenType axis tags.
func VariationSettings(v string) (map[fonts.Tag]float64, bool) {
	if v == "" || v == "normal" {
		return nil, true
	}
	values := map[fonts.Tag]float64{}
	for part := range strings.SplitSeq(v, ",") {
		part = strings.TrimSpace(part)
		if len(part) < 7 || part[0] != '\'' && part[0] != '"' || part[5] != part[0] {
			return nil, false
		}
		tag := part[1:5]
		for _, r := range tag {
			if r < 32 || r > 126 {
				return nil, false
			}
		}
		x, err := value.Number(strings.TrimSpace(part[6:]))
		if err != nil || math.IsNaN(x) || math.IsInf(x, 0) {
			return nil, false
		}
		values[fonts.Tag(tag)] = x
	}
	return values, true
}

// instance is the font at a size and a place on its axes. At the end of an axis
// the renderer can round the width of a mark to just under zero, and then turns
// the whole font down, so a refusal is tried again a hair inside.
func (w *WebFont) instance(size float64, coords map[fonts.Tag]float64) (*render.Face, error) {
	face, err := render.NewFace(w.Source, render.Options{PixelsPerEm: size, Coordinates: coords})
	if err == nil || len(coords) == 0 {
		return face, err
	}
	inside := maps.Clone(coords)
	for _, axis := range w.Axes {
		inside[axis.Tag] += (axis.Default - inside[axis.Tag]) * 1e-5
	}
	return render.NewFace(w.Source, render.Options{PixelsPerEm: size, Coordinates: inside})
}

// wholeFace gives the letters of a variable font that has no table of how their
// widths vary. Chrome then takes a width from the outline, and rounds it to a
// whole font unit.
type wholeFace struct {
	font.Face
	units font.Face // one pixel to a font unit
	scale float64
}

func (w *WebFont) whole(face font.Face, v *variants, s Style, coords map[fonts.Tag]float64) font.Face {
	if w.wholeWidths && v != nil {
		// Reuse the unadjusted advances. Pair adjustments apply at the
		// requested size, after rounding to whole font units.
		if widths := w.cachedWidths(v, s, coords); widths != nil {
			return wholeFace{face, widths.units, s.Size / float64(w.Source.UnitsPerEm())}
		}
	}
	return face
}

func (f wholeFace) advance(r rune, a fixed.Int26_6) fixed.Int26_6 {
	if exact, ok := f.units.GlyphAdvance(r); ok {
		return fixed.Int26_6(math.Round(float64(exact.Round()) * f.scale * 64))
	}
	return a
}

func (f wholeFace) GlyphAdvance(r rune) (fixed.Int26_6, bool) {
	a, ok := f.Face.GlyphAdvance(r)
	return f.advance(r, a), ok
}

func (f wholeFace) GlyphBounds(r rune) (fixed.Rectangle26_6, fixed.Int26_6, bool) {
	b, a, ok := f.Face.GlyphBounds(r)
	return b, f.advance(r, a), ok
}

func (f wholeFace) Glyph(dot fixed.Point26_6, r rune) (image.Rectangle, image.Image, image.Point, fixed.Int26_6, bool) {
	rect, mask, at, a, ok := f.Face.Glyph(dot, r)
	return rect, mask, at, f.advance(r, a), ok
}

// lineFace takes the measures of a line from the hhea table alone, as Chrome
// does on macOS. The outline renderer prefers those of the OS/2 table when a
// font asks for them, and rounds them up.
type lineFace struct {
	font.Face
	source *fonts.Font
	scale  float64
}

func (f lineFace) Metrics() font.Metrics {
	m := f.Face.Metrics()
	hhea, _ := f.source.Table("hhea")
	if len(hhea) < 10 {
		return m
	}
	at := func(i int) float64 { return float64(int16(binary.BigEndian.Uint16(hhea[i:]))) * f.scale }
	m.Ascent, m.Descent = cut(at(4)), cut(-at(6))
	m.Height = m.Ascent + m.Descent + fixed.Int26_6(math.Round(at(8)*64))
	return m
}

// Has reports whether the font itself has a character.
func (w *WebFont) Has(r rune) bool {
	if w.Static != nil {
		i, err := w.Static.GlyphIndex(nil, r)
		return err == nil && i != 0
	}
	if w.Source == nil {
		return false
	}
	chars, err := w.Source.CharacterMap()
	return err == nil && chars[r] != 0
}
