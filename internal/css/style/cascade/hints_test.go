package cascade

import (
	"testing"

	"github.com/elsebrowser/else/internal/css/value"

	"golang.org/x/net/html"
)

func TestHTMLDimension(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want value.Length
	}{
		{"  15px", value.Length{Set: true, Value: 15}},
		{"12.5% extra", value.Length{Set: true, Value: 12.5, Percent: true}},
		{"0", value.Length{Set: true}},
		{"-20", value.Length{}},
		{"auto", value.Length{}},
	} {
		n := &html.Node{Type: html.ElementNode, Attr: []html.Attribute{{Key: "width", Val: tc.raw}}}
		if got := HTMLDimension(n, "width"); got != tc.want {
			t.Errorf("%q = %+v, want %+v", tc.raw, got, tc.want)
		}
	}
}
