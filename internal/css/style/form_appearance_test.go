package style

import (
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/dom/state"
)

// Form controls don't inherit the look of the text around them, but can ask to.
func TestControlsResetText(t *testing.T) {
	page, err := html.Parse([]byte(`<!doctype html><style>
		body {letter-spacing: 2px; word-spacing: 3px; text-transform: uppercase; text-indent: 5px; text-shadow: 1px 1px red; text-align: right}
		.same {letter-spacing: inherit; text-transform: inherit}
	</style><body><input id=a><input type=date id=a><input type=checkbox id=a><textarea id=a></textarea><select id=a></select><button id=a>x</button><input type=submit id=a>
	<input id=b class=same>`))
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for n, c := range Compute(page.DOM) {
		switch id, _ := state.Attr(n, "id"); id {
		case "a":
			seen++
			if c.LetterSpacing != 0 || c.WordSpacing != 0 || c.TextTransform != "" || c.TextIndent != (Offset{}) || c.TextShadows != nil || c.Align == "right" {
				kind, _ := state.Attr(n, "type")
				t.Errorf("%s %s: %+v", n.Data, kind, c.Inherited)
			}
		case "b":
			seen++
			if c.LetterSpacing != 2 || c.TextTransform != "uppercase" {
				t.Errorf("inherit: %+v", c.Inherited)
			}
		}
	}
	if seen != 8 {
		t.Errorf("saw %d controls", seen)
	}
}

// A meter or progress bar that the page gives a background or a border is not
// drawn by the platform. What changes nothing in its look leaves it alone.
func TestStyledGauges(t *testing.T) {
	for _, tag := range []string{"meter", "progress"} {
		for rule, want := range map[string]bool{
			"": false, "color:red": false, "background-repeat:no-repeat": false, "background-color:revert": false,
			"background-color:lime": true, "border:0": true, "border-top-width:2px": true, "background:none;appearance:auto": true, "appearance:none": true,
		} {
			page, err := html.Parse([]byte(`<!doctype html><` + tag + ` id=a style="` + rule + `"></` + tag + `>`))
			if err != nil {
				t.Fatal(err)
			}
			for n, c := range Compute(page.DOM) {
				if id, _ := state.Attr(n, "id"); id == "a" && c.NoAppearance != want {
					t.Errorf("%s with %q has its look taken away: %v, want %v", tag, rule, c.NoAppearance, want)
				}
			}
		}
	}
}
