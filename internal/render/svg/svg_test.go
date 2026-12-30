package svg

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/render/paint"
	"golang.org/x/net/html"
)

func TestStaticSVG(t *testing.T) {
	budget := 800
	img := Decode([]byte(`<svg width="40" height="20" viewBox="0 0 20 10"><g fill="red" transform="translate(2)"><path d="m0 0h4v4h-4z"/><circle cx="10" cy="5" r="3" fill="#00f"/></g></svg>`), &budget, 800)
	if img == nil || img.Bounds().Size() != image.Pt(40, 20) || budget != 0 {
		t.Fatal(img, budget)
	}
	for pt, want := range map[image.Point]color.RGBA{{5, 1}: {R: 255, A: 255}, {24, 10}: {B: 255, A: 255}, {0, 0}: {}} {
		if got := img.At(pt.X, pt.Y); got != want {
			t.Error(pt, got)
		}
	}
}

func TestInvalidSVG(t *testing.T) {
	for _, body := range []string{`<svg width="999999"/>`, `<svg><rect width="5" height="2">`, `<svg viewBox="0 0 0 10"/>`, `<svg><path d="M1 1L1e99 2"/></svg>`} {
		budget := 100000
		if Decode([]byte(body), &budget, 100000) != nil {
			t.Fatal(body)
		}
	}
}

// A path with a mistake in it is drawn as far as the mistake.
func TestPathWithMistake(t *testing.T) {
	for _, end := range []string{"M8", "C", "L1", "?", "L9 0 9"} {
		budget := 100
		img := Decode([]byte(`<svg width="10" height="10"><path d="M0 0H4V4H0z`+end+`"/></svg>`), &budget, 100)
		if img == nil || img.At(2, 2) != (color.RGBA{A: 255}) || img.At(7, 7) != (color.RGBA{}) {
			t.Errorf("the path isn't drawn up to %q", end)
		}
	}
}

// The go.dev ladder contains inline mask definitions and empty masked groups.
func TestNonPaintingSVGDefinitions(t *testing.T) {
	budget := 100
	img := Decode([]byte(`<svg width="10" height="10">
 <mask id="m"><path d="M0 0H10V10H0Z" fill="white"/></mask>
 <g mask="url(#m)"></g>
 <clipPath id="c"><rect width="10" height="10" fill="blue"/></clipPath>
 <rect width="4" height="4" fill="red"/></svg>`), &budget, 100)
	if img == nil || img.At(1, 1) != (color.RGBA{R: 255, A: 255}) || img.At(7, 7) != (color.RGBA{}) {
		t.Fatal("expected only the visible rectangle to be painted")
	}
}

func TestLayerEffects(t *testing.T) {
	for _, tc := range []struct {
		body  string
		alpha [3]uint32
	}{
		{`<g opacity=".5"><rect width="7" height="4"/><rect x="4" width="6" height="4"/></g>`, [3]uint32{128, 128, 128}},
		{`<g clip-path="url(#c)"><rect width="10" height="4"/></g><defs><clipPath id="c"><rect x="3" width="4" height="4"/></clipPath></defs>`, [3]uint32{0, 255, 0}},
		{`<g transform="translate(1)" clip-path="url(#c)"><rect width="9" height="4"/></g><defs><clipPath id="c" transform="translate(1)"><rect transform="translate(2 1)" width="3" height="3"/></clipPath></defs>`, [3]uint32{0, 255, 0}},
		{`<mask id="m" mask-type="alpha"><g transform="translate(3)"><rect width="4" height="4"/></g><rect y="3" width="10" height="1"/></mask><rect width="10" height="4" mask="url(#m)"/>`, [3]uint32{0, 255, 0}},
		{`<mask id="m"><rect width="7" height="4" fill="white"/><rect width="3" height="4" fill="black"/></mask><rect width="10" height="4" mask="url(#m)"/>`, [3]uint32{0, 255, 0}},
		{`<mask id="m"><rect x="1" width="8" height="4" fill="white" clip-path="ellipse(25% 50% at 50% 50%)"/></mask><rect width="10" height="4" mask="url(#m)"/>`, [3]uint32{0, 255, 0}},
		{`<mask id="m" maskContentUnits="objectBoundingBox"><rect width=".5" height="100%" fill="white"/></mask><rect width="4" height="4" mask="url(#m)"/><rect x="4" width="6" height="4" mask="url(#m)"/>`, [3]uint32{255, 255, 0}},
		{`<mask mask-type="alpha" id="m"><rect width="7" height="4" fill="black"/></mask><g mask="url(#m)" opacity="0.5"><rect width="10" height="4"/></g>`, [3]uint32{128, 128, 0}},
	} {
		budget := 40
		img := Decode([]byte(`<svg width="10" height="4">`+tc.body+`</svg>`), &budget, 40)
		if img == nil {
			t.Fatal(tc.body)
		}
		for k, x := range []int{1, 5, 8} {
			_, _, _, a := img.At(x, 2).RGBA()
			if a>>8 != tc.alpha[k] {
				t.Errorf("%s pixel %d: alpha %d", tc.body, x, a>>8)
			}
		}
	}
}

func TestSmoothCurves(t *testing.T) {
	for _, paths := range [][2]string{
		{"M0 8C0 2 4 2 4 8s4 6 4 0Z", "M0 8C0 2 4 2 4 8C4 14 8 14 8 8Z"},
		{"M0 8Q2 2 4 8t4 0Z", "M0 8Q2 2 4 8Q6 14 8 8Z"},
	} {
		render := func(d string) *image.RGBA {
			budget := 256
			img := Decode([]byte(`<svg width="16" height="16"><path d="`+d+`"/></svg>`), &budget, 256)
			if img == nil {
				t.Fatal(d)
			}
			return img.(*image.RGBA)
		}
		if !bytes.Equal(render(paths[0]).Pix, render(paths[1]).Pix) {
			t.Fatal(paths)
		}
	}
}

// A height that isn't whole takes the size that the page rounded it to.
func TestInlineOverflowRegion(t *testing.T) {
	budget := 1 << 20
	drawing := DecodeInline([]byte(`<svg><rect x="-10" width="50%" height="150"/></svg>`), &budget, budget, style.Computed{}).(*Scalable)
	defer drawing.Release()
	expanded := drawing.FillRegion(image.Pt(100, 100), image.Rect(-20, 0, 100, 150))
	if expanded == nil || expanded.RGBAAt(10, 140).A != 255 || expanded.RGBAAt(60, 140).A != 0 {
		t.Fatal("incorrect SVG origin or percentage base")
	}
}

func TestRedrawAtRoundedSize(t *testing.T) {
	budget := 1 << 20
	img := DecodeImage([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 562 316"><rect width="562" height="316"/></svg>`), &budget, budget).(*Scalable)
	for _, size := range []image.Point{{1133, 637}, {1133, 638}, {562, 316}} {
		if got := img.AtSize(size); got == nil || got.Bounds().Size() != size {
			t.Errorf("not redrawn at %v", size)
		}
	}
}

// A box that isn't whole pixels, or is moved by part of one, covers part of
// the pixels at its edges.
func TestDrawAtExactSize(t *testing.T) {
	budget := 1 << 10
	img := DecodeInline([]byte(`<svg width="10" height="10" viewBox="0 0 5 5"><rect width="5" height="5"/></svg>`), &budget, budget, style.Computed{}).(*Scalable)
	for name, c := range map[string]struct {
		as          Drawing
		size        int
		first, last uint8
	}{
		"exact":           {Drawing{Pixels: image.Pt(11, 11), Exact: [2]float64{10.5, 10.5}, Scale: 1}, 11, 255, 128},
		"twice the scale": {Drawing{Pixels: image.Pt(21, 21), Exact: [2]float64{10.25, 10.25}, Scale: 2}, 21, 255, 128},
		"moved":           {Drawing{Pixels: image.Pt(10, 10), By: [2]float64{0.5, 0.5}}, 11, 128, 128},
	} {
		got := img.Draw(c.as)
		if got == nil || got.Bounds().Size() != image.Pt(c.size, c.size) {
			t.Errorf("%s: drew %v", name, got)
			continue
		}
		near := func(a, b uint8) bool { return max(a, b)-min(a, b) <= 2 }
		if first, last := got.RGBAAt(0, 5).A, got.RGBAAt(c.size-1, 5).A; !near(first, c.first) || !near(last, c.last) {
			t.Errorf("%s: edges cover %d and %d, want %d and %d", name, first, last, c.first, c.last)
		}
	}
}

// A drawing keeps its shape in a box of another one unless it says not to.
func TestPreserveAspectRatio(t *testing.T) {
	for _, tc := range []struct {
		attrs string
		want  image.Rectangle // of the ink in 40 by 20 pixels
	}{
		{`viewBox="0 0 10 10"`, image.Rect(10, 0, 30, 20)},
		{`viewBox="0 0 10 10" preserveAspectRatio="xMinYMid meet"`, image.Rect(0, 0, 20, 20)},
		{`viewBox="0 0 10 10" preserveAspectRatio="xMaxYMid"`, image.Rect(20, 0, 40, 20)},
		{`viewBox="0 0 10 10" preserveAspectRatio="none"`, image.Rect(0, 0, 40, 20)},
		{`viewBox="0 0 10 20" preserveAspectRatio="xMidYMin slice"`, image.Rect(0, 0, 40, 20)},
		{`viewBox="0 0 10 20" preserveAspectRatio="xMidYMax slice"`, image.Rectangle{}},
		{`width="10" height="10"`, image.Rect(0, 0, 40, 20)},
		{``, image.Rect(0, 0, 10, 10)},
	} {
		budget := 1 << 20
		img := DecodeImage([]byte(`<svg xmlns="http://www.w3.org/2000/svg" `+tc.attrs+`><rect width="10" height="10"/></svg>`), &budget, budget).(*Scalable).Fill(image.Pt(40, 20))
		for scale := 1; scale <= 2; scale++ {
			drawn := img.AtSize(image.Pt(40*scale, 20*scale))
			var ink image.Rectangle
			for y := range 20 * scale {
				for x := range 40 * scale {
					if drawn.RGBAAt(x, y).A > 127 {
						ink = ink.Union(image.Rect(x, y, x+1, y+1))
					}
				}
			}
			if want := (image.Rectangle{Min: tc.want.Min.Mul(scale), Max: tc.want.Max.Mul(scale)}); ink != want {
				t.Errorf("%s at %d: %v, want %v", tc.attrs, scale, ink, want)
			}
		}
	}
}

func TestScalableImage(t *testing.T) {
	for _, size := range []string{"1.5 1", "15000 10000"} {
		data := []byte(`<svg viewBox="0 0 ` + size + `"><rect width="1" height="1"/></svg>`)
		budget := 225 * 150
		img, ok := DecodeImage(data, &budget, 225*150).(*Scalable)
		if !ok || img.Ratio != 1.5 || img.Bounds().Size() != image.Pt(225, 150) || budget != 0 {
			t.Fatalf("viewBox %s, budget %d", size, budget)
		}
		budget = 225*150 - 1
		if DecodeImage(data, &budget, 225*150) != nil || budget != 225*150-1 {
			t.Fatal("raster budget not enforced")
		}
	}
}

// An image without a size or a ratio takes the size it is given.
func TestFluidImage(t *testing.T) {
	for attrs, want := range map[string][2]bool{`width="100%"`: {true, true}, `height="20"`: {true, false}, `width="20" height="20"`: {}} {
		budget := 1 << 20
		img, ok := DecodeImage([]byte(`<svg xmlns="http://www.w3.org/2000/svg" `+attrs+`><rect width="1" height="1"/></svg>`), &budget, 1<<20).(*Scalable)
		if got := ok && img.Fluid == want; !got && want != [2]bool{} {
			t.Errorf("%s: %+v", attrs, img)
		}
	}
}

func TestReflectedGradient(t *testing.T) {
	data := []byte(`<svg width="25.4mm" height="12.7mm" viewBox="0 0 96 48">
 <defs><linearGradient id="g" gradientUnits="userSpaceOnUse" x2="1" gradientTransform="matrix(0,24,-24,0,0,0)">
 <stop style="stop-color:red"/><stop offset="1" style="stop-color:blue"/></linearGradient></defs>
 <g transform="matrix(2,0,0,-2,0,48)"><rect width="48" height="24" fill="url(#g)"/></g></svg>`)
	budget := 96 * 48
	img := Decode(data, &budget, budget)
	if img == nil || img.Bounds().Size() != image.Pt(96, 48) {
		t.Fatal("invalid canvas")
	}
	top := img.At(4, 1).(color.RGBA)
	bottom := img.At(4, 46).(color.RGBA)
	if top.B < 230 || bottom.R < 230 {
		t.Fatal(top, bottom)
	}
}

func TestEvenOdd(t *testing.T) {
	for _, tc := range []struct {
		rule  string
		alpha uint32
	}{
		{"", 65535}, {`fill-rule="evenodd"`, 0}, {`style="fill-rule:evenodd"`, 0},
	} {
		budget := 100
		img := Decode([]byte(`<svg width="10" height="10"><g `+tc.rule+`><path d="M0 0h10v10H0Z M2 2h6v6H2Z"/></g></svg>`), &budget, 100)
		if img == nil {
			t.Fatal(tc.rule)
		}
		_, _, _, center := img.At(5, 5).RGBA()
		_, _, _, edge := img.At(1, 1).RGBA()
		if center != tc.alpha || edge != 65535 {
			t.Error(tc.rule, center, edge)
		}
	}
}

func TestOpenStroke(t *testing.T) {
	budget := 24 * 24
	img := Decode([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="m9 18 6-6-6-6"/></svg>`), &budget, budget)
	if img == nil {
		t.Fatal("missing chevron")
	}
	_, _, _, edge := img.At(14, 12).RGBA()
	_, _, _, base := img.At(9, 12).RGBA()
	if edge == 0 || base != 0 {
		t.Error("expected an open chevron", edge, base)
	}
}

func TestRotatedRectAndLine(t *testing.T) {
	budget := 100
	img := Decode([]byte(`<svg width="10" height="10"><rect transform="translate(10 0) rotate(90)" width="8" height="4" fill="red"/><line x1="2" x2="2" y2="10" stroke="blue" stroke-width="2"/></svg>`), &budget, 100)
	if img == nil || img.At(8, 4) != (color.RGBA{R: 255, A: 255}) || img.At(2, 4) != (color.RGBA{B: 255, A: 255}) {
		t.Fatal(img)
	}
}

func TestInlineEmDimensions(t *testing.T) {
	var c style.Computed
	c.Size = 14
	budget := 392
	img := DecodeInline([]byte(`<svg width="2em" height="1em" viewBox="0 0 112 56"><rect width="112" height="56"/></svg>`), &budget, 392, c)
	if img == nil || img.Bounds().Size() != image.Pt(28, 14) || budget != 0 {
		t.Fatal(img, budget)
	}
}

func TestInlineViewBoxHasRatioWithoutIntrinsicSize(t *testing.T) {
	budget := 300 * 150
	img := DecodeInline([]byte(`<svg viewBox="-3 -3 30 30"><path d="M8 5L19 12L8 19Z"/></svg>`), &budget, budget, style.Computed{})
	if v, ok := img.(*Scalable); !ok || v.Ratio != 1 {
		t.Fatalf("expected scalable square, got %T", img)
	}
}

func TestPolyline(t *testing.T) {
	budget := 1 << 20
	img := Decode([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="18" height="18"><polyline fill="none" stroke="#f00" stroke-width="2" points="2 5, 16 5, 16 14"><animate attributeName="points" fill="freeze" values="2 9, 16 9"/></polyline></svg>`), &budget, budget)
	if img == nil {
		t.Fatal("not drawn")
	}
	for _, tc := range []struct {
		x, y int
		want bool
	}{{9, 5, true}, {16, 10, true}, {9, 9, false}, {8, 11, false}} {
		if _, _, _, a := img.At(tc.x, tc.y).RGBA(); (a > 0) != tc.want {
			t.Errorf("alpha at %d,%d is %d", tc.x, tc.y, a)
		}
	}
}

// Shapes are moved by their styles as well as by their attributes.
func TestShapeTransforms(t *testing.T) {
	for _, tc := range []struct {
		attrs string
		want  image.Rectangle // of a shape at 10, 10 that is 20 by 10
	}{
		{`transform="rotate(90 10 10)"`, image.Rect(0, 10, 10, 30)},
		{`transform="rotate(90 10)"`, image.Rect(10, 10, 30, 20)},
		{`transform="rotate(90)" transform-origin="10 10"`, image.Rect(0, 10, 10, 30)},
		{`transform="scale(2)" style="transform: translate(5px, 10%)"`, image.Rect(15, 14, 35, 24)},
		{`style="transform: scale(.5); transform-origin: center; transform-box: fill-box"`, image.Rect(15, 12, 25, 18)},
		{`style="transform: translateX(-50%); transform-box: fill-box"`, image.Rect(0, 10, 20, 20)},
	} {
		budget := 1 << 20
		img := DecodeImage([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="40" height="40"><rect x="10" y="10" width="20" height="10" `+tc.attrs+`/></svg>`), &budget, budget)
		if img == nil {
			t.Errorf("%s: not drawn", tc.attrs)
			continue
		}
		var ink image.Rectangle
		for y := range 40 {
			for x := range 40 {
				if _, _, _, a := img.At(x, y).RGBA(); a > 0x7000 {
					ink = ink.Union(image.Rect(x, y, x+1, y+1))
				}
			}
		}
		if ink != tc.want {
			t.Errorf("%s: %v, want %v", tc.attrs, ink, tc.want)
		}
	}
}

// Hidden groups take no room, as a page may have many in a large drawing.
func TestHiddenGroups(t *testing.T) {
	hidden := `<g opacity="0"><path fill="red" d="M0 0H1000V1000H0Z"/></g>`
	show := func(inside string) *image.RGBA {
		budget := 8 << 20
		var c style.Computed
		c.Size = 16
		img := DecodeInline([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="1000" height="1000">`+inside+`<path fill="blue" d="M0 0H9V9H0Z"/></svg>`), &budget, 8<<20, c)
		out := image.NewRGBA(img.Bounds())
		draw.Draw(out, out.Rect, img, image.Point{}, draw.Src)
		return out
	}
	plain := show("")
	if many := show(strings.Repeat(hidden, 60)); !bytes.Equal(plain.Pix, many.Pix) || many.RGBAAt(4, 4).B != 255 {
		t.Error("hidden groups changed the picture")
	}
}

// A page can stretch any number of small drawings, so those that are drawn
// again for their boxes share a budget, which is given back when they go.
func TestFillBudget(t *testing.T) {
	size := image.Pt(2000, 2000)
	var held []*Scalable
	redrawn := 0
	for range 300 {
		budget := 1 << 20
		drawing := DecodeInline([]byte(`<svg width="1" height="1"><rect width="1" height="1"/></svg>`), &budget, budget, style.Computed{}).(*Scalable)
		if drawing.Fill(size).Bounds().Size() == size {
			redrawn++
		}
		held = append(held, drawing)
	}
	if most := maxFilled / (size.X * size.Y); redrawn == 0 || redrawn > most {
		t.Fatalf("%d drawings redrawn", redrawn)
	}
	runtime.KeepAlive(held)
	held = nil
	// Room comes back a little after the collector finds a drawing unused.
	for range 100 {
		if runtime.GC(); filled.Load() == 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if left := filled.Load(); left != 0 {
		t.Fatalf("%d pixels still counted", left)
	}
}

func TestForeignElementsDrawNothing(t *testing.T) {
	data := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"><g xmlns:h="http://www.w3.org/1999/xhtml"><h:div><rect width="10" height="10" fill="red"/></h:div></g><rect width="5" height="5" fill="blue"/></svg>`)
	budget := 1 << 20
	img := DecodeImage(data, &budget, 1<<20)
	if img == nil {
		t.Fatal("a picture with an element of another language was refused")
	}
	if _, _, _, a := img.At(8, 8).RGBA(); a != 0 {
		t.Error("what is inside the other language's element was drawn")
	}
	if _, _, b, _ := img.At(2, 2).RGBA(); b == 0 {
		t.Error("the shape after it was not drawn")
	}
}

// A picture that says it has no width keeps its shape for when it is given one.
func TestImageOfNoSize(t *testing.T) {
	for _, c := range []struct {
		size string
		want Natural
	}{
		{`width="0" height="20" viewBox="0 0 50 100"`, Natural{0, 20, .5, [2]bool{true, false}}},
		{`width="20" height="0"`, Natural{20, 0, 0, [2]bool{false, true}}},
	} {
		data := []byte(`<svg xmlns="http://www.w3.org/2000/svg" ` + c.size + `></svg>`)
		budget := 1 << 20
		v, _ := DecodeImage(data, &budget, budget).(*Scalable)
		if v == nil || v.Natural != c.want {
			t.Errorf("%s: %+v, want %+v", c.size, v, c.want)
		}
		if Decode(data, &budget, budget) != nil {
			t.Errorf("%s: drawn at no size", c.size)
		}
	}
}

func TestStyledGradientMask(t *testing.T) {
	g := &paint.Gradient{Kind: paint.Linear, X: 1, Stops: []paint.ColourStop{{Colour: color.RGBA{255, 255, 255, 255}}, {Position: 1, Colour: color.RGBA{A: 255}}}}
	m := &style.Mask{Backgrounds: style.Backgrounds{Images: []style.LayerImage{{Gradient: g}}}, Modes: []string{"luminance"}}
	budget := 40
	img := DecodeStyled([]byte(`<svg width="10" height="4"><rect x="2"/></svg>`), &budget, 40, style.Computed{Inherited: style.Initial()}, []ElementPaint{{}, {Width: "8", Height: "4", Mask: m}})
	for x, want := range map[int]uint32{1: 0, 2: 239, 9: 16} {
		_, _, _, a := img.At(x, 2).RGBA()
		if a>>8 != want {
			t.Errorf("alpha at %d = %d, want %d", x, a>>8, want)
		}
	}
}

func TestMaskRegionOutsideBox(t *testing.T) {
	root, err := html.Parse(strings.NewReader(`<svg><mask id="shadow" maskUnits="userSpaceOnUse" x="-10" y="-5" width="30" height="20"><rect x="-10" y="-5" width="6" height="6" fill="white"/></mask></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	var sources MaskSources
	img, origin, _ := sources.Image(sources.Local(root, nil, "shadow"), nil, image.Pt(10, 10))
	if img == nil || origin != image.Pt(-10, -5) || img.Bounds().Size() != image.Pt(30, 20) || img.RGBAAt(2, 2).A != 255 || img.RGBAAt(12, 7).A != 0 {
		t.Fatal("incorrect mask region or origin", origin)
	}
}

func TestInlineZoomViewport(t *testing.T) {
	budget := 320
	c := style.Computed{Inherited: style.Initial()}
	c.Zoom = 2
	img := DecodeStyled([]byte(`<svg width="10" height="8"><rect width="5" height="4"/></svg>`), &budget, 320, c, nil).(*Scalable)
	if img.Bounds().Size() != image.Pt(20, 16) {
		t.Fatal(img.Bounds())
	}
	for _, v := range []*Scalable{img, img.Fill(image.Pt(30, 20))} {
		if v.RGBAAt(9, 7).A != 255 || v.RGBAAt(10, 8).A != 0 {
			t.Fatal("zoom changed with viewport", v.Bounds())
		}
	}
}

// A fill costs no more than the area of its shape, so that a drawing with many
// small ones can be large, and be drawn at the size it is shown.
func TestEvenOddArea(t *testing.T) {
	budget := 2000 * 2000
	shape := `<path fill-rule="evenodd" d="M30.5 40h20v20h-20Z M35 45h10v10h-10Z"/>`
	img, _ := DecodeImage([]byte(`<svg viewBox="0 0 100 100">`+strings.Repeat(shape, 30)+strings.Repeat(" ", 70<<10)+`</svg>`), &budget, budget).(*Scalable)
	if img == nil {
		t.Fatal("no drawing")
	}
	large := img.AtSize(image.Pt(2000, 2000))
	if large == nil {
		t.Fatal("no large drawing")
	}
	for at, want := range map[image.Point]uint8{{605, 1000}: 0, {615, 1000}: 255, {800, 1000}: 0, {1005, 1000}: 255, {1015, 1000}: 0, {620, 795}: 0, {620, 1205}: 0} {
		if got := large.RGBAAt(at.X, at.Y).A; got != want {
			t.Errorf("%v: %d, want %d", at, got, want)
		}
	}
}

func TestOversizedSVGPreview(t *testing.T) {
	data := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="8000" height="4000" viewBox="0 0 2 1"><rect width="2" height="1" fill="red"/></svg>`)
	budget := 300 * 150
	v, ok := DecodeImage(data, &budget, budget).(*Scalable)
	if !ok || !v.Preview || v.Natural.Width != 8000 || v.Natural.Height != 4000 || v.Natural.Ratio != 2 {
		t.Fatal("lost intrinsic dimensions of oversized vector image")
	}
	if v.Bounds().Size() != image.Pt(300, 150) || budget != 0 || v.RGBAAt(299, 149).R != 255 {
		t.Errorf("preview bounds %v, budget left %d", v.Bounds(), budget)
	}
	budget = 100
	if DecodeImage(data, &budget, budget) != nil || budget != 100 {
		t.Fatal("preview exceeded pixel budget")
	}
}

func TestSVGDocumentType(t *testing.T) {
	const root = `<svg width="100%" height="100%" viewBox="0 0 200 100"><rect width="200" height="100" fill="green"/></svg>`
	const declaration = `<!DOCTYPE svg PUBLIC "-//W3C//DTD SVG 1.1//EN" "https://example.invalid/svg.dtd">`
	budget := 100000
	img, ok := DecodeImage([]byte(declaration+root), &budget, 100000).(*Scalable)
	if !ok || img.Ratio != 2 {
		t.Fatalf("expected scalable image with a 2:1 ratio, got %v", img)
	}
	for _, bad := range []string{`<!DOCTYPE svg [<!ENTITY x "123">]>`, `<!DOCTYPE html>`, declaration + declaration} {
		budget = 100000
		if DecodeImage([]byte(bad+root), &budget, 100000) != nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

// A picture with text in it shows the rest of what it draws.
func TestPictureWithText(t *testing.T) {
	budget := 1 << 20
	img := Decode([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="20" height="20"><text y="9"><tspan>Name</tspan></text><rect x="10" width="10" height="20" fill="#f00"/></svg>`), &budget, budget)
	if img == nil {
		t.Fatal("no picture")
	}
	if r, _, _, a := img.At(15, 10).RGBA(); r != 0xffff || a != 0xffff {
		t.Errorf("the shape after the text is %v", img.At(15, 10))
	}
}

// A mask can be in another drawing. Its area may be far larger than the box.
func TestRemoteMask(t *testing.T) {
	budget := 1000
	img := DecodeImage([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"><mask id="m" x="0" y="0" width="1000" height="1000"><rect width="5" height="10" fill="white"/></mask></svg>`), &budget, 100)
	if RemoteMask(img, "a.svg") != nil || RemoteMask(img, "a.svg#other") != nil {
		t.Fatal("found a mask that is not there")
	}
	var sources MaskSources
	got, origin, _ := sources.Image(RemoteMask(img, "a.svg#m"), nil, image.Pt(10, 10))
	if got == nil {
		t.Fatal("no mask")
	}
	if in, out := got.RGBAAt(2-origin.X, 2-origin.Y), got.RGBAAt(8-origin.X, 2-origin.Y); in.A != 255 || out.A != 0 {
		t.Fatal(in, out)
	}
}

func TestExternalRegionAndView(t *testing.T) {
	budget := 1 << 20
	v := DecodeView([]byte(`<svg><view id="crop" viewBox="0 0 4 64"/><rect width="100%" height="50%"/></svg>`), &budget, budget, "crop", false).(*Scalable)
	defer v.Release()
	if v.Natural.Ratio != 1.0/16 {
		t.Fatal(v.Natural)
	}
	crop := v.FillRegion(image.Pt(768, 12288), image.Rect(100, 6134, 200, 6154))
	if crop == nil || crop.RGBAAt(50, 9).A != 255 || crop.RGBAAt(50, 10).A != 0 {
		t.Fatal("incorrect viewBox region")
	}
}

func TestExtremeViewBoxCrop(t *testing.T) {
	budget := 1 << 20
	v := DecodeImage([]byte(`<svg width="8" viewBox="0 0 2147483647 1" preserveAspectRatio="none"><rect width="100%" height="100%"/></svg>`), &budget, budget).(*Scalable)
	defer v.Release()
	crop := v.FillRegion(image.Pt(2147483647*100, 100), image.Rect(0, 0, 50, 100))
	if crop == nil || crop.Bounds().Size() != image.Pt(50, 100) || crop.RGBAAt(49, 99).A != 255 {
		t.Fatal("incorrect cropped viewport")
	}
}

// A shape in a mask on the page is cut to a clip-path of its own.
func TestMaskShapeClip(t *testing.T) {
	root, err := html.Parse(strings.NewReader(`<svg><mask id="m" x="0" y="0" width="1" height="1"><rect width="40" height="40" fill="white" clip-path="circle(50%)"/></mask></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	var sources MaskSources
	img, _, _ := sources.Image(sources.Local(root, nil, "m"), nil, image.Pt(40, 40))
	if img == nil || img.RGBAAt(20, 20).A != 255 || img.RGBAAt(1, 1).A != 0 {
		t.Fatal("the corner of the shape is in the mask")
	}
}
