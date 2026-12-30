package layout_test

import (
	"fmt"
	"image"
	"net/url"
	"slices"
	"testing"

	"github.com/elsebrowser/else/internal/dom/forms"
	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/render/layout"

	"golang.org/x/net/html/atom"
)

func TestSecondaryButtonRow(t *testing.T) {
	l := place(t, `<style>nav{display:flex;justify-content:flex-end;gap:8px}button,a{display:inline-flex;min-width:65px;padding:0 10px;box-sizing:border-box}</style>
	<nav><button>Run</button><div><button>Share</button> <a href="/tour">Tour</a></div></nav>`, 390)
	// The link's font is larger than the buttons', so they share a row but not
	// a top edge.
	run, share, tour := l.text("Run").Bounds, l.text("Share").Bounds, l.text("Tour").Bounds
	if max(run.Min.Y, share.Min.Y, tour.Min.Y)-min(run.Min.Y, share.Min.Y, tour.Min.Y) > 3 || l.text("Share").Bounds.Max.X >= l.text("Tour").Bounds.Min.X {
		t.Fatal(l)
	}
}

func TestPlaygroundControls(t *testing.T) {
	l := build(t, `<body style="margin:0"><textarea style="display:block;min-height:180px">package main
  run()</textarea><select><option disabled>skip</option><option>Hello, World!</option><option>other</option></select><select><option>X</option><option selected label="Chosen">Y</option></select><button>Run</button> <button>Share</button>`, 390)
	r := runs(l)
	if len(r) != 8 || r[0].Text != "package" || r[2].Text != "run()" || r[2].Bounds.Min.Y <= r[0].Bounds.Min.Y || r[2].Bounds.Min.X <= r[0].Bounds.Min.X || r[3].Text != "Hello," || r[4].Text != "World!" || r[3].Bounds.Min.Y < 180 || r[5].Text != "Chosen" || r[6].Dot.Y != r[7].Dot.Y {
		t.Fatal(r)
	}
}

func TestInlineSelectBaseline(t *testing.T) {
	l := build(t, `<div style="float:right"><label>Theme <select style="margin-inline-start:.5em"><option>Auto</option><option>Light</option></select></label> |</div>`, 390)
	r := runs(l)
	if len(r) != 3 || r[0].Dot.Y != r[1].Dot.Y || r[1].Dot.Y != r[2].Dot.Y || r[1].Bounds.Min.X <= r[0].Bounds.Max.X || r[2].Bounds.Min.X <= r[1].Bounds.Max.X {
		t.Fatal(r)
	}
}

func TestClosedDialogHidesPositionedChildren(t *testing.T) {
	l := build(t, `<dialog><span style="position:absolute">Close</span></dialog><dialog open>Visible</dialog>`, 390)
	if r := runs(l); len(r) != 1 || r[0].Text != "Visible" {
		t.Fatal(r)
	}
}

func TestSelectKeepsNativeControlAndCSSBox(t *testing.T) {
	p, err := html.ParseAt([]byte(`<style>select{appearance:none;border:1px solid;padding:2px 6px;background:#abc;width:120px;height:22px}select:last-child{appearance:auto}</style><body><select><option>Short</option><option>Long label</option></select><select><option>Other</option></select>`), nil)
	if err != nil {
		t.Fatal(err)
	}
	d, err := forms.Parse(&p)
	if err != nil {
		t.Fatal(err)
	}
	prep := layout.Prepared{Page: &p, Controls: d}
	l, err := prep.Layout(390)
	if err != nil {
		t.Fatal(err)
	}
	painted := 0
	for _, cmd := range l.Commands {
		if cmd.Node != nil && cmd.Node.DataAtom == atom.Select {
			if cmd.Image != nil && d.Index[cmd.Node] == 1 {
				continue // the arrow of the one that keeps its appearance
			}
			if cmd.Bounds.Size() != image.Pt(120, 22) || cmd.Colour.R != 170 || cmd.Box == nil || cmd.Box.Border[0] != 1 {
				t.Fatal(cmd)
			}
			painted++
		}
	}
	if painted != 2 || len(l.Boxes) != 2 {
		t.Fatal(painted, l.Boxes)
	}
	for i, b := range l.Boxes {
		if d.Index[b.Node] != i || !b.Native || b.Bounds.Size() != image.Pt(120, 22) {
			t.Fatal(b)
		}
	}
	boxes, err := prep.Measure(390, 600)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range l.Boxes {
		if boxes[b.Node].Bounds != b.Bounds {
			t.Fatal(boxes[b.Node].Bounds, b.Bounds)
		}
	}
}

// A menu has the same box, edge and arrow whether or not the platform puts its
// label on top, and sits on the same baseline.
func TestNativeMenuIsThePagesOwn(t *testing.T) {
	p, err := html.ParseAt([]byte(`<style>body{font:20px/40px serif}.wide{padding:3px 9px;border:2px solid red}.bare{appearance:none}</style>
	<p>Theme <select><option>Auto<option>Light and long</select> after</p>
	<p>Theme <select class="wide"><option>Auto</select> after</p>
	<p>Theme <select class="bare"><option>Auto</select> after</p>
	<div style="display:flex;width:60px"><select><option>Longer than its room</select></div>`), nil)
	if err != nil {
		t.Fatal(err)
	}
	d, err := forms.Parse(&p)
	if err != nil {
		t.Fatal(err)
	}
	drawn := func(controls *forms.Document) (menus []string, words []image.Point) {
		prep := layout.Prepared{Page: &p, Controls: controls}
		l, err := prep.Layout(390)
		if err != nil {
			t.Fatal(err)
		}
		for _, cmd := range l.Commands {
			if cmd.Node != nil && cmd.Node.DataAtom == atom.Select && cmd.Text == "" {
				menus = append(menus, fmt.Sprint(cmd.Bounds, cmd.Colour, cmd.Image != nil, cmd.Box))
			}
		}
		for _, r := range runs(l) {
			if r.Text == "Theme" || r.Text == "after" {
				words = append(words, r.Bounds.Min)
			}
		}
		return menus, words
	}
	menus, words := drawn(nil)
	native, around := drawn(d)
	if len(menus) < 7 || !slices.Equal(menus, native) || len(words) != 6 || !slices.Equal(words, around) {
		t.Fatalf("page %v %v\nnative %v %v", menus, words, native, around)
	}
}

func TestTextareaWithInlineHelp(t *testing.T) {
	base, _ := url.Parse("https://example.invalid/")
	p, err := html.ParseAt([]byte(`<style>body{margin:0}textarea{vertical-align:bottom;line-height:16px}
        @media(max-width:500px){textarea{width:90%}}</style>
        <table cellspacing="0" cellpadding="0" width="100%"><tr><td><form><textarea cols="80" rows="8"></textarea>&nbsp;<a href="/help"><font size="-2" color="#afafaf">help</font></a><br>next</form></td></tr></table>`), base)
	if err != nil {
		t.Fatal(err)
	}
	d, err := forms.Parse(&p)
	if err != nil {
		t.Fatal(err)
	}
	for _, controls := range []*forms.Document{nil, d} {
		prep := layout.Prepared{Page: &p, Controls: controls}
		for _, width := range []int{1000, 390} {
			l, err := prep.Layout(width)
			if err != nil {
				t.Fatal(err)
			}
			var field image.Rectangle
			for _, c := range l.Commands {
				if c.Node != nil && c.Node.DataAtom == atom.Textarea && c.Image == nil {
					field = c.Bounds
				}
			}
			if field.Dy() != 134 || width == 1000 && field.Dx() != 662 || width == 390 && field.Dx() != 357 {
				t.Fatalf("native=%t width=%d field=%v", controls != nil, width, field)
			}
			r := runs(l)
			if len(r) > 0 && r[0].Text == "\u00a0" {
				r = r[1:]
			}
			if len(r) != 2 || r[0].Text != "help" || r[0].Style.Size != 10 || r[0].Colour.R != 175 || r[1].Bounds.Min.Y != field.Max.Y || len(l.Links) != 1 {
				t.Fatalf("field=%v runs=%v links=%v", field, r, l.Links)
			}
			hit := l.Links[0].Bounds
			if hit.Min.X <= field.Max.X || hit.Max.Y > field.Max.Y || hit.Dy() > 25 || !image.Pt(r[0].Dot.X.Round(), r[0].Dot.Y.Round()).In(hit) {
				t.Fatalf("field=%v help=%v baseline=%v", field, hit, r[0].Dot)
			}
		}
	}
}

func TestDimensionedSpacerAndTextField(t *testing.T) {
	for _, doctype := range []string{"", "<!doctype html>"} {
		l := place(t, doctype+`<body style="margin:0"><img src="missing" width="0" height="10"><form><input type="text" style="width:50%;background:red"></form>`, 300)
		if got := l.box("input").Bounds; got.Min.Y < 24 || got.Dx() != 158 || got.Dy() < 16 {
			t.Fatal(doctype, got)
		}
	}
}

func TestLinkBesideTallField(t *testing.T) {
	page, err := html.Parse([]byte(`<!doctype html><body style="margin:0"><textarea style="height:128px"></textarea> <a href="https://example.com/help" style="font-size:12px;line-height:16px">Help</a>`))
	if err != nil {
		t.Fatal(err)
	}
	p := layout.Prepared{Page: &page}
	list, err := p.Layout(600)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Links) != 1 || list.Links[0].Bounds.Dy() > 18 {
		t.Errorf("links %v", list.Links)
	}
}
