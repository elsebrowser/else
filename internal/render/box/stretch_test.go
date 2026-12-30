package box_test

import "testing"

// A stretched box fills the space beside a float, the space from where a
// positioned box was written, and a height that its own margin takes no part of.
func TestStretchFillsTheSpaceThereIs(t *testing.T) {
	_, g := lay(t, `<style>body{margin:0}#beside,#placed{height:10px}</style>
<div style="width:200px"><div style="float:left;width:80px;height:10px"></div><div id="beside" style="display:flow-root;width:1000px;max-width:stretch"></div></div>
<div style="position:relative;width:200px;padding-left:30px"><div id="placed" style="position:absolute;width:stretch"></div></div>
<div style="height:100px"><div id="margin" style="height:stretch;margin:10px 0"></div></div>
<div style="height:100px;border-top:1px solid"><div id="edge" style="height:stretch;margin:10px 0"></div></div>`, 400)
	for id, want := range map[string]int{"beside": 120, "placed": 200} {
		if got := g[id].Bounds.Dx(); got != want {
			t.Errorf("%s is %d wide, not %d", id, got, want)
		}
	}
	for id, want := range map[string]int{"margin": 100, "edge": 90} {
		if got := g[id].Bounds.Dy(); got != want {
			t.Errorf("%s is %d tall, not %d", id, got, want)
		}
	}
}

// Items as tall as a line of a known height don't grow with their content, and
// neither does the row of a grid whose item scrolls.
func TestItemsShrinkToTheirLine(t *testing.T) {
	_, g := lay(t, `<div style="display:flex;height:50px"><div id="flex"><div style="height:90px"></div></div></div>
<div style="display:grid;height:50px"><div id="grid" style="overflow:hidden"><div style="height:90px"></div></div></div>
<div style="display:flex;height:50px"><div id="least" style="min-height:70px"></div></div>`, 400)
	for id, want := range map[string]int{"flex": 50, "grid": 50, "least": 70} {
		if got := g[id].Bounds.Dy(); got != want {
			t.Errorf("%s is %d tall, not %d", id, got, want)
		}
	}
}

// A ratio gives a flex container and a table their height, but no less than
// their content needs. The last margin inside is not part of it.
func TestRatioOfContainers(t *testing.T) {
	_, g := lay(t, `<div id="short" style="display:flex;width:100px;aspect-ratio:2"></div>
<div id="tall" style="display:flex;width:100px;aspect-ratio:2"><div style="height:80px"></div></div>
<table id="table" style="width:100px;aspect-ratio:2"></table>
<div id="margin" style="width:100px;aspect-ratio:2"><div style="height:20px;margin-bottom:90px"></div></div>`, 400)
	for id, want := range map[string]int{"short": 50, "tall": 80, "table": 50, "margin": 50} {
		if got := g[id].Bounds.Dy(); got != want {
			t.Errorf("%s is %d tall, not %d", id, got, want)
		}
	}
}
