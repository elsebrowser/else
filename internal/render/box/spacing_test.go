package box_test

import (
	"fmt"
	"testing"
)

// The width of some text, in pixels, in letters 40px wide with a 5px space
// between scripts.
func TestAutospace(t *testing.T) {
	width := func(css, text string) int {
		_, g := lay(t, fmt.Sprintf(`<body style="margin:0;font:40px/50px sans-serif"><span id=a style="%s">%s</span>`, css, text), 900)
		return g["a"].Bounds.Dx()
	}
	for _, c := range []struct {
		css, text string
		gaps      int
	}{
		{"", "国A国", 0}, {"text-autospace:normal", "国A国", 2}, {"text-autospace:normal", "国1", 1}, {"text-autospace:normal", "国国", 0}, {"text-autospace:normal", "国 A", 0}, {"text-autospace:normal", "国（A", 0}, {"text-autospace:normal", "国Ａ", 0}, {"text-autospace:normal", "国<b>A</b>国", 2},
		{"text-autospace:normal", "e&#x301;国", 1}, {"text-autospace:ideograph-alpha", "国A国1", 2}, {"text-autospace:normal;text-transform:full-width", "国6", 0},
		{"text-autospace:no-autospace", "国A国", 0},
	} {
		if got, want := width(c.css, c.text)-width(c.css+";text-autospace:no-autospace", c.text), c.gaps*5; got < want-1 || got > want+1 {
			t.Errorf("%s %s has %dpx of space, want %d", c.css, c.text, got, want)
		}
	}
}

// Text that runs right to left has the space on both sides of it, as seen.
func TestAutospaceDirection(t *testing.T) {
	for _, dir := range []string{"ltr", "rtl"} {
		for _, text := range []string{"<span id=b>אבג</span>", "<span id=b>אב<i>ג</i></span>"} {
			_, g := lay(t, fmt.Sprintf(`<body style="margin:0;font:40px/50px sans-serif;text-autospace:normal"><div dir=%s><span id=a>国</span>%s<span id=c>国</span></div>`, dir, text), 900)
			a, b, c := g["a"].Bounds, g["b"].Bounds, g["c"].Bounds
			if dir == "rtl" {
				a, c = c, a
			}
			if l, r := b.Min.X-a.Max.X, c.Min.X-b.Max.X; l < 4 || l > 6 || r < 4 || r > 6 {
				t.Errorf("%s %s: %dpx and %dpx of space, want 5", dir, text, l, r)
			}
		}
	}
}

// No space goes at the start of a line, and text drawn in parts still wraps
// where it did.
func TestAutospaceWraps(t *testing.T) {
	_, g := lay(t, `<body style="margin:0;font:40px/50px sans-serif"><div style="width:85px">国国<span id=a>A国</span></div>`, 900)
	if r := g["a"].Bounds; r.Min.X != 0 || r.Min.Y < 45 {
		t.Errorf("wrapped to %v", r)
	}
}

func TestWordSpace(t *testing.T) {
	// The fallback glyph varies by platform. An ideographic space adds one em.
	_, ref := lay(t, `<body style="margin:0;font:40px/50px sans-serif"><span id=ref>国</span>`, 120)
	advance := ref["ref"].Bounds.Dx()
	for _, c := range []struct {
		value, text string
		x, lines    int
	}{
		{"none", "国<wbr><span id=b>国</span>", advance, 1},
		{"ideographic-space", "国<wbr><span id=b>国</span>", advance + 40, 1},
		{"ideographic-space", "国&#x200b;<span id=b>国</span>", advance + 40, 1},
		{"none", `国<wbr style="word-space-transform:ideographic-space"><span id=b>国</span>`, advance + 40, 1},
		{"ideographic-space", "国国<wbr><span id=b>国</span>", 0, 2}, // the space is lost where the line ends
	} {
		_, g := lay(t, fmt.Sprintf(`<body style="margin:0;font:40px/50px sans-serif"><div id=a style="width:120px;word-space-transform:%s">%s</div>`, c.value, c.text), 900)
		if x, lines := g["b"].Bounds.Min.X, g["a"].Bounds.Dy()/50; x != c.x || lines != c.lines {
			t.Errorf("%s %s: at %d on %d lines, want %d on %d", c.value, c.text, x, lines, c.x, c.lines)
		}
	}
}

// Text in an element with display: contents has the element's own font, and is
// on a line of the box around it, which has a height of its own.
func TestContentsStyle(t *testing.T) {
	_, g := lay(t, `<body style="margin:0;font:16px/20px sans-serif"><div id=a><span style="display:contents;font-size:32px;line-height:40px">Large</span><b id=b></b></div><span id=c style="font-size:32px">Large</span>`, 390)
	if h := g["a"].Bounds.Dy(); h != 20 {
		t.Errorf("%dpx high, want 20", h)
	}
	if x, w := g["b"].Bounds.Min.X, g["c"].Bounds.Dx(); w < 40 || x < w-1 || x > w+1 {
		t.Errorf("%dpx wide, want %d", x, w)
	}
}
