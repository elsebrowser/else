package box_test

import (
	"image"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/render/layout"
)

func TestVerticalStaticPosition(t *testing.T) {
	_, g := lay(t, `<style>
 body {margin:0}
 section {position:relative;writing-mode:vertical-rl;width:100px;height:80px;line-height:0}
 i {display:inline-block;width:20px;height:30px}
 span {position:absolute;width:10px;height:15px}
 </style><section><i></i><span id=a></span></section>
 <section style="writing-mode:sideways-lr"><i></i><span id=b></span></section>`, 300)
	expect(t, g, map[string]image.Rectangle{
		"a": image.Rect(90, 30, 100, 45),
		"b": image.Rect(0, 115, 10, 130),
	})
}

func TestOversizedRTLRoot(t *testing.T) {
	_, g := lay(t, `<!doctype html><html id=r dir=rtl style="width:400px"><body style="margin:0;height:20px"></body></html>`, 300)
	if b := g["r"].Bounds; b.Min.X != -100 || b.Max.X != 300 {
		t.Fatalf("root bounds %v", b)
	}
}

func TestVerticalDocumentFlow(t *testing.T) {
	page, err := html.Parse([]byte(`<!doctype html><style>
 body {writing-mode:vertical-rl;margin:8px}
 p {font-size:16px;width:40px}
 aside {writing-mode:horizontal-tb;width:50px;height:20px}
 </style><body><p id=p></p><div><aside id=a></aside></div></body>`))
	if err != nil {
		t.Fatal(err)
	}
	p := layout.Prepared{Page: &page}
	p.EnsureStyles(300)
	r := styled(&page, p.Styles.Zoomed(), nil, 300, 200)
	defer r.Close()
	expect(t, named(&page, r), map[string]image.Rectangle{
		"p": image.Rect(244, 8, 284, 192),
		"a": image.Rect(178, 8, 228, 28),
	})
}

// An inline image on its own still leaves room for the font descent
// in sideways text. Central alignment and edge alignment avoid that gap.
func TestVerticalImageLineBaseline(t *testing.T) {
	_, g := lay(t, `<!doctype html><style>
 section {writing-mode:sideways-rl;height:100px;font:16px/24px serif}
 img {width:80px;height:20px}
 #central {writing-mode:vertical-rl}
 #edge img {vertical-align:bottom}
 </style>
 <section id=alpha><img></section>
 <section id=central><img></section>
 <section id=edge><img></section>`, 400)
	if w := g["alpha"].Bounds.Dx(); w <= 80 {
		t.Errorf("sideways line width %d, missing descent", w)
	}
	for _, id := range []string{"central", "edge"} {
		if w := g[id].Bounds.Dx(); w != 80 {
			t.Errorf("%s line width %d, want 80", id, w)
		}
	}
}

func TestPrincipalFlowInlineStart(t *testing.T) {
	r, _ := lay(t, `<!doctype html><style>html{writing-mode:sideways-lr}body{margin:0;writing-mode:vertical-lr}html::after{content:"Q";margin-top:8px}</style><body></body>`, 300)
	for _, cmd := range r.Paint(nil).Commands {
		if cmd.Text == "Q" {
			if cmd.Dot.X.Round() != 8 {
				t.Errorf("inline start %v", cmd.Dot)
			}
			return
		}
	}
	t.Fatal("missing generated text")
}

func TestVerticalOrthogonalHeight(t *testing.T) {
	_, g := lay(t, `<style>
 body {margin:0}
 section {height:70px;overflow:hidden}
 div {writing-mode:vertical-lr;border:5px solid;line-height:0}
 i {display:inline-block;width:20px;height:40px}
 </style><section><article><div id=wrap><i></i><i></i></div></article></section>
 <section><div id=short><i></i></div></section>`, 300)
	expect(t, g, map[string]image.Rectangle{
		"wrap":  image.Rect(0, 0, 50, 70),
		"short": image.Rect(0, 70, 30, 120),
	})
}

func TestVerticalWhitespaceMargins(t *testing.T) {
	_, g := lay(t, `<style>body{margin:0}section{writing-mode:vertical-lr;height:100px}p{width:0;margin:8px}div{width:20px}</style><section><p></p><div id=a></div></section><section><p>  </p><div id=b></div></section>`, 300)
	for _, id := range []string{"a", "b"} {
		if g[id].Bounds.Min.X != 8 {
			t.Errorf("%s: %v", id, g[id].Bounds)
		}
	}
}

func TestVerticalEmptyMargins(t *testing.T) {
	_, g := lay(t, `<style>
 body {margin:0}
 section {writing-mode:vertical-lr;height:100px;border-inline:1px solid}
 div {margin-right:20px}
 </style><section id=s><div></div><div></div></section>`, 300)
	expect(t, g, map[string]image.Rectangle{"s": image.Rect(0, 0, 20, 102)})
}

func TestOrthogonalInlineAndLogicalBorders(t *testing.T) {
	_, g := lay(t, `<body style="margin:0;line-height:0">
 <span id="outer" style="writing-mode:vertical-rl;vertical-align:top;direction:rtl;
 width:70px;height:60px;border-block-start:3px solid;border-inline-start:5px solid">
 <span id="inner" style="writing-mode:horizontal-tb;width:20px;height:10px"></span>
 </span>`, 300)
	expect(t, g, map[string]image.Rectangle{
		"outer": image.Rect(0, 0, 73, 65),
		"inner": image.Rect(50, 50, 70, 60),
	})
}

func TestVerticalTextGeometry(t *testing.T) {
	r, g := lay(t, `<body style="margin:0"><div style="writing-mode:vertical-rl;width:100px;height:150px;font:16px/20px sans-serif"><span id=s style="position:relative;top:8px;left:-5px">Vertical</span></div>`, 300)
	for n, text := range r.Geometry() {
		if n.Data != "Vertical" {
			continue
		}
		bounds := text.Bounds
		if bounds.Min != image.Pt(75, 8) || bounds.Dx() != 20 || bounds.Dy() <= 20 || bounds.Dy() != g["s"].Bounds.Dy() {
			t.Fatalf("text %v, span %v", bounds, g["s"].Bounds)
		}
		return
	}
	t.Fatal("missing vertical text")
}

func TestVerticalControlSize(t *testing.T) {
	_, g := lay(t, `<style>textarea{padding:0;border:0}</style>
 <textarea id=h></textarea><textarea id=v style="writing-mode:vertical-lr"></textarea>`, 600)
	h, v := g["h"].Bounds.Size(), g["v"].Bounds.Size()
	if v != image.Pt(h.Y, h.X) || v.X == v.Y {
		t.Fatalf("horizontal %v, vertical %v", h, v)
	}
}

func TestVerticalTableSpans(t *testing.T) {
	_, g := lay(t, `<style>
 body{margin:0}
 table{border-spacing:2px;writing-mode:vertical-rl;direction:rtl}
 td{width:30px;height:20px;padding:0}
 </style><table id=t>
 <tr><td id=a rowspan=2></td><td id=b colspan=2></td></tr>
 <tr><td id=c></td><td id=d></td></tr>
 </table>`, 300)
	expect(t, g, map[string]image.Rectangle{
		"t": image.Rect(0, 0, 66, 68),
		"a": image.Rect(2, 46, 64, 66),
		"b": image.Rect(34, 2, 64, 44),
		"c": image.Rect(2, 24, 32, 44),
		"d": image.Rect(2, 2, 32, 22),
	})
}

// A vertical button in a column is no shorter than its label is long.
func TestVerticalButtonKeepsLabel(t *testing.T) {
	_, g := lay(t, `<style>input{appearance:none;border:0;padding:0;margin:0;writing-mode:vertical-lr}</style>
 <input id=free type=button value=XXXXXXXXXXXXXXXXXXXX>
 <div style="display:flex;flex-direction:column;height:300px"><div style="flex:0 0 290px"></div><input id=tight type=button value=XXXXXXXXXXXXXXXXXXXX style="height:100%"></div>`, 600)
	if free, tight := g["free"].Bounds.Dy(), g["tight"].Bounds.Dy(); tight != free || free <= 20 || free > 300 {
		t.Errorf("the button is %d tall, want %d", tight, free)
	}
}

// A horizontal block told to stretch fills the height of a vertical one.
func TestStretchInVerticalBlock(t *testing.T) {
	_, g := lay(t, `<style>section{writing-mode:vertical-lr;width:40px;height:40px}div{writing-mode:horizontal-tb;min-height:20px}</style>
 <section><div id=a style="justify-self:stretch"></div></section><section><div id=b></div></section>`, 600)
	if a, b := g["a"].Bounds.Dy(), g["b"].Bounds.Dy(); a != 40 || b != 20 {
		t.Errorf("the blocks are %d and %d tall, want 40 and 20", a, b)
	}
}

// The margins of a ruby's annotation don't meet those around the ruby.
func TestVerticalRubyMargins(t *testing.T) {
	_, g := lay(t, `<style>body{margin:0}section{writing-mode:vertical-lr}rt{display:ruby-text}</style>
 <section><div id=a><ruby>base<rt>note</rt></ruby></div><div id=b><ruby>base<rt style="margin-left:50px">note</rt></ruby></div></section>`, 600)
	if a, b := g["a"].Bounds.Dx(), g["b"].Bounds.Dx(); b < a+40 {
		t.Errorf("the line is %d wide with a margin and %d without", b, a)
	}
}

// Rows of floats in a vertical block are as wide as their floats.
func TestVerticalRowsOfFloats(t *testing.T) {
	const row = `<div><i></i><i></i><i></i></div>`
	_, g := lay(t, `<style>body{margin:0}section{writing-mode:vertical-lr;width:60px;height:60px}i{float:left;width:20px;height:20px}</style>
 <section>`+row+`<div><i></i><i id=mid></i><i></i></div>`+row+`</section>`, 600)
	expect(t, g, map[string]image.Rectangle{"mid": image.Rect(20, 20, 40, 40)})
}

func TestVerticalMixedClusters(t *testing.T) {
	r, g := lay(t, `<div style="writing-mode:vertical-rl;font:20px/24px monospace;height:180px"><span id=a>日本</span><span style="text-orientation:sideways">AB</span></div>`, 400)
	if g["a"].Bounds.Dy() != 40 {
		t.Fatalf("upright advances %v", g)
	}
	var upright string
	for _, cmd := range r.Paint(nil).Commands {
		if cmd.Transform == nil || cmd.Transform[1] == 0 {
			upright += cmd.Text
		}
	}
	if upright != "日本" {
		t.Fatalf("upright text %q", upright)
	}
}

// An upright letter is as tall as font-size-adjust draws it.
func TestVerticalAdjustedSize(t *testing.T) {
	_, g := lay(t, `<div style="writing-mode:vertical-rl;text-orientation:upright;font:20px/24px monospace;height:300px"><span id=a>日本</span><span id=b style="font-size-adjust:ic-height 2">日本</span></div>`, 400)
	if a, b := g["a"].Bounds.Dy(), g["b"].Bounds.Dy(); a != 40 || b <= a {
		t.Fatalf("%dpx tall, and %dpx adjusted to twice the size", a, b)
	}
}

func TestBreakAfterEmbeddedHyphen(t *testing.T) {
	_, g := lay(t, `<div id=a style="width:4ch;font:10px/10px monospace"><span style="unicode-bidi:embed">aa-</span><span style="unicode-bidi:embed">bb</span></div>`, 300)
	if g["a"].Bounds.Dy() != 20 {
		t.Fatalf("expected two lines, got %v", g["a"].Bounds)
	}
}

func TestVerticalCombinedText(t *testing.T) {
	r, g := lay(t, `<style>div{writing-mode:vertical-rl;height:180px;font:20px/24px monospace}
 span{text-combine-upright:digits 3}</style>
 <div><span id=a>123</span><span id=b>4567</span><span id=c style="text-combine-upright:all">AB CD</span></div>
 <span id=d>123</span>`, 400)
	if g["a"].Bounds.Dy() != 20 || g["b"].Bounds.Dy() <= 20 || g["c"].Bounds.Dy() != 20 || g["d"].Bounds.Dx() <= 20 {
		t.Fatalf("unexpected advances %v", g)
	}
	for _, cmd := range r.Paint(nil).Commands {
		if cmd.Text == "AB CD" {
			if cmd.Transform == nil || cmd.Transform[0] >= 1 || cmd.Transform[1] != 0 || cmd.Transform[3] != 0 || cmd.Transform[4] != 1 {
				t.Fatalf("combined text transform %v", cmd.Transform)
			}
			return
		}
	}
	t.Fatal("missing composition")
}

func TestOrthogonalPercentageInStretchedItem(t *testing.T) {
	for _, display := range []string{"grid", "flex"} {
		_, g := lay(t, `<section style="display:`+display+`;width:150px;height:100px"><div style="flex:1;writing-mode:vertical-lr;padding:10px;overflow:hidden"><div id=a style="writing-mode:horizontal-tb;width:100%;height:100%"></div></div></section>`, 400)
		if got := g["a"].Bounds.Size(); got != image.Pt(130, 80) {
			t.Errorf("%s child size %v", display, got)
		}
	}
}

func TestVerticalGauges(t *testing.T) {
	for _, tc := range []struct {
		mode, dir string
		bottom    bool
	}{
		{"vertical-rl", "ltr", false}, {"vertical-lr", "rtl", true}, {"sideways-lr", "ltr", true}, {"sideways-lr", "rtl", false},
	} {
		r, g := lay(t, `<style>progress,meter,input{writing-mode:`+tc.mode+`;direction:`+tc.dir+`;width:16px;height:100px;padding:0}</style>
 <progress id=p max=100 value=25></progress><meter id=m min=10 max=50 value=20></meter><input type=range id=s value=25>`, 500)
		for id, tag := range map[string]string{"p": "progress", "m": "meter", "s": "input"} {
			var fill image.Rectangle
			for _, cmd := range r.Paint(nil).Commands {
				if cmd.Node != nil && cmd.Node.Data == tag && cmd.Box != nil {
					fill = cmd.Bounds.Sub(g[id].Bounds.Min)
				}
			}
			start, height := 0, 25
			if id == "s" {
				start, height = 21, 16
			}
			if tc.bottom {
				start = 100 - start - height
			}
			if fill.Min.Y != start || fill.Dy() != height {
				t.Errorf("%s %s %s fill %v, want start %d height %d", tc.mode, tc.dir, tag, fill, start, height)
			}
		}
	}
}

func TestVerticalTableBorders(t *testing.T) {
	_, g := lay(t, `<style>body{margin:0}table{writing-mode:vertical-rl;border-spacing:4px 7px}td{padding:0;width:20px;height:10px}</style>
 <table id=t><tr><td id=a></td><td id=b></td></tr></table>`, 300)
	expect(t, g, map[string]image.Rectangle{
		"t": image.Rect(0, 0, 34, 32),
		"a": image.Rect(7, 4, 27, 14),
		"b": image.Rect(7, 18, 27, 28),
	})
	_, g = lay(t, `<style>body{margin:0}table{writing-mode:vertical-lr;border-collapse:collapse}td{padding:0;width:20px;height:10px}
 #a{border-bottom:6px solid green} #b{border-top:4px solid red}</style>
 <table id=t><tr><td id=a></td><td id=b></td></tr></table>`, 300)
	expect(t, g, map[string]image.Rectangle{
		"t": image.Rect(0, 0, 20, 26),
		"a": image.Rect(0, 0, 20, 13),
		"b": image.Rect(0, 13, 20, 26),
	})
}

func TestPositionedVerticalColumns(t *testing.T) {
	_, g := lay(t, `<style>
 body{margin:0}
 section{position:relative;height:100px}
 div{position:absolute;left:10px;top:0;height:50%;writing-mode:vertical-rl;line-height:0}
 i{display:inline-block;width:20px;height:40px}
 </style><section><article><div id=a><i></i><i></i></div></article></section>`, 300)
	expect(t, g, map[string]image.Rectangle{"a": image.Rect(10, 0, 50, 50)})
}

func TestVerticalCentralBaseline(t *testing.T) {
	_, g := lay(t, `<style>
 body{margin:0}
 div{writing-mode:vertical-rl;height:300px;font:20px/1 monospace}
 span{display:inline-block;padding-left:10px}
 b{display:block;width:40px;font-size:40px}
 small{font-size:10px}
 </style><div><i id=a>A</i><span><b>B</b><b id=b>C</b></span><small id=c>D</small></div>`, 300)
	for _, id := range []string{"a", "b", "c"} {
		r := g[id].Bounds
		// An odd snapped width can move the center by half a pixel.
		if center := r.Min.X + r.Max.X; r.Empty() || center < 59 || center > 61 {
			t.Errorf("%s not centered at x=30: %v", id, r)
		}
	}
}

func TestVerticalOrthogonalFloatBands(t *testing.T) {
	_, g := lay(t, `<style>
 body{margin:0}
 section{writing-mode:vertical-rl;height:100px;width:200px}
 i{float:left;width:50px;height:25px}
 i+i{clear:left;height:50px}
 div{writing-mode:horizontal-tb;width:50px;height:75px}
 </style><section><i></i><i></i><div id=a></div><div id=b></div></section>`, 300)
	expect(t, g, map[string]image.Rectangle{"a": image.Rect(150, 25, 200, 100), "b": image.Rect(50, 0, 100, 75)})
}

func TestVerticalFloatOnlyWidth(t *testing.T) {
	_, g := lay(t, `<style>
 body{margin:0}
 section{writing-mode:vertical-rl;height:90px}
 i{float:left;width:30px;height:40px}
 </style><section id=a><i></i><i></i><i id=b></i></section>`, 300)
	expect(t, g, map[string]image.Rectangle{"a": image.Rect(0, 0, 60, 90), "b": image.Rect(0, 0, 30, 40)})
}

func TestInitialContainingBlockDirection(t *testing.T) {
	_, g := lay(t, `<!doctype html><html dir=rtl><body><div id=a style="position:absolute;writing-mode:vertical-rl;left:20%;right:20%;width:20%;top:0;height:50px"></div></body></html>`, 500)
	expect(t, g, map[string]image.Rectangle{"a": image.Rect(300, 0, 400, 50)})
}

func TestOrthogonalCellAlignment(t *testing.T) {
	_, g := lay(t, `<style>
 body{margin:0}
 table{writing-mode:vertical-lr;border-spacing:0}
 td{writing-mode:horizontal-tb;height:100px;padding:0;line-height:0}
 i{display:inline-block;width:40px;height:20px;vertical-align:top}
 </style><table><tr><td style="vertical-align:middle"><i id=a></i></td><td style="vertical-align:bottom"><i id=b></i></td></tr></table>`, 300)
	expect(t, g, map[string]image.Rectangle{"a": image.Rect(0, 40, 40, 60), "b": image.Rect(0, 180, 40, 200)})
}

func TestVerticalShadowOffsets(t *testing.T) {
	for mode, want := range map[string]image.Point{"vertical-rl": image.Pt(4, -2), "sideways-lr": image.Pt(-4, 2)} {
		r, _ := lay(t, `<div style="writing-mode:`+mode+`;text-shadow:2px 4px red">X</div>`, 300)
		found := false
		for _, cmd := range r.Paint(nil).Commands {
			if len(cmd.Shadows) > 0 {
				found = true
				if got := cmd.Shadows[0].Offset; got != want {
					t.Errorf("%s shadow offset %v, want %v", mode, got, want)
				}
			}
		}
		if !found {
			t.Errorf("%s missing shadow", mode)
		}
	}
}

func TestVerticalCellStretchesChildren(t *testing.T) {
	_, g := lay(t, `<style>table{border-spacing:0}td{padding:0;writing-mode:vertical-rl;height:100px}div{width:20px}</style><table><tr><td><div id=a>X</div></td></tr></table>`, 300)
	if got := g["a"].Bounds.Dy(); got != 100 {
		t.Errorf("child height %d, want 100", got)
	}
}

func TestVerticalInlinePaintOrder(t *testing.T) {
	r, _ := lay(t, `<div style="writing-mode:vertical-rl"><input type=checkbox checked><label style="margin-top:-20px;background:red">X</label></div>`, 300)
	control, background := -1, -1
	for i, cmd := range r.Paint(nil).Commands {
		if cmd.Node == nil {
			continue
		}
		if cmd.Node.Data == "input" {
			control = i
		}
		if cmd.Node.Data == "label" && cmd.Colour.R == 255 {
			background = i
		}
	}
	if control < 0 || background <= control {
		t.Errorf("checkbox at %d, overlapping label background at %d", control, background)
	}
}

// The background of an inline box covers the text before it on the line.
func TestInlineBackgroundCoversEarlierText(t *testing.T) {
	r, _ := lay(t, `<div>One<span style="margin-left:-20px;background:red">Two</span></div>`, 300)
	var order []string
	for _, cmd := range r.Paint(nil).Commands {
		switch {
		case cmd.Text != "":
			order = append(order, cmd.Text)
		case cmd.Colour.R == 255 && cmd.Colour.G == 0:
			order = append(order, "red")
		}
	}
	if got := strings.Join(order, " "); got != "One red Two" {
		t.Errorf("painted %s", got)
	}
}

func TestFieldsetLegendInlineAlignment(t *testing.T) {
	_, g := lay(t, `<style>
 body, fieldset, legend { margin:0; padding:0 }
 fieldset { writing-mode:vertical-lr; width:50px; height:120px; border:10px solid }
 legend { width:10px; height:40px }
 </style><fieldset id=f><legend id=l align=center></legend></fieldset>`, 300)
	expect(t, g, map[string]image.Rectangle{
		"f": image.Rect(0, 0, 70, 140),
		"l": image.Rect(0, 50, 10, 90),
	})
}
func TestVerticalSiblingFloats(t *testing.T) {
	_, g := lay(t, `<style>body{margin:0}section{writing-mode:vertical-lr;width:200px;height:100px}
 i{float:left;width:20px;height:40px}</style>
 <section><div><i id=a></i></div><div><i id=b></i><i id=c></i></div></section>`, 300)
	expect(t, g, map[string]image.Rectangle{"a": image.Rect(0, 0, 20, 40), "b": image.Rect(0, 40, 20, 80), "c": image.Rect(20, 0, 40, 40)})
}

func TestVerticalClearThrough(t *testing.T) {
	_, g := lay(t, `<style>body{margin:0}section{writing-mode:vertical-rl;height:100px}
 div{width:20px;height:100px}</style><section><div style="margin-left:20px"></div>
 <div id=a style="float:left"></div><div style="clear:left;width:0;margin-right:100px;margin-left:80px"></div><div id=b></div></section>`, 300)
	expect(t, g, map[string]image.Rectangle{"a": image.Rect(80, 0, 100, 100), "b": image.Rect(0, 0, 20, 100)})
}

func TestOrthogonalPercentages(t *testing.T) {
	_, g := lay(t, `<style>body{margin:0}section{writing-mode:vertical-lr}
 div{writing-mode:horizontal-tb;height:100px}</style>
 <section style="width:400px"><article style="width:100%;box-sizing:border-box;padding-right:100%"><div id=a style="width:100%"></div></article></section>
 <section id=b><div style="width:50%">text</div></section>`, 600)
	if got := g["a"].Bounds.Dx(); got != 300 {
		t.Errorf("width after inline-relative padding = %d, want 300", got)
	}
	if got := g["b"].Bounds.Dx(); got != 300 {
		t.Errorf("width around percentage child = %d, want 300", got)
	}
}

func TestVerticalRowsWithoutGroup(t *testing.T) {
	_, g := lay(t, `<style>body{margin:0}section{display:table;writing-mode:vertical-lr;border-spacing:0}
 div{display:table-row}span{display:table-cell;width:30px;height:20px}</style>
 <section><div><span id=a rowspan=2></span><span></span></div><div><span id=b></span></div></section>`, 300)
	expect(t, g, map[string]image.Rectangle{"a": image.Rect(0, 0, 60, 20), "b": image.Rect(30, 20, 60, 40)})
}

// A fieldset that its greatest height keeps short is as one of that height.
func TestFieldsetGreatestHeight(t *testing.T) {
	heights := map[string]int{}
	for _, size := range []string{"height:20px", "aspect-ratio:20/1;max-height:20px"} {
		r, _ := lay(t, `<fieldset style="width:200px;background:red;`+size+`"><legend style="padding:3px 6px;font:16px/18px monospace">A</legend><p>B</fieldset>`, 400)
		for _, cmd := range r.Paint(nil).Commands {
			if cmd.Colour.R == 255 && cmd.Colour.G == 0 {
				heights[size] = cmd.Bounds.Dy()
			}
		}
	}
	if a, b := heights["height:20px"], heights["aspect-ratio:20/1;max-height:20px"]; a == 0 || a != b {
		t.Errorf("%dpx with a height, %dpx with a limit", a, b)
	}
}

// A positioned vertical box in a block with no height wraps its content, but is
// still tall enough for the tallest part of it.
func TestPositionedVerticalLeastHeight(t *testing.T) {
	_, g := lay(t, `<!doctype html><style>
 body {margin:0}
 section {position:relative}
 aside {position:absolute;top:0;writing-mode:vertical-lr}
 i {display:block;flex:none;width:20px;height:50px}
 </style><section>
 <aside id=block style="left:0"><i></i><i></i></aside>
 <aside style="left:100px"><div id=column style="display:flex;flex-direction:column;overflow-y:scroll"><i></i><i></i></div></aside>
 <aside id=row style="left:200px;display:flex"><i></i><i></i></aside>
 <aside id=padded style="left:300px;padding:5px"><i style="margin:10px 0"></i></aside>
 <aside id=limit style="left:400px;max-height:30px"><i></i></aside>
 </section>`, 800)
	expect(t, g, map[string]image.Rectangle{
		"block":  image.Rect(0, 0, 40, 50),
		"column": image.Rect(100, 0, 140, 50),
		"row":    image.Rect(200, 0, 220, 100),
		"padded": image.Rect(300, 0, 330, 80),
		"limit":  image.Rect(400, 0, 420, 30),
	})
}

func TestBalancedVerticalColumnBaselines(t *testing.T) {
	for _, mode := range []string{"vertical-rl", "vertical-lr"} {
		for _, source := range []string{"first", "last"} {
			_, g := lay(t, standards+`<style>body{writing-mode:`+mode+`;line-height:0}
 section{display:inline-block;columns:2;baseline-source:`+source+`}
 span{display:inline-block;width:20px;height:20px}
 div:nth-child(n+3) span{width:30px}</style>
 <span id=mark></span><section id=cols><div><span id=first></span></div><div><span></span></div><div><span></span></div><div><span id=last></span></div></section>`, 400)
			mark, line := g["mark"].Bounds, g[source].Bounds
			if g["cols"].Bounds.Dx() != 60 || mark.Min.X+mark.Max.X != line.Min.X+line.Max.X {
				t.Errorf("%s %s: columns %v, marker %v, line %v", mode, source, g["cols"].Bounds, mark, line)
			}
		}
	}
}

// Lines in vertical columns wrap where a column ends, which makes the box that
// holds the columns wider.
func TestVerticalColumnsWidth(t *testing.T) {
	_, g := lay(t, `<style>b{display:inline-block;inline-size:80px;block-size:20px}</style><div id=m style="position:absolute;columns:3;column-gap:10px;inline-size:290px;font:20px/1 monospace;writing-mode:vertical-lr"><div style="block-size:20px"></div><b></b> <b></b> <b></b> <b></b></div>`, 800)
	if got := g["m"].Bounds.Dx(); got != 40 {
		t.Errorf("columns %d wide, want 40", got)
	}
}
