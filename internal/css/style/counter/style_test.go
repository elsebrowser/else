package counter

import (
	"testing"

	"golang.org/x/net/html"
)

func TestFormat(t *testing.T) {
	lookup := Lookup(func(name string, _ *html.Node) *Style { return Predefined(name) })
	for _, tt := range []struct {
		kind   string
		number int
		flow   Direction
		want   string
	}{
		{"lower-roman", 49, Direction{}, "xlix"},
		{"lower-roman", 4000, Direction{}, "4000"},
		{"disclosure-closed", 1, Direction{RTL: true}, "◂"},
		{"disclosure-open", 1, Direction{Sideways: true}, "▸"},
	} {
		if text, _, _ := lookup.Format(tt.number, tt.kind, nil, tt.flow); text != tt.want {
			t.Errorf("%s(%d) = %q, want %q", tt.kind, tt.number, text, tt.want)
		}
	}
}
