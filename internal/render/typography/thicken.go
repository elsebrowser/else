package typography

import (
	"image"
	"image/draw"
	"math"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

// thickFace draws the letters of system fonts and downloaded fonts a
// little thicker, as macOS does when it smooths them. Advances and metrics are
// unchanged.
type thickFace struct {
	font.Face
	load   func(rune) (sfnt.Segments, bool) // the outline, if the font has the letter
	grow   float32
	bold   float32 // the width of the line around a letter with no bold font
	fit    fitting
	ink    uint8
	plain  bool // no ink curve, as macOS isn't smoothing it
	raster vector.Rasterizer
	mask   image.Alpha
	wide   image.Alpha // a letter at four times the width, to be softened
	points []point
}

type point struct{ x, y float32 }

// emboldening is the width of the line that Chrome draws around the letters of a
// font that has no bold, as Skia does.
func emboldening(size float64) float32 {
	return float32(size * (1./24 + (1./32-1./24)*min(1, max(0, (size-9)/(36-9)))))
}

// staticOutlines loads the letters of a font at a size.
func staticOutlines(f *opentype.Font, size float64) func(rune) (sfnt.Segments, bool) {
	buf, scale := new(sfnt.Buffer), fixed.Int26_6(math.Round(size*64))
	return func(r rune) (sfnt.Segments, bool) {
		i, err := f.GlyphIndex(buf, r)
		if err != nil || i == 0 {
			return nil, false
		}
		segments, err := f.LoadGlyph(buf, i, scale, nil)
		return segments, err == nil
	}
}

// staticHeights gives how far letters go below and above the baseline.
func staticHeights(f *opentype.Font, size float64) func(rune) (low, high float64) {
	var buf sfnt.Buffer
	return func(r rune) (low, high float64) {
		i, err := f.GlyphIndex(&buf, r)
		if err != nil || i == 0 {
			return 0, 0
		}
		em := fixed.I(int(f.UnitsPerEm()))
		b, _, err := f.GlyphBounds(&buf, i, em, font.HintingNone)
		if err != nil {
			return 0, 0
		}
		scale := size / float64(em)
		return -float64(b.Max.Y) * scale, -float64(b.Min.Y) * scale
	}
}

// thickening is how much wider and taller macOS makes a letter, in pixels.
// It was measured from Core Text with black ink, which Chrome uses for letters
// of every colour. No letter gets more than 0.6.
func thickening(size float64) float32 {
	return float32(min(0.6, size*0.0117))
}

// CentralOffset restores the fractional part of the central baseline lost
// when line metrics are snapped to pixels. Smoothing expands upwards from
// the alphabetic baseline, so centre the expanded outline as well.
func CentralOffset(s Style, m font.Metrics) fixed.Int26_6 {
	offset := (m.Ascent-m.Descent)/2 - fixed.I(m.Ascent.Round()-m.Descent.Round())/2
	if s.Smoothing != "antialiased" && !s.emboldened() {
		offset += fixed.Int26_6(math.Round(float64(thickening(s.Size)) * 32))
	}
	return offset
}

// Ink is the step from 0, for dark colours, to 3, for light ones, by which
// Chrome picks how strongly to draw the edges of letters.
func Ink(r, g, b uint8) uint8 {
	return uint8((54*int(r) + 183*int(g) + 18*int(b)) / 255 >> 6)
}

// inkCoverage is what Chrome makes of the coverage of a pixel at each step of
// Ink. The curves were fitted to its pixels, to within about 5 of 255.
var inkCoverage = func() (tables [4][256]uint8) {
	for ink, k := range [4][2]float64{{-0.12, 0}, {-0.14, 0.64}, {0.09, 0.8}, {0.62, 0.4}} {
		for v := range 256 {
			a := float64(v) / 255
			tables[ink][v] = uint8(math.Round(255 * (a + a*(1-a)*(k[0]+k[1]*a))))
		}
	}
	return tables
}()

// boldCoverage is the same for the letters that Chrome makes bold itself, which
// it draws from their outlines and not with Core Text. It is Skia's correction
// for each step of Ink: mix the text with its opposite in linear light.
var boldCoverage = func() (tables [4][256]uint8) {
	linear := func(v float64) float64 {
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	encoded := func(v float64) float64 {
		if v <= 0.0031308 {
			return v * 12.92
		}
		return 1.055*math.Pow(v, 1/2.4) - 0.055
	}
	for ink := range tables {
		text := float64(ink) / 3
		under := 1 - text
		for v := range 256 {
			a := float64(v) / 255
			mixed := encoded(linear(text)*a + linear(under)*(1-a))
			tables[ink][v] = uint8(math.Round(255 * (mixed - under) / (text - under)))
		}
	}
	return tables
}()

// softening is how much each quarter of a pixel, and of the pixels either side,
// adds to it in letters that Chrome makes bold itself, in 768ths. It is the sum
// of the filters that Skia has for the red, green and blue parts of a pixel.
var softening = [12]int{3, 13, 37, 78, 123, 154, 154, 123, 78, 37, 13, 3}

// soften fills mask, which is a pixel wider on each side, from a letter drawn at
// four times the width.
func soften(mask, wide *image.Alpha, coverage *[256]uint8) {
	w, across := mask.Rect.Dx(), wide.Rect.Dx()
	for y := range mask.Rect.Dy() {
		from, to := wide.Pix[y*wide.Stride:][:across], mask.Pix[y*mask.Stride:][:w]
		for x := range to {
			sum, start := 0, 4*(x-2)
			for i, k := range softening {
				if at := start + i; at >= 0 && at < across {
					sum += k * int(from[at])
				}
			}
			to[x] = coverage[min(255, sum/768)]
		}
	}
}

// resize gives a mask a size, and keeps its memory when that is enough.
func resize(mask *image.Alpha, w, h int) {
	if cap(mask.Pix) < w*h {
		mask.Pix = make([]uint8, 2*w*h)
	}
	mask.Pix, mask.Stride, mask.Rect = mask.Pix[:w*h], w, image.Rect(0, 0, w, h)
}

func (f *thickFace) Glyph(dot fixed.Point26_6, r rune) (image.Rectangle, image.Image, image.Point, fixed.Int26_6, bool) {
	segments, ok := f.load(r)
	if !ok {
		return f.Face.Glyph(dot, r) // from a fallback font
	}
	advance, ok := f.Face.GlyphAdvance(r)
	if !ok {
		return f.Face.Glyph(dot, r)
	}
	if len(segments) == 0 {
		return image.Rectangle{}, &image.Alpha{}, image.Point{}, advance, true
	}
	// Leave out whole pixels until the end, so that a letter comes out the same
	// wherever it is on the page.
	origin := image.Pt(dot.X.Floor(), dot.Y.Floor())
	dot = dot.Sub(fixed.P(origin.X, origin.Y))
	f.points = f.points[:0]
	for _, s := range segments {
		for _, p := range s.Args[:arguments(s.Op)] {
			f.points = append(f.points, point{float32(p.X+dot.X) / 64, float32(p.Y+dot.Y) / 64})
		}
	}
	if f.bold == 0 && bars(segments, f.points, float32(dot.X)/64, float32(advance)/64) {
		for i, p := range f.points {
			f.points[i] = point{float32(math.Round(float64(p.x))), float32(math.Round(float64(p.y)))}
		}
	} else if f.bold > 0 {
		thicken(segments, f.points, f.bold, true)
	} else {
		thicken(segments, f.points, f.grow, false)
		f.fit.move(f.points, float32(dot.Y)/64, f.grow)
	}

	low, high := f.points[0], f.points[0]
	for _, p := range f.points {
		low = point{min(low.x, p.x), min(low.y, p.y)}
		high = point{max(high.x, p.x), max(high.y, p.y)}
	}
	floor := func(v float32) int { return int(math.Floor(float64(v))) }
	ceil := func(v float32) int { return int(math.Ceil(float64(v))) }
	rect := image.Rect(floor(low.x), floor(low.y), ceil(high.x), ceil(high.y))
	for i := range f.points {
		f.points[i].x -= float32(rect.Min.X)
		f.points[i].y -= float32(rect.Min.Y)
	}

	w, h := rect.Dx(), rect.Dy()
	// A page's font may give an outline of any size, whatever the text's.
	if side := 2 * int(Sizes.High); w <= 0 || h <= 0 || w > side || h > side {
		return image.Rectangle{}, &image.Alpha{}, image.Point{}, advance, true
	}
	mask, soft := &f.mask, f.bold > 0 && !f.plain
	if soft {
		mask, w = &f.wide, 4*w
		for i := range f.points {
			f.points[i].x *= 4
		}
	}
	resize(mask, w, h)
	f.raster.Reset(w, h)
	f.raster.DrawOp = draw.Src
	p := f.points
	for n, s := range segments {
		switch s.Op {
		case sfnt.SegmentOpMoveTo:
			if n > 0 {
				f.raster.ClosePath()
			}
			f.raster.MoveTo(p[0].x, p[0].y)
		case sfnt.SegmentOpLineTo:
			f.raster.LineTo(p[0].x, p[0].y)
		case sfnt.SegmentOpQuadTo:
			f.raster.QuadTo(p[0].x, p[0].y, p[1].x, p[1].y)
		case sfnt.SegmentOpCubeTo:
			f.raster.CubeTo(p[0].x, p[0].y, p[1].x, p[1].y, p[2].x, p[2].y)
		}
		p = p[arguments(s.Op):]
	}
	f.raster.ClosePath()
	f.raster.Draw(mask, mask.Rect, image.Opaque, image.Point{})
	if soft {
		rect.Min.X--
		rect.Max.X++
		resize(&f.mask, rect.Dx(), h)
		soften(&f.mask, mask, &boldCoverage[f.ink&3])
		return rect.Add(origin), &f.mask, image.Point{}, advance, true
	}
	if f.plain {
		return rect.Add(origin), &f.mask, image.Point{}, advance, true
	}
	for i, v := range f.mask.Pix {
		f.mask.Pix[i] = inkCoverage[f.ink&3][v]
	}
	return rect.Add(origin), &f.mask, image.Point{}, advance, true
}

// fitting is how macOS moves the parts of letters up or down at small whole
// sizes, so that the tops of small letters and capitals are on whole pixels.
// Heights are in pixels above the baseline. The zero value moves nothing.
type fitting struct {
	stem, small, capital float32 // the heights of a stroke, an x and an H
	smallBy, capitalBy   float32 // how far the last two move up
	fixed                bool    // whether capitals were put on a whole pixel
}

// fitted was measured from Core Text, which leaves sizes such as 13.33 alone.
func fitted(bounds func(rune) (low, high float64), size float64) fitting {
	if size != math.Trunc(size) || size < 10 || size > 18 {
		return fitting{}
	}
	_, small := bounds('x')
	_, round := bounds('o')
	_, capital := bounds('H')
	low, high := bounds('-')
	stem := high - low
	if stem == 0 { // trial versions of fonts can lack a hyphen
		stem = capital / 9
	}
	if !(0 < stem && stem < small && small <= round && small < capital-stem) {
		return fitting{}
	}
	// The top of an o goes to the nearest whole pixel, with a little added for the
	// size, as measured at each size in 255 fonts. Capitals go a whole number of
	// pixels above it, but only if that moves them about as far as the o, and not
	// down when the o goes up.
	top := math.Floor(round + 0.48 + 0.017*size)
	smallBy := top - round
	capitalBy := top + math.Floor(capital-small+0.44) - capital
	fits := math.Abs(capitalBy-smallBy) <= 1./3 && !(capitalBy < 0 && smallBy > 0)
	if !fits {
		capitalBy = 0
	}
	return fitting{float32(stem), float32(small), float32(capital), float32(smallBy), float32(capitalBy), fits}
}

// move fits a thickened outline whose baseline is at base. Thickening moved
// its top edges up by grow, which is undone where they are on whole pixels.
func (f fitting) move(points []point, base, grow float32) {
	if f.capital == 0 {
		return
	}
	smallBy, capitalBy := f.smallBy-grow, f.capitalBy
	if f.fixed {
		capitalBy -= grow
	}
	between := func(y, a, b, from, to float32) float32 {
		return from + (to-from)*min(1, max(0, (y-a)/(b-a)))
	}
	for i, p := range points {
		y := base - p.y
		by := between(y, f.stem, f.small, 0, smallBy)
		if y > f.small+grow {
			by = between(y, f.small+grow, f.capital-f.stem, smallBy, capitalBy)
		}
		points[i].y -= by
	}
}

func arguments(op sfnt.SegmentOp) int {
	switch op {
	case sfnt.SegmentOpQuadTo:
		return 2
	case sfnt.SegmentOpCubeTo:
		return 3
	}
	return 1
}

// bars reports whether a letter is only blocks as wide as the space it takes,
// which starts at left. They go on whole pixels, so that they show no seams where
// they meet those of other letters. Thin lines are left to be smoothed.
func bars(segments sfnt.Segments, points []point, left, width float32) bool {
	if len(segments) != len(points) || len(points)%4 != 0 {
		return false
	}
	near := func(a, b float32) bool { return max(a-b, b-a) < 1./32 }
	for i := 0; i < len(points); i += 4 {
		for j, s := range segments[i : i+4] {
			if (s.Op == sfnt.SegmentOpMoveTo) != (j == 0) || s.Op > sfnt.SegmentOpLineTo {
				return false
			}
		}
		a, b, c, d := points[i], points[i+1], points[i+2], points[i+3]
		if near(a.y, b.y) { // it starts along the bottom or top
			a, b, c, d = b, c, d, a
		}
		if !near(a.x, b.x) || !near(b.y, c.y) || !near(c.x, d.x) || !near(d.y, a.y) || max(a.y-b.y, b.y-a.y) < width/8 ||
			!near(min(a.x, c.x), left) || !near(max(a.x, c.x), left+width) {
			return false
		}
	}
	return true
}

// thicken moves each edge of an outline out by half of grow both across and up,
// so diagonals move further, as macOS does. It then moves the outline up by the
// same, so that its bottom edges stay where they were. An even thickening moves
// every edge by the same and leaves the outline where it is.
func thicken(segments sfnt.Segments, points []point, grow float32, even bool) {
	// Outer contours turn one way in TrueType and the other in PostScript.
	area, at := float32(0), 0
	var contours [][]point
	for n, s := range segments {
		if s.Op == sfnt.SegmentOpMoveTo && n > 0 {
			contours, points, at = append(contours, points[:at]), points[at:], 0
		}
		at += arguments(s.Op)
	}
	contours = append(contours, points[:at])
	for _, c := range contours {
		for i, p := range c {
			q := c[(i+1)%len(c)]
			area += p.x*q.y - q.x*p.y
		}
	}
	half, up := grow/2, grow/2
	if even {
		up = 0
	}
	if area < 0 {
		half = -half
	}
	var moved []point
	for _, c := range contours {
		moved = moved[:0]
		for i, p := range c {
			in, out := direction(c, i, -1), direction(c, i, 1)
			in = point{-in.x, -in.y}
			// The two edges at p, each moved out, meet here. A sharp corner is
			// cut short.
			cos := in.x*out.x + in.y*out.y
			a, b := outward(in), outward(out)
			if even {
				a, b = 1, 1
			}
			d := half * (a + b) / 2 / max(0.5, 1+cos)
			q := point{p.x + d*(in.y+out.y), p.y - d*(in.x+out.x) - up}
			if cos < 0.98 {
				d = half * (a - b) / 2 / (1 - cos)
				q.x += d * (in.y - out.y)
				q.y -= d * (in.x - out.x)
			}
			moved = append(moved, q)
		}
		copy(c, moved)
	}
}

// outward is how far an edge with this direction moves for each pixel across
// and up.
func outward(edge point) float32 {
	return float32(math.Abs(float64(edge.x)) + math.Abs(float64(edge.y)))
}

// direction is the unit vector from a point of a contour to the next one that
// is somewhere else, going forwards or backwards.
func direction(c []point, i, step int) point {
	for n := 1; n < len(c); n++ {
		q := c[((i+n*step)%len(c)+len(c))%len(c)]
		x, y := q.x-c[i].x, q.y-c[i].y
		if l := float32(math.Hypot(float64(x), float64(y))); l > 1./128 {
			return point{x / l, y / l}
		}
	}
	return point{}
}
