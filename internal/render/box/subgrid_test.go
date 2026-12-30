package box_test

import (
	"image"
	"testing"
)

const subgridCSS = `<style>*{margin:0;padding:0;font:10px/1 monospace}</style>`

// Cards that share the rows of the grid around them line up their parts.
func TestSubgridRows(t *testing.T) {
	card := func(a, b string) string {
		return `<div style="display:grid;grid-template-rows:subgrid;grid-row:span 2;padding:5px"><div id=` + a + ` style="height:20px"></div><div id=` + b + ` style="height:30px"></div></div>`
	}
	_, g := lay(t, subgridCSS+`<div id=grid style="display:grid;grid-template-columns:100px 100px;row-gap:10px">`+card("a", "b")+
		`<div style="display:grid;grid-template-rows:subgrid;grid-row:span 2;padding:5px"><div id=c style="height:40px"></div><div id=d></div></div></div>`, 600)
	expect(t, g, map[string]image.Rectangle{
		"a": image.Rect(5, 5, 95, 25), "b": image.Rect(5, 55, 95, 85),
		"c": image.Rect(105, 5, 195, 45), "d": image.Rect(105, 55, 195, 85),
		"grid": image.Rect(0, 0, 600, 90),
	})
}

// What is in a subgrid, or in one inside it, sizes the columns around it, with
// room for the edges of each.
func TestSubgridColumns(t *testing.T) {
	inner := `<div id=a style="width:40px"></div><div id=b style="width:60px"></div>`
	for name, c := range map[string]struct {
		body string
		a, b int // where they start
		wide int // the grid
	}{
		"one":     {`<div style="display:grid;grid-template-columns:subgrid;grid-column:span 2;padding:0 7px 0 3px">` + inner + `</div>`, 3, 53, 120},
		"nested":  {`<div style="display:grid;grid-template-columns:subgrid;grid-column:span 2;padding:0 7px 0 3px"><div style="display:grid;grid-template-columns:subgrid;grid-column:span 2;margin-left:5px">` + inner + `</div></div>`, 8, 58, 125},
		"clipped": {`<div style="display:grid;grid-template-columns:subgrid;grid-column:span 2;overflow:hidden">` + inner + `</div>`, 0, 50, 110},
	} {
		_, g := lay(t, subgridCSS+`<div id=grid style="display:inline-grid;grid-template-columns:auto auto;gap:10px">`+c.body+`</div>`, 600)
		if a, b, wide := g["a"].Bounds.Min.X, g["b"].Bounds.Min.X, g["grid"].Bounds.Dx(); a != c.a || b != c.b || wide != c.wide {
			t.Errorf("%s: at %d and %d in %d, want %d and %d in %d", name, a, b, wide, c.a, c.b, c.wide)
		}
	}
}

// A subgrid with a gap of its own centres it on that of the grid around it.
func TestSubgridGap(t *testing.T) {
	for gap, want := range map[string][2]image.Rectangle{
		"":                {image.Rect(0, 0, 100, 10), image.Rect(120, 0, 220, 10)},
		"column-gap:40px": {image.Rect(0, 0, 90, 10), image.Rect(130, 0, 220, 10)},
		"column-gap:0":    {image.Rect(0, 0, 110, 10), image.Rect(110, 0, 220, 10)},
	} {
		_, g := lay(t, subgridCSS+`<div style="display:grid;grid-template-columns:100px 100px;column-gap:20px"><div style="display:grid;grid-template-columns:subgrid;grid-column:span 2;`+gap+`"><p id=a>a</p><p id=b>b</p></div></div>`, 600)
		if a, b := g["a"].Bounds, g["b"].Bounds; a != want[0] || b != want[1] {
			t.Errorf("%q: %v and %v, want %v", gap, a, b, want)
		}
	}
}

// Items can use the lines and areas of the grid around a subgrid as well as
// its own, and never leave it.
func TestSubgridLines(t *testing.T) {
	for column, want := range map[string][2]int{
		"mid":        {100, 200},
		"own":        {100, 200},
		"main":       {100, 300},
		"1 / -1":     {0, 300},
		"3 / span 5": {200, 300},
		"9":          {200, 300},
		"span 9":     {0, 300},
		"-1":         {200, 300},
	} {
		_, g := lay(t, subgridCSS+`<div style="display:grid;grid-template:'x x main main' / 100px 100px [mid] 100px 100px"><div style="display:grid;grid-template-columns:subgrid [] [own];grid-column:2 / 5"><p id=a style="grid-column:`+column+`">a</p></div></div>`, 600)
		if r := g["a"].Bounds; r.Min.X != 100+want[0] || r.Max.X != 100+want[1] {
			t.Errorf("%s: %v, want %v", column, r, want)
		}
	}
}

// Without a grid to share, subgrid is the same as none.
func TestSubgridAlone(t *testing.T) {
	for _, c := range []struct{ around, own string }{
		{"display:block", ""}, {"display:flex", ""},
		{"display:grid;grid-template-columns:100px 100px", "contain:layout"},
		{"display:grid;grid-template-columns:100px 100px", "contain:paint"},
		{"display:grid;grid-template-columns:100px 100px", "position:absolute"},
	} {
		_, g := lay(t, subgridCSS+`<div style="`+c.around+`"><div style="display:grid;grid-template-columns:subgrid;grid-column:span 2;`+c.own+`"><p id=a>a</p><p id=b>b</p></div></div>`, 600)
		if a, b := g["a"].Bounds, g["b"].Bounds; a.Min.X != b.Min.X || b.Min.Y != 10 {
			t.Errorf("%s: %v and %v are not one column", c, a, b)
		}
	}
}

// Text in a subgrid shares a baseline with that in the rows around it.
func TestSubgridBaseline(t *testing.T) {
	_, g := lay(t, subgridCSS+`<div style="display:grid;grid-template-columns:50px 50px;align-items:baseline"><p id=a style="grid-row:2;font-size:30px">A</p><div style="display:grid;grid-template-rows:subgrid;grid-row:1/3;grid-column:2;place-items:inherit"><p id=b style="grid-row:2">B</p></div></div>`, 200)
	expect(t, g, map[string]image.Rectangle{"a": image.Rect(0, 0, 50, 30), "b": image.Rect(50, 18, 100, 28)})
}

// A subgrid without a place in a grid-lanes container asks every track for
// what its items need, and takes the shortest.
func TestSubgridInGridLanes(t *testing.T) {
	_, g := lay(t, subgridCSS+`<div id=grid style="display:inline-grid-lanes;vertical-align:top;fit-tolerance:0;grid-template-columns:repeat(3,auto)"><div style="height:30px"></div><div id=s style="display:grid;grid-template-columns:subgrid;grid-column:span 2;padding-left:10px"><div id=a style="width:20px;height:5px"></div><div id=b style="width:40px;height:5px"></div></div></div>`, 600)
	expect(t, g, map[string]image.Rectangle{
		"grid": image.Rect(0, 0, 150, 30), "s": image.Rect(50, 0, 150, 5),
		"a": image.Rect(60, 0, 80, 5), "b": image.Rect(100, 0, 140, 5),
	})
}

// A grid-lanes container can use the columns around it to pack its items.
func TestGridLanesSubgrid(t *testing.T) {
	_, g := lay(t, subgridCSS+`<div style="display:grid;grid-template-columns:50px 100px 150px"><div style="display:grid-lanes;fit-tolerance:0;grid-template-columns:subgrid;grid-column:2/4"><div id=a style="height:30px"></div><div id=b style="height:10px"></div><div id=c style="height:10px"></div></div></div>`, 600)
	expect(t, g, map[string]image.Rectangle{
		"a": image.Rect(50, 0, 150, 30), "b": image.Rect(150, 0, 300, 10), "c": image.Rect(150, 10, 300, 20),
	})
}

// Sizes far beyond any page are laid out without a fault.
func TestSubgridExtremes(t *testing.T) {
	for _, style := range []string{"gap:1e9px", "padding:1e9px", "margin:-1e9px", "grid-column:span 100000", "grid-column:-9999 / 9999", "grid-template-columns:subgrid repeat(100000,[a])"} {
		for _, display := range []string{"grid", "grid-lanes"} {
			lay(t, subgridCSS+`<div style="display:`+display+`;grid-template-columns:repeat(3,auto)"><div style="display:grid;grid-template:subgrid/subgrid;`+style+`"><div style="display:`+display+`;grid-template-columns:subgrid;`+style+`"><p>a</p><p>b</p></div></div></div>`, 600)
		}
	}
}

// A subgrid can run the other way to the grid around it, and still uses the
// same columns.
func TestSubgridDirections(t *testing.T) {
	for _, c := range []struct {
		around, own string
		a, b        image.Rectangle
	}{
		{"ltr", "ltr", image.Rect(5, 0, 50, 10), image.Rect(50, 0, 150, 10)},
		{"rtl", "rtl", image.Rect(250, 0, 300, 10), image.Rect(155, 0, 250, 10)},
		{"ltr", "rtl", image.Rect(50, 0, 150, 10), image.Rect(5, 0, 50, 10)},
		{"rtl", "ltr", image.Rect(155, 0, 250, 10), image.Rect(250, 0, 300, 10)},
	} {
		_, g := lay(t, subgridCSS+`<div style="display:grid;width:300px;direction:`+c.around+`;grid-template-columns:50px 100px 150px"><div style="display:grid;grid-template-columns:subgrid;grid-column:1/3;padding-left:5px;direction:`+c.own+`"><p id=a>a</p><p id=b>b</p></div></div>`, 600)
		if a, b := g["a"].Bounds, g["b"].Bounds; a != c.a || b != c.b {
			t.Errorf("%s in %s: %v and %v, want %v and %v", c.own, c.around, a, b, c.a, c.b)
		}
	}
}

// A subgrid of rows can cross a vertical one that shares its own columns.
func TestSubgridAcrossVerticalSubgrid(t *testing.T) {
	for _, display := range []string{"grid", "grid-lanes"} {
		for _, outer := range []string{"vertical-lr", "vertical-rl"} {
			for _, item := range []string{"A B", `<p id=a style="grid-row:2/span 2;height:100px">A B</p>`} {
				_, g := lay(t, subgridCSS+`<div style="display:`+display+`;grid-template-rows:repeat(5,auto)">
<div style="display:grid;writing-mode:`+outer+`;grid-template-columns:subgrid;grid-column:2/span 5">
<div style="display:grid;writing-mode:horizontal-tb;grid-template-rows:subgrid;grid-row:2/span 5">`+item+`</div></div></div>`, 600)
				if a, ok := g["a"]; ok && a.Bounds.Dy() != 100 {
					t.Errorf("%s in %s: %v", outer, display, a.Bounds)
				}
			}
		}
	}
}

func TestSubgridOrthogonalTracks(t *testing.T) {
	_, g := lay(t, subgridCSS+`<style>
 main{display:grid;grid:50px 70px / 40px 80px}
 section{display:grid;grid-area:1/1/3/3;writing-mode:vertical-rl;grid:subgrid / subgrid}
 div{grid-row:1;grid-column:2}
 </style><main><section id=sub><div id=item></div></section></main>`, 400)
	expect(t, g, map[string]image.Rectangle{"sub": image.Rect(0, 0, 120, 120), "item": image.Rect(40, 50, 120, 120)})
}

func TestSubgridVerticalInlineDirection(t *testing.T) {
	_, g := lay(t, subgridCSS+`<style>
 main{display:grid;grid:50px 70px / 40px}
 section{display:grid;grid-row:span 2;writing-mode:vertical-lr;direction:rtl;grid:40px / subgrid}
 div{grid-column:1}
 </style><main><section><div id=item></div></section></main>`, 400)
	expect(t, g, map[string]image.Rectangle{"item": image.Rect(0, 50, 40, 120)})
}

func TestSubgridColumnBaseline(t *testing.T) {
	_, g := lay(t, subgridCSS+`<style>
 main{display:grid;grid:40px 40px / 100px}
 section{display:grid;grid-template-columns:subgrid;padding-left:10px}
 div{writing-mode:vertical-lr;justify-self:baseline;width:20px}
 #outer{margin-left:30px}
 </style><main><section><div id=inner></div></section><div id=outer></div></main>`, 300)
	expect(t, g, map[string]image.Rectangle{"inner": image.Rect(30, 0, 50, 40), "outer": image.Rect(30, 40, 50, 80)})
}
