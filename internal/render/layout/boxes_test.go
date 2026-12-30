package layout_test

import (
	"image"
	"slices"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/render/paint"
)

// Every way of moving finished output has to move the recorded boxes too. The
// background paints the border box, so the two must always agree.
func TestBoxesFollowPaint(t *testing.T) {
	const style = `<style>body{margin:0}.t{width:40px;height:20px;background:#123456}.tall{height:100px}</style>`
	for name, markup := range map[string]string{
		"flex row":    `<div style="display:flex;align-items:center"><div class="tall">a</div><div class="t"></div></div>`,
		"flex column": `<div style="display:flex;flex-direction:column;justify-content:end;height:200px"><div class="t"></div></div>`,
		"reversed":    `<div style="display:flex;flex-direction:column-reverse"><div class="t"></div><div class="tall">a</div></div>`,
		"auto margin": `<div style="display:flex;flex-direction:column;height:200px"><div class="t" style="margin-top:auto"></div></div>`,
		"grid":        `<div style="display:grid;grid-template-columns:50px 50px;align-items:end"><div class="tall">a</div><div class="t"></div></div>`,
		"stretch":     `<div style="display:flex"><div class="tall">a</div><div class="t" style="height:auto">b</div></div>`,
		"table":       `<table><tr><td><div class="tall">a</div></td><td><div class="t"></div></td></tr></table>`,
		"cell":        `<table><tr><td><div class="tall">a</div></td><td class="t" style="height:auto">b</td></tr></table>`,
		"inline":      `<div style="text-align:right">word <span class="t" style="display:inline-block"></span></div>`,
		"float":       `<div class="t" style="float:right"></div>`,
		"relative":    `<div style="position:relative;top:9px;left:7px"><div class="t"></div></div>`,
		"absolute":    `<div style="position:relative;height:90px"><div class="t" style="position:absolute;bottom:3px;right:4px"></div></div>`,
		"fixed":       `<div class="t" style="position:fixed;bottom:0"></div>`,
		"transform":   `<div style="transform:scale(2)"><div class="t"></div></div>`,
		"clip":        `<div style="overflow:hidden;height:9px"><div class="t"></div></div>`,
		"sticky":      `<div class="t" style="position:sticky;top:0"></div><div style="height:900px">a</div>`,
	} {
		t.Run(name, func(t *testing.T) {
			page, err := html.ParseAt([]byte(style+markup), nil)
			if err != nil {
				t.Fatal(err)
			}
			p := layout.Prepared{Page: &page, StickyLayers: true}
			list, err := p.InspectLayout(400, 300, 1)
			if err != nil {
				t.Fatal(err)
			}
			if name == "fixed" || name == "sticky" {
				if list = list.Fixed; list == nil {
					t.Fatal("no fixed layer")
				}
			}
			found := false
			for _, cmd := range list.Commands {
				if cmd.Colour.R != 0x12 || cmd.Colour.G != 0x34 {
					continue
				}
				found = true
				same := func(a, b *image.Rectangle) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }
				if !slices.ContainsFunc(list.Boxes, func(b paint.ElementBox) bool {
					return b.Node == cmd.Node && b.Bounds == cmd.Bounds && same(b.Clip, cmd.Clip) &&
						(b.Transform == nil) == (cmd.Transform == nil) && (b.Transform == nil || *b.Transform == *cmd.Transform)
				}) {
					t.Fatalf("painted %v, recorded %+v", cmd.Bounds, list.Boxes)
				}
			}
			if !found {
				t.Fatal("no background")
			}
		})
	}
}

func TestInlineBlockPictureBox(t *testing.T) {
	l := place(t, `<body style="margin:0">a <img style="display:inline-block;width:50px;height:30px">`, 200, image.NewRGBA(image.Rect(0, 0, 50, 30)))
	if got := l.box("img").Bounds.Size(); got != image.Pt(50, 30) {
		t.Fatal(got)
	}
}

func TestArticleBox(t *testing.T) {
	for _, tc := range []struct{ width, x, w int }{{390, 0, 354}, {1280, 302, 640}} {
		l := placeWithPaint(t, `<style>body{margin:0}article{max-width:640px;margin:10px auto;padding:16px;border:2px solid red;background:blue}</style><article>Hello</article>`, tc.width)
		if got := l.box("article").Bounds; got != image.Rect(tc.x, 10, tc.x+tc.w+36, 70) || l.Bounds.Dy() != 80 || l.line("Hello").Min != image.Pt(tc.x+18, 28) {
			t.Fatal(got, l)
		}
	}
	l := placeWithPaint(t, `<body style="margin:0"><div style="background:red;width:50%;box-sizing:border-box;padding:1em;margin:0 auto">test</div>`, 400)
	if got := l.box("div").Bounds; got != image.Rect(100, 0, 300, 56) {
		t.Fatal(got)
	}
}

func TestBorderSides(t *testing.T) {
	l := placeWithPaint(t, `<style>body{margin:0}div{border:2px solid red;border-width:3px 4px 5px 6px;border-right:none;border-top-color:transparent;border-left-width:7px;box-sizing:border-box;width:120px}</style><div>One</div><div>Two</div>`, 300)
	if l.box("div").Bounds != image.Rect(0, 0, 120, 32) || l.line("One").Min != image.Pt(7, 3) || l.line("Two").Min.Y != 35 {
		t.Fatal(l)
	}
	for _, cmd := range l.Commands {
		if cmd.Box != nil {
			if cmd.Box.Border != [4]int{3, 0, 5, 7} || cmd.Box.BorderColour[0].A != 0 {
				t.Fatal(cmd.Box)
			}
			return
		}
	}
	t.Fatal("missing border")
}

func TestStyledHorizontalRule(t *testing.T) {
	list := build(t, `<style>body{margin:0}hr{height:2px;border:0;margin:0;width:20px;background:red}</style><hr>`, 300)
	for _, c := range list.Commands {
		if c.Colour.R == 255 && c.Colour.G == 0 && c.Bounds == image.Rect(0, 0, 20, 2) {
			return
		}
	}
	t.Fatal("missing styled rule")
}

func TestLogicalBorderEdges(t *testing.T) {
	l := place(t, `<style>body{margin:0;line-height:20px}div{border-block-end:solid 3px red;border-inline-start:4px solid blue}</style><div>A</div>B`, 300)
	if l.line("A").Min.X != 4 || l.line("B").Min.Y != 23 {
		t.Fatal(l)
	}
}
