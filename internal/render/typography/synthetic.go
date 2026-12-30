package typography

import (
	"image"
	"maps"
	"math"
	"unicode"

	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
)

// sharedFace is a face that another style in the same Faces will close.
type sharedFace struct{ font.Face }

func (sharedFace) Close() error { return nil }

// describedFace has line metrics that an @font-face rule replaces.
type describedFace struct {
	font.Face
	Descriptors
	size float64
}

func (f describedFace) Metrics() font.Metrics {
	m := f.Face.Metrics()
	gap := max(0, m.Height-m.Ascent-m.Descent)
	override := func(to *fixed.Int26_6, from Metric) {
		if from.Set {
			*to = cut(from.Value * f.size)
		}
	}
	override(&m.Ascent, f.Ascent)
	override(&m.Descent, f.Descent)
	override(&gap, f.Gap)
	m.Height = m.Ascent + m.Descent + gap
	return m
}

// SizeAdjust is a font-size-adjust value: how large one measure of a font
// is to be, in ems.
type SizeAdjust struct {
	Metric string // empty for the height of an x
	Value  float64
	Set    bool
}

// resizing is a font-size-adjust value that a size has been changed for, and by
// how much.
type resizing struct {
	SizeAdjust
	ratio float64
}

// Measure is that measure of a style's font, in ems of its size, or 0 when the
// font does not have it.
func (a SizeAdjust) Measure(f Faces, s Style) float64 {
	var measure fixed.Int26_6
	face := f.Face(s)
	switch a.Metric {
	case "":
		return f.XHeight(s) / s.Size
	case "cap-height":
		measure = face.Metrics().CapHeight
	case "ch-width":
		measure, _ = face.GlyphAdvance('0')
	default:
		measure, _ = face.GlyphAdvance('水')
	}
	return max(0, float64(measure)/64/s.Size)
}

// adjusted is a style at the size that its font-size-adjust gives it.
func (f Faces) adjusted(s Style) Style {
	adjust := s.Adjust
	s.Adjust = SizeAdjust{}
	if size := adjust.Measure(f, s); size > 0 {
		was := s.Size
		s.Size = Sizes.Clamp(s.Size * adjust.Value / size)
		s.resized = resizing{adjust, s.Size / was}
	}
	return s
}

// UsedSize is the size that a style's text is drawn at.
func (f Faces) UsedSize(s Style) float64 {
	if s.Adjust == (SizeAdjust{}) {
		return s.Size
	}
	s.LetterSpacing, s.WordSpacing = 0, 0
	return f.adjusted(s).Size
}

// capsFeatures are the features of each font-variant-caps value. A font that
// has no petite capitals uses its small ones.
var capsFeatures = map[string][]string{
	"small-caps": {"smcp"}, "all-small-caps": {"smcp", "c2sc"},
	"petite-caps": {"pcap"}, "all-petite-caps": {"pcap", "c2pc"},
	"unicase": {"unic"}, "titling-caps": {"titl"},
}

// smallCapsScale is the size of a synthetic small capital.
const smallCapsScale = 0.7

func (f Faces) capitals(s Style) font.Face {
	caps := s.Caps
	s.Caps = ""
	for {
		tags := capsFeatures[caps]
		found := len(tags) > 0
		for _, tag := range tags {
			found = found && s.Web.has(tag)
		}
		if found {
			return sharedFace{f.Face(s.with(tags...))}
		}
		switch caps {
		case "petite-caps":
			caps = "small-caps"
			continue
		case "all-petite-caps":
			caps = "all-small-caps"
			continue
		}
		break
	}
	if s.PlainCaps || caps == "titling-caps" {
		return sharedFace{f.Face(s)}
	}
	// They are a whole number of CSS pixels, as in Chrome.
	size := s.Size
	if s.OpticalSize > 0 {
		size = s.OpticalSize
	}
	small := s
	small.Size *= math.Round(size*smallCapsScale) / size
	return smallCaps{f.Face(s), f.Face(small), caps != "unicase", caps != "small-caps"}
}

// with turns on features, unless the style already sets them.
func (s Style) with(tags ...string) Style {
	on := Features{}
	for _, tag := range tags {
		on[tag] = 1
	}
	set, _ := FeatureSettings(s.Features)
	maps.Copy(on, set)
	s.Features = on.String()
	return s
}

// Combined tries progressively narrower glyphs for a horizontal run
// occupying one em on a vertical line. Keep the original if none fits.
func (f Faces) Combined(s Style, text string) (Style, fixed.Int26_6) {
	s.LetterSpacing, s.WordSpacing = 0, 0
	_, width := f.Measure(s, text)
	em := fixed.Int26_6(math.Round(f.UsedSize(s) * 64))
	if width > em && s.Web != nil {
		for _, tag := range []string{"hwid", "twid", "qwid"} {
			if !s.Web.has(tag) {
				continue
			}
			candidate := s.with(tag)
			if _, w := f.Measure(candidate, text); w > 0 && w <= em {
				return candidate, w
			}
		}
	}
	return s, width
}

// raised draws subscripts and superscripts, from the font when it has them.
func (f Faces) raised(s Style) font.Face {
	tag, shift := "subs", 0.2
	if s.Raised == "super" {
		tag, shift = "sups", -0.34
	}
	s.Raised = ""
	if s.PlainPosition || s.Web.has(tag) {
		return sharedFace{f.Face(s.with(tag))}
	}
	small := s
	small.Size *= 0.65
	return raisedFace{f.Face(small), f.Face(s).Metrics(), fixed.Int26_6(math.Round(shift * s.Size * 64))}
}

// raisedFace moves its glyphs, and keeps the line metrics of the full size.
type raisedFace struct {
	font.Face
	metrics font.Metrics
	shift   fixed.Int26_6
}

func (raisedFace) Close() error { return nil }

func (f raisedFace) Metrics() font.Metrics { return f.metrics }

func (f raisedFace) Glyph(dot fixed.Point26_6, r rune) (image.Rectangle, image.Image, image.Point, fixed.Int26_6, bool) {
	dot.Y += f.shift
	return f.Face.Glyph(dot, r)
}

func (f raisedFace) GlyphBounds(r rune) (fixed.Rectangle26_6, fixed.Int26_6, bool) {
	b, a, ok := f.Face.GlyphBounds(r)
	b.Min.Y += f.shift
	b.Max.Y += f.shift
	return b, a, ok
}

// smallCaps draws small capitals for a font that has none. Letters keep
// their own code points, so that a page's text is unchanged.
type smallCaps struct {
	font.Face
	small        font.Face
	lower, upper bool // which letters are made small
}

func (smallCaps) Close() error { return nil }

func (f smallCaps) pick(r rune) (font.Face, rune) {
	if capital := unicode.ToUpper(r); f.lower && capital != r {
		return f.small, capital
	}
	if f.upper && unicode.ToLower(r) != r {
		return f.small, r
	}
	return f.Face, r
}

func (f smallCaps) Glyph(dot fixed.Point26_6, r rune) (image.Rectangle, image.Image, image.Point, fixed.Int26_6, bool) {
	face, r := f.pick(r)
	return face.Glyph(dot, r)
}

func (f smallCaps) GlyphAdvance(r rune) (fixed.Int26_6, bool) {
	face, r := f.pick(r)
	return face.GlyphAdvance(r)
}

func (f smallCaps) GlyphBounds(r rune) (fixed.Rectangle26_6, fixed.Int26_6, bool) {
	face, r := f.pick(r)
	return face.GlyphBounds(r)
}

func (f smallCaps) Kern(a, b rune) fixed.Int26_6 {
	left, x := f.pick(a)
	right, y := f.pick(b)
	if left != right {
		return 0
	}
	return left.Kern(x, y)
}

// slantedFace draws an upright font as an oblique one, by moving each row of
// a glyph in proportion to its height above the baseline.
type slantedFace struct {
	font.Face
	slant float64
	drawn bool // the face draws its letters from outlines that lean already
	mask  image.Alpha
}

func (f *slantedFace) Glyph(dot fixed.Point26_6, r rune) (image.Rectangle, image.Image, image.Point, fixed.Int26_6, bool) {
	rect, mask, p, a, ok := f.Face.Glyph(dot, r)
	from, valid := mask.(*image.Alpha)
	if !ok || !valid || rect.Empty() || f.drawn {
		return rect, mask, p, a, ok
	}
	shift := func(y int) float64 { return (float64(dot.Y)/64 - float64(y) - 0.5) * f.slant }
	top, bottom := shift(rect.Min.Y), shift(rect.Max.Y-1)
	left := int(math.Floor(min(top, bottom)))
	right := int(math.Ceil(max(top, bottom))) + 1
	out := image.Rect(rect.Min.X+left, rect.Min.Y, rect.Max.X+right, rect.Max.Y)
	size := out.Dx() * out.Dy()
	if cap(f.mask.Pix) < size {
		f.mask.Pix = make([]uint8, size)
	}
	f.mask.Pix, f.mask.Stride, f.mask.Rect = f.mask.Pix[:size], out.Dx(), image.Rect(0, 0, out.Dx(), out.Dy())
	for y := range out.Dy() {
		move := shift(rect.Min.Y+y) - float64(left)
		whole := int(math.Floor(move))
		part := int(math.Round((move - float64(whole)) * 256))
		row := f.mask.Pix[y*out.Dx() : (y+1)*out.Dx()]
		for x := range row {
			at := x - whole
			near, far := 0, 0
			if at >= 0 && at < rect.Dx() {
				near = int(from.AlphaAt(p.X+at, p.Y+y).A)
			}
			if at > 0 && at <= rect.Dx() {
				far = int(from.AlphaAt(p.X+at-1, p.Y+y).A)
			}
			row[x] = uint8((near*(256-part) + far*part + 128) / 256)
		}
	}
	return out, &f.mask, image.Point{}, a, ok
}

func (f *slantedFace) GlyphBounds(r rune) (fixed.Rectangle26_6, fixed.Int26_6, bool) {
	b, a, ok := f.Face.GlyphBounds(r)
	top, bottom := float64(-b.Min.Y)*f.slant, float64(-b.Max.Y)*f.slant
	b.Min.X += fixed.Int26_6(math.Floor(min(top, bottom)))
	b.Max.X += fixed.Int26_6(math.Ceil(max(top, bottom)))
	return b, a, ok
}
