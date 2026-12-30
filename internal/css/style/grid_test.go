package style

import (
	"fmt"
	"testing"

	"github.com/elsebrowser/else/internal/css/syntax"
)

func TestGridLanesProperties(t *testing.T) {
	for _, tc := range []struct{ src, name, want string }{
		{"grid-lanes: none", "grid-lanes-direction", "column"},
		{"grid-lanes: 10px", "grid-template-columns", "10px"},
		{"grid-lanes: 10px", "grid-template-rows", "none"},
		{`grid-lanes: "b b a" 1fr 2fr 3fr row`, "grid-template-areas", `"b" "b" "a"`},
		{`grid-lanes: "b b a" 1fr 2fr 3fr row`, "grid-template-rows", "1fr 2fr 3fr"},
		{`grid-lanes: row 10px 20px "a b"`, "grid-lanes", `"a b" 10px 20px row`},
		{"grid-lanes: column fill-reverse repeat(4, 10px)", "grid-lanes", "repeat(4, 10px) column fill-reverse"},
		{"grid-lanes: column 100px; grid-lanes-direction: normal", "grid-lanes", "100px normal"},
		// The shorthand has only one template, so it can't say these.
		{"grid-lanes: normal 100px; grid-template-rows: 200px", "grid-lanes", ""},
		{"grid-lanes: row 100px; grid-lanes-direction: normal", "grid-lanes", ""},
		{"grid-lanes-direction: row track-reverse", "grid-lanes-direction", "row track-reverse"},
		{"grid-lanes-pack: dense", "grid-lanes-pack", "dense"},
		{"fit-tolerance: calc(20% + 10px)", "fit-tolerance", "calc(20% + 10px)"},
		{"display: inline grid-lanes", "display", "inline grid-lanes"},
		// These are not valid, so nothing is set.
		{`grid-lanes: row normal "a a" 1fr`, "grid-lanes-direction", ""},
		{`grid-lanes: 10px 20px "a a" "b b" row`, "grid-lanes-direction", ""},
		{`grid-lanes: "a a" 1fr normal track-reverse`, "grid-lanes-direction", ""},
		{"grid-lanes: 100px 100px column-reverse", "grid-lanes-direction", ""},
		{"grid-lanes: 20% 40% column, reverse", "grid-lanes-direction", ""},
		{"grid-lanes: [one] 10px [two] [three]", "grid-lanes-direction", ""},
		{"grid-lanes-direction: normal fill-reverse", "grid-lanes-direction", ""},
		{"grid-lanes-pack: normal dense", "grid-lanes-pack", ""},
		{"fit-tolerance: -1px", "fit-tolerance", ""},
	} {
		if got, _ := ReadStyle(tc.src).Get(tc.name); got != tc.want {
			t.Errorf("%s of %q is %q, not %q", tc.name, tc.src, got, tc.want)
		}
	}
}

func TestGridShorthands(t *testing.T) {
	for _, tc := range []struct{ src, name, want string }{
		{"grid: none", "grid-template-rows", "none"},
		{"grid: 10px / 20%", "grid-template-columns", "20%"},
		{`grid: "a b" 10px "c c" / 1fr 2fr`, "grid-template-areas", `"a b" "c c"`},
		{`grid: "a b" 10px "c c" / 1fr 2fr`, "grid-template-rows", "10px auto"},
		{`grid-template: [x] "a" 10px [y] [z] "b"`, "grid-template-rows", "[x] 10px [y z] auto"},
		{"grid: 100px / dense auto-flow 50px", "grid-auto-columns", "50px"},
		{"grid: 100px / dense auto-flow 50px", "grid-auto-flow", "column dense"},
		{"grid: 100px / dense auto-flow 50px", "grid", "100px / auto-flow dense 50px"},
		{"grid: auto-flow 1fr / 100px", "grid-auto-rows", "1fr"},
		{`grid-template: "a" auto / 10px`, "grid-template", `"a" / 10px`},
		{"grid: subgrid / subgrid [a]", "grid-template-columns", "subgrid [a]"},
		{"grid: subgrid / 10px", "grid", "subgrid / 10px"},
		{"grid: auto-flow / subgrid", "grid-template-columns", "subgrid"},
		// These are not valid, so nothing is set.
		{"grid: subgrid 10px / 10px", "grid-template-rows", ""},
		{"grid: 10px", "grid-template-rows", ""},
		{`grid: "a" [x] 10px`, "grid-template-rows", ""},
		{`grid: "a b" "b a"`, "grid-template-areas", ""},
		{"grid: auto-flow / auto-flow", "grid-auto-flow", ""},
		{`grid: "a" / repeat(2, 10px)`, "grid-template-columns", ""},
	} {
		if got, _ := ReadStyle(tc.src).Get(tc.name); got != tc.want {
			t.Errorf("%s of %q is %q, not %q", tc.name, tc.src, got, tc.want)
		}
	}
}

// Names given after subgrid go to its lines in order, and an automatic repeat
// fills the lines that are left.
func TestSubgridLines(t *testing.T) {
	for _, c := range []struct {
		src, want string // over two tracks
		span      int
	}{
		{"subgrid", "[[] [] []]", 1},
		{"subgrid [a] [b c]", "[[a] [b c] []]", 1},
		{"SUBGRID [a] [] [b]", "[[a] [] [b]]", 2},
		{"subgrid repeat(2, [a] [b])", "[[a] [b] [a]]", 3},
		{"subgrid [a] repeat(auto-fill, [b]) [c]", "[[a] [b] [c]]", 1},
		{"subgrid repeat(auto-fill, [a] [b])", "[[a] [b] []]", 1},
		{"subgrid [a] [b] [c] repeat(auto-fill, [d]) [e]", "[[a] [b] [c]]", 3},
		{"subgrid repeat(9000000000, [a])", "[[a] [a] [a]]", MaxTracks},
	} {
		var got Computed
		apply(&got, "grid-template-columns", syntax.ASCIILower(c.src), 16)
		if got.SubColumns == nil {
			t.Errorf("%s was not read", c.src)
		} else if lines := fmt.Sprint(got.SubColumns.Lines(2)); lines != c.want || got.SubColumns.Span() != c.span {
			t.Errorf("%s: %s over %d, want %s over %d", c.src, lines, got.SubColumns.Span(), c.want, c.span)
		}
	}
	for _, src := range []string{"subgrid 10px", "subgrid [a", "subgrid repeat(0, [a])", "subgrid repeat(2)", "subgrid repeat(auto-fit, [a])", "subgrid repeat(auto-fill, [a]) repeat(auto-fill, [b])", "subgrid repeat(2, repeat(2, [a]))", "10px subgrid"} {
		var got Computed
		if apply(&got, "grid-template-rows", src, 16); got.SubRows != nil {
			t.Errorf("%s was read as a subgrid", src)
		}
	}
}
