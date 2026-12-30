package grid

import (
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"

	"golang.org/x/net/html/atom"
)

func TestFrameTracks(t *testing.T) {
	for raw, want := range map[string]string{"4294967227%,*": "800px 0px", "4294967227*,*": "799px 1px", "100,25%,*,3*": "100px 200px 125px 375px"} {
		page, err := html.Parse([]byte("<frameset cols='" + raw + "'><frame></frameset>"))
		if err != nil {
			t.Fatal(err)
		}
		for n := range page.DOM.Descendants() {
			if n.DataAtom == atom.Frameset {
				if got := FrameTracks(n, "cols", 800); got != want {
					t.Errorf("%s: got %s, want %s", raw, got, want)
				}
			}
		}
	}
}
