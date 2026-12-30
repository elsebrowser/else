package box_test

import "testing"

// A block inside an inline box splits it: text before and after the block
// stays on lines of its own, and the inline's box covers each part.
func TestBlockSplitsAnInline(t *testing.T) {
	r, g := lay(t, `<body style="margin:0;font:16px/1.5 Helvetica"><div style="width:300px"><a id=a style="padding:0 5px">before <b id=b>bold</b><div id=block style="height:30px"></div>after <i id=i>it</i></a> <span id=tail>tail</span></div>`, 390)
	if got := g["block"].Bounds; got.Min.Y != 24 || got.Dx() != 300 || got.Dy() != 30 {
		t.Errorf("block %v, want 300 wide and 30 tall at y=24\n%s", got, r.Dump())
	}
	if n := len(g["a"].Rects); n != 2 {
		t.Fatalf("inline has %d parts, want 2: %v", n, g["a"].Rects)
	}
	before, after := g["a"].Rects[0], g["a"].Rects[1]
	if level(before).Min.Y != 12 || level(after).Min.Y != 66 {
		t.Errorf("parts at %v and %v, want them centred on lines at y=0 and y=54", before, after)
	}
	// The left padding belongs to the first part and the right to the last.
	if g["b"].Bounds.Min.X-before.Min.X < 5 || after.Min.X != 0 {
		t.Errorf("edges: first part %v with bold at %v, last part %v", before, g["b"].Bounds, after)
	}
	if g["tail"].Bounds.Min.Y != after.Min.Y {
		t.Errorf("tail %v, want it on the last part's line", g["tail"].Bounds)
	}
}

// Splitting passes up through nested inline boxes.
func TestSplitPassesThroughNestedInlines(t *testing.T) {
	_, g := lay(t, `<body style="margin:0;font:16px/1.5 Helvetica"><div style="width:300px"><em id=em>a <strong id=strong>b <div id=block style="height:10px"></div> c</strong> d</em></div>`, 390)
	if len(g["em"].Rects) != 2 || len(g["strong"].Rects) != 2 {
		t.Errorf("em %v strong %v, want two parts each", g["em"].Rects, g["strong"].Rects)
	}
	if got := g["block"].Bounds; got.Min.Y != 24 || got.Dx() != 300 {
		t.Errorf("block %v", got)
	}
}

// The empty part of an inline box before a block inside it takes no line.
func TestEmptyInlineTakesNoLine(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div><a><div id=a style="height:10px"></div></a></div><div><br><span></span></div><div id=b style="height:10px"></div>`, 390)
	if a := g["a"].Bounds; a.Min.Y != 0 {
		t.Errorf("block starts at %d, want 0", a.Min.Y)
	}
	if b := g["b"].Bounds; b.Min.Y < 20 {
		t.Errorf("a line break took no line: %v", b)
	}
}
