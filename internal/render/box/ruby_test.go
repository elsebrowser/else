package box_test

import "testing"

// An annotation in a ruby goes above what it is for, or below, and the two stay
// on one line.
func TestRuby(t *testing.T) {
	const page = `<style>*{margin:0} i{display:inline-block;vertical-align:top;width:20px;height:30px} rt i{height:20px}</style><body><p id=p style="width:20px`
	_, g := lay(t, page+`"><ruby><i id=a></i><rt><i id=b></i></rt></ruby></p>`, 800)
	if a, b := g["a"].Bounds, g["b"].Bounds; b.Max.Y != a.Min.Y || b.Min.X != a.Min.X || g["p"].Bounds.Dy() != 50 {
		t.Errorf("the annotation is at %v, over %v, in %v", b, a, g["p"].Bounds)
	}
	_, g = lay(t, page+`;ruby-position:under"><ruby><i id=a></i><rt><i id=b></i></rt></ruby></p>`, 800)
	if a, b := g["a"].Bounds, g["b"].Bounds; b.Min.Y != a.Max.Y || g["p"].Bounds.Dy() != 50 {
		t.Errorf("the annotation is at %v, under %v, in %v", b, a, g["p"].Bounds)
	}
	_, g = lay(t, `<p style="font:20px/1 monospace">x<ruby><span id=a>ab</span><rp>(</rp><rt id=b>cdef</rt><rp>)</rp></ruby></p>`, 800)
	if a, b := g["a"].Bounds, g["b"].Bounds; b.Dx() != a.Dx() || b.Min.Y >= a.Min.Y {
		t.Errorf("text of half the size is at %v, over %v", b, a)
	}
}

// An annotation goes in the space that a line height leaves above the text,
// so the line is where it would be without one.
func TestRubySpare(t *testing.T) {
	_, g := lay(t, `<body style="font:16px/3 monospace"><p><ruby><span id=a>a</span><rt id=b>b</rt></ruby> <span id=c>c</span></p><p><span id=d>d</span></p>`, 800)
	a, b := g["a"].Bounds, g["b"].Bounds
	if a.Min.Y != g["c"].Bounds.Min.Y || g["d"].Bounds.Min.Y-a.Min.Y != 48+16 || b.Max.Y > a.Min.Y {
		t.Errorf("the text is at %v with %v over it, beside %v and above %v", a, b, g["c"].Bounds, g["d"].Bounds)
	}
}

// What is in a ruby stays on its line, down to the base, and the cells of a
// table there share one table.
func TestRubyHoldsLines(t *testing.T) {
	_, g := lay(t, `<body style="font:20px/1 monospace"><ruby><rb><span>a<div id=a style="display:table">b</div><div id=b>c</div><i id=c style="display:table-cell">d</i><i id=d style="display:table-cell">e</i></span></rb></ruby>`, 800)
	for _, pair := range [][2]string{{"a", "b"}, {"b", "c"}, {"c", "d"}} {
		if from, to := g[pair[0]].Bounds, g[pair[1]].Bounds; to.Min.X != from.Max.X || to.Min.Y != from.Min.Y {
			t.Errorf("%s is at %v and %s at %v", pair[0], from, pair[1], to)
		}
	}
}

// The blocks of a vertical stack are all as tall as the tallest, so what is
// centred in a shorter one is beside the middle of the others.
func TestVerticalStackFills(t *testing.T) {
	_, g := lay(t, `<style>i{display:inline-block;width:10px}</style><div style="writing-mode:vertical-rl;line-height:1"><div id=a style="text-align:center"><i id=b style="height:20px"></i></div><div id=c><i style="height:60px"></i></div></div>`, 800)
	a, b, c := g["a"].Bounds, g["b"].Bounds, g["c"].Bounds
	if a.Dy() != 60 || c.Dy() != 60 || b.Min.Y-a.Min.Y != 20 {
		t.Errorf("blocks at %v and %v, with %v in the middle of the first", a, c, b)
	}
}

// Letters that are combined upright take one em whatever their tracking is.
func TestCombinedTracking(t *testing.T) {
	_, g := lay(t, `<style>span{text-combine-upright:all}</style><p style="writing-mode:vertical-rl;font:20px/1 monospace"><span id=a style="letter-spacing:4px">this</span><span id=b>this</span></p>`, 800)
	if a, b := g["a"].Bounds, g["b"].Bounds; a.Dy() != b.Dy() || a.Dy() != 20 {
		t.Errorf("combined text at %v and %v", a, b)
	}
}
