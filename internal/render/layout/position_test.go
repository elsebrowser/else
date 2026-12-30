package layout_test

import (
	"image"
	"math"
	"testing"

	"github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
)

func TestClippedSkipLink(t *testing.T) {
	l := build(t, `<style>a{position:absolute;clip:rect(0 0 0 0)}</style>
	<a href="/skip">Skip</a><a style="clip:rect(0px,0px,0px,0px)" href="/other">Other</a>
	<a style="clip:rect(1px,1px,1px,1px);padding:16px;background:red" href="/hidden">Skip</a>
    <a style="clip:rect(0 2px 20px 2px)" href="/zero-width">Skip</a>
    <a style="clip:auto;clip-path:inset(50%)" href="/inset">Skip</a>
    <a style="clip:auto;clip-path:inset(50%);clip-path:none" href="/visible">Visible</a><div style="clip:rect(0 0 0 0)">Normal</div>`, 390)
	r := runs(l)
	if len(r) != 2 || r[0].Text != "Normal" || r[1].Text != "Visible" || len(l.Links) != 1 || l.Links[0].URL.Path != "/visible" {
		t.Fatal(r, l.Links)
	}
}

func TestPosition(t *testing.T) {
	l := placeWithPaint(t, `<body style="margin:0"><div style="position:relative;left:8px;top:3px;width:200px;height:60px"><a href="/a" style="position:absolute;right:10px;top:4px;width:40px">A</a>base</div><div>after</div><aside style="position:fixed;right:0;top:0;width:90px;transform:translateX(100%)"><a href="/d">drawer</a></aside>`, 390)
	// In-flow text paints before the relatively positioned box.
	if l.line("base").Min != image.Pt(8, 3) || l.line("after").Min.Y != 60 || l.line("A").Min != image.Pt(158, 7) || l.line("drawer").Min.X != 390 || l.Bounds.Dy() != 84 {
		t.Fatal(l, l.Bounds)
	}
	if h := l.HitTest(image.Pt(159, 8)); h == nil || h.URL.Path != "/a" || l.HitTest(image.Pt(301, 2)) != nil {
		t.Fatal(l.Links)
	}
}

func TestStackingContexts(t *testing.T) {
	for _, position := range []string{"relative", "absolute"} {
		l := build(t, `<!doctype html><style>body{margin:0}div{position:`+position+`;z-index:1}a{position:absolute;top:0;left:0;width:100px;height:40px;background:red}</style>
 <a href="/top" style="z-index:2;background:green">Top</a>
 <div><a href="/inside" style="z-index:100">Inside</a></div>
 <a href="/back" style="z-index:-1">Back</a>`, 320)
		r := runs(l)
		if len(r) != 3 || r[0].Text != "Back" || r[1].Text != "Inside" || r[2].Text != "Top" {
			t.Fatal(position, r)
		}
		if link := l.HitTest(image.Pt(2, 2)); link == nil || link.URL.Path != "/top" {
			t.Fatal(l.Links)
		}
	}
}

func TestSignedDrawerOffset(t *testing.T) {
	l := placeWithPaint(t, `<!doctype html><style>body{margin:0}nav{position:fixed;top:0;width:300px;transform:translateX(calc(-100% - 10px))}</style><a href="/page">Page</a><nav><a href="/menu">Menu</a></nav>`, 390)
	if len(l.Links) != 2 || l.text("Menu").Bounds.Min.X != -310 || l.HitTest(image.Pt(1, 1)).URL.Path != "/page" {
		t.Fatal(l.Links)
	}
}

func TestGridRowMovesPositionedBadge(t *testing.T) {
	l := placeWithPaint(t, `<style>body{margin:0}main{display:grid}section{position:relative;height:60px;overflow:hidden}a{position:absolute;left:10px;top:5px}</style><main><section>Headline</section><section><a href="/video">Play</a></section></main>`, 320)
	if l.line("Play").Min != image.Pt(10, 65) || l.HitTest(image.Pt(12, 68)) == nil {
		t.Fatal(l, l.Links)
	}
}

func TestPositionedIconInInlineButton(t *testing.T) {
	l := placeWithPaint(t, `<body style="margin:0"><div style="margin-left:100px;padding-top:30px"><button style="position:relative;width:50px;height:50px;overflow:hidden;text-indent:-5000px">Search site<span style="text-indent:0;position:absolute;left:10px;top:5px">Q</span></button></div>`, 390)
	r := runs(l.List)
	// The words are drawn far to the left of the button, which clips them.
	if len(r) != 3 || r[1].Bounds.Overlaps(*r[1].Clip) || r[2].Text != "Q" || l.box("span").Bounds.Min != image.Pt(112, 37) {
		t.Fatal(r)
	}
}

func TestNestedInsetAndClip(t *testing.T) {
	l := placeWithPaint(t, `<style>body{margin:0}main{position:relative;left:70px;top:20px;overflow:hidden;width:100px;height:60px}
 section{position:relative;left:10px;width:50px;height:50px;overflow:hidden}
 a{position:absolute;inset:5px auto auto 35px;width:40px;height:30px;background:red}</style>
 <main><section><a href="/x">ABC</a></section></main>`, 300)
	r := runs(l.List)
	if len(r) != 1 || l.box("a").Bounds.Min != image.Pt(115, 25) || r[0].Clip == nil || *r[0].Clip != image.Rect(80, 20, 130, 70) || l.HitTest(image.Pt(120, 28)) == nil || l.HitTest(image.Pt(132, 28)) != nil {
		t.Fatal(r, l.Links)
	}
}

func TestInsetPaddedBox(t *testing.T) {
	l := place(t, `<style>body{margin:0}main{position:relative;height:100px}div{position:absolute;inset:10px 20px;inset:0 bad;inset-inline:5px 15px;padding:4px;background:red}</style><main><div></div></main>`, 300)
	if got := l.box("div").Bounds; got != image.Rect(5, 10, 285, 90) {
		t.Fatal(got)
	}
}

func TestScaleCreatesStackContext(t *testing.T) {
	l := build(t, `<style>body{margin:0}section{transform:scale(1)}a{position:absolute;inset:0 auto auto 0;z-index:2}</style><a href="/top">Top</a><section><a href="/nested" style="z-index:10">Inside</a></section>`, 300)
	if hit := l.HitTest(image.Pt(2, 2)); hit == nil || hit.URL.Path != "/top" {
		t.Fatal(l.Links)
	}
}

// W3C uses the viewport width to break out of a centred parent.
func TestFullWidthLogicalMargins(t *testing.T) {
	l := placeWithPaint(t, `<style>body{margin:0}main{width:80%;margin-inline:auto}section{position:relative;inline-size:100vw;inset-inline:50%;margin-inline:-50vw}</style><main><section><a href="/full">Full</a></section></main>`, 400)
	if got := l.text("Full").Bounds.Min.X; got != 0 || l.HitTest(image.Pt(2, 3)) == nil {
		t.Fatal(got, l.Links)
	}
}

func TestPositionedMaskBelowCaption(t *testing.T) {
	l := build(t, `<style>body{margin:0}main{position:relative;height:120px}
	aside{position:absolute;inset:0;mask-image:linear-gradient(180deg, transparent 0px, rgba(0,0,0,.5) 30px, black 60px);background-color:rgba(255,0,0,.8)}
	section{position:relative}</style><main><aside></aside><section>Caption</section></main>`, 320)
	if len(l.Commands) != 4 || l.Commands[3].Text != "Caption" {
		t.Fatal(l.Commands)
	}
	if len(l.Commands[1].Mask) != 1 || l.Commands[2].Group != l.Commands[1].Group || l.Commands[3].Group != nil {
		t.Fatal(l.Commands)
	}
	g := l.Commands[1].Mask[0].Content.Gradient
	if g == nil || len(g.Stops) != 3 || g.Stops[0].Colour.A != 0 || math.Abs(g.Stops[1].Position-.25) > 1e-6 || g.Stops[1].Colour.A != 128 || math.Abs(g.Stops[2].Position-.5) > 1e-6 || g.Stops[2].Colour.A != 255 {
		t.Fatal(g)
	}
}

func TestAutoPositionDoesNotTrapZIndex(t *testing.T) {
	l := build(t, `<style>section{position:relative}span{position:absolute;z-index:2}aside{position:relative;z-index:1}</style>
	<section><span>Front</span></section><aside>Middle</aside>`, 320)
	r := runs(l)
	if len(r) != 2 || r[0].Text != "Middle" || r[1].Text != "Front" {
		t.Fatal(r)
	}
}

func TestAbsoluteContentInsideFloat(t *testing.T) {
	l := place(t, `<style>body{margin:0}article{float:left;width:50%;height:100px;position:relative;overflow:hidden}div{position:absolute;bottom:0;width:100%;line-height:20px}</style><article><div><a href="/a">A</a></div></article><article><div><a href="/b">B</a></div></article>`, 400)
	if l.line("A").Min != image.Pt(0, 80) || l.line("B").Min != image.Pt(200, 80) {
		t.Fatal(l)
	}
}

func TestRegisteredTranslateCentersClippedPoster(t *testing.T) {
	l := build(t, `<style>
 @property --dy {syntax:"*";inherits:false;initial-value:0}
 body {margin:0; --dy:40px}
 main {position:relative;height:100px;overflow:hidden}
 div {position:absolute;left:50%;width:100%;height:100%;--dx:-50%;translate:var(--dx) var(--dy)}
 video {position:absolute;left:50%;width:100%;height:100%;transform:translate(-50%)}
 </style><main><div><video></video></div></main>`, 320)
	for _, cmd := range l.Commands {
		if cmd.Image != nil {
			want := image.Rect(0, 0, 320, 100)
			if cmd.Bounds != want || cmd.Clip == nil || *cmd.Clip != want {
				t.Fatal(cmd.Bounds, cmd.Clip)
			}
			return
		}
	}
	t.Fatal("missing poster")
}

func TestAbsoluteBoxInsideBorder(t *testing.T) {
	for css, want := range map[string]image.Rectangle{
		"top:0;left:0;width:100%;height:100%":   image.Rect(10, 5, 130, 75),
		"right:0;bottom:0;width:50%;height:50%": image.Rect(70, 40, 130, 75),
		"inset:0":                               image.Rect(10, 5, 130, 75),
	} {
		l := place(t, `<!doctype html><style>body{margin:0}main{position:relative;width:100px;height:50px;padding:10px;border:solid #000;border-width:5px 20px 15px 10px}div{position:absolute;background:red}</style><main><div style="`+css+`"></div></main>`, 300)
		if got := l.box("div").Bounds; got != want {
			t.Error(css, got, want)
		}
	}
}

func TestAutoMarginsCentrePositionedBox(t *testing.T) {
	const page = `<!doctype html><style>body{margin:0}main{position:relative;width:300px;height:200px}div{position:absolute;inset:0;background:red;`
	for css, want := range map[string]image.Rectangle{
		"margin:auto;width:100px;height:40px":      image.Rect(100, 80, 200, 120),
		"margin-left:auto;width:100px;height:40px": image.Rect(200, 0, 300, 40),
		"width:100px;height:40px":                  image.Rect(0, 0, 100, 40),
	} {
		l := build(t, page+css+`}</style><main><div></div></main>`, 390)
		if got := l.Commands[len(l.Commands)-1].Bounds; got != want {
			t.Errorf("%s: %v, want %v", css, got, want)
		}
	}
}

func TestDialogIsCentred(t *testing.T) {
	const page = `<!doctype html><style>body{margin:0}dialog{width:58px;padding:0;border:0;background:red}</style>`
	if l := build(t, page+`<dialog>Closed</dialog><p popover>Hidden</p>`, 358); len(runs(l)) != 0 {
		t.Fatal(runs(l))
	}
	r := runs(build(t, page+`<dialog open>Open</dialog>`, 358))
	if len(r) != 1 || r[0].Bounds.Min.X != 150 {
		t.Fatal(r)
	}
}

func TestPositionedContentsPaintOrder(t *testing.T) {
	list := build(t, `<div style="position:relative;background:red"><span style="position:relative;display:contents">Hi</span></div>`, 300)
	painted := false
	for _, c := range list.Commands {
		if c.Colour.R == 255 && c.Colour.G == 0 {
			painted = true
		}
		if c.Text == "Hi" && painted {
			return
		}
	}
	t.Fatal("text should paint above its parent background")
}

// A modal dialog is over the whole page and in the middle of it, even in
// something that keeps its fixed boxes and its paint to itself.
func TestModalLeavesContainment(t *testing.T) {
	p := fixturePage(t, `<!doctype html><style>body{margin:0}main{contain:strict;width:50px;height:20px}div{position:relative;z-index:9;width:358px;height:90px;background:blue}dialog{width:58px;padding:0;border:0}</style><main><dialog open>Open</dialog></main><div></div>`, nil)
	for n := range p.Page.DOM.Descendants() {
		if n.Data == "dialog" {
			n.Attr = append(n.Attr, html.Attribute{Key: state.StateMark, Val: "modal"})
		}
	}
	l, err := p.Layout(358)
	if err != nil {
		t.Fatal(err)
	}
	last := l.Commands[len(l.Commands)-1]
	if last.Text != "Open" || last.Bounds.Min.X != 150 {
		t.Fatalf("%q at %v is painted last, not the dialog", last.Text, last.Bounds)
	}
}
