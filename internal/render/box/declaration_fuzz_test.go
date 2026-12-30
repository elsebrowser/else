package box_test

import (
	"strings"
	"testing"
)

// FuzzDeclarationLayout lays out a small page with any property and value on
// each kind of box. A value that makes no sense is left out or held to a size
// that can be laid out, and nothing fails.
func FuzzDeclarationLayout(f *testing.F) {
	names := []string{"width", "height", "min-width", "max-height", "margin", "padding", "border", "flex", "flex-basis", "grid-template-columns", "grid-template-rows", "grid-template-areas", "grid-area", "grid-column", "gap", "aspect-ratio", "line-height", "font-size", "letter-spacing", "text-indent", "tab-size", "line-clamp", "columns", "column-width", "inset", "top", "transform", "translate", "scale", "rotate", "background", "background-size", "background-position", "background-repeat", "border-radius", "box-shadow", "clip-path", "shape-outside", "float", "position", "display", "writing-mode", "text-emphasis", "vertical-align", "z-index", "order", "contain", "content-visibility", "overflow", "white-space", "word-spacing", "font", "counter-reset", "quotes", "content", "list-style", "table-layout", "border-spacing", "object-fit", "zoom"}
	values := []string{"", ",", "/", "()", "0", "-1px", "1e9px", "1e30px", "-1e30px", "1e999px", "100000%", "-100%", "calc(1e30px * 1e30)", "calc(1px / 0)", "calc(0px / 0)", "calc(infinity * 1px)", "calc(-infinity * 1px)", "calc(NaN * 1px)", "1 / 0", "0 / 0", "1e30", "-1e30", "999999999", "-999999999", "0.0000001", "auto", "none", "max-content", "min-content", "fit-content(0)", "stretch", "repeat(1000000, 1px)", "repeat(auto-fill, 0)", "repeat(auto-fill, 0px)", "repeat(0, 1px)", "minmax(0, 0)", "minmax(1e30px, 0)", "span 100000", "-100000", "1 / span 100000", "subgrid", "masonry", "scale(1e30)", "scale(0)", "scale(1e-30)", "rotate(1e30deg)", "translate(1e30px, -1e30px)", "matrix(0,0,0,0,0,0)", "matrix(1e30,1e30,1e30,1e30,1e30,1e30)", "perspective(0)", "radial-gradient()", "radial-gradient(,black)", "linear-gradient(black 1e30px, white -1e30px)", "repeating-linear-gradient(black, white 0)", "conic-gradient(from 1e30deg, black, white)", "0 0 / 0 0", "1e30px 1e30px / 1e30px", "space round", "inset(1e30px)", "circle(1e30px at -1e30px)", "polygon()", "polygon(0 0)", "0 0 1e30px 1e30px black", "inset 0 0 0 -1e30px", "1e30px solid", "'a' 'b' 'c'", "\"a b\" \"c\"", "vertical-rl", "absolute", "fixed", "sticky", "grid", "flex", "table", "inline-grid", "contents", "list-item", "left", "1e30", "counter(a) counter(b, '", "x 1e30"}
	for i, name := range names {
		for k := range 6 {
			f.Add(name, values[(i*5+k*13)%len(values)])
		}
	}
	for i, value := range values {
		f.Add(names[(i*7)%len(names)], value)
	}
	f.Fuzz(func(t *testing.T, name, value string) {
		if len(name) > 64 || len(value) > 512 || strings.ContainsAny(name+value, "<>{};\"") {
			return
		}
		d := name + ":" + value
		lay(t, `<!doctype html><style>.x{`+d+`}</style><div class=x style="width:300px">text <span class=x>more <img class=x width=20 height=10> text</span><div class=x>block</div></div><div style="display:flex" class=x><div class=x>one</div><div>two</div></div><div style="display:grid" class=x><div class=x>one</div><div>two</div></div><table class=x><tr class=x><td class=x>cell<td>cell</table><ul class=x><li class=x>item</ul><div style="position:relative"><div style="position:absolute" class=x>out</div></div>`, 400)
	})
}
