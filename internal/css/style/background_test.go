package style

import (
	"image/color"
	"math"
	"testing"

	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/selector"
	"github.com/elsebrowser/else/internal/css/style/cascade"
	"github.com/elsebrowser/else/internal/dom/html"

	"golang.org/x/net/html/atom"
)

func TestBackgroundLayerInterpolation(t *testing.T) {
	for _, tc := range []struct {
		name, from, to string
		at             float64
		want           string
	}{
		{"background-image", "linear-gradient(0deg,red,blue)", "linear-gradient(90deg,green,black)", .25, "linear-gradient(22.5deg, rgb(191, 32, 0), rgb(0, 0, 191))"},
		{"background-image", "linear-gradient(0deg,red,blue)", "radial-gradient(green,black)", .25, "linear-gradient(0deg,red,blue)"},
		{"background-position-x", "10px, 20px", "30px, 40px, 50px", .5, "20px, 30px, 30px, 25px, 25px, 35px"},
		{"background-position", "top left", "bottom", .5, "25% 50%"},
		{"background-size", "auto", "20px 20px, 0px 0px", 0, "auto"},
		{"background-size", "10px 10px", "20px 20px, 0px 0px", 1.25, "22.5px 22.5px, 0px 0px"},
	} {
		if got := new(resolver).mix(tc.name, tc.from, tc.to, tc.at); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestGradientMethods(t *testing.T) {
	c := Computed{}
	for _, tc := range []struct{ text, space, hue string }{
		{"linear-gradient(to right in srgb-linear, red, blue)", "srgb-linear", "shorter"},
		{"radial-gradient(in hsl longer hue at center, red, blue)", "hsl", "longer"},
		{"conic-gradient(color(srgb 1 0 0), blue)", "oklab", "shorter"},
	} {
		if g := c.gradient(tc.text, 16); g == nil || g.Space != tc.space || g.Hue != tc.hue {
			t.Errorf("%s: got %+v", tc.text, g)
		}
	}
}

func TestLinearGradientBackground(t *testing.T) {
	c := Computed{}
	c.applyBackground("background", "linear-gradient(65.99deg,#000 0,transparent 99.04%)", nil, 16)
	g := c.Backgrounds.Images[0].Gradient
	if g == nil || g.X < .91 || g.Y >= -.40 || math.Abs(g.Stops[1].Position-.9904) > .00001 || g.Stops[0].Colour.A != 255 || g.Stops[1].Colour.A != 0 {
		t.Fatal(g)
	}
	c.applyBackground("background-image", "linear-gradient(NaNdeg,red,blue)", nil, 16)
	if c.Backgrounds.Images[0].Gradient != g {
		t.Fatal("invalid gradient replaced valid background")
	}
	c.applyBackground("background", "white", nil, 16)
	if len(c.Backgrounds.Images) != 0 {
		t.Fatal("gradient not reset")
	}
}

func TestGradientStopsAndImage(t *testing.T) {
	var c Computed
	c.applyBackground("background-image", "linear-gradient(to right, black 10%, red, white 90%), url(Photo.jpg)", nil, 16)
	g := c.Backgrounds.Images[0].Gradient
	if c.Backgrounds.Images[1].ImageSource.Src != "Photo.jpg" || g == nil || g.X != 1 || len(g.Stops) != 3 || g.Stops[1].Position != .5 {
		t.Fatal(c.Backgrounds.Images[1].ImageSource, g)
	}
}

func TestBackgroundLayerCascade(t *testing.T) {
	var c Computed
	c.applyBackground("background-size", "12px auto,cover", nil, 16)
	c.applyBackground("background-repeat", "repeat-x,no-repeat", nil, 16)
	c.applyBackground("background-image", "url(A.png),none,url(C.svg)", nil, 16)
	b := c.Backgrounds
	if len(b.Images) != 3 || b.Layer(0).Src != "A.png" || b.Layer(1).Size.Mode != "cover" || b.Layer(2).Size.Width.Pixels(0) != 12 || b.Layer(2).Repeat != [2]bool{true, false} {
		t.Fatal(b)
	}
	c.applyBackground("background", "url(A.png) right bottom/contain no-repeat content-box, url(B.png) center/50% 50% repeat-y red", nil, 16)
	a, z := c.Backgrounds.Layer(0), c.Backgrounds.Layer(1)
	if a.Size.Mode != "contain" || a.Clip != "content-box" || a.Origin != "content-box" || a.Position.Offset(0, 50) != 50 || z.Repeat != [2]bool{false, true} || z.Size.Height.Pixels(80) != 40 || c.Background.R != 255 {
		t.Fatal(a, z)
	}
	c.applyBackground("background-image", "url(other.png),broken", nil, 16)
	if c.Backgrounds.Layer(0).Src != "A.png" {
		t.Fatal("invalid declaration replaced layers")
	}
}

func TestBackdropReset(t *testing.T) {
	page, err := html.Parse([]byte(`<style>*, :before, :after, ::backdrop {margin:0;box-sizing:border-box} ::backdrop{display:none} a{text-decoration:inherit;border-radius:3.40282e38px}</style><body><a href="/">next</a></body>`))
	if err != nil {
		t.Fatal(err)
	}
	styles := Compute(page.DOM)
	for _, tag := range []atom.Atom{atom.Body, atom.A} {
		n := selector.QueryAll(page.DOM, tag.String())
		if len(n) != 1 {
			t.Fatalf("got %d %s elements, want one", len(n), tag)
		}
		c, ok := styles[n[0]]
		if !ok {
			t.Fatalf("missing computed style for %s", tag)
		}
		if tag == atom.Body && (!c.BorderBox || c.Display == None || c.Margin[0].Pixels(300) != 0) {
			t.Error("body reset skipped")
		}
		if tag == atom.A && (c.Underline || c.Corners == nil || c.Corners[0][0].Pixels(300) != 16384) {
			t.Error("expected plain pill link")
		}
	}
}

func TestInitialAnimatedBackground(t *testing.T) {
	page, err := html.Parse([]byte(`<style>
 @keyframes pulse {0%, 100% {background-color: red} 50% {background-color:green}}
 article > section + p {animation:2s infinite pulse}
 p + p {animation-name:pulse;background:blue!important}
 </style><article><section></section><p></p><p></p></article>`))
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for n, c := range Compute(page.DOM) {
		if n.DataAtom != atom.P {
			continue
		}
		count++
		name := "red"
		if n.PrevSibling.DataAtom == atom.P {
			name = "blue"
		}
		want, _ := Colour(name)
		if c.Background != want {
			t.Errorf("got %v want %s", c.Background, name)
		}
	}
	if count != 2 {
		t.Fatal(count)
	}
}

func TestRelativeGradientOpacity(t *testing.T) {
	g := new(Computed).gradient("linear-gradient(180deg, hsl(from #000 h s l / 0) 40%, #000 85%)", 16)
	if g == nil || len(g.Stops) != 2 || g.Stops[0].Colour.A != 0 || g.Stops[1].Colour.A != 255 {
		t.Fatal(g)
	}
	c, ok := Colour("rgb(from red r g b / 50%)")
	if !ok || c.A != 128 || c.R != 128 || c.B != 0 {
		t.Fatal(c)
	}
}

func TestPositionFromEdges(t *testing.T) {
	for value, want := range map[string][2]float64{
		"right 8px center":         {92, 25},
		"center right 8px":         {92, 25},
		"top -10px center":         {50, -10},
		"center bottom 10%":        {50, 45},
		"right 8px bottom 4px":     {92, 46},
		"bottom 4px left 3px":      {3, 46},
		"right -8px top":           {108, 0},
		"left calc(1px + 2px) top": {3, 0},
	} {
		c := styled(t, `<p id=x style="background-position:`+value+`">`)
		if len(c.Backgrounds.Positions) != 1 {
			t.Errorf("%s is ignored", value)
			continue
		}
		p := c.Backgrounds.Positions[0]
		if got := [2]float64{p[0].Evaluate(100), p[1].Evaluate(50)}; got != want {
			t.Errorf("%s = %v, want %v", value, got, want)
		}
	}
	for _, value := range []string{"right 8px left", "8px right center", "center 8px top", "top 1px bottom 2px", "left 1px 2px top"} {
		if c := styled(t, `<p id=x style="background-position:`+value+`">`); len(c.Backgrounds.Positions) != 0 {
			t.Errorf("%s is accepted", value)
		}
	}
	// Only backgrounds take three values.
	if a, b := styled(t, `<img id=x style="object-position:right 8px center">`), styled(t, `<img id=x>`); a.ObjectPosition != b.ObjectPosition {
		t.Error("object-position takes three values")
	}
}

// A value can follow the end of a url() with no space, as Wikipedia writes it.
func TestBackgroundWithoutSpaces(t *testing.T) {
	for _, v := range []string{`url("a.svg")right 0.1em center/9px no-repeat`, `linear-gradient(red,blue)center/9px`} {
		if !supportsDeclaration("background", v) {
			t.Errorf("%s is refused", v)
		}
	}
}

// A gradient has the colour of the text, wherever that is set.
func TestGradientCurrentColour(t *testing.T) {
	page, err := html.Parse([]byte(`<style>p{background-image:linear-gradient(currentColor,#0000)}p{color:#f00}</style><p>x`))
	if err != nil {
		t.Fatal(err)
	}
	for n, c := range Compute(page.DOM) {
		if n.DataAtom == atom.P {
			if got := c.Backgrounds.Images[0].Gradient.Stops[0].Colour; got != (color.RGBA{255, 0, 0, 255}) {
				t.Errorf("colour %v", got)
			}
		}
	}
}

func TestContrastGradientUsesTextColour(t *testing.T) {
	for _, kind := range []string{"linear", "radial", "conic"} {
		gradient := "background-image:" + kind + "-gradient(contrast-color(currentColor) 0 0);"
		for _, style := range []string{"color:white;" + gradient, gradient + "color:white"} {
			c := paragraphStyle(t, `<p style="`+style+`">text</p>`)
			if len(c.Backgrounds.Images) != 1 || c.Backgrounds.Images[0].Gradient == nil {
				t.Fatalf("%s: missing gradient", style)
			}
			for _, stop := range c.Backgrounds.Images[0].Gradient.Stops {
				if stop.Colour != (color.RGBA{A: 255}) {
					t.Errorf("%s: got %v, want black", style, stop.Colour)
				}
			}
		}
	}
}

// Stops are mixed in Oklab unless every one of them is written in an old way.
func TestGradientDefaultSpace(t *testing.T) {
	for stops, want := range map[string]string{
		"red, rgb(0, 255, 0)":                  "",
		"red, rgb(none 255 0)":                 "oklab",
		"red, rgb(from rgb(0, 255, 0) r g b)":  "oklab",
		"in lch longer hue, red, lch(50% 9 9)": "lch",
	} {
		c := Computed{}
		g := c.gradient("linear-gradient("+stops+")", 16)
		if g == nil || g.Space != want || g.Stops[1].Written.Space == "" {
			t.Errorf("%s: %+v", stops, g)
		}
	}
}

func TestMasks(t *testing.T) {
	masked := func(src string) Computed {
		c := Computed{Inherited: Initial()}
		parent := c
		a := resolver{width: 800, height: 600, budget: 1000, bytes: 1 << 16}
		a.applyRules(&c, &parent, 16, []cascade.Rule{{Declarations: parser.Declarations(src)}}, false)
		return c
	}
	for src, want := range map[string]bool{
		"mask-image:linear-gradient(red,blue)":                       true,
		"-webkit-mask-image:url(a.svg)":                              true,
		"mask:url(a.svg) center/contain no-repeat":                   true,
		"mask:url(a.svg);mask:none":                                  false,
		"mask:url(a.svg);mask-image:initial":                         false,
		"mask:url(a.svg);mask-image:nonsense":                        true,
		"mask:url(#shape)":                                           true,
		"mask-size:cover":                                            false,
		"mask:linear-gradient(#fff 0 0) content-box, url(a) red":     false,
		"mask:linear-gradient(#fff 0 0) content-box exclude, url(a)": true,
	} {
		if c := masked(src); c.Masked() != want {
			t.Errorf("%s: masked %v", src, !want)
		}
	}
	c := masked("-webkit-mask:url(a) no-repeat 50% 50%/20px, url(b) content-box;-webkit-mask-composite:xor")
	first, op := c.Mask.Layer(0)
	second, _ := c.Mask.Layer(1)
	if op != "exclude" || first.Repeat != [2]bool{} || first.Size.Width.Value != 20 || first.Origin != "border-box" || second.Origin != "content-box" || second.Clip != "content-box" {
		t.Errorf("%+v %+v %s", first, second, op)
	}
	c = masked("mask:url(a) fill-box no-clip luminance")
	if first, _ = c.Mask.Layer(0); first.Origin != "fill-box" || first.Clip != "no-clip" || !c.Mask.Unclipped() || c.Mask.Mode(0) != "luminance" {
		t.Errorf("%+v", c.Mask)
	}
	for src, want := range map[string]string{
		"mask: url(a) center / cover no-repeat": "url(\"a\") center center / cover no-repeat",
		"-webkit-mask: none":                    "none",
		"mask: url(a) luminance":                "url(\"a\") luminance",
		"mask: url(a) border-box no-clip":       "url(\"a\") no-clip",
		"mask: url(a) view-box":                 "url(\"a\") view-box",
	} {
		if got, _ := ReadStyle(src).Get("mask"); got != want {
			t.Errorf("%s: read back as %q, want %q", src, got, want)
		}
	}
}

func TestGradientStops(t *testing.T) {
	g := new(Computed).gradient("linear-gradient(90deg,red calc(100% - 40px),blue)", 16)
	if g == nil || g.Stops[0].Position != 1 || g.Stops[0].Pixels != -40 {
		t.Fatal(g)
	}
	if g = new(Computed).gradient("linear-gradient(#fff 0 0)", 16); g == nil || len(g.Stops) != 2 {
		t.Fatal(g)
	}
	if g = new(Computed).gradient("linear-gradient(red 0 25%,blue 25% 100%)", 16); g == nil || len(g.Stops) != 4 || g.Stops[2].Position != .25 {
		t.Fatal(g)
	}
}

func TestGradientKinds(t *testing.T) {
	c := &Computed{Size: 20, Colour: color.RGBA{G: 255, A: 255}}
	for v, want := range map[string][]float64{ // the centre, radii and first two stops in a box of 100 by 50
		"radial-gradient(red,blue)":                                   {50, 25, 70.7107, 35.3553, 0, 1},
		"radial-gradient(circle at 20px 20px,red 10px,blue 40px)":     {20, 20, 85.44, 85.44, 10 / 85.44, 40 / 85.44},
		"radial-gradient(circle closest-side,red,blue)":               {50, 25, 25, 25, 0, 1},
		"radial-gradient(farthest-side at 25% 0,red,blue)":            {25, 0, 75, 50, 0, 1},
		"radial-gradient(55% 70% at 0% 28%,red,blue 70%)":             {0, 14, 55, 35, 0, .7},
		"radial-gradient(1em,currentcolor .5em,blue)":                 {50, 25, 20, 20, .5, 1},
		"conic-gradient(from 90deg at 30% 60%,red 36deg,blue .5turn)": {30, 30, 0, 0, .1, .5},
	} {
		g := c.gradient(v, 16)
		if g == nil {
			t.Error(v, "rejected")
			continue
		}
		g = g.Resolve(100, 50)
		got := []float64{g.Centre[0].Share * 100, g.Centre[1].Share * 50, g.Radii[0].Share * 100, g.Radii[1].Share * 50, g.Stops[0].Position, g.Stops[1].Position}
		for i := range want {
			if math.Abs(got[i]-want[i]) > .001 {
				t.Error(v, "got", got, "want", want)
				break
			}
		}
	}
	if g := c.gradient("linear-gradient(to top right,red,blue)", 16).Resolve(30, 40); math.Abs(g.X-.8) > 1e-9 || math.Abs(g.Y+.6) > 1e-9 {
		t.Error("corner", g.X, g.Y)
	}
	for _, v := range []string{
		"radial-gradient(circle 10%,red,blue)", "radial-gradient(circle 1px 2px,red,blue)", "radial-gradient(ellipse 1px,red,blue)",
		"radial-gradient(circle circle,red,blue)", "conic-gradient(from 3px,red,blue)",
		"conic-gradient(red 3px,blue)", "linear-gradient(to left right,red,blue)", "linear-gradient(1px red,blue)", "linear-gradient()",
	} {
		if c.gradient(v, 16) != nil {
			t.Error(v, "accepted")
		}
	}
}
