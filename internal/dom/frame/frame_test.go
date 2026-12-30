package frame

import (
	"testing"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func TestFrameApart(t *testing.T) {
	for _, tt := range []struct {
		attrs []string
		apart bool
	}{
		{[]string{"src", "data:text/html,abc"}, true},
		{[]string{"src", "data:text/html,abc", "srcdoc", ""}, false},
		{[]string{"srcdoc", "", "sandbox", ""}, true},
		{[]string{"sandbox", "allow-scripts ALLOW-SAME-ORIGIN"}, false},
	} {
		n := &html.Node{Type: html.ElementNode, Data: "iframe", DataAtom: atom.Iframe}
		for i := 0; i < len(tt.attrs); i += 2 {
			n.Attr = append(n.Attr, html.Attribute{Key: tt.attrs[i], Val: tt.attrs[i+1]})
		}
		if got := OpaqueOrigin(n); got != tt.apart {
			t.Errorf("OpaqueOrigin(%q) = %t, want %t", tt.attrs, got, tt.apart)
		}
	}
}
