package snapshot

import (
	"strings"
	"testing"
)

func TestReveal(t *testing.T) {
	const guard = "visibility:hidden;opacity:0"
	for _, test := range []struct {
		page   string
		hidden bool
	}{
		{"a{color:red}my-menu:not(:defined),my-tab:not(:defined){" + guard + "}b{color:red}", false},
		{"<style>@media screen{my-menu:not(:defined){ " + guard + "; }}</style>", false},
		{"my-menu:not(:defined){color:red}.closed{" + guard + "}", true},
		{"my-menu:defined{" + guard + "}", true},
		{"my-popup:not(:defined){visibility:hidden}", true},
	} {
		got := string(reveal([]byte(test.page)))
		if len(got) != len(test.page) {
			t.Errorf("%q changed length: %q", test.page, got)
		}
		if strings.Contains(got, "visibility:hidden") != test.hidden {
			t.Errorf("%q became %q", test.page, got)
		}
		if test.hidden && got != test.page {
			t.Errorf("%q was changed to %q", test.page, got)
		}
	}
}
