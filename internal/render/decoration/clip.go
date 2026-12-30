package decoration

import (
	"cmp"
	"image"
	"iter"
	"math"
	"slices"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/render/svg/pathdata"
)

// Overflow returns the area that an element's overflow clips its contents
// to. An axis that isn't clipped has no practical limit.
func Overflow(c *styles.Computed, box Box) image.Rectangle {
	clip := box.PaddingBox()
	x, y := c.Clips()
	// Only overflow:clip expands its clipping edge. Scroll containers
	// still clip at the padding edge.
	if (c.ClipMargin != 0 || c.ClipEdge != "") && !c.ScrollsX() && !c.ScrollsY() {
		switch c.ClipEdge {
		case "content-box":
			clip = box.Content()
		case "border-box":
			clip = box.Bounds
		}
		clip = clip.Inset(-int(math.Round(c.ClipMargin)))
	}
	if !x {
		clip.Min.X, clip.Max.X = -1<<28, 1<<28
	}
	if !y {
		clip.Min.Y, clip.Max.Y = -1<<28, 1<<28
	}
	return clip
}

// InnerCorners returns the corner radii of the padding box.
func InnerCorners(c *styles.Computed, box Box) (radii [4]image.Point) {
	var inset [4]float64
	for i, w := range box.Border {
		inset[i] = float64(w)
	}
	// Resolve overlaps on the outer box. A radius may legitimately
	// extend beyond the opposite edge of the smaller inner box.
	if inner := BoxCorners(c.Corners, float64(box.Bounds.Dx()), float64(box.Bounds.Dy()), inset); inner != nil {
		for i, d := range inner {
			radii[i] = image.Pt(d[0].Pixels(0), d[1].Pixels(0))
		}
	}
	return radii
}

// Rounded is the box that background-clip names, if it has round corners, for
// a picture or background layer drawn at a point.
func Rounded(c *styles.Computed, box Box, clip string, at image.Point) *paint.ImageClip {
	if c.Corners == nil {
		return nil
	}
	area := box
	switch clip {
	case "border-box", "stroke-box", "view-box", "text":
		area.Border = [4]int{}
	case "content-box", "fill-box":
		for i, d := range box.Padding {
			area.Border[i] += d
		}
	}
	radii := InnerCorners(c, area)
	if radii == [4]image.Point{} {
		return nil
	}
	return &paint.ImageClip{Bounds: area.PaddingBox().Sub(at), Corners: radii}
}

// BoxCorners returns the radii of a box whose sides are inside those of a border
// box by some distances, or outside it by negative ones. It is nil for none.
func BoxCorners(c *styles.Corners, w, h float64, in [4]float64) *styles.Corners {
	var r [4][2]float64
	for i, d := range c {
		r[i] = [2]float64{d[0].Evaluate(w), d[1].Evaluate(h)}
	}
	fit := 1.0
	for _, side := range [4][2]float64{{r[0][0] + r[1][0], w}, {r[2][0] + r[3][0], w}, {r[0][1] + r[3][1], h}, {r[1][1] + r[2][1], h}} {
		if side[0] > side[1] {
			fit = min(fit, side[1]/side[0])
		}
	}
	out, any := &styles.Corners{}, false
	for i := range r {
		for axis, side := range [2]int{[4]int{3, 1, 1, 3}[i], [4]int{0, 0, 2, 2}[i]} {
			radius := r[i][axis] * fit
			if by := -in[side]; by > 0 && radius < by {
				// It tapers towards a square corner.
				radius += by * (1 + math.Pow(radius/by-1, 3))
			} else {
				radius = max(0, radius+by)
			}
			any = any || radius > 0
			out[i][axis] = styles.Length{Set: true, Value: radius}
		}
	}
	if !any {
		return nil
	}
	return out
}

// Clips returns a style for each of the clips that make up a clip-path, all of
// which apply.
func Clips(c *styles.Computed) iter.Seq[*styles.Computed] {
	return func(yield func(*styles.Computed) bool) {
		for s := c.ClipPath; s != nil; s = s.Within {
			own := c
			if s != c.ClipPath {
				own = new(*c)
				own.ClipPath = s
			}
			if !yield(own) {
				return
			}
		}
	}
}

// Clip returns the area that clip-path leaves of a box, and the outline in the
// border box unless that is the whole area.
func Clip(c *styles.Computed, box Box) (image.Rectangle, *paint.Outline) {
	s, area := c.ClipPath, box.Bounds
	if s.Ref != "" { // to nothing that can clip
		return image.Rect(-1<<28, -1<<28, 1<<28, 1<<28), nil
	}
	switch s.Box {
	case "half-border-box":
		for i := range box.Border {
			box.Border[i] /= 2
		}
		area = box.PaddingBox()
	case "margin-box":
		for i, m := range box.Margin {
			box.Border[i] = -m
		}
		area = box.PaddingBox()
	}
	if s.Kind == "" {
		own := *s
		if r := Rounded(c, box, cmp.Or(s.Box, "border-box"), image.Point{}); r != nil {
			own.Corners = &styles.Corners{}
			for i, p := range r.Corners {
				own.Corners[i] = [2]styles.Length{{Set: true, Value: float64(p.X)}, {Set: true, Value: float64(p.Y)}}
			}
		}
		s = &own
	}
	switch s.Box {
	case "padding-box":
		area = box.PaddingBox()
	case "content-box":
		area = box.Content()
	}
	if s.View && !box.View.Empty() {
		area = box.View
	}
	w, h := float64(area.Dx()), float64(area.Dy())
	if !c.Cut() {
		x0, y0, x1, y1 := s.Rect(w, h)
		near := func(v float64) int { return int(math.Round(max(-1<<28, min(1<<28, v)))) }
		return image.Rect(near(x0), near(y0), near(x1), near(y1)).Add(area.Min), nil
	}
	out := ShapeOutline(s, w, h)
	by := area.Min.Sub(box.Bounds.Min)
	low, high := [2]float64{1 << 28, 1 << 28}, [2]float64{-1 << 28, -1 << 28}
	for _, line := range slices.Concat(out.Lines, out.Letters) {
		for i := range line {
			line[i][0] += float64(by.X)
			line[i][1] += float64(by.Y)
			for k, v := range line[i] {
				low[k], high[k] = min(low[k], v), max(high[k], v)
			}
		}
	}
	if low[0] > high[0] {
		return image.Rectangle{Min: area.Min, Max: area.Min}, out
	}
	floor := func(v float64) int { return int(math.Floor(max(-1<<28, v))) }
	ceil := func(v float64) int { return int(math.Ceil(min(1<<28, v))) }
	return image.Rect(floor(low[0]), floor(low[1]), ceil(high[0]), ceil(high[1])).Add(box.Bounds.Min), out
}

// RectClip returns the area that the clip property leaves of a border box. It
// can reach outside the box.
func RectClip(rect *styles.ClipRect, bounds image.Rectangle) image.Rectangle {
	area := bounds
	for i, edge := range []*int{&area.Min.Y, &area.Max.X, &area.Max.Y, &area.Min.X} {
		if rect[i].Auto {
			continue
		}
		from := bounds.Min.Y
		if i%2 == 1 {
			from = bounds.Min.X
		}
		*edge = from + int(math.Round(max(-1<<28, min(1<<28, rect[i].At))))
	}
	if area.Empty() {
		area.Max = area.Min
	}
	return area
}

// ShapeOutline resolves a basic shape in the coordinates of its reference box.
func ShapeOutline(s *styles.Shape, w, h float64) *paint.Outline {
	out := s.Outline(w, h)
	if s.Letters != nil {
		letters := *s
		letters.Lines, letters.Letters = s.Letters, nil
		out.Letters = ShapeOutline(&letters, w, h).Lines
	}
	if s.Path != "" {
		out.Lines = pathdata.Trace(s.Path)
		for _, line := range out.Lines {
			for i := range line {
				line[i][0] *= cmp.Or(s.Zoom, 1)
				line[i][1] *= cmp.Or(s.Zoom, 1)
			}
		}
	}
	if s.Moved != nil {
		m := *s.Moved
		m[2], m[5] = m[2]*cmp.Or(s.Zoom, 1), m[5]*cmp.Or(s.Zoom, 1)
		for _, line := range out.Lines {
			for i, p := range line {
				line[i] = [2]float64{m[0]*p[0] + m[1]*p[1] + m[2], m[3]*p[0] + m[4]*p[1] + m[5]}
			}
		}
	}
	return out
}
