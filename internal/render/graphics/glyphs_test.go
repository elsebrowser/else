package graphics

import (
	"image"
	"os"
	"testing"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/weburl"
	"github.com/elsebrowser/else/internal/render/typography"
	"github.com/elsebrowser/else/internal/render/typography/webfont"

	"golang.org/x/image/math/fixed"
)

// Unmodified https://ghostlinux.dev/assets/raleway-latin.woff2 (see testdata/OFL.txt).
func raleway(t testing.TB) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/raleway-latin.woff2")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestGlyphVariants(t *testing.T) {
	budget := webfont.MaxDecodedBytes
	web := webfont.Parse(&content.Document{MediaType: "font/woff2", Body: raleway(t)}, &budget)
	if web == nil {
		t.Fatal("no font")
	}
	faces := typography.Faces{}
	plain := typography.Style{Web: web, Size: 64, WebWeight: 400, Slope: 14}
	box := func(s typography.Style, r rune) image.Rectangle {
		rect, _, _, _, ok := faces.Face(s).Glyph(fixed.P(0, 100), r)
		if !ok {
			t.Fatalf("no glyph for %c in %+v", r, s)
		}
		return rect
	}
	x, capital := box(plain, 'x'), box(plain, 'X')

	small := plain
	small.Caps = "small-caps"
	if b, want := box(small, 'x'), capital.Dy()*7/10; b == x || b.Dy() < want-2 || b.Dy() > want+2 {
		t.Errorf("small capital %v from %v", b, capital)
	}
	small.PlainCaps = true
	if b := box(small, 'x'); b != x {
		t.Errorf("small capital without synthesis: %v", b)
	}
	slanted := plain
	slanted.Slant = true
	if b := box(slanted, 'X'); b.Dy() < capital.Dy() || b.Dy() > capital.Dy()+1 || b.Dx() <= capital.Dx() {
		t.Errorf("slanted %v from %v", b, capital)
	}
	raised := plain
	raised.Raised = "super"
	if b := box(raised, 'x'); b.Max.Y >= x.Max.Y || b.Dy() >= x.Dy() {
		t.Errorf("raised %v from %v", b, x)
	}
	adjusted := plain
	adjusted.Adjust = typography.SizeAdjust{Value: 1, Set: true}
	if b := box(adjusted, 'x'); b.Dy() < 60 || b.Dy() > 68 {
		t.Errorf("adjusted %v", b)
	}
	described := plain
	described.Web = web.Described(typography.Descriptors{Scale: 2, Ascent: typography.Metric{Value: 1, Set: true}})
	if b := box(described, 'x'); b.Dy() < 2*x.Dy()-2 {
		t.Errorf("scaled %v from %v", b, x)
	}
	if a := faces.Face(described).Metrics().Ascent; a != fixed.I(128) {
		t.Errorf("ascent %v", a)
	}
	if described.Web != web.Described(described.Web.Descriptors) {
		t.Error("equal rules have different fonts")
	}
}

func TestInlineFont(t *testing.T) {
	u := weburl.DataURL("data:font/woff2;base64,d09GMg==")
	if u == nil || weburl.DataURL("https://example.com/a.woff2") != nil {
		t.Fatal(u)
	}
	if doc := webfont.Inline(u); doc == nil || doc.MediaType != "font/woff2" || string(doc.Body) != "wOF2" {
		t.Error(doc)
	}
}
