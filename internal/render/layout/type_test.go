package layout_test

import (
	"math"
	"testing"

	"github.com/elsebrowser/else/internal/render/typography"
)

func TestSharedTextStyles(t *testing.T) {
	r := runs(build(t, "<p>one <b>two</b> three</p>", 390))
	if len(r) != 3 || r[0].Style == nil || r[0].Style != r[2].Style || r[0].Style == r[1].Style {
		t.Fatal(r)
	}
}

func TestRelativeFontSizes(t *testing.T) {
	r := runs(build(t, `<div style="font-size:18px"><span style="font-size:smaller">small <b style="font-size:larger">big</b></span> <span style="font:italic medium sans-serif">default</span></div>`, 390))
	if len(r) != 3 || r[0].Style.Size != 15 || r[1].Style.Size != 18 || r[2].Style.Size != 16 || !r[2].Style.Italic {
		t.Fatal(r)
	}
}
func TestInlineTextSpacing(t *testing.T) {
	r := runs(build(t, `<style>body{margin:0}a{display:inline-block;padding:0 4px}nav span{padding:0 7px}</style><a>Back to
	<b>Home</b></a><nav><span>one</span><span>two</span></nav>`, 390))
	if len(r) != 5 || r[0].Dot.Y != r[2].Dot.Y || r[0].Bounds.Min.X != 4 || r[3].Bounds.Min.X != 7 || r[4].Bounds.Min.X-r[3].Bounds.Max.X != 14 {
		t.Fatal(r)
	}
}
func TestWordSpacing(t *testing.T) {
	r := runs(build(t, `<div>a b</div><div style="word-spacing:5px">a b</div><pre style="word-spacing:5px">a b</pre><pre>a b</pre>`, 390))
	if len(r) != 6 || r[3].Dot.X-r[1].Dot.X != 5*64 || r[4].Bounds.Dx()-r[5].Bounds.Dx() != 5 {
		t.Fatal(r)
	}
}

func TestTextTransformFlex(t *testing.T) {
	r := runs(build(t, `<main style="display:flex;text-transform:uppercase"><span>online payments</span><b style="text-transform:none">Go</b><i style="text-transform:lowercase">API</i></main>`, 480))
	if len(r) != 4 || r[0].Text != "ONLINE" || r[1].Text != "PAYMENTS" || r[2].Text != "Go" || r[3].Text != "api" || r[0].Dot.Y != r[1].Dot.Y {
		t.Fatal(r)
	}
}

func TestNestedNavigationRows(t *testing.T) {
	for _, css := range []string{"ul{display:flex}", "li{display:inline-block}", "nav{display:contents}ul,section{display:inherit}main{display:flex}"} {
		r := runs(build(t, `<style>nav{display:inline-block}ul{list-style:none;margin:0;padding:0}a{display:block;padding:4px 10px}`+css+`</style><main><nav><section><ul><li><a>News</a></li><li><a>Sport</a></li><li><a>Travel</a></li></ul></section></nav></main>`, 600))
		if len(r) != 3 || r[0].Dot.Y != r[2].Dot.Y || r[1].Bounds.Min.X < r[0].Bounds.Max.X+20 {
			t.Fatal(css, r)
		}
	}
}

func TestTypographyFlow(t *testing.T) {
	const a = `<a href="/">hello world</a><div style="display:none"><a href="/">missing</a></div>`
	small := build(t, a, 160)
	large := build(t, `<style>html{font-size:20px} body{font-size:1rem;text-align:right} a{font-size:150%;font-family:monospace;font-style:italic;font-weight:700;line-height:2em;text-decoration:none}</style>`+a, 160)
	r := runs(large)
	if len(small.Links) != 1 || len(large.Links) != 2 || len(r) != 2 || !r[0].Style.Italic || !r[0].Style.Mono || !r[0].Style.Bold || r[0].Style.Size != 30 || r[0].Bounds.Max.X != 152 || r[0].Bounds.Dy() != 60 || large.Links[0].Bounds != r[0].Bounds {
		t.Fatalf("%+v %+v", r, large.Links)
	}
	r = runs(build(t, "<div style='white-space:pre-wrap'>a  b\nhello world</div>", 84))
	if len(r) != 4 || r[1].Bounds.Min.X-r[0].Bounds.Max.X < 8 || r[2].Dot.Y <= r[1].Dot.Y || r[3].Dot.Y <= r[2].Dot.Y {
		t.Fatal(r)
	}
}

func TestHeadingWeightAndParagraphSpacing(t *testing.T) {
	l := placeWithPaint(t, `<style>body{margin:0}h1{font-weight:500;margin:0}p{margin:0}section p+p{margin-top:.75rem}</style>
 <h1>Title</h1><section><p>One</p> <!-- comment --> <p>Two</p><span></span><p>Three</p></section>`, 480)
	r := runs(l.List)
	if len(r) != 4 || !r[0].Style.Medium || r[1].Style.Medium || l.line("Two").Min.Y-l.line("One").Max.Y != 12 || l.line("Three").Min.Y != l.line("Two").Max.Y {
		t.Fatal(r)
	}
}

func TestSystemDisplaySpacingAndWrappedLink(t *testing.T) {
	r := runs(build(t, `<style>body{font-family:-apple-system,sans-serif}h1{font-size:2.45rem;font-weight:500}p{width:72px}a{text-align:center}</style>
    <h1>Build simple, secure, scalable systems with Go</h1><p>Details <a href="/">More</a></p>`, 851))
	if len(r) != 9 || r[0].Dot.Y != r[6].Dot.Y || r[6].Bounds.Max.X > 843 || r[7].Style.FallbackTracking != 0 || r[8].Dot.Y <= r[7].Dot.Y || r[7].Dot.X != r[8].Dot.X {
		t.Fatal(r)
	}
}

func TestTypographyInheritance(t *testing.T) {
	for _, tc := range []struct {
		height string
		want   int
	}{{"1.5", 45}, {"150%", 34}, {"2em", 44}} {
		l := build(t, `<div style="font-size:20px;line-height:`+tc.height+`;font-family:monospace;font-weight:bold"><span style="font-size:150%;font-style:italic">One</span><br>Two</div>`, 400)
		r := runs(l)
		if len(r) != 2 || r[0].FontStyle() != (typography.Style{Size: 30, Mono: true, Bold: true, Italic: true}) || r[1].Bounds.Min.Y-r[0].Bounds.Min.Y != tc.want || r[1].Style.Italic || r[1].Style.Size != 20 {
			t.Errorf("%s: %+v", tc.height, r)
		}
	}
}

func TestFontShorthand(t *testing.T) {
	l := build(t, `<style>body{font:17px/1.6 "Raleway",system-ui,sans-serif}div{font:italic bold 20px / 1.2 monospace;font-size:25px}</style>one<div>two</div>`, 400)
	r := runs(l)
	if len(r) != 2 || r[0].Style.Size != 17 || r[0].Bounds.Dy() != 27 || r[1].Style.Size != 25 || !r[1].Style.Italic || !r[1].Style.Bold || !r[1].Style.Mono || r[1].Bounds.Dy() != 30 {
		t.Fatal(r)
	}
}

func TestFractionalTypography(t *testing.T) {
	l := build(t, `<style>html{font-size:12.5px}body{margin:0;font-size:120%;line-height:1.1}span{font-size:0.9em}b{font-size:1.1rem}</style>one<br>two<br>three<br>four<div><span>child</span><b>root</b></div>`, 400)
	r := runs(l)
	if len(r) != 6 || r[3].Bounds.Max.Y != 66 || r[4].Bounds.Min.Y != 66 || r[4].Style.Size != 13.5 || math.Abs(r[5].Style.Size-13.75) > 1e-9 {
		t.Fatal(r)
	}
}

func TestBlockLineHeightWithSmallerInlineText(t *testing.T) {
	l := place(t, `<style>body{margin:0}section{font-size:17px;line-height:1.15}span{font-size:16px}
 div{font-size:12px;line-height:15px}</style><section><div>Label</div><span>One<br>Two<br>Three<br>Four</span></section>After`, 390)
	// Four 19.55px lines share a fractional remainder after the label.
	if l.box("div").Bounds.Max.Y != 15 || l.box("section").Bounds.Dy() != 93 || l.line("After").Min.Y != 93 {
		t.Fatal(l)
	}
}
