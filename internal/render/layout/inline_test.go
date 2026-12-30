package layout_test

import (
	"testing"
)

func TestInline(t *testing.T) {
	list := build(t, `<title>ignored</title><h1>Start</h1><p>One <b>bold</b> <i>word</i><br>next</p><p hidden>ignored</p><script>bad</script>`, 480)
	r := runs(list)
	if len(r) != 5 || !r[0].Style.Bold || r[0].Style.Size <= r[1].Style.Size || !r[2].Style.Bold || !r[3].Style.Italic {
		t.Fatalf("wrong styles: %+v", r)
	}
	if r[1].Dot.Y != r[2].Dot.Y || r[2].Dot.Y != r[3].Dot.Y || r[4].Dot.Y <= r[3].Dot.Y {
		t.Fatal("baseline or break")
	}
	if r[2].Node.Parent.Data != "b" {
		t.Fatal("lost DOM text association")
	}
}

func TestHeadingInlineBlocks(t *testing.T) {
	l := placeWithPaint(t, `<style>body{margin:0}h1{margin:0;font-size:40px;line-height:1.15;letter-spacing:-.02em;text-align:center}span{display:inline-block}</style><h1><span>Someone is trying to break in.</span> <span>Would you know?</span></h1>`, 704)
	if spacing := runs(l.List)[0].Style.LetterSpacing; spacing != -.8 {
		t.Fatal(spacing)
	}
	spans := l.all("span")
	if len(spans) != 2 || spans[0].Bounds.Min.X < 76 || spans[0].Bounds.Min.X > 80 || spans[0].Bounds.Dy() != 46 || spans[1].Bounds.Min.Y != 46 || spans[1].Bounds.Dy() != 46 {
		t.Fatal(l)
	}
}

func TestInlineBlockPercentageClip(t *testing.T) {
	l := build(t, `<span style="display:inline-block;overflow:hidden;max-width:80%">Learn</span>`, 390)
	r := runs(l)
	if len(r) != 1 || r[0].Clip == nil {
		t.Fatal("missing clipped label")
	}
	if r[0].Clip.Max.X < r[0].Bounds.Max.X {
		t.Fatalf("label %v clipped by %v", r[0].Bounds, *r[0].Clip)
	}
}

func TestInlineBlockOuterWidth(t *testing.T) {
	for width, label := range map[string]string{"auto": "Examples", "5px": "i"} {
		l := place(t, `<div><a style="display:inline-block;margin-left:2px;padding:0 8px;overflow-wrap:anywhere;width:`+width+`">`+label+`</a>!</div>`, 320)
		if l.text("!").Bounds.Min.X < l.text(label).Bounds.Max.X+7 {
			t.Fatal(width, l)
		}
	}
}

func TestInlineBlockLastLineBaseline(t *testing.T) {
	l := build(t, `<style>body{margin:0;line-height:20px}span{display:inline-block}</style><div><span>One<br>Two</span> Three</div>After`, 390)
	r := runs(l)
	if len(r) != 4 || r[1].Dot.Y != r[2].Dot.Y || r[3].Bounds.Min.Y != 40 {
		t.Fatal(r)
	}
}

func TestFractionalInlineBlockBaseline(t *testing.T) {
	for _, height := range []string{"18.2px", "18.4px", "18.6px", "18.8px"} {
		l := build(t, `<style>body{margin:0;font-size:14px;line-height:`+height+`}span{display:inline-block}</style><div>AB</div><div><span>A</span>B</div>`, 320)
		r := runs(l)
		if len(r) != 3 || r[2].Dot.Y-r[0].Dot.Y > 19*64 || r[1].Dot.Y != r[2].Dot.Y {
			t.Fatal(height, r)
		}
	}
}
