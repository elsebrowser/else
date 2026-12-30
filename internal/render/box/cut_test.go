package box_test

import (
	"fmt"
	"image"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/render/layout"
)

// Boxes, and those side by side in them, are cut where a column ends.
func TestCutBetweenColumns(t *testing.T) {
	const two = `<div id=u style="width:220px;column-count:2;column-gap:20px;`
	tall := func(id, css string, h int) string {
		return fmt.Sprintf(`<div id=%s style="height:%dpx;%s"></div>`, id, h, css)
	}
	rect := image.Rect
	for _, tc := range []struct {
		name, markup string
		want         map[string]image.Rectangle
	}{
		{"one box", two + `">` + tall("a", "", 100) + `</div>`, map[string]image.Rectangle{
			"u": rect(0, 0, 220, 50), "a": rect(0, 0, 220, 50)}},
		{"box after another", two + `height:50px;column-fill:auto">` + tall("a", "", 30) + tall("b", "width:40px", 40) + tall("c", "", 10) + `</div>`, map[string]image.Rectangle{
			"b": rect(0, 0, 160, 50), "c": rect(120, 20, 220, 30)}},
		{"padding stays whole", two + `"><div id=a style="padding:25px 0"><div style="height:50px;contain:size"></div></div></div>`, map[string]image.Rectangle{
			"u": rect(0, 0, 220, 100)}},
		{"flex row", two + `"><div style="display:flex">` + tall("a", "width:30px", 100) + tall("b", "width:30px", 20) + `</div></div>`, map[string]image.Rectangle{
			"u": rect(0, 0, 220, 50), "a": rect(0, 0, 150, 50), "b": rect(30, 0, 60, 20)}},
		{"flex column", two + `"><div style="display:flex;flex-direction:column">` + tall("a", "", 40) + tall("b", "", 40) + `</div></div>`, map[string]image.Rectangle{
			"u": rect(0, 0, 220, 40), "a": rect(0, 0, 100, 40), "b": rect(120, 0, 220, 40)}},
		{"grid", two + `"><div style="display:grid;grid-template-columns:50px 50px">` + tall("a", "", 40) + tall("b", "", 40) + tall("c", "", 40) + tall("d", "", 40) + `</div></div>`, map[string]image.Rectangle{
			"u": rect(0, 0, 220, 40), "b": rect(50, 0, 100, 40), "c": rect(120, 0, 170, 40), "d": rect(170, 0, 220, 40)}},
		{"table", two + `"><table style="border-spacing:0;width:100px"><tr id=a><td style="padding:0;height:30px"></td></tr><tr id=b><td style="padding:0;height:30px"></td></tr></table></div>`, map[string]image.Rectangle{
			"u": rect(0, 0, 220, 30), "a": rect(0, 0, 100, 30), "b": rect(120, 0, 220, 30)}},
		{"float that doesn't fit", two + `height:50px;column-fill:auto">` + tall("a", "", 30) + tall("b", "float:left;width:10px;contain:size", 40) + tall("c", "clear:left", 10) + `</div>`, map[string]image.Rectangle{
			"b": rect(120, 0, 130, 40), "c": rect(120, 40, 220, 50)}},
		{"what overflows", two + `height:50px;column-fill:auto"><div id=a style="height:20px">` + tall("b", "", 80) + `</div>` + tall("c", "", 10) + `</div>`, map[string]image.Rectangle{
			"a": rect(0, 0, 100, 20), "b": rect(0, 0, 220, 50), "c": rect(0, 20, 100, 30)}},
		{"positioned box", two + `height:50px;column-fill:auto"><div style="position:relative;height:20px">` + tall("b", "position:absolute;width:10px", 80) + `</div></div>`, map[string]image.Rectangle{
			"u": rect(0, 0, 220, 50), "b": rect(0, 0, 130, 50)}},
		{"right to left", two + `direction:rtl">` + tall("a", "", 40) + tall("b", "", 40) + `</div>`, map[string]image.Rectangle{
			"a": rect(120, 0, 220, 40), "b": rect(0, 0, 100, 40)}},

		{"fill auto", two + `height:80px;column-fill:auto">` + tall("a", "", 40) + tall("b", "", 40) + tall("c", "", 40) + `</div>`, map[string]image.Rectangle{
			"b": rect(0, 40, 100, 80), "c": rect(120, 0, 220, 40)}},
		{"fill auto with no height", two + `column-fill:auto">` + tall("a", "", 20) + tall("b", "", 40) + `</div>`, map[string]image.Rectangle{
			"u": rect(0, 0, 220, 60), "b": rect(0, 20, 100, 60)}},
		{"forced break", two + `">` + tall("a", "", 20) + tall("b", "break-before:column", 40) + tall("c", "", 10) + `</div>`, map[string]image.Rectangle{
			"u": rect(0, 0, 220, 50), "b": rect(120, 0, 220, 40), "c": rect(120, 40, 220, 50)}},
		{"forced break in a row", two + `"><div style="display:flex">` + tall("a", "width:10px", 20) + tall("b", "width:10px;break-after:column", 10) + `</div>` + tall("c", "", 10) + `</div>`, map[string]image.Rectangle{
			"c": rect(120, 0, 220, 10)}},
		{"break avoided", two + `height:50px;column-fill:auto">` + tall("a", "contain:size", 20) + tall("b", "contain:size", 20) + tall("c", "contain:size;break-before:avoid", 20) + `</div>`, map[string]image.Rectangle{
			"b": rect(120, 0, 220, 20), "c": rect(120, 20, 220, 40)}},
		{"page breaks ignored", two + `height:50px;column-fill:auto">` + tall("a", "page-break-after:always", 20) + tall("b", "", 20) + `</div>`, map[string]image.Rectangle{
			"b": rect(0, 20, 100, 40)}},

		{"spanner", two + `">` + tall("a", "", 40) + tall("b", "column-span:all;margin:5px 0", 10) + tall("c", "", 20) + `</div>`, map[string]image.Rectangle{
			"u": rect(0, 0, 220, 50), "a": rect(0, 0, 220, 20), "b": rect(0, 25, 220, 35), "c": rect(0, 40, 220, 50)}},
		{"spanner in a box", two + `"><div id=a>` + tall("b", "", 20) + tall("c", "column-span:all;-webkit-column-span:all", 10) + tall("d", "", 20) + `</div></div>`, map[string]image.Rectangle{
			"u": rect(0, 0, 220, 30), "c": rect(0, 10, 220, 20), "d": rect(0, 20, 220, 30)}},
		{"no spanner in another flow", two + `"><div style="display:flow-root">` + tall("a", "column-span:all", 20) + `</div></div>`, map[string]image.Rectangle{
			"a": rect(0, 0, 220, 10)}},
	} {
		checkRects(t, tc.name, plain+tc.markup, 400, tc.want)
	}
}

func TestOrphansAndWidows(t *testing.T) {
	para := func(id string, n int) string {
		return `<div id=` + id + `>` + strings.Repeat("x<br>", n-1) + `x</div>`
	}
	for _, tc := range []struct {
		css  string
		want image.Rectangle
	}{
		{"", image.Rect(120, 0, 220, 60)}, // one line would be left alone
		{"orphans:1", image.Rect(0, 0, 220, 80)},
		{"orphans:1;widows:3", image.Rect(120, 0, 220, 60)},
	} {
		checkRects(t, tc.css, plain+`<div style="width:220px;height:80px;column-count:2;column-gap:20px;column-fill:auto;`+tc.css+`"><div style="height:60px"></div>`+para("p", 3)+`</div>`, 400,
			map[string]image.Rectangle{"p": tc.want})
	}
}

func BenchmarkColumns(b *testing.B) {
	text := strings.Repeat(`<p>`+strings.Repeat("word ", 40)+`</p>`, 1500)
	for _, css := range []string{"", "height:100px"} {
		b.Run(css, func(b *testing.B) {
			for b.Loop() {
				page, err := html.Parse([]byte(plain + `<div style="columns:3;` + css + `">` + text + `</div>`))
				if err != nil {
					b.Fatal(err)
				}
				p := layout.Prepared{Page: &page}
				p.EnsureStyles(900)
				styled(&page, p.Styles, nil, 900, 0).Close()
			}
		})
	}
}

func TestAlignmentAcrossColumns(t *testing.T) {
	checkRects(t, "fragmented block", plain+`<div style="width:220px;height:50px;column-count:2;column-gap:20px;column-fill:auto">
	<div style="height:90px;align-content:end"><div id=a style="height:10px"></div></div>
	</div>`, 400, map[string]image.Rectangle{"a": image.Rect(0, 0, 100, 10)})
}

// A float that moves to the next column frees the line it was on and
// narrows the lines it lands beside, including those of later blocks.
func TestDeferredColumnFloat(t *testing.T) {
	checkRects(t, "overflow", plain+`<style>i{display:inline-block;width:20px;height:20px;vertical-align:top}</style>
	<div style="width:220px;column-count:2;column-gap:20px;height:60px;column-fill:auto;text-align:center">
	  <div style="height:120px"><div style="height:20px"></div><div style="height:0">
	    x<br><b id=flt style="float:right;width:40px;height:50px;break-inside:avoid"></b><i id=a></i><br><i id=b></i>
	    <div><i id=c></i></div>
	  </div></div>
	</div>`, 400, map[string]image.Rectangle{
		"flt": image.Rect(180, 0, 220, 50), "a": image.Rect(40, 40, 60, 60),
		"b": image.Rect(140, 0, 160, 20), "c": image.Rect(140, 20, 160, 40),
	})
}

// The float belongs to the first flex item. The second item has
// its own formatting context in both fragments.
func TestDeferredFloatInFlexItem(t *testing.T) {
	checkRects(t, "flex items", plain+`<style>i{display:inline-block;width:20px;height:20px;vertical-align:top}</style>
	<div style="width:420px;column-count:2;column-gap:20px;height:40px;column-fill:auto">
	  <div style="display:flex;flex-direction:row-reverse">
	    <div style="width:100px">x<br><b id=flt style="float:left;width:40px;height:40px;break-inside:avoid"></b><i id=a></i><br><i id=b></i><br>x</div>
	    <div style="width:100px">x<br>x<br><i id=c></i><br>x</div>
	  </div>
	</div>`, 480, map[string]image.Rectangle{
		"flt": image.Rect(320, 0, 360, 40), "a": image.Rect(100, 20, 120, 40),
		"b": image.Rect(360, 0, 380, 20), "c": image.Rect(220, 0, 240, 20),
	})
}
