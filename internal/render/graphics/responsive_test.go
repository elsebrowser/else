package graphics

import (
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/dom/srcset"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func TestResponsiveCandidates(t *testing.T) {
	const bbc = "small 240w, standard 480w, medium 640w, large 976w, largest 1920w"
	const sizes = "(min-width: 1008px) 33vw, (min-width: 600px) 66vw, 100vw"
	for _, tc := range []struct {
		set, sizes string
		width      int
		scale      float64
		want       string
	}{
		{bbc, sizes, 390, 1, "standard"},
		{bbc, sizes, 960, 1, "medium"},
		{bbc, sizes, 1280, 1, "standard"},
		{bbc, sizes, 960, 2, "largest"},
		{bbc, "(width >= 50em) calc(50vw - 24px), 100vw", 960, 1, "standard"},
		{bbc, "50%, bogus, min(40vw, 240px)", 960, 1, "small"},
		{bbc, "", 2000, 1, "largest"},
		{"two 2x, three 3x", "", 320, 1, "fallback"},
		{"three 3x, two 2x", "", 320, 1.5, "two"},
		{"one, two 2x", "", 320, 1, "one"},
		{"a 2x, b 2x", "", 320, 2, "a"},
		{"a 0w, b -1x, c NaNx, d 1.5w, e 2x 3x", "", 320, 2, "fallback"},
		{"path,crop 1x, high 2x", "", 320, 1, "path,crop"},
		{"bad 2x, fine .5x", "", 320, .5, "fine"},
	} {
		got := srcset.Select(tc.set, tc.sizes, "fallback", tc.width, 0, 0, tc.scale)
		if got.URL != tc.want {
			t.Errorf("%q sizes %q at %d @ %g got %v want %q", tc.set, tc.sizes, tc.width, tc.scale, got, tc.want)
		}
	}
}

func TestLazyAutoSizeFitsViewport(t *testing.T) {
	const img = `<img loading="lazy" width="2048" sizes="auto, 100vw" srcset="small 400w, medium 1024w, large 2048w">`
	root, err := html.Parse(strings.NewReader(img))
	if err != nil {
		t.Fatal(err)
	}
	for n := range root.Descendants() {
		if n.DataAtom != atom.Img {
			continue
		}
		for width, want := range map[int]string{390: "small", 1000: "medium", 2560: "large"} {
			if got := srcset.Source(n, "", width, 0, 1).URL; got != want {
				t.Errorf("at %d got %s want %s", width, got, want)
			}
		}
	}
}

func TestResponsiveDescriptors(t *testing.T) {
	for _, set := range []string{
		"bad ( , ignored 1x, ), good",
		"good 100h 40w, large 200w",
		"bad 5h, good 40w 10h",
		"bad 1x 20w, good 1x",
	} {
		if got := srcset.Select(set, "10vh", "", 800, 400, 0, 1); got.URL != "good" {
			t.Errorf("%q selected %q", set, got.URL)
		}
	}
}
