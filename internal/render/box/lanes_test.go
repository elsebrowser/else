package box_test

import (
	"image"
	"testing"

	"github.com/elsebrowser/else/internal/render/box"
)

// laneBoxes is five items of different heights for a grid-lanes container.
const laneBoxes = `<div id=a style="height:30px"></div><div id=b style="height:50px"></div><div id=c style="height:20px"></div><div id=d style="height:40px"></div><div id=e style="height:10px"></div>`

// Each item goes in the column that is shortest so far.
func TestGridLanesPackColumns(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div id=grid style="display:grid-lanes;fit-tolerance:0;width:320px;gap:10px;grid-template-columns:repeat(3,100px)">`+laneBoxes+`</div>`, 600)
	expect(t, g, map[string]image.Rectangle{
		"a": image.Rect(0, 0, 100, 30), "b": image.Rect(110, 0, 210, 50), "c": image.Rect(220, 0, 320, 20),
		"d": image.Rect(220, 30, 320, 70), "e": image.Rect(0, 40, 100, 50),
		"grid": image.Rect(0, 0, 320, 70),
	})
}

// Columns within the tolerance of the shortest are as good as it, so items
// keep to their order. That is 1em unless it is set.
func TestGridLanesTolerance(t *testing.T) {
	for _, c := range []struct {
		style string
		want  image.Rectangle // of d
	}{
		{"fit-tolerance:0", image.Rect(200, 20, 300, 60)},
		{"font-size:10px", image.Rect(0, 30, 100, 70)},
		{"font-size:9px", image.Rect(200, 20, 300, 60)},
		{"fit-tolerance:5%", image.Rect(0, 30, 100, 70)},
		{"fit-tolerance:infinite", image.Rect(0, 30, 100, 70)},
	} {
		_, g := lay(t, `<body style="margin:0"><div style="display:grid-lanes;width:300px;grid-template-columns:repeat(3,100px);`+c.style+`">`+laneBoxes+`</div>`, 600)
		if got := g["d"].Bounds; got != c.want {
			t.Errorf("%s: %v, want %v", c.style, got, c.want)
		}
	}
}

// With only a row template the lanes are rows, and an item that spans several
// starts after the longest. The container is as wide as they are.
func TestGridLanesPackRows(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div id=grid style="display:inline-grid-lanes;fit-tolerance:0;vertical-align:top;gap:10px;grid-template-rows:40px 40px"><div id=a style="width:30px"></div><div id=b style="width:50px"></div><div id=c style="width:20px"></div><div id=d style="width:40px;grid-row:span 2"></div></div>`, 600)
	expect(t, g, map[string]image.Rectangle{
		"a": image.Rect(0, 0, 30, 40), "b": image.Rect(0, 50, 50, 90),
		"c": image.Rect(40, 0, 60, 40), "d": image.Rect(70, 0, 110, 90),
		"grid": image.Rect(0, 0, 110, 90),
	})
}

// Dense packing puts an item back in a space that an earlier one skipped.
func TestGridLanesDense(t *testing.T) {
	items := `<div id=a style="height:50px"></div><div id=wide style="grid-column:span 2;height:20px"></div><div id=small style="height:30px"></div></div>`
	for mode, want := range map[string]image.Rectangle{"normal": image.Rect(0, 70, 100, 100), "dense": image.Rect(100, 0, 200, 30)} {
		_, g := lay(t, `<body style="margin:0"><div style="display:grid-lanes;width:200px;grid-template-columns:100px 100px;grid-lanes-pack:`+mode+`">`+items, 600)
		if got := g["small"].Bounds; got != want {
			t.Errorf("%s: %v, want %v", mode, got, want)
		}
	}
}

// The lanes can be filled from the bottom, or from the last to the first.
func TestGridLanesReversed(t *testing.T) {
	for direction, want := range map[string]map[string]image.Rectangle{
		"column fill-reverse":  {"a": image.Rect(0, 70, 100, 100), "b": image.Rect(100, 50, 200, 100), "c": image.Rect(0, 50, 100, 70)},
		"column track-reverse": {"a": image.Rect(100, 0, 200, 30), "b": image.Rect(0, 0, 100, 50), "c": image.Rect(100, 30, 200, 50)},
	} {
		_, g := lay(t, `<body style="margin:0"><div style="display:grid-lanes;width:200px;height:100px;grid-template-columns:100px 100px;grid-lanes-direction:`+direction+`">`+laneBoxes+`</div>`, 600)
		expect(t, g, want)
	}
}

// The last item of a column is aligned in the space left under it.
func TestGridLanesAlign(t *testing.T) {
	_, g := lay(t, `<body style="margin:0"><div style="display:grid-lanes;width:300px;height:100px;grid-template-columns:repeat(3,100px)"><div id=tall style="height:80px"></div><div id=fills style="align-self:stretch"></div><div id=low style="align-self:end;height:10px"></div></div>`, 600)
	expect(t, g, map[string]image.Rectangle{
		"fills": image.Rect(100, 0, 200, 100), "low": image.Rect(200, 90, 300, 100),
	})
}

// A repetition of automatic columns is as wide as the widest item, and those
// that auto-fit leaves empty are dropped.
func TestGridLanesRepeatContent(t *testing.T) {
	for repeat, want := range map[string]image.Rectangle{
		"auto-fill": image.Rect(100, 0, 200, 10),
		"auto-fit":  image.Rect(200, 0, 400, 10),
	} {
		_, g := lay(t, `<body style="margin:0"><div style="display:grid-lanes;width:400px;grid-template-columns:repeat(`+repeat+`,auto)"><div style="height:10px"><div style="width:100px"></div></div><div id=b style="height:10px"></div></div>`, 600)
		if got := g["b"].Bounds; got != want {
			t.Errorf("%s: %v, want %v", repeat, got, want)
		}
	}
}

// Sizes and spans at the limits still find a place, however they are packed.
func TestGridLanesExtremes(t *testing.T) {
	for _, way := range []string{"column", "row", "column fill-reverse track-reverse", "row fill-reverse track-reverse"} {
		for _, tolerance := range []string{"0", "infinite", "99999999px"} {
			for _, tracks := range []string{"none", "repeat(auto-fit,auto)", "repeat(auto-fill,1px)", "0px 0px 1fr"} {
				items := ""
				for _, s := range []string{"", "width:9999999999px;height:9999999999px", "margin:-9999999px", "grid-area:span 9999/span 9999", "grid-area:-99/-99", "width:9999999px;height:9999999px", "height:100%;width:100%", "position:absolute;grid-area:2/2"} {
					items += `<div style="` + s + `">x</div>`
				}
				lay(t, `<body><div style="display:grid-lanes;grid-lanes-pack:dense;gap:9999999px;grid-lanes-direction:`+way+`;fit-tolerance:`+tolerance+`;grid-template:`+tracks+`/`+tracks+`">`+items+items+`</div><div style="display:inline-grid-lanes"></div>`, 600)
			}
		}
	}
}

// The lanes of a right-to-left container start from its right, whichever way
// they run, and so do the lines and alignment of its items.
func TestGridLanesRightToLeft(t *testing.T) {
	lay := func(style, items string) map[string]box.Geometry {
		_, g := lay(t, `<body style="margin:0"><div style="display:grid-lanes;position:relative;direction:rtl;fit-tolerance:0;width:300px;`+style+`">`+items+`</div>`, 600)
		return g
	}
	expect(t, lay("grid-template-columns:50px 100px;gap:10px", `<div id=a style="height:30px"></div><div id=b style="height:10px;width:20px;margin-right:5px"></div><div id=c style="height:10px;width:20px;justify-self:end"></div><div id=d style="height:10px;width:20px;justify-self:left"></div><div id=e style="position:absolute;grid-column:1/2;left:0;top:0;width:5px;height:5px"></div>`), map[string]image.Rectangle{
		"a": image.Rect(250, 0, 300, 30), "b": image.Rect(215, 0, 235, 10),
		"c": image.Rect(140, 20, 160, 30), "d": image.Rect(250, 40, 270, 50), "e": image.Rect(250, 0, 255, 5),
	})
	expect(t, lay("grid-template-rows:20px 20px;column-gap:10px", `<div id=a style="width:30px"></div><div id=b style="width:50px"></div><div id=c style="width:20px;margin-left:5px"></div>`), map[string]image.Rectangle{
		"a": image.Rect(270, 0, 300, 20), "b": image.Rect(250, 20, 300, 40), "c": image.Rect(240, 0, 260, 20),
	})
	expect(t, lay("grid-template-columns:50px 50px;justify-content:left", `<div id=a style="height:9px"></div>`), map[string]image.Rectangle{"a": image.Rect(50, 0, 100, 9)})
	expect(t, lay("grid-template-columns:50px 100px;grid-lanes-direction:column track-reverse", `<div id=a style="height:9px"></div>`), map[string]image.Rectangle{"a": image.Rect(150, 0, 250, 9)})
	for margin, want := range map[string]int{"margin:auto": 215, "margin-left:auto": 230, "margin-right:auto": 200} {
		for _, display := range []string{"", "display:grid;"} {
			if got := lay(display+"grid-template-columns:100px", `<div id=a style="width:70px;height:9px;`+margin+`"></div>`)["a"].Bounds.Min.X; got != want {
				t.Errorf("%s%s: at %d, want %d", display, margin, got, want)
			}
		}
	}
	// A subgrid that runs the other way still uses the same columns.
	expect(t, lay("grid-template-columns:50px 100px 150px", `<div style="display:grid-lanes;direction:ltr;grid-template-columns:subgrid;grid-column:1/3"><div id=a style="height:9px"></div><div id=b style="height:9px"></div></div>`), map[string]image.Rectangle{
		"a": image.Rect(150, 0, 250, 9), "b": image.Rect(250, 0, 300, 9),
	})
}
