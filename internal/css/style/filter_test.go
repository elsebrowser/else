package style

import (
	"image/color"
	"math"
	"testing"

	"github.com/elsebrowser/else/internal/render/paint"
)

func TestFilters(t *testing.T) {
	c := &Computed{Size: 20}
	for v, want := range map[string]int{ // how many are left, or -1 if the list is invalid
		"none": 0, "blur(0)": 0, "invert(0)": 0, "blur()": 0, "blur(2px)": 1, "blur(1em) sepia()": 2,
		"invert(95%)sepia(3%)hue-rotate(189deg)": 3, "drop-shadow(1px 2px 3px red)": 1, "drop-shadow(red 1px 2px)": 1,
		"blur(-1px)": -1, "blur(2%)": -1, "blur(1px": -1, "brightness(-1)": -1, "hue-rotate(5)": -1, "drop-shadow(1px)": -1, "drop-shadow(none)": -1,
		"drop-shadow(1px 1px,2px 2px)": -1, "url(#a)": -1, "wobble(1)": -1, `progid:dximagetransform.microsoft.gradient(startcolorstr="#d4000000")`: -1,
	} {
		list, ok := c.filters(v, 16)
		if got := len(list); !ok && want != -1 || ok && got != want {
			t.Errorf("%s: %d filters, valid %t, want %d", v, got, ok, want)
		}
	}
	list, _ := c.filters("blur(1em) drop-shadow(3px -4px 5px)", 16)
	if list[0].Blur != 20 || list[1].Blur != 5 || list[1].Shadow.Offset.Y != -4 {
		t.Error(list)
	}
	if reach := paint.Reach(list); reach != 80+2+20+2+4 {
		t.Error("reach", reach)
	}
	// Turning colours right round changes nothing.
	for i, row := range colourFilter("hue-rotate", 2*math.Pi) {
		for j, v := range row {
			if want := map[bool]float64{true: 1}[i == j]; math.Abs(v-want) > 1e-9 {
				t.Error("hue-rotate", i, j, v)
			}
		}
	}
}

func TestFilterAnimationDefaults(t *testing.T) {
	a := resolver{}
	for _, tc := range []struct {
		from, to string
		part     float64
		want     string
	}{
		{"blur()", "blur(6px)", .5, "blur(3px)"},
		{"brightness(100%)", "brightness(2)", .5, "brightness(1.5)"},
		{"none", "blur(6px)", -1, "blur(0px)"},
		{"none", "hue-rotate(20deg)", -1, "hue-rotate(-20deg)"},
	} {
		if got := a.mix("filter", tc.from, tc.to, tc.part); got != tc.want {
			t.Errorf("%s to %s: got %s, want %s", tc.from, tc.to, got, tc.want)
		}
	}
}

func TestSVGColourMatrix(t *testing.T) {
	swap := SVGColourMatrix("matrix", "0 1 0 0 0, 1 0 0 0 0, 0 0 1 0 0, 0 0 0 1 0")
	if swap == nil || paint.Recolour(swap, color.RGBA{100, 20, 40, 128}) != (color.RGBA{20, 100, 40, 128}) {
		t.Fatal("channel swap")
	}
	if SVGColourMatrix("matrix", "1 0 0 0") != nil || SVGColourMatrix("hueRotate", "NaN") != nil {
		t.Fatal("invalid matrix")
	}
	if got := paint.Recolour(SVGColourMatrix("luminanceToAlpha", ""), color.RGBA{255, 255, 255, 255}); got != (color.RGBA{A: 255}) {
		t.Fatal(got)
	}
}

func TestFilterMath(t *testing.T) {
	a := resolver{}
	c := &Computed{Size: 20}
	for _, name := range []string{"filter", "backdrop-filter"} {
		if got := a.filterEndpoints(c, c, name, "blur(min(2em, 50px))"); got != "blur(40px)" {
			t.Errorf("%s endpoint: %q", name, got)
		}
		if got, ok := a.numbers(c, c, 20, name, "blur(min(-2px, 3px))"); !ok || got != "blur(0px)" {
			t.Errorf("%s computed blur: %q, valid %t", name, got, ok)
		}
	}
}
