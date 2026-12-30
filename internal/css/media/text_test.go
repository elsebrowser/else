package media

import (
	"slices"
	"testing"
)

func TestMediaText(t *testing.T) {
	for src, want := range map[string][]string{
		"":                                      nil,
		"(color":                                {"(color)"},
		"(aspect-ratio:1/3)":                    {"(aspect-ratio: 1 / 3)"},
		"(resolution:calc(1x + 2x))":            {"(resolution: calc(3dppx))"},
		"SCREEN,print":                          {"screen", "print"},
		"all and (Min-Width:10px)":              {"(min-width: 10px)"},
		"(100px<=width<200px)":                  {"(100px <= width < 200px)"},
		"screen, ,x":                            {"screen", "not all", "x"},
		"(--Wide: bar)":                         {"(--Wide: bar)"},
		"not screen and (orientation:portrait)": {"not screen and (orientation: portrait)"},
	} {
		if got := Text(src); !slices.Equal(got, want) {
			t.Errorf("%q is %q, not %q", src, got, want)
		}
	}
}
