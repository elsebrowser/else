package box_test

import (
	"testing"

	"github.com/elsebrowser/else/internal/render/paint"
)

// The clipPath element that a clip-path refers to cuts a box to its shapes.
func TestClipReference(t *testing.T) {
	for name, tc := range map[string]struct {
		path, style string
		at          [2]float64
		lines       int
		evenOdd     bool
	}{
		"path":      {`<clipPath id=c><path clip-rule="evenodd" d="M10 20h9v9z"/></clipPath>`, "", [2]float64{10, 20}, 1, true},
		"share":     {`<clipPath id=c clipPathUnits="objectBoundingBox"><path d="M.5 .5h.1v.1z"/></clipPath>`, "", [2]float64{50, 25}, 1, false},
		"zoom":      {`<clipPath id=c><path d="M10 20h9v9z"/></clipPath>`, "zoom:2;", [2]float64{20, 40}, 1, false},
		"two":       {`<clipPath id=c><rect x="3" y="4" width="5" height="5"/><circle r="9"/></clipPath>`, "", [2]float64{3, 4}, 2, false},
		"empty":     {`<clipPath id=c></clipPath>`, "", [2]float64{}, -1, false},
		"missing":   {``, "", [2]float64{}, -1, false},
		"elsewhere": {`<clipPath id=c><path d="M10 20h9v9z"/></clipPath>`, "clip-path:url(other.svg#c);", [2]float64{}, -1, false},
	} {
		t.Run(name, func(t *testing.T) {
			laid, _ := lay(t, `<div style="width:100px;height:50px;clip-path:url(#c);`+tc.style+`">x</div><svg width=0 height=0>`+tc.path+`</svg>`, 400)
			lines, shown := -1, false
			for _, cmd := range laid.Paint(nil).Commands {
				shown = shown || cmd.Text == "x"
				if cmd.Cut == nil {
					continue
				}
				if lines = len(cmd.Cut.Lines); lines > 0 && cmd.Cut.Lines[0][0] != tc.at || cmd.Cut.EvenOdd != tc.evenOdd {
					t.Error(cmd.Cut)
				}
			}
			if shown == (name == "empty") {
				t.Error("text shown:", shown)
			}
			if lines != tc.lines {
				t.Error(lines, "lines, want", tc.lines)
			}
		})
	}
}

// cuts returns the commands that clip, and the letters in them.
func cuts(cmds []paint.Command) (out []paint.Command, letters string) {
	for _, cmd := range cmds {
		if cmd.Cut == nil {
			continue
		}
		if out = append(out, cmd); cmd.Letters != nil {
			for _, l := range cmd.Letters.Commands {
				letters += l.Text
			}
		}
	}
	return out, letters
}

// The text in a clipPath clips to its letters, where the pointer is too.
func TestClipText(t *testing.T) {
	const page = `<style>body{margin:0}</style><div style="width:200px;height:50px;clip-path:url(#c)"></div><svg width=0 height=0><clipPath id=c><rect width="5" height="5"/><text x="20" y="40" fill="none">Hi</text></clipPath></svg>`
	found, letters := cuts(drawn(t, page, 400))
	if len(found) != 1 || letters != "Hi" || len(found[0].Cut.Lines) != 1 || len(found[0].Cut.Letters) != 2 {
		t.Fatal(found, letters)
	}
	if x := found[0].Cut.Letters[0][0][0]; x < 20 || x > 25 {
		t.Error("letters start at", x)
	}
}

// Clips on a clipPath all apply, each at its own depth.
func TestNestedClips(t *testing.T) {
	found, _ := cuts(drawn(t, `<div style="width:100px;height:50px;clip-path:url(#c)"></div><svg width=0 height=0><clipPath id=c clip-path="url(#d)"><circle r="9"/></clipPath><clipPath id=d><circle r="5"/></clipPath></svg>`, 400))
	if len(found) != 2 || found[0].Cut.Depth == found[1].Cut.Depth {
		t.Error(found)
	}
	// One that leads back to itself ends.
	drawn(t, `<div style="clip-path:url(#c)">x</div><svg><clipPath id=c clip-path="url(#c)"><circle r="9"/></clipPath></svg>`, 400)
}

// An inline box is clipped once, from its parts on the first line.
func TestClipInline(t *testing.T) {
	found, _ := cuts(drawn(t, `<span style="border:8px solid;margin-left:-8px;clip-path:padding-box">x</span>`, 400))
	if len(found) != 1 || found[0].Bounds.Dx() <= 16 {
		t.Error(found)
	}
}
