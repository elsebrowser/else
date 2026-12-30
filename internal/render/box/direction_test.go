package box_test

import (
	"image"
	"slices"
	"strings"
	"testing"
)

// The blocks, flex items, grid columns, table cells and floats of a
// right-to-left box go from its right.
func TestDirectionMirrorsLayout(t *testing.T) {
	const size = "width:50px;height:10px"
	for name, tc := range map[string]struct {
		markup string
		left   map[string]int
	}{
		"block":    {`<div id=a style="` + size + `"></div>`, map[string]int{"a": 250}},
		"margins":  {`<div id=a style="margin-inline-start:20px;` + size + `"></div>`, map[string]int{"a": 230}},
		"flex":     {`<div style="display:flex;gap:10px"><b id=a style="` + size + `"></b><b id=b style="` + size + `"></b></div>`, map[string]int{"a": 250, "b": 190}},
		"grid":     {`<div style="display:grid;grid-template-columns:100px 60px"><b id=a style="` + size + `"></b><b id=b></b></div>`, map[string]int{"a": 250, "b": 140}},
		"table":    {`<table cellspacing=0 cellpadding=0><tr><td id=a style="` + size + `"><td id=b style="` + size + `"></table>`, map[string]int{"a": 250, "b": 200}},
		"absolute": {`<div style="position:relative"><div id=a style="position:absolute;` + size + `"></div></div>`, map[string]int{"a": 250}},
		"start":    {`<div id=a style="float:inline-start;` + size + `"></div>`, map[string]int{"a": 250}},
		"left":     {`<div id=a dir=ltr style="` + size + `"><b id=b style="display:block;width:20px;height:5px"></b></div>`, map[string]int{"a": 250, "b": 250}},
	} {
		_, g := lay(t, `<style>*{margin:0}</style><div dir=rtl style="width:300px">`+tc.markup+`</div>`, 400)
		for id, left := range tc.left {
			if got := g[id].Bounds.Min.X; got != left {
				t.Errorf("%s: %s is at %d, want %d", name, id, got, left)
			}
		}
	}
}

// Text is drawn where it is seen, but its commands stay in the order that it
// is read in, for copying and finding.
func TestMixedDirections(t *testing.T) {
	for _, tc := range []struct{ markup, read, seen string }{
		{`<p>abc אבג דהו xyz`, "abc אבג דהו xyz", "abc דהו אבג xyz"},
		{`<p dir=rtl>abc אבג xyz`, "abc אבג xyz", "xyz אבג abc"},
		{`<p dir=rtl>Hello.`, "Hello .", ". Hello"},
		{`<p>a <bdi>אבג</bdi> 12`, "a אבג 12", "a אבג 12"},
		{`<p>אבג<bdi>cd</bdi>`, "אבג cd", "אבג cd"},
		{`<p dir=rtl>ab<bdi>גד</bdi>`, "ab גד", "גד ab"},
		{`<p>a אבג 12`, "a אבג 12", "a 12 אבג"},
		{`<p>ab <bdo dir=rtl>cd ef</bdo>`, "ab cd ef", "ab ef cd"},
		{`<p>a <span dir=rtl>b אב</span> c`, "a b אב c", "a אב b c"},
		{`<p style="unicode-bidi:plaintext">אב cd<br>ab גד`, "אב cd ab גד", ""},
	} {
		var read []string
		type word struct {
			text string
			x    int
		}
		var seen []word
		for _, c := range drawn(t, `<style>p{width:300px}</style>`+tc.markup, 400) {
			if c.Text != "" {
				read = append(read, c.Text)
				seen = append(seen, word{c.Text, c.Bounds.Min.X})
				hebrew := strings.ContainsAny(c.Text, "אבגדהו")
				if hebrew && !c.RTL || !hebrew && c.RTL && !strings.Contains(tc.markup, "bdo") && c.Text != "." {
					t.Errorf("%s: %q has RTL %v", tc.markup, c.Text, c.RTL)
				}
			}
		}
		if got := strings.Join(read, " "); got != tc.read {
			t.Errorf("%s: read as %q, want %q", tc.markup, got, tc.read)
		}
		slices.SortStableFunc(seen, func(a, b word) int { return a.x - b.x })
		var words []string
		for _, w := range seen {
			words = append(words, w.text)
		}
		if got := strings.Join(words, " "); tc.seen != "" && got != tc.seen {
			t.Errorf("%s: seen as %q, want %q", tc.markup, got, tc.seen)
		}
	}
}

// An inline box in right-to-left text starts at its right, and goes round what
// is in it.
func TestInlineBoxDirection(t *testing.T) {
	_, g := lay(t, `<p dir=rtl style="width:300px;margin:0"><span id=a style="padding-inline-start:30px">אבג</span> <span id=b>דה</span></p>`, 300)
	a, b := g["a"].Bounds, g["b"].Bounds
	if a.Max.X != 308 || a.Dx() <= 30 || b.Max.X >= a.Min.X {
		t.Errorf("boxes are at %v and %v", a, b)
	}
}

// Text that is too long for a right-to-left box is cut off at the left.
func TestEllipsisDirection(t *testing.T) {
	var box image.Rectangle
	dots := 0
	for _, c := range drawn(t, `<p dir=rtl style="margin:0;width:60px;overflow:hidden;white-space:nowrap;text-overflow:ellipsis">אבגד הוזח טיכל מנסע`, 200) {
		if c.Text == "" {
			continue
		}
		if box = box.Union(c.Bounds); c.Text == "…" {
			dots = c.Bounds.Min.X
		}
	}
	if box.Min.X != dots || box.Min.X < 0 || box.Max.X != 60 {
		t.Errorf("text is at %v with the ellipsis at %d", box, dots)
	}
}

// Arabic letters join, across the edges of a plain inline box too, and only what
// is drawn changes.
func TestArabicJoins(t *testing.T) {
	forms := func(markup string) (text string, joined int) {
		for _, c := range drawn(t, markup, 400) {
			text += c.Text
			for i, r := range []rune(c.Shown()) {
				if r != []rune(c.Text)[i] {
					joined++
				}
			}
		}
		return text, joined
	}
	for _, tc := range []struct {
		markup string
		joined int
	}{
		{`<p dir=rtl>ببب`, 3},
		{`<p dir=rtl>ب<span style="color:red">ب</span>ب`, 3},
		{`<p dir=rtl>ب<span style="padding:0 5px">ب</span>ب`, 0},
		{`<p>ب ب ب`, 0},
		{`<p style="width:1px;overflow-wrap:anywhere">ببب`, 3}, // as if the line hadn't broken
	} {
		if text, joined := forms(tc.markup); strings.Trim(text, "ب ") != "" || joined != tc.joined {
			t.Errorf("%s: %q has %d letters joined, want %d", tc.markup, text, joined, tc.joined)
		}
	}
}

// An inline box whose text is put in another order is in pieces along the
// line, one for each run of it that is seen together.
func TestReorderedInlineBoxIsInPieces(t *testing.T) {
	_, g := lay(t, "<p style='white-space:pre;font:32px/1 serif'>a\u202El\u202D<span id=one style='border:solid'>c\u202Ej\u202De\u202E</span>h\u202Dg\u202Cf<span id=two style='border:solid'>\u202Ci\u202Cd\u202Ck\u202Cb</span>\u202Cm \u05D0</p>", 800)
	if n := len(g["one"].Rects); n != 3 {
		t.Errorf("first box is in %d pieces, want 3: %v", n, g["one"].Rects)
	}
	if n := len(g["two"].Rects); n != 4 {
		t.Errorf("second box is in %d pieces, want 4: %v", n, g["two"].Rects)
	}
}

// The characters that set the order of text give a line no place to break.
func TestOrderCharactersDoNotBreakLines(t *testing.T) {
	for _, markup := range []string{"aaaa<span>cccc\u202E</span>hhhh\u202C", "aaaa\u202Ell\u202D<span id=s>cccc</span>\u202C\u202C"} {
		_, g := lay(t, "<div id=d style='width:20px;font:16px/1 serif'>"+markup+"</div>", 800)
		if h := g["d"].Bounds.Dy(); h != 16 {
			t.Errorf("%q is %dpx tall, want one line of 16px", markup, h)
		}
	}
}

// A page that declares one language in its head is in that language where no
// element says otherwise.
func TestDeclaredContentLanguage(t *testing.T) {
	head := `<head><meta http-equiv="Content-Language" content="fr"><style>div { width: 10px } div:lang(fr) { width: 50px }</style></head>`
	_, g := lay(t, head+`<div id=a></div><div id=b lang=en></div>`, 800)
	if a, b := g["a"].Bounds.Dx(), g["b"].Bounds.Dx(); a != 50 || b != 10 {
		t.Errorf("widths %d and %d, want 50 for the page's language and 10 for the element's own", a, b)
	}
}

// In right-to-left text the part of an inline box before a block keeps the
// box's right edge, so it has a line of its own, and the part after has none.
func TestSplitInlineStartsOnTheRight(t *testing.T) {
	_, g := lay(t, `<body style="direction:rtl;margin:0;font:16px/20px serif"><span style="padding-right:10px"> <span id=x style="display:block">x</span> </span>`, 800)
	if y := g["x"].Bounds.Min.Y; y != 20 {
		t.Errorf("the block is at %d, want 20, below the line of the box's start", y)
	}
}

// The ellipsis is cut to fit down the lines of vertical text too.
func TestEllipsisVertical(t *testing.T) {
	text := func(style string) (text string) {
		for _, c := range drawn(t, `<p style="margin:0;height:60px;writing-mode:vertical-lr;white-space:nowrap;text-overflow:ellipsis;`+style+`">some words that are too long`, 200) {
			text += c.Text
		}
		return text
	}
	if got := text("overflow-y:clip"); !strings.HasSuffix(got, "…") {
		t.Errorf("drew %q, want an ellipsis at the end", got)
	}
	if got := text("overflow-x:clip"); strings.Contains(got, "…") {
		t.Errorf("drew %q, want no ellipsis where only the other axis clips", got)
	}
}

// Overflow that is clipped but can't scroll leaves a box on its baseline.
func TestClipBaseline(t *testing.T) {
	_, g := lay(t, `<body style="font:20px/1 monospace">a<span id=a style="display:inline-block;overflow:clip">b</span><span id=b style="display:inline-block">c</span>`, 400)
	if g["a"].Bounds.Min.Y != g["b"].Bounds.Min.Y {
		t.Errorf("boxes are at %v and %v", g["a"].Bounds, g["b"].Bounds)
	}
}

func TestCursiveSpacing(t *testing.T) {
	_, g := lay(t, standards+`<div style="width:max-content" id=a>مرحبا</div><div id=b style="width:max-content;letter-spacing:20px">مر<span>ح</span>با</div>`, 400)
	if a, b := g["a"].Bounds.Dx(), g["b"].Bounds.Dx(); a == 0 || a != b {
		t.Errorf("Arabic width %d, with tracking across span %d", a, b)
	}
}
