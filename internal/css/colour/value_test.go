package colour

import (
	"math"
	"regexp"
	"strconv"
	"testing"
)

var numbers = regexp.MustCompile(`-?[0-9.]+`)

// alike compares two colours as text, with their numbers within a tolerance.
func alike(got, want string, tolerance float64) bool {
	if numbers.ReplaceAllString(got, "") != numbers.ReplaceAllString(want, "") {
		return false
	}
	a, b := numbers.FindAllString(got, -1), numbers.FindAllString(want, -1)
	for i := range a {
		x, _ := strconv.ParseFloat(a[i], 64)
		y, _ := strconv.ParseFloat(b[i], 64)
		if math.Abs(x-y) > tolerance {
			return false
		}
	}
	return true
}

func TestComputedText(t *testing.T) {
	for _, test := range []struct {
		value, want string
		tolerance   float64
	}{
		{"rgb(none none none)", "color(srgb none none none)", 0},
		{"rgb(128 none none / none)", "color(srgb 0.501961 none none / none)", 1e-6},
		{"hsl(120 none 50)", "hsl(120 none 50%)", 0},
		{"hsl(120 30 50 / 0.5)", "rgba(89, 166, 89, 0.5)", 0},
		{"hwb(120 30 50)", "rgb(77, 128, 77)", 0},
		{"hsl(0 -50% 40%)", "rgb(102, 102, 102)", 0},
		{"lch(200 300 400 / 500%)", "lch(100 300 40)", 0},
		{"color(xyz 1 2 3)", "color(xyz-d65 1 2 3)", 0},
		{"rgb(from rebeccapurple r g b)", "color(srgb 0.4 0.2 0.6)", 1e-6},
		{"rgb(from rebeccapurple b alpha r / g)", "color(srgb 0.6 0.003922 0.4)", 1e-6},
		{"rgb(from rgb(none none none / none) r g b / alpha)", "color(srgb none none none / none)", 0},
		{"hsl(from rebeccapurple h s l)", "color(srgb 0.4 0.2 0.6)", 1e-6},
		{"hsl(from rebeccapurple none s l / alpha)", "hsl(none 50% 40%)", 1e-6},
		{"hsl(from lch(0.1 0 0) h s l)", "hsl(none 0% 0.14303169%)", 1e-5},
		{"hwb(from rebeccapurple h alpha w / b)", "color(srgb 0.405 0.01 0.8)", 1e-3},
		{"lab(from lab(-200 -300 -400 / -500%) l a b / alpha)", "lab(0 -300 -400 / 0)", 0},
		{"lch(from color(display-p3 0 0 0) l c h / alpha)", "lch(0 0 none)", 1e-6},
		{"lch(from lab(0.7 45 30) l c h / alpha)", "lch(0.7 54.08327 33.690068)", 1e-5},
		{"lch(from lch(.7 45 30) l c c / alpha)", "lch(0.7 45 45)", 0},
		{"color(from color(srgb 0.25 0.5 0.75) xyz-d50 x y z)", "color(xyz-d50 0.179385 0.196438 0.39462)", 1e-4},
		{"lab(from color(srgb 0.25 0.5 0.75) l a b)", "lab(51.4321 -5.22826 -40.1438)", 2e-2},
		{"oklch(from color(srgb 0.25 0.5 0.75) l c h)", "oklch(0.58555 0.118266 250.532)", 2e-2},
		{"color(from hsl(from color(xyz-d50 0.99 0.88 0.77) h s l) xyz-d50 x y z)", "color(xyz-d50 0.99 0.88 0.77)", 1e-4},
		{"rgb(from lab(100 104.3 -50.9) r g b)", "color(srgb 1.5935 0.58776 1.40555)", 1e-4},
		{"rgb(from oklch(0 0.399 336.3) r g b)", "color(srgb 0.07651 -0.04579 0.0937)", 1e-4},
		{"hwb(from lch(100 116 334) h w b)", "color(srgb 1.59336 0.58802 1.40517)", 1e-4},
		{"hsl(from oklab(0 0.365 -0.16) h s l)", "color(srgb 0.07636 -0.04559 0.09322)", 1e-4},
		{"oklch(from green l c h)", "oklch(0.519752 0.176858 142.4953)", 1e-4},

		{"color-mix(in hsl, hsl(120deg 10% 20%), hsl(30deg 30% 40%))", "color(srgb 0.33 0.36 0.24)", 1e-6},
		{"color-mix(in hsl, hsl(120deg 10% 20%) 0%, hsl(30deg 30% 40%) 0%)", "color(srgb 0.33 0.36 0.24 / 0)", 1e-6},
		{"color-mix(in hsl, hsl(none none none), hsl(none none none))", "hsl(none none none)", 0},
		{"color-mix(in hsl, hsl(120deg 40% 40% / none), hsl(0deg 40% 40% / none))", "hsl(60 40% 40% / none)", 1e-6},
		{"color-mix(in hsl, lch(0.1 0 0), hsl(11 33 44))", "color(srgb 0.25713316 0.19765042 0.18429716)", 1e-5},
		{"color-mix(in hsl decreasing hue, red, black)", "color(srgb 0.375 0.125 0.125)", 1e-6},
		{"color-mix(in hsl longer hue, hsl(20deg 50% 50%), hsl(320deg 50% 50%))", "color(srgb 0.25 0.75 0.666667)", 1e-5},
		{"color-mix(in lch, lch(0.1 0.2 120deg / 0), lch(0.3 0.4 30deg))", "lch(0.3 0.4 75 / 0.5)", 1e-6},
		{"color-mix(in lch, white 10%, blue)", "lch(36.61 118.08 301.36)", 0.1},
		{"color-mix(in lch decreasing hue, lch(100 0 50deg), lch(100 0 330deg))", "lch(100 0 10)", 1e-6},
		{"color-mix(oklab(10% 20 30 / .4) 0%, oklab(50% 60 70 / .8) 0%)", "oklab(0.366667 46.666664 56.666664 / 0)", 1e-5},
		{"color-mix(in xyz, color(xyz .1 .2 .3 / .4), color(xyz .5 .6 .7 / .8) 25%)", "color(xyz-d65 0.26000002 0.36 0.46 / 0.5)", 1e-6},
		{"color-mix(in srgb, red 50%, blue 40%)", "color(srgb 0.555556 0 0.444444 / 0.9)", 1e-6},
		{"color-mix(in srgb, red 0%, blue 0%)", "color(srgb 0.5 0 0.5 / 0)", 1e-6},
		{"color-mix(in hsl, hwb(0 50.0 50.0), blue)", "color(srgb 0.25 0.25 0.75)", 1e-6},
		{"color-mix(in hwb, lch(100% 0 0), blue)", "color(srgb 0.5 0.5 1)", 1e-4},
		{"color-mix(in oklch, oklch(100% 0 0), blue)", "oklch(0.726 0.15661 312.026)", 1e-3},
		{"color-mix(in lch, hwb(0 50.0 50.0), blue)", "lch(41.4786 65.6 301.364)", 1e-3},
		{"color-mix(in hsl, color-mix(in hsl longer hue, hsl(none 50% 50%), hsl(none 50% 50%)), hsl(180deg 50% 50%))", "color(srgb 0.25 0.75 0.75)", 1e-6},
		{"color-mix(in lch, color-mix(in lch longer hue, hsl(50deg 0% 50%), hsl(50deg 0% 50%)), lch(50% 100% 180deg))", "lch(51.69448237 75 180)", 1e-3},
		{"color-mix(in oklch, oklab(0.1 none none), oklch(0.3 0.2 90deg))", "oklch(0.2 0.2 90)", 1e-6},
		{"color-mix(in hsl, hwb(none none none), hsl(none 0.2 0.4))", "hsl(none 0.2% 0.4%)", 1e-6},
		{"color-mix(in oklch, oklab(0.1 none 0.3), oklch(0.3 0.2 0deg))", "oklch(0.2 0.25 45)", 1e-6},
		{"color-mix(in hsl, hwb(none 40% none), hsl(none 0.2 0.4))", "hsl(none 50.1% 35.2%)", 1e-6},
		{"color-mix(in hwb, hsl(none none 20%), hwb(none 0.2 0.4))", "hwb(none 10.1% 40.2%)", 1e-6},
		{"color-mix(in srgb, red 50%)", "color(srgb 1 0 0 / 0.5)", 0},
		{"color-mix(in srgb, red, green, blue)", "color(srgb 0.333333 0.16732 0.333333)", 1e-5},
		{"color-mix(in srgb, red 60%, green, white, blue 50%)", "color(srgb 0.545455 0 0.454545)", 1e-5},
		{"color-mix(in srgb, red 0%, green 0%, blue 0%)", "color(srgb 0.25 0.12549 0.5 / 0)", 1e-5},
		{"color-mix(in srgb, red 0%, green 0%, blue 50%)", "color(srgb 0 0 1 / 0.5)", 1e-6},
		{"color-mix(in srgb, oklch(0 none none), white)", "color(srgb 0.5 0.5 0.5)", 1e-6},
		{"color-mix(in srgb, rgb(0 255 0 / none), rgb(0 255 0 / 0.5))", "color(srgb 0 1 0 / 0.5)", 1e-6},
		{"color-mix(in hsl, color(display-p3 0 1 0) 100%, rgb(0, 0, 0) 0%)", "color(srgb -0.511814 1.01832 -0.310726)", 1e-3},
		{"color-mix(in hwb, oklch(0 0.399 336.3) 100%, rgb(0, 0, 0) 0%)", "color(srgb 0.0765361 -0.045825 0.0937443)", 1e-4},
		{"contrast-color(pink)", "rgb(0, 0, 0)", 0},
		{"contrast-color(darkblue)", "rgb(255, 255, 255)", 0},
		{"light-dark(rgb(from rebeccapurple r g b), red)", "color(srgb 0.4 0.2 0.6)", 1e-6},
	} {
		c, ok := Read(test.value, Context{})
		if got := c.Text(); !ok || !alike(got, test.want, test.tolerance) {
			t.Errorf("%s: got %s (%v), want %s", test.value, got, ok, test.want)
		}
	}
	for _, bad := range []string{
		"rgb(from rebeccapurple r 10deg 10)", "rgb(from rebeccapurple red g b)", "rgb(from rebeccapurple, r, g, b)", "rgb(from rebeccapurple calc(r + 1%) g b)",
		"rgb(0 0 0 / alpha)", "hsl(from rebeccapurple 10% s l)", "hsl(from rebeccapurple calc(h + 1deg) s l)", "lch(from lch(.70 45 30) l c 10%)",
		"color(from color(srgb 0.7 0.5 0.3) srgb x y z)", "color(from color(xyz 7 -20.5 100) xyz r g b)", "color(from color(srgb 0.7 0.5 0.3) srgb r g b / 10deg)",
		"color-mix(in srgb, red, blue blue)", "color-mix(in lch hue, red, blue)", "color-mix(in lch shorter, red, blue)", "color-mix(in lab longer hue, red, blue)",
		"color-mix(in lch lch(10% 20 30deg), red)", "color-mix(red, blue, in lch)", "color-mix()", "color-mix(in srgb)", "color-mix(in srgb,)", "color-mix(in srgb, red,)",
		"color-mix(red,, blue)", "color-mix(in srgb, red 10% 20%)", "contrast-color()", "contrast-color(white max)",
		"rgb(1, 2, none)", "rgb(1, 2%, 3)", "hsl(1, 2, 3)",
	} {
		if c, ok := Read(bad, Context{}); ok {
			t.Errorf("accepted %s as %s", bad, c.Text())
		}
	}
	// A share outside 0% to 100% is only refused as it is written.
	if text, ok := Specified("color-mix(in srgb, red -10%, green 50%, blue)"); ok {
		t.Errorf("accepted a negative share as %s", text)
	}
}
