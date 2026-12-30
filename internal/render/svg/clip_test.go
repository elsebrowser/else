package svg

import "testing"

func TestClipShapes(t *testing.T) {
	for body, want := range map[string][3]uint8{ // alpha at 1,1 5,5 and 9,9
		`<rect width="10" height="10" clip-path="inset(0 5 5 0)"/>`:                               {255, 0, 0},
		`<rect width="10" height="10" clip-path="path('M4 4h6v6h-6z')"/>`:                         {0, 255, 255},
		`<rect width="10" height="10" clip-path="path(evenodd, 'M0 0h10v10h-10zM4 4h3v3h-3z')"/>`: {255, 0, 255},
		`<rect x="4" y="4" width="6" height="6" clip-path="polygon(0 0, 3 0, 3 3, 0 3)"/>`:        {0, 255, 0},
	} {
		budget := 1 << 20
		img := Decode([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10">`+body+`</svg>`), &budget, 1<<20)
		if img == nil {
			t.Error(body, "is not drawn")
			continue
		}
		for i, at := range []int{1, 5, 9} {
			if _, _, _, a := img.At(at, at).RGBA(); uint8(a) != want[i] {
				t.Error(body, "at", at, "is", a, "want", want[i])
			}
		}
	}
}

func TestClipBoxes(t *testing.T) {
	for _, c := range []struct {
		name, markup string
		in, out      [2]int
	}{
		{"group", `<g clip-path="inset(50% 0 0 0)"><rect width="4" height="4"/><rect x="6" y="6" width="4" height="4"/></g>`, [2]int{8, 8}, [2]int{2, 2}},
		{"fill box", `<rect x="2" y="2" width="8" height="8" clip-path="inset(0 50% 0 0) fill-box"/>`, [2]int{4, 5}, [2]int{8, 5}},
		{"view box", `<rect x="2" y="2" width="8" height="8" clip-path="inset(0 50% 0 0) view-box"/>`, [2]int{3, 5}, [2]int{6, 5}},
		{"shares of the box", `<clipPath id="c" clipPathUnits="objectBoundingBox"><rect width=".5" height="1"/></clipPath><rect x="2" width="8" height="10" clip-path="url(#c)"/>`, [2]int{4, 5}, [2]int{8, 5}},
		{"clipped clip", `<clipPath id="a"><rect width="5" height="10"/></clipPath><clipPath id="c" clip-path="url(#a)"><rect y="5" width="10" height="5"/></clipPath><rect width="10" height="10" clip-path="url(#c)"/>`, [2]int{2, 8}, [2]int{8, 8}},
		{"clipped child", `<clipPath id="a"><rect width="5" height="10"/></clipPath><clipPath id="c"><rect width="10" height="10" clip-path="url(#a)"/></clipPath><rect width="10" height="10" clip-path="url(#c)"/>`, [2]int{2, 5}, [2]int{8, 5}},
		{"moved use", `<defs><rect id="r" width="5" height="10"/></defs><clipPath id="c"><use href="#r" x="5"/></clipPath><rect width="10" height="10" clip-path="url(#c)"/>`, [2]int{8, 5}, [2]int{2, 5}},
	} {
		img := logo(t, c.markup)
		if img.RGBAAt(c.in[0], c.in[1]).A != 255 || img.RGBAAt(c.out[0], c.out[1]).A != 0 {
			t.Errorf("%s: inside %v, outside %v", c.name, img.RGBAAt(c.in[0], c.in[1]), img.RGBAAt(c.out[0], c.out[1]))
		}
	}
}

// A clip path that leads back to itself must end.
func TestClipLoop(t *testing.T) {
	logo(t, `<clipPath id="a" clip-path="url(#b)"><rect width="10" height="10"/></clipPath><clipPath id="b" clip-path="url(#a)"><rect width="10" height="10" clip-path="url(#b)"/></clipPath><rect width="10" height="10" clip-path="url(#a)"/>`)
}
