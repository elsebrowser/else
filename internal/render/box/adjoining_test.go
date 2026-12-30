package box_test

import "testing"

func TestBreaksBetweenElements(t *testing.T) {
	const note = `<style>*{margin:0}p{font:20px/20px sans-serif;width:0}i{font-style:normal;white-space:nowrap}.a i{unicode-bidi:isolate}</style>`
	for _, tc := range []struct {
		name, markup string
		lines        int
	}{
		{"isolated notes", `<p id=p class=a>a.<i>[1]</i><i>[2]</i></p>`, 3},
		{"notes that aren't isolated", `<p id=p>a.<i>[1]</i><i>[2]</i></p>`, 1},
		{"isolated notes in a line that doesn't wrap", `<p id=p class=a style="white-space:nowrap">a.<i>[1]</i><i>[2]</i></p>`, 1},
		{"a hyphen after an element", `<p id=p><b>Web</b>-based</p>`, 2},
		{"a minus sign after a space", `<p id=p style="width:900px"><b>is</b> -5</p>`, 1},
	} {
		_, g := lay(t, note+tc.markup, 1000)
		if got := g["p"].Bounds.Dy() / 20; got != tc.lines {
			t.Errorf("%s: %d lines, want %d", tc.name, got, tc.lines)
		}
	}
}

func TestKernsBetweenElements(t *testing.T) {
	_, g := lay(t, `<style>span{font:100px sans-serif}</style><span id=a>AVAV</span><br><span id=b>A<u>V</u>A<u>V</u></span>`, 1000)
	if a, b := g["a"].Bounds.Dx(), g["b"].Bounds.Dx(); a != b {
		t.Errorf("%d wide with elements in the word, want %d", b, a)
	}
}

// Letters are only kerned with those they are drawn beside: a comma after a
// Latin word goes to the far side of it in a line that runs right to left.
func TestKernsWithinOneDirection(t *testing.T) {
	_, g := lay(t, `<style>span{font:100px sans-serif}</style><div dir=rtl><span id=a><b style="font:inherit">V</b></span><br><span id=b><b id=c style="font:inherit">V</b>, </span><span>א</span></div>`, 1000)
	if a, c := g["a"].Bounds.Dx(), g["c"].Bounds.Dx(); a != c {
		t.Errorf("%d wide before a comma, want %d", c, a)
	}
}

func TestTrailingSpaceKerning(t *testing.T) {
	_, g := lay(t, `<style>div{display:flex;font:64px serif}</style><div>PA<span id=a>SS</span></div><div>PA <span id=b>SS</span></div>`, 1000)
	if a, b := g["a"].Bounds.Min.X, g["b"].Bounds.Min.X; a != b {
		t.Errorf("following flex item starts at %d after a trimmed space, want %d", b, a)
	}
}
