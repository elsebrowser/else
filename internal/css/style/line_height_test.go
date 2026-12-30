package style

import (
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/render/typography"

	nethtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// A line is as tall as the font of its spaces makes it, whatever subset or
// later family the text itself is in.
func TestLineStyle(t *testing.T) {
	latin, system := &typography.WebFont{}, &typography.WebFont{System: true}
	fonts := Fonts{
		FontKey{Family: "sample"}: {{Min: 400, Max: 400, Font: latin, Coverage: ParseUnicodeRanges("U+00??")}},
		FontKey{Family: "arial"}:  {{Min: 400, Max: 400, Font: system}},
	}
	for _, text := range []string{"one", "→"} {
		n := &nethtml.Node{Type: nethtml.ElementNode}
		n.AppendChild(&nethtml.Node{Type: nethtml.TextNode, Data: text})
		c := Computed{Inherited: Initial()}
		c.Families = "sample, arial"
		styles := Map{n: c}
		styles.BindFonts(fonts)
		if s := styles[n]; s.LineStyle().Web != latin || (s.Web == latin) != (text == "one") {
			t.Errorf("%s: wrong font", text)
		}
	}
}

// Chrome multiplies a line height in single precision, so that one divided out
// to 20 pixels has the leading of 20 pixels, and one just short of it does not.
// All lines except the last should place text at the same height.
// The last falls just below the rounding boundary.
func TestLineHeightPrecision(t *testing.T) {
	for name, markup := range map[string]string{
		"unitless":          `<style>p{font:14px Courier}</style><p style="line-height:20px"><p style="line-height:calc(1.25 / .875)"><p style="line-height:1.4285714"><p style="line-height:1.428571">`,
		"shorter than text": `<style>p{font:16.8px Helvetica}</style><p style="line-height:18px"><p style="line-height:1.07143"><p style="line-height:17.99px"><p style="line-height:17.97px">`,
		"fractional pixels": `<style>p{font:14px Courier}</style><p style="line-height:20px"><p style="line-height:19.995px"><p style="line-height:19.9px">`,
	} {
		t.Run(name, func(t *testing.T) {
			page, err := html.Parse([]byte(markup))
			if err != nil {
				t.Fatal(err)
			}
			styles := Compute(page.DOM)
			var tops []float64
			for n := range page.DOM.Descendants() {
				if n.DataAtom == atom.P {
					c := styles[n]
					top, _ := c.LineSize(typography.Faces{}, 1)
					tops = append(tops, top)
				}
			}

			if len(tops) != strings.Count(markup, "<p ") || tops[len(tops)-1] != tops[0]-1 {
				t.Fatalf("tops %v", tops)
			}
			for _, top := range tops[1 : len(tops)-1] {
				if top != tops[0] {
					t.Fatalf("tops %v", tops)
				}
			}
		})
	}
}
