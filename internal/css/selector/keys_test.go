package selector

import (
	"slices"
	"testing"
)

func TestSelectorKeys(t *testing.T) {
	for _, tt := range []struct {
		text string
		want []string
	}{
		{"main > .peer + #card span", []string{"span", "#card", "main"}},
		{"div ~ .row > [data-active]", []string{"", ".row"}},
		{":is(.button:active, .button.active)", []string{".button"}},
		{":where(main .button, .large.button)", []string{".button"}},
		{":is(.button, .button span)", []string{""}},
		{":not(.button)", []string{""}},
		{":root", []string{""}},
	} {
		sel, ok := parseSelector(tt.text, nil)
		if !ok {
			t.Fatalf("could not parse %q", tt.text)
		}
		if got := sel.Keys(); !slices.Equal(got, tt.want) {
			t.Errorf("%s keys = %q, want %q", tt.text, got, tt.want)
		}
	}
}
