package style

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/dom/state"

	nethtml "golang.org/x/net/html"
)

// malformed are values that a page can write and that no property expects:
// empty lists, stray separators and functions with nothing in them.
func malformed() []string {
	out := []string{"", " ", ",", ", ,", "/", "/ /", "1px /", "/ 1px", "(", ")", "()", "[]", "[", "!", "#", "-", "+", ".", "%", "1px,", ",1px", "a,,b", "1px 2px 3px 4px 5px 6px 7px 8px 9px", "' '", `""`, "'", "at", "at at", "from", "to", "in", "span", "auto /", "url(", "url()", "var(--none)", "var(--none,)", "calc()", "calc(", "calc(1px +)", "inherit inherit", "none none", "0 0 0 0 0", "-1", "1e999px", "NaN", "repeat", "black, , white", "legacy", "x / y / z / w", "1 / 0", "0 / 0"}
	for _, name := range []string{"linear-gradient", "radial-gradient", "conic-gradient", "repeating-linear-gradient", "repeating-radial-gradient", "repeating-conic-gradient", "image-set", "cross-fade", "url", "rgb", "rgba", "hsl", "hwb", "lab", "lch", "oklab", "oklch", "color", "color-mix", "light-dark", "calc", "min", "max", "clamp", "round", "minmax", "repeat", "fit-content", "translate", "translate3d", "scale", "rotate", "rotate3d", "skew", "matrix", "matrix3d", "perspective", "cubic-bezier", "steps", "linear", "inset", "circle", "ellipse", "polygon", "path", "xywh", "rect", "shape", "blur", "drop-shadow", "brightness", "counter", "counters", "attr", "env", "anchor", "anchor-size", "symbols", "scroll", "view", "stretch", "calc-size", "sibling-index", "format", "local", "var"} {
		for _, args := range []string{"", " ", ",", ",,", "/", "at", "at ,", ", black", "black,", "black, ,", "in", "in srgb", "from", "from red", "1", "1,", "1 /", "to", "to ,", "circle at", "at 1px", "auto-fill", "auto-fill,", "1, ", "red 1% 2% 3%", "0deg", "(", "[", "[] 1px", "calc()"} {
			out = append(out, name+"("+args+")", "x "+name+"("+args+")", name+"("+args+") y", name+"("+args)
		}
	}
	return out
}

// FuzzDeclaration works out the style of an element for any property and value
// that a page can write. A value that no property expects is left out, and
// nothing fails. The seeds are every property with a few such values, and
// every such value with one property.
func FuzzDeclaration(f *testing.F) {
	names := slices.Sorted(maps.Keys(descriptorGrammars))
	for name, p := range properties {
		if p.Rule != nil {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	names = append(names, "-webkit-line-clamp", "-webkit-mask", "-webkit-box-orient", "font", "src", "--custom")
	values := malformed()
	for i, name := range names {
		for _, value := range values[:12] {
			f.Add(name, value)
		}
		for k := range 3 {
			f.Add(name, values[(i*7+k*131)%len(values)])
		}
	}
	for i, value := range values {
		f.Add(names[(i*11)%len(names)], value)
	}
	// Values that once failed.
	f.Add("rotate", "")
	f.Add("rotate", "x")
	f.Add("background-image", "radial-gradient()")
	f.Add("background-image", "radial-gradient(,black, white)")
	f.Fuzz(func(t *testing.T, name, value string) {
		if len(name) > 64 || len(value) > 4096 || strings.ContainsAny(name+value, "<>{};") {
			return
		}
		page := "<!DOCTYPE html><style>#x{" + name + ":" + value + "} p{" + name + ":" + value + " !important}</style><div style=\"display:grid\"><p id=x style=\"" + strings.ReplaceAll(name+":"+value, `"`, "&quot;") + "\">x</p></div>"
		root, err := nethtml.Parse(strings.NewReader(page))
		if err != nil {
			return
		}
		for n, c := range Compute(root) {
			if id, _ := state.Attr(n, "id"); id == "x" {
				c.Declared(name)
				c.Resolved()
			}
		}
	})
}
