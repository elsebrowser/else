package svg

import (
	"bytes"
	"image"
	"image/color"
	"testing"
)

func logo(t *testing.T, body string) *image.RGBA {
	t.Helper()
	budget := 100
	img := Decode([]byte(`<svg width="10" height="10">`+body+`</svg>`), &budget, 100)
	if img == nil {
		t.Fatal("unable to decode", body)
	}
	return img.(*image.RGBA)
}

func TestCompactArcFlags(t *testing.T) {
	a := logo(t, `<path d="M1 5A4 4 0 019 5a4 4 0 01-8 0Z"/>`)
	b := logo(t, `<path d="M1 5A4 4 0 0 1 9 5a4 4 0 0 1 -8 0Z"/>`)
	if !bytes.Equal(a.Pix, b.Pix) || a.RGBAAt(5, 5).A != 255 {
		t.Fatal("compact flags changed arc")
	}
}
func TestLogoStyles(t *testing.T) {
	// Transparent canvas and coloured foreground, as in the Netflix logo.
	for _, sheet := range []string{`<defs><style>.bg{fill:none}.ink{fill:#d81f26}</style></defs>`, `<style type="text/css">.bg {fill:none;} .ink {fill:#d81f26;}</style>`} {
		img := logo(t, `<rect class="bg" width="10" height="10"/><g class="ink"><rect width="5" height="5"/></g>`+sheet)
		if img.RGBAAt(8, 8).A != 0 || img.RGBAAt(2, 2) != (color.RGBA{216, 31, 38, 255}) {
			t.Fatal(img.RGBAAt(8, 8), img.RGBAAt(2, 2))
		}
	}
	img := logo(t, `<style>.first{fill:red}.second{fill:blue}</style><rect class="second first" fill="black" width="10" height="10"/><rect class="second" style="fill:white" width="3" height="3"/>`)
	if img.RGBAAt(1, 1).R != 255 || img.RGBAAt(5, 5).B != 255 {
		t.Fatal("incorrect fill priority")
	}
}

// A class sets how a shape is painted, not only its fill.
func TestRootPaint(t *testing.T) {
	img := logo(t, `<style>:root{color:blue}@media (prefers-color-scheme:dark){:root{color:purple}}</style><rect fill="currentColor" width="10" height="10"/>`)
	if got := img.RGBAAt(5, 5); got != (color.RGBA{B: 255, A: 255}) {
		t.Errorf("root color = %v", got)
	}
}

func TestImageColorScheme(t *testing.T) {
	budget := 100
	v := DecodeImage([]byte(`<svg width="10" height="10"><style>:root{color:blue}@media (prefers-color-scheme:dark){:root{color:purple}}</style><rect width="10" height="10" fill="currentColor"/></svg>`), &budget, 100).(*Scalable)
	dark := v.Draw(Drawing{Pixels: image.Pt(10, 10), Dark: true})
	if dark.RGBAAt(5, 5) != (color.RGBA{R: 128, B: 128, A: 255}) || v.RGBAAt(5, 5) != (color.RGBA{B: 255, A: 255}) {
		t.Fatal("drawing a dark image must preserve the original light image")
	}
}

func TestClassPaint(t *testing.T) {
	for _, markup := range []string{
		`<style>.a{opacity:.2}</style><rect class="a" width="10" height="10"/>`,
		`<style>.a{fill-opacity:.2}</style><rect class="a" width="10" height="10"/>`,
		`<style>.a{fill:none;stroke:#000;stroke-width:20px;stroke-opacity:.2}</style><path class="a" d="M0 5h10"/>`,
		`<style>.a{opacity:1}</style><rect class="a" style="opacity:.2" width="10" height="10"/>`,
	} {
		if got := logo(t, markup).RGBAAt(5, 5).A; got != 51 {
			t.Errorf("%s: alpha %d, want 51", markup, got)
		}
	}
}
func TestMaskPathReference(t *testing.T) {
	img := logo(t, `<defs><path id="p" d="M0 0h4v10H0Z"/></defs><g transform="translate(2 0)"><mask id="m" fill="#fff"><use xmlns:xlink="http://www.w3.org/1999/xlink" xlink:href="#p"/></mask><rect mask="url(#m)" fill="red" width="8" height="10"/></g>`)
	if img.RGBAAt(3, 3).R != 255 || img.RGBAAt(7, 3).A != 0 {
		t.Fatal("translated mask coverage")
	}
}

func TestInvalidMaskReferences(t *testing.T) {
	for _, href := range []string{"https://example.invalid/shape.svg#p", "#m", "#missing"} {
		budget := 100
		img := Decode([]byte(`<svg width="10" height="10"><mask id="m" fill="white"><use href="`+href+`"/></mask><rect width="10" height="10" mask="url(#m)"/></svg>`), &budget, 100)
		if img != nil {
			t.Errorf("unexpected reference %s", href)
		}
	}
}
func TestLogoGradient(t *testing.T) {
	img := logo(t, `<rect width="10" height="10" fill="url(#fade)"/><defs><linearGradient id="fade" x1="0" y1="0" x2="10" y2="0" gradientUnits="userSpaceOnUse"><stop stop-color="#ff0000"/><stop offset="50%" stop-color="#00ff00"/><stop offset="1" stop-color="#0000ff"/></linearGradient></defs>`)
	for x, want := range map[int]color.RGBA{0: {230, 26, 0, 255}, 5: {0, 230, 26, 255}, 9: {0, 26, 230, 255}} {
		got := img.RGBAAt(x, 4)
		for _, d := range []int{int(got.R) - int(want.R), int(got.G) - int(want.G), int(got.B) - int(want.B)} {
			if d < -1 || d > 1 {
				t.Errorf("x=%d got %v want %v", x, got, want)
			}
		}
	}
}

func TestLocalGroupMatrixAndGradient(t *testing.T) {
	im := logo(t, `<linearGradient id="colors"><stop stop-color="red"/><stop offset="1" stop-color="blue"/></linearGradient>
 <linearGradient id="fade" href="#colors" gradientUnits="userSpaceOnUse" gradientTransform="scale(2 1)" x2="5"/>
 <use href="#bar" transform="matrix(0 1 -1 0 10 0)"/>
 <defs><g id="bar" transform="translate(0 1)"><path fill="url(#fade)" d="M0 0h10v4H0z"/></g></defs>`)
	if im.RGBAAt(6, 0).R < 230 || im.RGBAAt(6, 9).B < 230 || im.RGBAAt(1, 1).A != 0 {
		t.Fatal("rotated gradient bounds or colours")
	}
}
func TestRadialGradientScale(t *testing.T) {
	im := logo(t, `<radialGradient id="r" gradientUnits="userSpaceOnUse" cx="2.5" cy="5" r="3" gradientTransform="scale(2 1)"><stop stop-color="red"/><stop offset="1" stop-color="blue"/></radialGradient><rect width="10" height="10" fill="url(#r)"/>`)
	if im.RGBAAt(5, 5).R < 190 || im.RGBAAt(5, 0).B != 255 || im.RGBAAt(0, 5).R == 0 {
		t.Fatal("radial position")
	}
}
func TestRejectRecursiveAndExternalGroupUse(t *testing.T) {
	for _, href := range []string{"#loop", "#a", "https://example.org/img.svg#loop"} {
		budget := 100
		if Decode([]byte(`<svg width="10" height="10"><defs><g id="loop"><use href="#loop"/></g><g id="a"><use href="#b"/></g><g id="b"><use href="#a"/></g></defs><use href="`+href+`"/></svg>`), &budget, 100) != nil {
			t.Fatal(href)
		}
	}
}

func TestCompositeShadow(t *testing.T) {
	for _, input := range []string{"offset", "unknown"} {
		img := logo(t, `<defs><filter id="s">
			<feFlood flood-opacity=".5" result="ink"/>
			<feGaussianBlur in="SourceAlpha" result="blur"/>
			<feOffset dx="4" in="blur" result="offset"/>
			<feComposite in="ink" in2="`+input+`" operator="in" result="cut"/>
			<feComposite in="SourceGraphic" in2="cut" operator="over"/>
			</filter></defs><g filter="url(#s)"><rect width="3" height="3" fill="red"/></g>`)
		got := img.RGBAAt(5, 1)
		if img.RGBAAt(1, 1).R != 255 || input == "offset" && (got.A < 126 || got.A > 129 || got.R != 0) || input == "unknown" && got.A != 0 {
			t.Fatal(input, got)
		}
	}
}

// A group has its shadow over what was drawn before it, which has none.
func TestShadowOverEarlierShapes(t *testing.T) {
	img := logo(t, `<filter id="s"><feDropShadow dx="4" dy="0" stdDeviation="0" flood-opacity=".5"/></filter>
		<rect width="10" height="2" fill="blue"/><rect y="6" width="3" height="3" fill="blue"/>
		<g><g filter="url(#s)"><rect width="3" height="3" fill="red"/></g></g>`)
	for at, want := range map[image.Point]color.RGBA{
		{1, 1}: {R: 255, A: 255}, {5, 1}: {B: 128, A: 255}, {9, 1}: {B: 255, A: 255}, {5, 7}: {},
	} {
		if got := img.RGBAAt(at.X, at.Y); max(got.B, want.B)-min(got.B, want.B) > 1 || got.R != want.R || got.A != want.A {
			t.Errorf("at %v got %v, want %v", at, got, want)
		}
	}
}

// A gradient goes over the box of the shape that it fills, unless it says otherwise.
func TestGradientOverShape(t *testing.T) {
	const stops = `<stop stop-color="red"/><stop offset="1" stop-color="blue"/>`
	for name, c := range map[string]struct {
		def         string
		left, right color.RGBA
	}{
		"default":  {`<linearGradient id="g">` + stops + `</linearGradient>`, color.RGBA{242, 0, 13, 255}, color.RGBA{13, 0, 242, 255}},
		"link":     {`<linearGradient id="g" href="#h" x1="1" x2="0"/><linearGradient id="h">` + stops + `</linearGradient>`, color.RGBA{13, 0, 242, 255}, color.RGBA{242, 0, 13, 255}},
		"reflect":  {`<linearGradient id="g" x2="50%" spreadMethod="reflect">` + stops + `</linearGradient>`, color.RGBA{230, 0, 26, 255}, color.RGBA{229, 0, 26, 255}},
		"no width": {`<linearGradient id="g" x2="0">` + stops + `</linearGradient>`, color.RGBA{0, 0, 255, 255}, color.RGBA{0, 0, 255, 255}},
	} {
		img := logo(t, `<defs>`+c.def+`</defs><rect width="10" height="10" fill="url('#g')"/>`)
		if l, r := img.At(0, 5), img.At(9, 5); l != c.left || r != c.right {
			t.Errorf("%s: %v to %v", name, l, r)
		}
	}
	img := logo(t, `<radialGradient id="g" fx="25%">`+stops+`</radialGradient><rect width="10" height="10" fill="url(#g)"/>`)
	near, far := img.At(2, 5).(color.RGBA), img.At(7, 5).(color.RGBA)
	if near.R < 200 || far.R > 150 {
		t.Errorf("focus: %v and %v", near, far)
	}
}
