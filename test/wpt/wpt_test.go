package wpt

import (
	"bytes"
	"image"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	csssheet "github.com/elsebrowser/else/internal/css/sheet"
	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/render/raster"
	"github.com/elsebrowser/else/test/internal/fixture"

	xhtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

type reference struct {
	path  string
	match bool
}

// These reviewed fixtures use HTML or HTML-compatible XHTML and embedded CSS only.
func renderWPT(t *testing.T, path string) ([]byte, []reference) {
	t.Helper()
	if !filepath.IsLocal(path) {
		t.Fatal("invalid fixture path", path)
	}
	body, err := os.ReadFile(filepath.Join(fixture.Dir(t, "wpt"), path))
	if err != nil {
		t.Fatal(err)
	}
	page, err := html.Parse(body)
	if err != nil {
		t.Fatal(err)
	}
	var refs []reference
	for n := range page.DOM.Descendants() {
		switch n.DataAtom {
		case atom.Script, atom.Img, atom.Iframe:
			t.Fatal("unsupported fixture", path, n.Data)
		case atom.Link:
			rel, _ := state.Attr(n, "rel")
			if rel == "stylesheet" {
				t.Fatal("external stylesheet", path)
			}
			if rel == "match" || rel == "mismatch" {
				href, _ := state.Attr(n, "href")
				refs = append(refs, reference{filepath.Join(filepath.Dir(path), href), rel == "match"})
			}
		}
	}
	viewport := image.Rect(0, 0, 800, 600)
	list, err := layout.Page(&page, viewport.Dx())
	if err != nil {
		t.Fatal(err)
	}
	if list.Bounds.Dy() > viewport.Dy() {
		t.Fatal("fixture exceeds viewport", path)
	}
	// Extend the document background to the bottom of the viewport.
	list.Bounds = viewport
	list.Commands[0].Bounds = viewport
	c, err := raster.Paint(list, viewport, 1)
	if err != nil {
		t.Fatal(err)
	}
	return c.Image.Pix, refs
}

func TestWPT(t *testing.T) {
	// Keep only fixtures from the shared reference directory. The other
	// references belong to individual tests and each costs nearly 2 MiB.
	shared := make(map[string][]byte)
	for _, name := range []string{
		"css-sizing/aspect-ratio/block-aspect-ratio-001.html",
		"css-sizing/aspect-ratio/block-aspect-ratio-002.html",
		"css-sizing/aspect-ratio/block-aspect-ratio-004.html",
		"css-sizing/aspect-ratio/block-aspect-ratio-005.html",
		"css-sizing/aspect-ratio/block-aspect-ratio-006.html",
		"css-sizing/aspect-ratio/block-aspect-ratio-007.html",
		"css-sizing/aspect-ratio/block-aspect-ratio-008.html",
		"css-sizing/aspect-ratio/block-aspect-ratio-009.html",
		"css-flexbox/flex-grow-006.html", "css-flexbox/flex-grow-007.html", "css-flexbox/flex-grow-008.html",
		"css-selectors/has-style-sharing-001.html",
		"css-selectors/has-style-sharing-002.html",
		"css-selectors/has-style-sharing-003.html",
		"css-selectors/has-style-sharing-004.html",
		"css-selectors/has-style-sharing-005.html",
		"css-selectors/has-style-sharing-006.html",
		"css-selectors/has-style-sharing-007.html",
		"selectors/class-selector-001", "selectors/class-selector-002", "selectors/id-selector-001",
		"selectors/child-selector-001", "selectors/universal-selector-001", "selectors/attribute-selector-002",
		"cascade/cascade-001", "cascade/cascade-005", "cascade/cascade-009", "cascade/specificity-001",
		"box-display/display-none-001",
		"css-values/calc-width-block-1.html",
		"fonts/font-weight-rule-001", "fonts/font-weight-rule-003",
		"css-text/white-space/white-space-normal-011.html", "css-text/white-space/white-space-pre-011.html",
	} {
		t.Run(name, func(t *testing.T) {
			if name == "cascade/cascade-001" {
				t.Skip("requires a user stylesheet")
			}
			path := name
			if !strings.HasSuffix(path, ".html") {
				path += ".xht"
			}
			pixels, refs := renderWPT(t, path)
			if len(refs) == 0 {
				t.Fatal("missing reference")
			}
			for _, ref := range refs {
				want := shared[ref.path]
				if want == nil {
					want, _ = renderWPT(t, ref.path)
					if filepath.Dir(ref.path) == "reference" {
						shared[ref.path] = want
					}
				}
				equal := bytes.Equal(pixels, want)
				if equal == ref.match {
					continue
				}
				if equal {
					t.Fatal("unexpected match", ref.path)
				}
				for i, b := range pixels {
					if b != want[i] {
						t.Fatalf("%s differs at (%d,%d)", ref.path, i/4%800, i/4/800)
					}
				}
			}
		})
	}
}

// Replay literal selector/ID pairs from three WPT fixtures through the
// stylesheet cascade. The testharness scripts themselves are never executed.
func TestWPTSelectorData(t *testing.T) {
	call := regexp.MustCompile(`^test_selector\('([^']+)', \[([a-f, ]*)\]\);$`)
	for name, want := range map[string]int{"is-where-basic": 15, "is-where-not": 18, "not-complex": 20} {
		raw, err := os.ReadFile(filepath.Join(fixture.Dir(t, "wpt"), "css-selectors", name+".html"))
		if err != nil {
			t.Fatal(err)
		}
		// Keep one immutable DOM per fixture. Each case supplies a fresh
		// stylesheet at the same position as the original appended rule.
		page, err := html.Parse(append(raw[:len(raw):len(raw)], "<style></style>"...))
		if err != nil {
			t.Fatal(err)
		}
		var sheet, main *xhtml.Node
		for n := range page.DOM.Descendants() {
			switch n.DataAtom {
			case atom.Main:
				main = n
			case atom.Style:
				sheet = n
			}
		}
		if main == nil || sheet == nil {
			t.Fatalf("%s: missing main or style element", name)
		}
		count := 0
		for line := range strings.SplitSeq(string(raw), "\n") {
			line = strings.TrimSpace(line)
			if !strings.HasPrefix(line, "test_selector(") {
				continue
			}
			m := call.FindStringSubmatch(line)
			if m == nil {
				t.Fatalf("unhandled %s case %s", name, line)
			}
			count++
			t.Run(name+"/"+m[1], func(t *testing.T) {
				rule := &content.Document{Body: []byte(m[1] + "{background-color:green}")}
				styles := style.ComputeWithSheets(page.DOM, csssheet.Sheets{sheet: {Document: rule}})
				var ids []string
				for child := range main.Descendants() {
					if child.Type != xhtml.ElementNode {
						continue
					}
					c, ok := styles[child]
					if !ok {
						t.Fatalf("missing computed style for %s", child.Data)
					}
					if c.Background.A != 0 {
						id, _ := state.Attr(child, "id")
						ids = append(ids, id)
					}
				}
				slices.Sort(ids)
				if got := strings.Join(ids, ", "); got != m[2] {
					t.Errorf("got [%s], want [%s]", got, m[2])
				}
			})
		}
		if count != want {
			t.Fatalf("%s: found %d selector cases, want %d", name, count, want)
		}
	}
}
