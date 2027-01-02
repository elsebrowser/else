package layout

import (
	"cmp"
	"fmt"
	"image"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/render/raster"
)

func hoverPage(t testing.TB, css, body string) (*Prepared, *paint.List) {
	t.Helper()
	p := movingPrepared(t, css, body)
	p.Scripted, p.StickyLayers = true, true
	list, err := p.LayoutViewport(400, 300, 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Forget)
	return p, list
}

// Only the rows that the pointer leaves and enters are painted again, so a
// longer list must not take more work. Allocations stand for the work here, as
// they don't vary from one machine to another.
func TestHoverWorkIsLocal(t *testing.T) {
	work := func(rows int) float64 {
		p, list := hoverPage(t, hoverRowsCSS, hoverRows(rows))
		i := 0
		return testing.AllocsPerRun(20, func() {
			i++
			at := image.Pt(100, 20+40*(i%7))
			next, err := p.Advance(float64(i), p.Point(list, Pointer{Page: at, Fixed: at}), 400, 300, 1)
			if err != nil || next == nil {
				t.Fatal("no frame", err)
			}
			list = next
		})
	}
	if short, long := work(50), work(2000); long > short+50 {
		t.Errorf("hovering made %.0f allocations with 50 rows and %.0f with 2000", short, long)
	}
}

// However little of a page is painted again, the frame has to be the one that
// painting all of it gives, as do the areas that are found to have changed.
func TestHoverMatchesFullPaint(t *testing.T) {
	block := func(s string) string { return strings.Repeat(s, 6) }
	// What is usual under a pointer must not take painting the page in full.
	usual := []string{"rows", "links", "child", "own button", "border", "shadow", "before", "marker", "nested", "link in td", "clipped", "sticky", "grid", "absolute"}
	for name, tt := range map[string][2]string{
		"rows":        {hoverRowsCSS, hoverRows(12)},
		"links":       {`a{color:blue}a:hover{color:red;text-decoration:underline}`, block(`<p>Some <a href=x>linked <b>words</b></a> and more <a href=y>here</a></p>`)},
		"child":       {`.r:hover span{color:red;background:yellow}`, block(`<div class=r>one <span>two</span><i>three</i></div>`)},
		"button":      {`button:hover{background:#9a3324;color:white}`, block(`<button>go</button> text `)},
		"own button":  {`button{background:#eee;border:1px solid red;border-radius:4px;color:black}button:hover{background:#9a3324;color:white}`, block(`<button>go</button> text `)},
		"border":      {`p{border:3px solid red}p:hover{border-color:blue;color:green}`, block(`<p>x</p>`)},
		"shadow":      {`p:hover{box-shadow:0 2px 9px red;text-shadow:1px 1px red}`, block(`<p>x y</p>`)},
		"before":      {`p::before{content:"a";color:blue}p:hover::before{color:red;background:pink}`, block(`<p>x</p>`)},
		"marker":      {`li:hover{color:red}`, `<ul>` + block(`<li>x</li>`) + `</ul>`},
		"counter":     {`li:hover{color:red}`, `<ol>` + block(`<li>x</li>`) + `</ol>`},
		"atom":        {`p:hover{color:red}b{display:inline-block;background:#eee}`, block(`<p>x <b>y <u>z</u></b> w</p>`)},
		"atom itself": {`b:hover{color:red;background:pink}b{display:inline-block}`, block(`<p>x <b>y</b> w <b>v</b></p>`)},
		"nested":      {`div:hover{background:#eee}p:hover{background:pink}`, block(`<div>a<p>b</p>c</div>`)},
		"rows of td":  {`tr:hover{background:pink}td:hover{color:red}`, `<table>` + block(`<tr><td>x<td>y</tr>`) + `</table>`},
		"collapsed":   {`td{border:1px solid red}td:hover{background:pink;color:blue}table{border-collapse:collapse}`, `<table>` + block(`<tr><td>x<td><a href=x>y</a></tr>`) + `</table>`},
		"link in td":  {`a:hover{color:red;background:pink}`, `<table>` + block(`<tr><td>x<td><a href=x>y</a></tr>`) + `</table>`},
		"faded":       {`div{opacity:.5}p:hover{background:pink}`, `<div>` + block(`<p>x</p>`) + `</div>`},
		"fading":      {`p:hover{opacity:.5}`, block(`<p>x</p>`)},
		"blend":       {`p{mix-blend-mode:multiply}p:hover{background:pink}`, block(`<p>x</p>`)},
		"turned":      {`div{transform:rotate(3deg)}p:hover{background:pink}`, `<div>` + block(`<p>x</p>`) + `</div>`},
		"deep":        {`div{transform-style:preserve-3d;transform:rotateY(9deg)}p{transform:translateZ(3px)}p:hover{background:pink}`, `<div>` + block(`<p>x</p>`) + `</div>`},
		"clipped":     {`div{overflow:hidden;height:90px;border-radius:9px}p:hover{background:pink}`, `<div>` + block(`<p>x</p>`) + `</div>`},
		"corners":     {`p{overflow:hidden}p:hover{border-radius:9px;background:pink}b{background:red;display:block}`, block(`<p><b>x</b></p>`)},
		"scrolls":     {`div{overflow:auto;height:90px}p:hover,div:hover{background:pink}`, `<div>` + block(`<p>x</p>`) + `</div>`},
		"sticky":      {`header{position:sticky;top:0;background:#eee}a:hover{background:pink;color:red}`, `<header><a href=x>top</a></header>` + strings.Repeat(`<p><a href=y>x</a></p>`, 30)},
		"fixed":       {`header{position:fixed;top:0;background:#eee}a:hover{background:pink;color:red}`, `<header><a href=x>top</a></header>` + strings.Repeat(`<p><a href=y>x</a></p>`, 30)},
		"z-index":     {`p{position:relative}p:nth-child(2n){z-index:-1}p:nth-child(3n){z-index:2}p:hover{background:pink}`, block(`<p>x</p>`)},
		"inline z":    {`a{position:relative;z-index:1}a:hover{background:pink}`, block(`<p>x <a href=x>some words to point at</a> z</p>`)},
		"absolute":    {`p{position:relative}p:hover b{background:pink}b{position:absolute;right:0}`, block(`<p>x<b>y</b></p>`)},
		"float":       {`b{float:left}p:hover b{background:pink}`, block(`<p>x<b>y</b></p>`)},
		"outline":     {`p:hover{outline:2px solid red;background:pink}`, block(`<p>x</p>`)},
		"outlined":    {`p{outline:2px solid}p:hover{color:red}`, block(`<p>x</p>`)},
		"first line":  {`p::first-line{color:green}p:hover{color:red;background:pink}`, block(`<p>x <b>y</b><br>z</p>`)},
		"letter":      {`p::first-letter{color:green}p:hover{color:red}`, block(`<p>xyz</p>`)},
		"columns":     {`div{columns:2}p:hover{background:pink}`, `<div>` + block(`<p>some words to go over more than a single line of the column</p>`) + `</div>`},
		"contents":    {`div{display:contents}div:hover{color:red}`, block(`<div>x<p>y</p></div>`)},
		"body":        {`body:hover{background:pink}`, block(`<p>x</p>`)},
		"clip text":   {`p{background:linear-gradient(red,blue);background-clip:text;color:transparent}b:hover{color:red}`, block(`<p>x<b>y</b></p>`)},
		"gradient":    {`p:hover{background:linear-gradient(red,blue)}`, block(`<p>x</p>`)},
		"cursor":      {`p:hover{cursor:pointer;color:red}`, block(`<p>x</p>`)},
		"hidden":      {`p:hover b{visibility:hidden}`, block(`<p>x<b>y</b></p>`)},
		"taller":      {`p:hover{padding:9px}`, block(`<p>x</p>`)},
		"grid":        {`div{display:grid;grid-template-columns:1fr 1fr}p:hover{background:pink}p{order:1}p:nth-child(3){order:0}`, `<div>` + block(`<p>x</p>`) + `</div>`},
		"svg":         {`p:hover{color:red}`, block(`<p>x<svg width=9 height=9 fill=currentColor><rect width=9 height=9 /></svg></p>`)},
		"disclosure":  {`summary:hover{background:pink;color:red}`, block(`<details open><summary>x</summary>y</details>`)},
		"zoomed":      {`div{zoom:1.5}p:hover{background:pink}`, `<div>` + block(`<p>x</p>`) + `</div>`},
		"filtered":    {`div{backdrop-filter:blur(3px)}p:hover{background:pink}`, `<div>` + block(`<p>x</p>`) + `</div>`},
	} {
		t.Run(name, func(t *testing.T) {
			p, list := hoverPage(t, tt[0], tt[1])
			changed, apart := 0, 0
			// Cross each part of the page, and leave it, more than once.
			for i := range 400 {
				at := Pointer{Page: image.Pt(5+(i*53)%390, (i*37)%300), Away: i%13 == 12}
				at.Fixed = at.Page
				next, err := p.Advance(float64(i+1), p.Point(list, at), 400, 300, 1)
				if err != nil {
					t.Fatal(err)
				}
				if next == nil {
					continue
				}
				changed++
				if _, ok := next.Edits(list); ok {
					apart++
				}
				if changed%5 != 0 {
					// Let what is painted apart build up before comparing.
					list = next
					continue
				}
				full := p.draw(p.kept.laid, p.Styles, 300)
				if diff := unlike(next, full); diff != "" {
					t.Fatalf("step %d: %s differ from painting the page in full", i, diff)
				}
				// A group has to be one and the same for all that is in it, which
				// only shows in the pixels.
				if !slices.Equal(pixels(t, next), pixels(t, full)) {
					t.Fatalf("step %d: the pixels differ from painting the page in full", i)
				}
				got, want := areas(list, next), areas(list, full)
				if !reflect.DeepEqual(got, want) {
					t.Fatalf("step %d: changed areas %v, want %v", i, got, want)
				}
				list = full
			}
			if changed == 0 {
				t.Error("nothing changed under the pointer")
			}
			if slices.Contains(usual, name) && apart < changed*9/10 {
				t.Errorf("painted only what changed in %d of %d frames", apart, changed)
			}
		})
	}
}

func pixels(t *testing.T, list *paint.List) []uint8 {
	t.Helper()
	img, err := raster.Paint(list, list.Bounds.Intersect(image.Rect(0, 0, 400, 300)), 1)
	if err != nil {
		t.Fatal(err)
	}
	return img.Image.Pix
}

// areas are those that changed, in the same order however they were found.
func areas(old, now *paint.List) []image.Rectangle {
	out := raster.Changed(old, now)
	slices.SortFunc(out, func(a, b image.Rectangle) int {
		return cmp.Or(cmp.Compare(a.Min.Y, b.Min.Y), cmp.Compare(a.Min.X, b.Min.X))
	})
	return out
}

func unlike(a, b *paint.List) string {
	if (a == nil) != (b == nil) {
		return "layers"
	}
	if a == nil {
		return ""
	}
	for _, part := range []struct {
		name string
		a, b any
	}{
		{"commands", a.Commands, b.Commands}, {"links", a.Links, b.Links}, {"cursors", a.Cursors, b.Cursors},
		{"hits", a.Hits, b.Hits}, {"boxes", a.Boxes, b.Boxes},
		{"bounds", fmt.Sprint(a.Bounds, a.Zoom, a.Dark, a.CanvasColor, a.ScrollDependent), fmt.Sprint(b.Bounds, b.Zoom, b.Dark, b.CanvasColor, b.ScrollDependent)},
	} {
		if x, y := reflect.ValueOf(part.a), reflect.ValueOf(part.b); x.Kind() == reflect.Slice && x.Len() == 0 && y.Len() == 0 {
			continue
		}
		if !reflect.DeepEqual(part.a, part.b) {
			return part.name
		}
	}
	if diff := unlike(a.Fixed, b.Fixed); diff != "" {
		return "fixed " + diff
	}
	return unlike(a.Backdrop, b.Backdrop)
}
