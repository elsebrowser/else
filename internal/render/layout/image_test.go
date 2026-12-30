package layout_test

import (
	"image"
	"slices"
	"testing"

	"github.com/elsebrowser/else/internal/dom/forms"
	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/render/decoration"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/render/svg"

	dom "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func TestObjectFit(t *testing.T) {
	for _, tc := range []struct {
		css      string
		dst, src image.Rectangle
	}{
		{"cover;object-position:100% 0", image.Rect(0, 0, 100, 100), image.Rect(100, 0, 200, 100)},
		{"cover", image.Rect(0, 0, 100, 100), image.Rect(50, 0, 150, 100)},
		{"contain;object-position:bottom", image.Rect(0, 50, 100, 100), image.Rect(0, 0, 200, 100)},
		{"none;object-position:left top", image.Rect(0, 0, 100, 100), image.Rect(0, 0, 100, 100)},
		{"fill;transform:scale(.5)", image.Rect(25, 25, 75, 75), image.Rect(0, 0, 200, 100)},
		{"fill", image.Rect(0, 0, 100, 100), image.Rect(0, 0, 200, 100)},
	} {
		p, err := html.ParseAt([]byte(`<body style="margin:0"><img style="width:100px;height:100px;object-fit:`+tc.css+`">`), nil)
		if err != nil {
			t.Fatal(err)
		}
		prep := layout.Prepared{Page: &p, Images: map[*dom.Node]image.Image{}}
		for n := range p.DOM.Descendants() {
			if n.DataAtom == atom.Img {
				prep.Images[n] = image.NewRGBA(image.Rect(0, 0, 200, 100))
			}
		}
		l, err := prep.LayoutViewport(320, 300, 1)
		if err != nil {
			t.Fatal(err)
		}
		cmd := l.Commands[1]
		got := cmd.Bounds
		if cmd.Transform != nil {
			got = cmd.Transform.Around(float64(got.Min.X), float64(got.Min.Y)).Bounds(got)
		}
		if len(l.Commands) != 2 || got != tc.dst || cmd.ImageSource() != tc.src {
			t.Fatal(tc, l.Commands)
		}
	}
}

func TestGridLogoBounds(t *testing.T) {
	l := place(t, `<style>body{margin:0}main{display:flex}ul{display:grid;width:100%;padding:0;margin:0;grid-template-columns:repeat(2,1fr)}li{display:flex;align-items:center;height:96px;justify-content:center}img{max-width:150px;max-height:64px}</style><main><ul><li><img></li><li><img></li></ul></main>`, 400, image.NewRGBA(image.Rect(0, 0, 600, 600)))
	logos := l.all("img")
	if len(logos) != 2 || logos[0].Bounds != image.Rect(68, 16, 132, 80) || logos[1].Bounds != image.Rect(268, 16, 332, 80) {
		t.Fatal(l)
	}
}

func TestInlineImageMiddle(t *testing.T) {
	p, err := html.ParseAt([]byte(`<body style="margin:0;font-size:16px">A<img style="vertical-align:middle">B`), nil)
	if err != nil {
		t.Fatal(err)
	}
	prep := layout.Prepared{Page: &p, Images: map[*dom.Node]image.Image{}}
	for n := range p.DOM.Descendants() {
		if n.DataAtom == atom.Img {
			prep.Images[n] = image.NewRGBA(image.Rect(0, 0, 20, 20))
		}
	}
	l, err := prep.Layout(390)
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Commands) != 4 {
		t.Fatal(len(l.Commands))
	}
	text, pic := l.Commands[1], l.Commands[2]
	delta := text.Dot.Y.Round() - pic.Bounds.Min.Y - 10
	if delta < 3 || delta > 5 || pic.Bounds.Dy() != 20 || pic.Bounds.Max.Y > l.Bounds.Max.Y {
		t.Fatal(delta, pic.Bounds)
	}
}

func TestFullBleedImageInNestedGrid(t *testing.T) {
	l := place(t, `<style>
	body { margin:0 }
	main, article { display:grid; width:100%; max-width:calc(100% - 32px); grid-template-columns:repeat(12,1fr); column-gap:8px }
	main { margin-inline:16px }
	article { min-width:fit-content }
	section, header { grid-column:1/span 12 }
	@media screen and (max-width:599px) { .media { margin-inline:-16px } }
	img { width:100%; object-fit:contain }
	</style><main><section><article><header><div class="media"><img></div></header></article></section></main>`, 390, image.NewRGBA(image.Rect(0, 0, 800, 400)))
	if got := l.box("img").Bounds; got.Min.X != 0 || got.Max.X != 390 {
		t.Fatalf("expected edge-to-edge image, got %v", got)
	}
}

func TestInlineImageBaselineDescent(t *testing.T) {
	for _, display := range []string{"inline", "block"} {
		l := place(t, `<style>body{margin:0;line-height:24px}img{display:`+display+`}</style><div><img></div>After`, 320, image.NewRGBA(image.Rect(0, 0, 50, 50)))
		y := l.line("After").Min.Y
		if display == "inline" && y <= 50 || display == "block" && y != 50 {
			t.Fatal(display, y)
		}
	}
}

func TestFlexPercentageImageIntrinsicSize(t *testing.T) {
	l := place(t, `<style>body{margin:0}main{display:flex;gap:20px;height:80px}
 @media(min-width:600px){main{height:unset}}section{flex-basis:50%}img{display:block;width:100%}</style>
 <main><section><img></section><section>Label</section></main>After`, 940, image.NewRGBA(image.Rect(0, 0, 800, 400)))
	if l.line("Label").Min.X != 480 || l.line("After").Min.Y != 230 {
		t.Fatal(l)
	}
}

func TestInlineImageBottomMarginAtBaseline(t *testing.T) {
	p, err := html.ParseAt([]byte(`<body style="margin:0;font-size:12px;line-height:14px">A<img style="margin-bottom:-5px">B`), nil)
	if err != nil {
		t.Fatal(err)
	}
	prep := layout.Prepared{Page: &p, Images: map[*dom.Node]image.Image{}}
	for n := range p.DOM.Descendants() {
		if n.DataAtom == atom.Img {
			prep.Images[n] = image.NewRGBA(image.Rect(0, 0, 14, 14))
		}
	}
	l, err := prep.Layout(320)
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Commands) != 4 {
		t.Fatal(len(l.Commands))
	}
	text, pic := l.Commands[1], l.Commands[2]
	if pic.Bounds.Max.Y != text.Dot.Y.Round()+5 || pic.Bounds.Dy() != 14 || text.Bounds.Dy() != 14 {
		t.Fatal(text.Bounds, text.Dot, pic.Bounds)
	}
}

func TestGradientTileStopDistances(t *testing.T) {
	l := build(t, `<style>div{height:200px;background-image:linear-gradient(black 10%, red, white 40px, blue 25%)}</style>
	<div></div><div style="background-size:100% 80px"></div>`, 320)
	var count int
	for _, cmd := range l.Commands {
		if g := cmd.Gradient; g != nil {
			want := [][]float64{{.1, .15, .2, .25}, {.1, .3, .5, .5}}
			if count >= len(want) || len(g.Stops) != 4 {
				t.Fatal(count, g)
			}
			for i, s := range g.Stops {
				d := s.Position - want[count][i]
				if d < -1e-6 || d > 1e-6 || s.Pixels != 0 || s.Auto {
					t.Fatal(count, g)
				}
			}
			count++
		}
	}
	if count != 2 {
		t.Fatal(count)
	}
}

func TestBackdropFilterCascade(t *testing.T) {
	l := build(t, `<style>div{height:100px;backdrop-filter:blur(8px) brightness(50%);mask-image:linear-gradient(transparent,black 25px)}
	@supports not (backdrop-filter:blur(8px)){div{background:red}}
	@supports (backdrop-filter:unknown(1)){div{background:blue}}</style><div></div>`, 320)
	if len(l.Commands) != 3 || len(l.Commands[1].Mask) != 1 {
		t.Fatal(l.Commands)
	}
	f, g := l.Commands[2], l.Commands[1].Mask[0].Content.Gradient
	if f.Backdrop == nil || len(f.Backdrop.Filters) != 2 || f.Backdrop.Filters[0].Blur != 8 || f.Backdrop.Filters[1].Colours[0][0] != .5 || !f.Group.Through || g == nil || g.Stops[1].Position < .249 || g.Stops[1].Position > .251 {
		t.Fatal(f, g)
	}
}

func TestUnloadedVideoPreview(t *testing.T) {
	l := placeWithPaint(t, `<style>body{margin:0}video{display:block}</style>
	<video style="width:100%;aspect-ratio:4/5"><picture><img src="fallback.jpg"></picture>Fallback</video>
	<video></video>`, 320)
	videos := l.all("video")
	if len(videos) != 2 || videos[0].Bounds != image.Rect(0, 0, 320, 400) || videos[1].Bounds != image.Rect(0, 400, 300, 550) || slices.ContainsFunc(l.Commands, func(c paint.Command) bool { return c.Text == "Fallback" }) {
		t.Fatal(l)
	}
}

func TestPercentageHeightLogoInFlexGrid(t *testing.T) {
	logo := &svg.Scalable{RGBA: image.NewRGBA(image.Rect(0, 0, 104, 27)), Ratio: 104.0 / 27}
	l := place(t, `<style>body{margin:0}main{display:flex;justify-content:center}section{display:grid;height:26px}svg{display:block;height:100%;width:auto}</style><main><section><svg viewBox="0 0 104 27"></svg></section></main>`, 1280, logo)
	if got := l.box("svg").Bounds; got != image.Rect(590, 0, 690, 26) {
		t.Fatal(got)
	}
}

func TestPositionedInlineImageTransformAndClip(t *testing.T) {
	l := build(t, `<style>body{margin:0}main{position:relative;text-align:center;width:90px;height:100px;margin:-4px 0 0;padding-top:4px}
 video{position:absolute;top:4px;transform:translateX(-50%);width:64px;height:48px;clip-path:inset(0 2px)}</style><main><video></video></main>`, 320)
	for _, cmd := range l.Commands {
		if cmd.Image != nil {
			if cmd.Bounds != image.Rect(13, 0, 77, 48) || cmd.Transform != nil || cmd.Clip == nil || *cmd.Clip != image.Rect(15, 0, 75, 48) {
				t.Fatal(cmd.Bounds, cmd.Transform, cmd.Clip)
			}
			return
		}
	}
	t.Fatal("missing image")
}

func TestRoundedOverflowAndFlexibleImage(t *testing.T) {
	p, err := html.ParseAt([]byte(`<style>body{margin:0}main{display:flex;flex-wrap:wrap}div{flex-basis:40%;overflow:hidden;border-radius:50%}img{display:block;max-width:100%}</style><main><div><img></div><div><img></div></main>`), nil)
	if err != nil {
		t.Fatal(err)
	}
	prep := layout.Prepared{Page: &p, Images: map[*dom.Node]image.Image{}}
	for n := range p.DOM.Descendants() {
		if n.DataAtom == atom.Img {
			prep.Images[n] = image.NewRGBA(image.Rect(0, 0, 300, 300))
		}
	}
	l, err := prep.Layout(200)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, cmd := range l.Commands {
		if cmd.Image != nil {
			if cmd.Bounds.Dx() != 80 || cmd.Bounds.Min.Y != 0 || cmd.Rounds == nil || cmd.Rounds.Corners[0] != image.Pt(40, 40) {
				t.Fatal(cmd)
			}
			count++
		}
	}
	if count != 2 {
		t.Fatal(count)
	}
}

func TestDecodedVideoAspectRatio(t *testing.T) {
	for _, tc := range []struct {
		css         string
		frame, want image.Point
	}{
		{"width:100%;height:auto", image.Pt(640, 360), image.Pt(358, 201)},
		{"width:100%;height:auto", image.Pt(180, 320), image.Pt(358, 636)},
		{"height:180px", image.Pt(640, 360), image.Pt(320, 180)},
		{"width:100%;height:90px", image.Pt(640, 360), image.Pt(358, 90)},
		{"width:100%;aspect-ratio:1/1", image.Pt(640, 360), image.Pt(358, 358)},
		{"width:100%;aspect-ratio:auto 1/1", image.Pt(640, 360), image.Pt(358, 201)},
	} {
		l := place(t, `<body style="margin:0"><video style="display:block;object-fit:fill;`+tc.css+`"></video><div style="height:5px"></div>`, 358, &decoration.VideoFrame{Image: image.NewRGBA(image.Rectangle{Max: tc.frame})})
		if got := l.box("video").Bounds.Size(); got != tc.want || l.box("div").Bounds.Min.Y != tc.want.Y {
			t.Errorf("%s: expected %v, got %v", tc.css, tc.want, l)
		}
	}
}

func TestIconButtonAndStretchedLogo(t *testing.T) {
	p, err := html.ParseAt([]byte(`<style>body{margin:0}nav,span{display:flex;align-items:center}nav,div{height:40px}span{height:100%}button{display:block;height:32px;padding:0;border:none}svg{display:block}</style>
	<nav><button aria-label="Menu"><svg width="24" height="24"></svg></button><div><span><svg width="24" height="24"></svg></span></div></nav>`), nil)
	if err != nil {
		t.Fatal(err)
	}
	controls, err := forms.Parse(&p)
	if err != nil {
		t.Fatal(err)
	}
	prep := layout.Prepared{Page: &p, Controls: controls, Images: map[*dom.Node]image.Image{}}
	for n := range p.DOM.Descendants() {
		if n.DataAtom == atom.Svg {
			prep.Images[n] = image.NewRGBA(image.Rect(0, 0, 24, 24))
		}
	}
	l, err := prep.Layout(390)
	if err != nil {
		t.Fatal(err)
	}
	var icons []image.Rectangle
	for _, cmd := range l.Commands {
		if cmd.Image != nil {
			icons = append(icons, cmd.Bounds)
		}
	}
	if len(icons) != 2 || icons[0] != image.Rect(0, 8, 24, 32) || icons[1] != image.Rect(24, 8, 48, 32) {
		t.Fatal(icons)
	}
}

func TestRoundedOverflowWithPositionedImages(t *testing.T) {
	p, err := html.ParseAt([]byte(`<style>body{margin:0;display:flex;height:100px;align-items:center}
	div{position:relative;width:60px;height:60px;border-radius:50%;overflow:hidden}
	span,img{position:absolute;top:0;left:0;width:60px;height:60px}img{left:-5px}</style>
	<div><span><img></span><img style="position:fixed"></div>`), nil)
	if err != nil {
		t.Fatal(err)
	}
	prep := layout.Prepared{Page: &p, Images: map[*dom.Node]image.Image{}}
	for n := range p.DOM.Descendants() {
		if n.DataAtom == atom.Img {
			prep.Images[n] = image.NewRGBA(image.Rect(0, 0, 60, 60))
		}
	}
	l, err := prep.Layout(200)
	if err != nil {
		t.Fatal(err)
	}
	for _, cmd := range l.Commands {
		if cmd.Image != nil && cmd.Node.Parent.DataAtom == atom.Span {
			if cmd.Rounds == nil || cmd.Rounds.Bounds != image.Rect(0, 20, 60, 80) || cmd.Rounds.Corners[0] != image.Pt(30, 30) {
				t.Fatal(cmd.Bounds, cmd.Rounds)
			}
			return
		}
	}
	t.Fatal("missing positioned image")
}

func TestAutoWidthBorderBoxThumbnail(t *testing.T) {
	p, err := html.ParseAt([]byte(`<style>body{margin:0}img{display:block;box-sizing:border-box;width:auto;max-width:100%;max-height:110px;padding:4px;border:1px solid;margin:0 auto}</style><img>`), nil)
	if err != nil {
		t.Fatal(err)
	}
	prep := layout.Prepared{Page: &p, Images: map[*dom.Node]image.Image{}}
	for n := range p.DOM.Descendants() {
		if n.DataAtom == atom.Img {
			prep.Images[n] = image.NewRGBA(image.Rect(0, 0, 160, 200))
		}
	}
	for _, tc := range []struct {
		width        int
		outer, inner image.Rectangle
	}{
		{200, image.Rect(55, 0, 145, 110), image.Rect(60, 5, 140, 105)},
		{50, image.Rect(0, 0, 50, 60), image.Rect(5, 5, 45, 55)},
	} {
		l, err := prep.Layout(tc.width)
		if err != nil {
			t.Fatal(err)
		}
		var frame, pixels image.Rectangle
		for _, cmd := range l.Commands {
			if cmd.Image != nil {
				pixels = cmd.Bounds
			}
			if cmd.Box != nil {
				frame = cmd.Bounds
			}
		}
		if frame != tc.outer || pixels != tc.inner {
			t.Fatalf("width %d: border %v, image %v", tc.width, frame, pixels)
		}
	}
}

func TestFractionalBlockEdgesBeforeText(t *testing.T) {
	l := place(t, `<style>
		body{margin:0;line-height:20.33px}
		nav{display:flex}
		a{display:block;padding-bottom:2px}
		section{width:40.4px}
		img{display:block;max-width:100%;height:auto}
	</style><nav><div><a>A</a></div><div><a>B</a></div></nav><section><img></section><div>C</div>`, 400, image.NewRGBA(image.Rect(0, 0, 100, 100)))
	// Both items start together. The line is at 22.33 + 40.4 with a whole pixel
	// above its text, and is rounded once to 64.
	if l.text("A").Bounds.Min.Y != l.text("B").Bounds.Min.Y || l.text("C").Bounds.Min.Y != 64 {
		t.Fatal(l)
	}
}

func TestDefiniteHeightChainAndPositionedVector(t *testing.T) {
	p, err := html.ParseAt([]byte(`<body style="margin:0"><div style="height:120px"><section style="height:50%;width:60px"><img style="display:block;height:100%;width:60px"></section></div><div style="position:relative;width:20px;height:20px"><svg style="position:absolute;left:0;top:0" viewBox="0 0 24 24"></svg></div>`), nil)
	if err != nil {
		t.Fatal(err)
	}
	prep := layout.Prepared{Page: &p, Images: map[*dom.Node]image.Image{}}
	for n := range p.DOM.Descendants() {
		switch n.DataAtom {
		case atom.Img:
			prep.Images[n] = image.NewRGBA(image.Rect(0, 0, 100, 50))
		case atom.Svg:
			prep.Images[n] = &svg.Scalable{RGBA: image.NewRGBA(image.Rect(0, 0, 24, 24)), Ratio: 1}
		}
	}
	boxes, err := prep.Measure(320, 480)
	if err != nil {
		t.Fatal(err)
	}
	for n := range prep.Images {
		want := image.Pt(60, 60)
		if n.DataAtom == atom.Svg {
			want = image.Pt(20, 20)
		}
		if boxes[n].Bounds.Size() != want {
			t.Errorf("%s got %v want %v", n.Data, boxes[n].Bounds, want)
		}
	}
}

// The box of a block picture is as wide as the picture, not its container.
func TestBlockPictureBox(t *testing.T) {
	for _, tag := range []string{"img", "svg", "video"} {
		l := place(t, `<style>body{margin:0}`+tag+`{display:block;width:40px;height:20px;padding:3px;border:2px solid;margin:0 auto}</style><`+tag+`></`+tag+`>`, 200, image.NewRGBA(image.Rect(0, 0, 80, 40)))
		if got := l.box(tag).Bounds; got != image.Rect(75, 0, 125, 30) {
			t.Errorf("%s: %v", tag, got)
		}
	}
}

func TestMissingInlineImageSlot(t *testing.T) {
	for _, tc := range []struct {
		alt string
		y   int
	}{{"", 16}, {`alt=""`, 16}} {
		if got := place(t, `<body style="margin:0;line-height:16px"><img src="missing" `+tc.alt+`><div>After</div>`, 390).box("div").Bounds.Min.Y; got != tc.y {
			t.Fatal(tc, got)
		}
	}
}
