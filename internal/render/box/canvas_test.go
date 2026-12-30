package box_test

import (
	"image"
	"testing"
)

// A picture behind html, or else body, covers the canvas past its box, and is
// painted once.
func TestCanvasPicture(t *testing.T) {
	for _, on := range []string{"html", "body"} {
		wide, small := 0, 0
		for _, c := range drawn(t, `<style>`+on+`{background:linear-gradient(red,blue)}body{margin:20px;height:10px}</style>`, 300) {
			switch {
			case c.Gradient == nil && c.Pattern == nil:
			case c.Bounds == image.Rect(0, 0, 300, 300):
				wide++
			default:
				small++
				t.Log(c.Bounds)
			}
		}
		if wide != 1 || small != 0 {
			t.Errorf("%s: %d pictures over the canvas and %d elsewhere, want 1 and 0", on, wide, small)
		}
	}
}

// The first row of an inline table is level with the text beside it.
func TestInlineTableSitsOnItsFirstRow(t *testing.T) {
	_, g := lay(t, `<!doctype html><body style="margin:0"><span id=text>a</span><span style="display:inline-table"><span style="display:table-row"><span id=first>b</span></span><span style="display:table-row"><span id=second>c</span></span></span>`, 300)
	if g["text"].Bounds.Min.Y != g["first"].Bounds.Min.Y || g["second"].Bounds.Min.Y <= g["first"].Bounds.Min.Y {
		t.Errorf("text %v, rows %v and %v", g["text"].Bounds, g["first"].Bounds, g["second"].Bounds)
	}
}

// The background of a link on several lines is placed once, as if its parts
// were side by side, and each part shows its own piece.
func TestBackgroundAcrossLines(t *testing.T) {
	var at, clips []image.Rectangle
	for _, c := range drawn(t, `<body style="margin:0"><a style="background:linear-gradient(red,red) right/10px 10px no-repeat;padding-right:12px"><i style="display:inline-block;width:80px;height:10px"></i> <i style="display:inline-block;width:50px;height:10px"></i></a>`, 100) {
		if c.Gradient != nil {
			at = append(at, c.Bounds)
			clip := c.Bounds
			if c.Clip != nil {
				clip = clip.Intersect(*c.Clip)
			}
			clips = append(clips, clip)
		}
	}
	if len(at) != 2 || !clips[0].Empty() || clips[1].Min.X != 52 || clips[1].Max.X != 62 {
		t.Errorf("drawn at %v, showing %v", at, clips)
	}
}
