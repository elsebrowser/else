package graphics

import (
	"fmt"
	"image"
	"testing"
)

// The sizes are Chrome's.
func TestIconSizes(t *testing.T) {
	const full = `width="100%" height="100%" viewBox="0 0 24 24"`
	for _, tc := range []struct {
		box, icon string
		want      image.Point
	}{
		{"display:inline-flex;align-items:center;justify-content:center;width:16px;height:16px", full, image.Pt(16, 16)},
		{"display:inline-flex;width:16px;height:16px", full, image.Pt(16, 16)},
		{"width:16px;height:16px", full, image.Pt(16, 16)},
		{"display:grid;width:16px;height:16px", full, image.Pt(16, 16)},
		{"display:flex;flex-direction:column;align-items:center;width:16px;height:16px", full, image.Pt(16, 16)},
		{"display:flex;align-items:center;width:16px;height:16px", `width="100%" viewBox="0 0 24 24"`, image.Pt(16, 16)},
		{"display:flex;align-items:center;width:16px;height:16px", `height="100%" viewBox="0 0 24 24"`, image.Pt(16, 16)},
		{"display:flex;align-items:center;width:32px;height:16px", `width="50%" height="50%" viewBox="0 0 24 24"`, image.Pt(16, 8)},
		{"display:flex;align-items:center;width:142px", `width="100%" height="100%" viewBox="0 0 48 24"`, image.Pt(142, 71)},
		{"display:inline-flex;align-items:center;height:20px", full, image.Pt(20, 20)},
		{"display:flex;align-items:center;width:16px;height:16px", full + ` style="width:auto"`, image.Pt(16, 16)},
		{"width:16px;height:16px", `width="100%" height="100%"`, image.Pt(16, 16)},
		{"width:40px;height:16px", `width="100%" height="20" viewBox="0 0 24 24"`, image.Pt(40, 20)},
		{"width:40px;height:16px", `width="12" height="8" viewBox="0 0 24 24"`, image.Pt(12, 8)},
		{"display:flex;width:16px;height:16px", `width="1em" height="1.5em" viewBox="0 0 24 24"`, image.Pt(16, 24)},
		{"display:flex;width:16px;height:16px;font-size:20px", `width="1em" height="1em" viewBox="0 0 24 24" style="font-size:10px;flex:none"`, image.Pt(10, 10)},
		{"width:16px;height:16px", full + ` class="icon"`, image.Pt(9, 9)},
	} {
		p := preparedFrames(t, fmt.Sprintf(`<style>@layer a{.icon{width:9px;height:9px}}</style><body style="margin:0"><div style="%s"><svg %s><circle cx="12" cy="12" r="9"/></svg></div>`, tc.box, tc.icon))
		l, err := p.Layout(300)
		if err != nil {
			t.Fatal(err)
		}
		got := image.Point{}
		for _, c := range l.Commands {
			if c.Image != nil {
				got = c.Bounds.Size()
			}
		}
		if got != tc.want {
			t.Errorf("%s in %q: %v, not %v", tc.icon, tc.box, got, tc.want)
		}
	}
}
