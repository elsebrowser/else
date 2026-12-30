package typography

import (
	"testing"

	"github.com/coalaura/fonts"
)

func TestOpticalCoordinates(t *testing.T) {
	w := WebFont{Axes: []fonts.Axis{{Tag: "opsz", Minimum: 17, Maximum: 96, Default: 28}, {Tag: "wght", Minimum: 100, Maximum: 900, Default: 400}}}
	s := Style{Size: 80, OpticalSize: 40, WebWeight: 500}
	if c := w.coordinates(s); c["opsz"] != 40 || c["wght"] != 500 {
		t.Fatal(c)
	}
	s.Settings = `"opsz" 22, "wght" 720`
	if c := w.coordinates(s); c["opsz"] != 22 || c["wght"] != 720 {
		t.Fatal(c)
	}
	// What the @font-face rule sets gives way to what the element does.
	w.Settings = `"opsz" 30, "wght" 600`
	if c := w.coordinates(s); c["opsz"] != 22 || c["wght"] != 720 {
		t.Fatal(c)
	}
	s.Settings = `"wght" 450`
	if c := w.coordinates(s); c["opsz"] != 30 || c["wght"] != 450 {
		t.Fatal(c)
	}
	w.Settings = ""
	s.Settings = ""
	s.OpticalSize = 12
	s.WebWeight = 1000
	if c := w.coordinates(s); c["opsz"] != 17 || c["wght"] != 900 {
		t.Fatal(c)
	}
}
