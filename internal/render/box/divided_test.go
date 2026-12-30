package box_test

import "testing"

// Padding that is a percentage of no width doesn't keep margins apart, and a
// length in a smallest width counts beside a percentage.
func TestNoPadding(t *testing.T) {
	_, g := lay(t, `<style>*{margin:0}</style><body><div style="float:left"><div style="width:0"><div style="padding-top:100%;margin:20px 0 30px"></div><p id=x style="height:5px"></p></div></div>`, 800)
	if got := g["x"].Bounds.Min.Y; got != 30 {
		t.Errorf("the box is at %d, want 30", got)
	}
	_, g = lay(t, `<style>*{margin:0}</style><body><div id=x style="float:left"><div style="min-width:calc(60px + 10%);height:5px"></div></div>`, 800)
	if got := g["x"].Bounds.Dx(); got != 60 {
		t.Errorf("the box is %d wide, want 60", got)
	}
	_, g = lay(t, `<style>*{margin:0}</style><body><div id=x style="float:left"><div style="min-height:calc(60px + 10%);width:5px"></div></div>`, 800)
	if got := g["x"].Bounds.Dy(); got != 60 {
		t.Errorf("the box is %d tall, want 60", got)
	}
}
