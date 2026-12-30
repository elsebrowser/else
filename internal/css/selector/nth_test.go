package selector

import (
	"slices"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func TestSiblingPositionFilters(t *testing.T) {
	body := "<main>" + strings.Repeat("<i class=x></i> text <b></b><i></i><!-- -->", 50) + "</main>"
	root, err := html.Parse(strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	items := QueryAll(root, "i.x")
	var want []*html.Node
	for i := 0; i < len(items); i += 2 {
		want = append(want, items[i])
	}
	for _, q := range []string{"i:nth-last-child(even of .x)", "i:nth-of-type(4n+1)", "i:nth-child(odd of .x):nth-last-of-type(4n)"} {
		if got := QueryAll(root, q); !slices.Equal(got, want) {
			t.Errorf("%s: wrong matches (got %d, want %d)", q, len(got), len(want))
		}
	}
}
