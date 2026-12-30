package layout_test

import (
	"fmt"
	"image"
	"math"
	"net/url"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/css/selector"
	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/document"
	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/lib/testutil"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/render/typography"
	dom "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// placed is a page after layout. Tests find boxes by selector or text, so
// they do not depend on the order or number of the commands painting them.
type placed struct {
	t     *testing.T
	page  *document.Page
	style style.Map
	boxes map[*dom.Node]layout.Geometry
}

func fixturePage(t *testing.T, markup string, picture []image.Image) *layout.Prepared {
	t.Helper()
	base, _ := url.Parse("https://example.invalid/docs/")
	page, err := html.ParseAt([]byte(markup), base)
	if err != nil {
		t.Fatal(err)
	}
	testutil.SetLineHeight(page.DOM)
	p := &layout.Prepared{Page: &page}
	if len(picture) > 0 {
		p.Images = map[*dom.Node]image.Image{}
		for n := range page.DOM.Descendants() {
			if n.DataAtom == atom.Img || n.DataAtom == atom.Svg || n.DataAtom == atom.Video {
				p.Images[n] = picture[0]
			}
		}
	}
	return p
}

func place(t *testing.T, markup string, width int, picture ...image.Image) placed {
	t.Helper()
	return measurePage(t, fixturePage(t, markup, picture), width)
}

func measurePage(t *testing.T, p *layout.Prepared, width int) placed {
	t.Helper()
	p.EnsureViewport(width, 800)
	boxes, err := p.Measure(width, 800)
	if err != nil {
		t.Fatal(err)
	}
	return placed{t, p.Page, p.Styles, boxes}
}

type paintedPage struct {
	placed
	*paint.List
}

// Only tests inspecting links, clips or paint commands also need the
// flattened full-document layout. Measurements use an 800px viewport.
func placeWithPaint(t *testing.T, markup string, width int, picture ...image.Image) paintedPage {
	t.Helper()
	p := fixturePage(t, markup, picture)
	list, err := p.Layout(width)
	if err != nil {
		t.Fatal(err)
	}
	return paintedPage{measurePage(t, p, width), list}
}

// all returns the boxes of the elements matching a selector, in document order.
func (p placed) all(query string) []layout.Geometry {
	var found []layout.Geometry
	for _, n := range selector.QueryAll(p.page.DOM, query) {
		if g, ok := p.boxes[n]; ok {
			found = append(found, g)
		}
	}
	return found
}

func (p placed) box(selector string) layout.Geometry {
	p.t.Helper()
	found := p.all(selector)
	if len(found) == 0 {
		p.t.Fatalf("no box for %s", selector)
	}
	return found[0]
}

func (p placed) textNode(words string) (*dom.Node, layout.Geometry) {
	p.t.Helper()
	for n := range p.page.DOM.Descendants() {
		if n.Type == dom.TextNode && strings.Join(strings.Fields(n.Data), " ") == words {
			if g, ok := p.boxes[n]; ok {
				return n, g
			}
		}
	}
	p.t.Fatalf("no text %q", words)
	return nil, layout.Geometry{}
}

func (p placed) text(words string) layout.Geometry {
	p.t.Helper()
	_, g := p.textNode(words)
	return g
}

// line returns the box of a text's line, which is where the page places it.
// The text's own box is as tall as its font, centred in that.
func (p placed) line(words string) image.Rectangle {
	p.t.Helper()
	n, g := p.textNode(words)
	c := p.style[n.Parent]
	faces := typography.Faces{}
	defer faces.Close()
	rise, drop := c.LineSize(faces, 1)
	above := int(math.Round(rise)) - faces.Face(c.Style).Metrics().Ascent.Round()
	return image.Rect(g.Bounds.Min.X, g.Bounds.Min.Y-above, g.Bounds.Max.X, g.Bounds.Min.Y-above+int(math.Round(rise+drop)))
}

func (p placed) String() string {
	var s strings.Builder
	for n := range p.page.DOM.Descendants() {
		if g, ok := p.boxes[n]; ok {
			fmt.Fprintf(&s, "\n%q %v", n.Data, g.Rects)
		}
	}
	return s.String()
}
