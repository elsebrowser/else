package style

import (
	"fmt"
	"image/color"
	"math"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/dom/state"

	nethtml "golang.org/x/net/html"
)

func TestColumnProperties(t *testing.T) {
	red := color.RGBA{R: 255, A: 255}
	for _, c := range []struct {
		name, value string
		ok          func(c *Computed) bool
	}{
		{"column-fill", "auto", func(c *Computed) bool { return c.FillAuto }},
		{"column-fill", "balance", func(c *Computed) bool { return !c.FillAuto }},
		{"column-span", "all", func(c *Computed) bool { return c.SpanAll }},
		{"column-span", "none", func(c *Computed) bool { return !c.SpanAll }},
		{"break-before", "column", func(c *Computed) bool { return c.BreakBefore == BreakForced }},
		{"break-before", "avoid", func(c *Computed) bool { return c.BreakBefore == BreakAvoid }},
		{"break-before", "page", func(c *Computed) bool { return c.BreakBefore == BreakAuto }},
		{"break-after", "avoid-column", func(c *Computed) bool { return c.BreakAfter == BreakAvoid }},
		{"-webkit-column-break-after", "always", func(c *Computed) bool { return c.BreakAfter == BreakForced }},
		{"page-break-after", "always", func(c *Computed) bool { return c.BreakAfter == BreakAuto }},
		{"orphans", "3", func(c *Computed) bool { return c.Orphans == 3 && c.Widows == 2 }},
		{"widows", "4", func(c *Computed) bool { return c.Orphans == 2 && c.Widows == 4 }},
		{"widows", "0", func(c *Computed) bool { return c.Widows == 2 }},
		{"column-rule", "5px solid red", func(c *Computed) bool {
			r := c.ColumnRule
			return r.SpecifiedWidth == 5 && r.Style == "solid" && r.Colour == red
		}},
		{"column-rule", "outset", func(c *Computed) bool { return c.ColumnRule.SpecifiedWidth == 3 && c.ColumnRule.Style == "groove" }},
		{"column-rule-style", "dotted", func(c *Computed) bool { return c.ColumnRule.SpecifiedWidth == 3 && c.ColumnRule.Style == "dotted" }},
	} {
		got := Computed{Inherited: Initial()}
		apply(&got, c.name, c.value, 16)
		if !c.ok(&got) {
			t.Errorf("%s: %s gave fill %t, span %t, breaks %d %d, lines %d %d, rule %+v", c.name, c.value,
				got.FillAuto, got.SpanAll, got.BreakBefore, got.BreakAfter, got.Orphans, got.Widows, got.ColumnRule)
		}
	}
}

func TestDecorationCascade(t *testing.T) {
	c := Computed{}
	apply(&c, "border-radius", "1rem 50% / 3px 6px", 16)
	apply(&c, "border-top-right-radius", "4px", 16)
	apply(&c, "border-radius", "-1px", 16)
	if c.Corners == nil || c.Corners[0][0].Pixels(100) != 16 || c.Corners[1][1].Pixels(40) != 4 || c.Corners[3][0].Pixels(100) != 50 || c.Corners[3][1].Pixels(40) != 6 {
		t.Fatal(c.Corners)
	}
	apply(&c, "box-shadow", "red -2px 0 1rem -2px, 1px 2px", 16)
	apply(&c, "box-shadow", "2px 3px -1px", 16)
	if len(c.Shadows) != 2 || c.Shadows[0].Blur != 16 || c.Shadows[0].Spread != -2 || !c.Shadows[1].Current {
		t.Fatal(c.Shadows)
	}
	apply(&c, "box-shadow", "0 1px 1.5px black", 16)
	if len(c.Shadows) != 1 || c.Shadows[0].Blur != 1.5 {
		t.Fatal(c.Shadows)
	}
	apply(&c, "box-shadow", "none", 16)
	if len(c.Shadows) > 0 {
		t.Fatal(c.Shadows)
	}
}

func TestLogicalCorners(t *testing.T) {
	c := styled(t, `<p id=x style="border-start-start-radius:1px;border-start-end-radius:2px;border-end-end-radius:3px 5px;border-end-start-radius:4px">`)
	if c.Corners == nil {
		t.Fatal("ignored")
	}
	for i, want := range [4][2]float64{{1, 1}, {2, 2}, {3, 5}, {4, 4}} {
		if got := [2]float64{c.Corners[i][0].Value, c.Corners[i][1].Value}; got != want {
			t.Errorf("corner %d is %v, want %v", i, got, want)
		}
	}
}

func TestCornerKeywords(t *testing.T) {
	for style, want := range map[string][4]float64{
		"border-radius:inherit":                              {1, 2, 3, 4},
		"-webkit-border-radius:inherit":                      {1, 2, 3, 4},
		"border-radius:9px;border-top-right-radius:inherit":  {9, 2, 9, 9},
		"border-radius:9px;border-end-start-radius:inherit":  {9, 9, 9, 4},
		"border-radius:inherit;border-top-left-radius:unset": {0, 2, 3, 4},
		"border-radius:9px;border-radius:initial":            {},
		"border-radius:9px;border-radius:unset":              {},
		"border-radius:9px;border-radius:revert":             {},
		"border-radius:9px;border-top-left-radius:revert":    {0, 9, 9, 9},
		"border-radius:9px;border-radius:inherit 2px":        {9, 9, 9, 9},
	} {
		c := styled(t, `<div style="border-radius:1px 2px 3px 4px"><p id=x style="`+style+`">`)
		var got [4]float64
		if c.Corners != nil {
			for i := range got {
				got[i] = c.Corners[i][0].Value
			}
		}
		if got != want {
			t.Errorf("%s = %v, want %v", style, got, want)
		}
	}
	// A percentage is inherited as one, and square corners are inherited too.
	if c := styled(t, `<div style="border-radius:50%"><p id=x style="border-radius:inherit">`); c.Corners == nil || !c.Corners[0][0].Percent {
		t.Error("percentage", c.Corners)
	}
	if c := styled(t, `<div><p id=x style="border-radius:9px;border-radius:inherit">`); c.Corners == nil || c.Corners[0][0].Value != 0 {
		t.Error("square", c.Corners)
	}
}

func TestDirection(t *testing.T) {
	page, err := html.Parse([]byte(`<!doctype html><style>
		p {margin-inline: 1px 2px; padding-inline-start: 3px; float: inline-end}
		#css {direction: rtl}
		#late {margin-inline-start: 5px; direction: rtl}
	</style><p id=ltr>x<p id=attr dir=rtl>x<p id=css>x<p id=late>x<div dir=rtl><span dir=ltr><p id=container dir=ltr>x</p></span></div><ul id=list dir=rtl><li>x</ul><bdo id=bdo dir=rtl>x</bdo><bdi id=bdi>אב</bdi>`))
	if err != nil {
		t.Fatal(err)
	}
	styles := map[string]Computed{}
	for n, c := range Compute(page.DOM) {
		if id, ok := state.Attr(n, "id"); ok {
			styles[id] = c
		}
	}
	for id, want := range map[string]struct {
		left, right, pad float64
		float            string
	}{"ltr": {1, 2, 3, "right"}, "attr": {2, 1, 0, "right"}, "css": {2, 1, 0, "right"}, "late": {2, 5, 0, "right"}, "container": {1, 2, 3, "left"}} {
		c := styles[id]
		if c.RTL != (id != "ltr" && id != "container") || c.Margin[3].Value != want.left || c.Margin[1].Value != want.right || c.Padding[3].Value != want.pad || c.Float != want.float {
			t.Errorf("%s: RTL %v, margins %v and %v, left padding %v, float %q", id, c.RTL, c.Margin[3].Value, c.Margin[1].Value, c.Padding[3].Value, c.Float)
		}
	}
	if c := styles["list"]; c.Padding[1].Value == 0 || c.Padding[3].Value != 0 {
		t.Errorf("a list is padded %v", c.Padding)
	}
	if c := styles["bdo"]; !c.RTL || c.Bidi != "isolate-override" {
		t.Errorf("bdo has RTL %v and %q", c.RTL, c.Bidi)
	}
	if c := styles["bdi"]; !c.RTL || c.Bidi != "isolate" {
		t.Errorf("bdi has RTL %v and %q", c.RTL, c.Bidi)
	}
}

func TestComputedDisplay(t *testing.T) {
	for _, tc := range []struct{ rules, want string }{
		{"", "inline"},
		{"#x{display:inline flow-root}", "inline-block"},
		{"#x{display:run-in flow}", "run-in"},
		{"#x{display:nonsense}", "inline"},
		{"#x{display:inline-flex;float:left}", "flex"},
		{"#x{display:run-in;position:absolute}", "block"},
		{"div{display:grid}#x{display:inline-table}", "table"},
		{"div{display:ruby}#x{display:block}", "inline-block"},
		{"div{display:ruby-base}#x{display:table}", "inline-table"},
		{"#x{display:contents;float:left}", "contents"},
		{"#x{display:block;display-visibility:none}", "none"},
	} {
		c := styled(t, "<style>"+tc.rules+"</style><div><span id=x>")
		if got := c.DisplayText(); got != tc.want {
			t.Errorf("%s: display is %q, want %q", tc.rules, got, tc.want)
		}
	}
}

// Pictures and frames clip to their content box unless the page says otherwise.
func TestReplacedClip(t *testing.T) {
	for markup, want := range map[string]bool{"<img id=x>": true, "<iframe id=x></iframe>": true, "<img id=x style=overflow:visible>": false, "<span id=x>": false} {
		c := styled(t, "<div>"+markup)
		if c.ClipX != want || c.ClipY != want || c.ScrollsX() || want && c.ClipEdge != "content-box" {
			t.Errorf("%s: clips %t %t to %q", markup, c.ClipX, c.ClipY, c.ClipEdge)
		}
	}
}

// Text whose only family is monospace is 13px where other text is 16px, and
// sizes in ems inside it are measured from that.
func TestMonospaceAloneIsSmaller(t *testing.T) {
	doc, _ := nethtml.Parse(strings.NewReader(`<!doctype html><body>` +
		`<pre id=pre>a<b id=em style="font-size:2em">b</b><i id=serif style="font-family:serif">c</i></pre>` +
		`<code id=named style="font-family:Menlo,monospace">d</code>` +
		`<code id=px style="font-size:20px">e</code>` +
		`<p style="font-size:20px"><code id=within>f</code></p>` +
		`<p style="font-size:1.25em"><code id=scaled>g</code></p>` +
		`<code id=small style="font-size:small">h</code>` +
		`<pre><code id=rem style="font:.875rem Menlo,monospace">i</code></pre>` +
		`<textarea id=area></textarea>` +
		`<pre><input id=field></pre>`))
	styles, _ := CompileViewport(doc, nil, 400, 400).All()
	want := map[string]float64{"pre": 13, "em": 26, "serif": 16, "named": 16, "px": 20, "within": 20, "scaled": 16.25, "small": 12, "rem": 14, "area": 40. / 3, "field": 40. / 3}
	var walk func(*nethtml.Node)
	walk = func(n *nethtml.Node) {
		if id, _ := state.Attr(n, "id"); id != "" {
			if got := styles[n].Size; math.Abs(got-want[id]) > .001 {
				t.Errorf("%s is %gpx, want %gpx", id, got, want[id])
			}
			delete(want, id)
		}
		for k := n.FirstChild; k != nil; k = k.NextSibling {
			walk(k)
		}
	}
	walk(doc)
	if len(want) > 0 {
		t.Errorf("not found: %v", want)
	}
}

// A string that runs to the end of a sheet ends there, even after an escaped
// line break, and one that runs to the end of its line is not a string.
func TestStringAtTheEndOfASheet(t *testing.T) {
	for value, want := range map[string]string{
		"\"Filler Text\\\n  ": "\"Filler Text  \"",
		"\"Filler Text\\":     "\"Filler Text\"",
		"\"Filler Text":       "\"Filler Text\"",
		"\"Filler\n Text":     "",
	} {
		if got, _ := Specified("content", value); got != want {
			t.Errorf("%q is %q, want %q", value, got, want)
		}
	}
}

func TestFlexFactors(t *testing.T) {
	var c Computed
	c.FlexStyle.Apply("flex", "30% 2.34e6 6.78e8", c.Size, 16, c.viewport, Specified)
	if c.Grow != 2340000 || c.Shrink != 678000000 || c.Basis.CSS() != "30%" {
		t.Fatalf("basis-first shorthand gave %+v", c.FlexStyle)
	}
	if got, _ := ReadStyle("-webkit-flex: 3px 1 2").Get("flex"); got != "1 2 3px" {
		t.Errorf("legacy flex shorthand = %q", got)
	}
}

func TestInvalidGapShorthand(t *testing.T) {
	for _, v := range []string{"10px 1px 5px", "10px / 5px", "10px -5px"} {
		if _, ok := longhands("gap", v); ok {
			t.Errorf("expanded invalid gap %q", v)
		}
	}
}

// The attributes of a table draw lines around it and its cells, which any rule
// overrides.
func TestTableBorderAttributes(t *testing.T) {
	for _, c := range []struct{ attributes, table, cell string }{
		{``, "0  0 ", "0  0 "},
		{`border=0`, "0  0 ", "0  0 "},
		{`border`, "1 outset 1 outset", "1 inset 1 inset"},
		{`border=5`, "5 outset 5 outset", "1 inset 1 inset"},
		{`border=1 rules=rows`, "1 outset 1 outset", "0  0 "},
		{`border=1 rules=none`, "1 outset 1 outset", "0  0 "},
		{`rules=all`, "0 hidden 0 hidden", "1 solid 1 solid"},
		{`border=1 class=x`, "2 solid 2 solid", "3 solid 1 inset"},
	} {
		page, err := html.Parse([]byte(`<!doctype html><style>.x {border: 2px solid} .x td {border-top: 3px solid; border-color: red}</style><table ` + c.attributes + `><tr><td>a</table>`))
		if err != nil {
			t.Fatal(err)
		}
		all := Compute(page.DOM)
		for n := range page.DOM.Descendants() {
			want := map[string]string{"table": c.table, "td": c.cell}[n.Data]
			if n.Data == "tr" && c.attributes == "border=1 rules=rows" {
				want = "1 solid 0 "
			}
			if want == "" {
				continue
			}
			w, b := all[n].Borders.Widths(), all[n].Borders
			if got := fmt.Sprint(w[0], " ", b[0].Style, " ", w[3], " ", b[3].Style); got != want {
				t.Errorf("%s: %s has %q, not %q", c.attributes, n.Data, got, want)
			}
		}
	}
}

// A hairline is as thin as a line can be drawn, for every kind of line.
func TestHairline(t *testing.T) {
	page, err := html.Parse([]byte(`<!doctype html><p style="border: hairline solid; outline: hairline solid; column-rule: hairline solid">a`))
	if err != nil {
		t.Fatal(err)
	}
	all := Compute(page.DOM)
	for n := range page.DOM.Descendants() {
		if n.Data != "p" {
			continue
		}
		if c := all[n]; c.Borders.Widths() != [4]int{1, 1, 1, 1} || c.Outline.Width != 1 || c.ColumnRule.Width() != 1 {
			t.Errorf("border %v, outline %v, rule %v", c.Borders.Widths(), c.Outline.Width, c.ColumnRule.Width())
		}
	}
}
