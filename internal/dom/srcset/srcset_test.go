package srcset

import (
	"strings"
	"testing"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// The auto size of a source only counts if the image has one as well.
func TestAutoSourceSize(t *testing.T) {
	for attrs, want := range map[string]string{
		`loading=lazy sizes=auto`:           "small",
		`loading=lazy sizes="AUTO , 100vw"`: "small",
		`loading=lazy`:                      "large",
		`loading=lazy sizes=100vw`:          "large",
		`sizes=auto`:                        "large",
	} {
		doc, err := html.Parse(strings.NewReader(`<picture><source srcset="small 200w, large 800w" sizes="auto, 700px"><img width=180 ` + attrs + `></picture>`))
		if err != nil {
			t.Fatal(err)
		}
		for n := range doc.Descendants() {
			if n.DataAtom == atom.Img {
				if got := Source(n, "", 1280, 900, 1).URL; got != want {
					t.Errorf("%s: got %s, want %s", attrs, got, want)
				}
			}
		}
	}
}

// A picture follows the scheme that its page prefers.
func TestPictureScheme(t *testing.T) {
	for meta, want := range map[string]string{"dark": "night", "light": "day", "light dark": "day"} {
		doc, err := html.Parse(strings.NewReader(`<meta name=color-scheme content="` + meta + `"><picture><source media="(prefers-color-scheme: dark)" srcset=night><img src=day></picture>`))
		if err != nil {
			t.Fatal(err)
		}
		for n := range doc.Descendants() {
			if n.DataAtom == atom.Img {
				if got := Source(n, "day", 1280, 900, 1).URL; got != want {
					t.Errorf("%s: got %s, want %s", meta, got, want)
				}
			}
		}
	}
}
