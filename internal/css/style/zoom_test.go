package style

import (
	"reflect"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
)

func zoomStyles(t *testing.T, page string) (Map, func(id string) *html.Node) {
	t.Helper()
	root, err := html.Parse(strings.NewReader("<!DOCTYPE html>" + page))
	if err != nil {
		t.Fatal(err)
	}
	return Compute(root), func(id string) *html.Node {
		for n := range root.Descendants() {
			if v, _ := state.Attr(n, "id"); v == id {
				return n
			}
		}
		t.Fatalf("no element %s", id)
		return nil
	}
}

// What is zoomed is laid out as if its lengths had been written that much larger.
func TestZoomScalesLengths(t *testing.T) {
	for name, tc := range map[string]struct {
		small, large string
		read         func(c *Computed) any
	}{
		"block step": {"block-step-size:10px", "block-step-size:20px", func(c *Computed) any { return c.BlockStep.Evaluate(0) }},
		"box": {"width:10px;margin:1px 2px;padding:3px;max-height:4px", "width:20px;margin:2px 4px;padding:6px;max-height:8px",
			func(c *Computed) any { return []any{c.Width, c.Margin, c.Padding, c.MaxHeight} }},
		"text": {"font-size:10px;letter-spacing:1px;word-spacing:2px;text-indent:3px;tab-size:5px", "font-size:20px;letter-spacing:2px;word-spacing:4px;text-indent:6px;tab-size:10px",
			func(c *Computed) any {
				return []any{c.Size, c.LetterSpacing, c.WordSpacing, c.TextIndent, c.TabLength}
			}},
		"font units":      {"font-size:10px;width:2em;height:1rem", "font-size:20px;width:40px;height:32px", func(c *Computed) any { return []any{c.Width.Evaluate(0), c.Height.Evaluate(0)} }},
		"share":           {"width:50%", "width:50%", func(c *Computed) any { return c.Width }},
		"share and more":  {"width:calc(50% + 10px)", "width:calc(50% + 20px)", func(c *Computed) any { return c.Width.Evaluate(100) }},
		"borders":         {"border:3px solid;border-radius:4px", "border:6px solid;border-radius:8px", func(c *Computed) any { return []any{c.Borders, c.Corners} }},
		"outline":         {"outline:3px solid;outline-offset:2px", "outline:6px solid;outline-offset:4px", func(c *Computed) any { return []any{c.Outline.Width, c.Outline.Offset} }},
		"shadows":         {"box-shadow:1px 2px 3px 4px red;text-shadow:1px 2px 3px red", "box-shadow:2px 4px 6px 8px red;text-shadow:2px 4px 6px red", func(c *Computed) any { return []any{c.Shadows, c.TextShadows} }},
		"grid":            {"display:grid;grid-template-columns:10px 1fr;gap:5px", "display:grid;grid-template-columns:20px 1fr;gap:10px", func(c *Computed) any { return []any{c.Columns, c.RowGap, c.ColumnGap} }},
		"moved":           {"transform:translate(10px,20px) rotate(45deg)", "transform:translate(20px,40px) rotate(45deg)", func(c *Computed) any { return c.Transform.Matrix3D(0, 0) }},
		"moved by matrix": {"transform:matrix(1,2,3,4,5,6)", "transform:matrix(1,2,3,4,10,12)", func(c *Computed) any { return c.Transform.Matrix3D(0, 0) }},
		"perspective":     {"transform:perspective(100px)", "transform:perspective(200px)", func(c *Computed) any { return c.Transform.Matrix3D(0, 0) }},
		"clip":            {"clip-path:circle(5px at 10px 50%)", "clip-path:circle(10px at 20px 50%)", func(c *Computed) any { return []any{c.ClipPath.Centre, c.ClipPath.Radii} }},
		"backgrounds": {"background:linear-gradient(red 5px,blue 50%) 3px 4px/6px 7px", "background:linear-gradient(red 10px,blue 50%) 6px 8px/12px 14px", func(c *Computed) any {
			return []any{c.Backgrounds.Images, c.Backgrounds.Positions, c.Backgrounds.Sizes}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			styles, find := zoomStyles(t, `<div style="zoom:2"><p id=a style="`+tc.small+`"></p></div><p id=b style="`+tc.large+`"></p>`)
			before := styles[find("a")]
			a, b := styles.Zoomed()[find("a")], styles[find("b")]
			if got, want := tc.read(&a), tc.read(&b); !reflect.DeepEqual(got, want) {
				t.Errorf("got %+v, want %+v", got, want)
			}
			// Scripts still read what the page says.
			after, fresh := styles[find("a")], styled(t, `<div style="zoom:2"><p id=x style="`+tc.small+`"></p></div>`)
			if !reflect.DeepEqual(tc.read(&before), tc.read(&after)) || !reflect.DeepEqual(tc.read(&after), tc.read(&fresh)) {
				t.Errorf("the styles of the page changed to %+v", tc.read(&after))
			}
		})
	}
}

func TestZoomInside(t *testing.T) {
	styles, find := zoomStyles(t, `<div id=a style="zoom:2;width:50px;font-size:10px"><div id=b style="zoom:150%;width:inherit"></div><div id=c style="zoom:0.5"></div><div id=d style="zoom:0"></div></div>
<svg id=e style="zoom:2"><rect id=f></rect><foreignObject><p id=g style="zoom:3"></p></foreignObject></svg><p id=h></p>`)
	for id, want := range map[string]float64{"a": 2, "b": 3, "c": 1, "d": 2, "e": 2, "f": 1, "g": 3, "h": 1} {
		if got := styles.Magnified(find(id)); got != want {
			t.Errorf("%s is %v times larger, want %v", id, got, want)
		}
	}
	b := styles.Laid(find("b"))
	if b.Width.Evaluate(0) != 150 || b.Size != 30 {
		t.Errorf("inherited width %v and font size %v, want 150 and 30", b.Width.Evaluate(0), b.Size)
	}
	plain, _ := zoomStyles(t, `<p style="zoom:1"></p>`)
	if plain.Zooms() {
		t.Error("a zoom of 1 counts as one")
	}
}

func TestImageSetDensity(t *testing.T) {
	for value, want := range map[string]float64{
		`image-set(url(a.png) 2x)`:                2,
		`image-set(url(a.png) 2x, url(b.png) 1x)`: 0,
		`image-set(url(a.png) 192dpi)`:            2,
		`image-set(url(a.png) type("image/png"))`: 0,
		`image-set("a.png" 3dppx, "b.png" 4x)`:    3,
		`-webkit-image-set(url("a.png") 1dppx)`:   0,
	} {
		c := styled(t, `<p id=x style='background-image:`+value+`'>`)
		if len(c.Backgrounds.Images) != 1 || c.Backgrounds.Images[0].Density != want {
			t.Errorf("%s: got %+v, want a density of %v", value, c.Backgrounds.Images, want)
		}
	}
}

func TestZoomInheritedRuleWidths(t *testing.T) {
	styles, node := zoomStyles(t, `<div style="outline: 5px solid;outline-offset:3px;column-rule:4px solid"><div id="child" style="zoom:2;outline-width:inherit;outline-offset:inherit;outline-style:dashed;column-rule-style:solid;column-rule-width:inherit"></div></div>`)
	c := styles.Zoomed()[node("child")]
	if c.Outline.Width != 10 || c.Outline.Offset != 6 || c.Outline.Style != "dashed" || c.ColumnRule.Width() != 8 {
		t.Errorf("outline %+v, rule %v", c.Outline, c.ColumnRule)
	}
}

func TestSVGUserUnitsAtZoom(t *testing.T) {
	styles, find := zoomStyles(t, `<style>html{font-size:10px} div{zoom:2;font-size:20px;stroke:red;stroke-width:3px}</style><div><svg id="s"><line id="l" x2="2em" y2="3rem"/></svg></div>`)
	drawing, line := styles[find("s")], styles[find("l")]
	if drawing.SVGStroke != "red" || drawing.SVGLine["stroke-width"] != "3" || drawing.Magnified() != 2 {
		t.Fatalf("inherited stroke %q, %v, zoom %g", drawing.SVGStroke, drawing.SVGLine, drawing.Magnified())
	}
	if line.SVGLine["x2"] != "40px" || line.SVGLine["y2"] != "30px" {
		t.Fatalf("user coordinates %v", line.SVGLine)
	}
}
