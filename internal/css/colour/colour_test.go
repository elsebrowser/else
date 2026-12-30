package colour

import (
	"image/color"
	"testing"
)

func TestModernColours(t *testing.T) {
	for value, want := range map[string]string{
		"hsl(197,37%,96%)":                      "#f1f6f9",
		"hsla(-120deg 100% 50% / 50%)":          "#0000ff80",
		"hsl(.5turn 100% 50%)":                  "cyan",
		"color-mix(in srgb, #e0a030 58%, #000)": "#825d1c",
		"color-mix(in srgb,red 75%,blue 75%)":   "#800080",
		"color-mix(in srgb, transparent, red)":  "#ff000080",
		"color-mix(in srgb, red 20%, red 20%)":  "#ff000066",
		"rgb(33 24 25 / .1)":                    "rgba(33,24,25,.1)",
		"rgb(100% 0% 0% / 50%)":                 "#ff000080",
	} {
		got, ok := Parse(value)
		expected, _ := Parse(want)
		if !ok || got != expected {
			t.Errorf("%s: got %v want %v", value, got, expected)
		}
	}
	for _, bad := range []string{"hsl(NaN 10% 20%)", "hsl(12, 30, 50%)", "rgb(1 2 3 .4)", "rgb(1 2 / .4)"} {
		if _, ok := Parse(bad); ok {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestRelativeChannels(t *testing.T) {
	for value, want := range map[string]string{
		"rgb(from red calc(r - 55) max(g, 10) b)":       "rgb(200 10 0)",
		"rgb(from red pow(2, 3) g b / calc(alpha / 1))": "rgb(8 0 0)",
		"hsl(from red calc(h + 480) s l)":               "rgb(0 255 0)",
		"rgb(from red min(50%, 20%) g b)":               "rgb(51 0 0)",
	} {
		got, ok := Parse(value)
		expected, _ := Parse(want)
		if !ok || got != expected {
			t.Errorf("%s = %v, %v, want %v", value, got, ok, expected)
		}
	}
	for _, value := range []string{"rgb(from red calc(r + 1px) g b)", "rgb(from red calc(h) g b)", "hsl(from red calc(h * 1%) s l)"} {
		if _, ok := Parse(value); ok {
			t.Errorf("%s is accepted", value)
		}
	}
}

func TestLightDark(t *testing.T) {
	for input, want := range map[string]string{
		"light-dark(red, green)": "red", "1px solid LIGHT-DARK(rgb(0, 0, 0), white)": "1px solid rgb(0, 0, 0)", "light-dark(red)": "light-dark(red)",
	} {
		if got := LightDark(input, false); got != want {
			t.Errorf("%s is %q, want %q", input, got, want)
		}
	}
	if got := LightDark("light-dark(red, light-dark(blue, green))", true); got != "green" {
		t.Errorf("dark scheme chose %q", got)
	}
}

func TestWrittenChannels(t *testing.T) {
	for _, want := range []color.NRGBA{{17, 34, 51, 0}, {17, 34, 51, 1}, {17, 34, 51, 128}} {
		ink, written, ok := ParseWithCurrent("currentcolor", want)
		if !ok || written != want || ink != color.RGBAModel.Convert(want) || AsWritten(ink, written) != want {
			t.Errorf("currentcolor gave %v and %v, want channels %v", ink, written, want)
		}
	}
	changed := color.RGBA{R: 255, A: 255}
	if got := AsWritten(changed, color.NRGBA{}); got != (color.NRGBA{R: 255, A: 255}) {
		t.Errorf("changed colour gave %v", got)
	}
}
