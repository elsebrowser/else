package typography

import (
	"encoding/binary"
	"testing"

	ot "github.com/elsebrowser/else/internal/render/typography/opentype"

	"golang.org/x/image/math/fixed"
)

func TestUprightAlternateMetrics(t *testing.T) {
	f := goregularFont()
	from, _ := f.GlyphIndex(nil, 'i')
	to, _ := f.GlyphIndex(nil, 'W')
	// A single vert lookup replaces i with W. Give W a shorter vertical
	// advance and a wider horizontal outline than the original.
	gsub := table16(1, 0, 0, 10, 24, 1)
	gsub = append(gsub, "vert"...)
	gsub = append(gsub, table16(8, 0, 1, 0, 1, 4, 1, 0, 1, 8, 2, 8, 1, int(to), 1, 1, int(from))...)
	n := int(max(from, to)) + 1
	header, metrics := make(ot.Table, 36), make(ot.Table, n*4)
	binary.BigEndian.PutUint16(header[34:], uint16(n))
	binary.BigEndian.PutUint16(metrics[4*from:], 1000)
	binary.BigEndian.PutUint16(metrics[4*to:], 250)
	w := &WebFont{Static: f}
	w.setVertical(header, metrics, gsub, 1000)
	s := Style{Web: w, Size: 32}
	if !RelaxedWPTFonts {
		s.Features = `"vert" 1`
		if got := s.VerticalAdvance('i'); got != 1 || len(w.vertical.steps) != 0 {
			t.Fatalf("vertical substitution changed the original advance: %v", got)
		}
		return
	}
	if got := s.VerticalAdvance('i'); got != .25 {
		t.Fatalf("vertical advance %v", got)
	}
	faces := Faces{}
	defer faces.Close()
	base, vertical := faces.Face(s), faces.Face(s.VerticalForm())
	bounds, width, _ := base.GlyphBounds('W')
	if b, a, ok := vertical.GlyphBounds('i'); !ok || b != bounds || a != width {
		t.Errorf("alternate bounds %v advance %v, want %v %v", b, a, bounds, width)
	}
	if r, _, _, a, ok := vertical.Glyph(fixed.P(0, 32), 'i'); !ok || a != width || r.Dx() < 20 {
		t.Errorf("alternate ink %v advance %v", r, a)
	}
	s.Features = `"vert" 0`
	if got := s.VerticalAdvance('i'); got != 1 {
		t.Errorf("disabled advance %v", got)
	}
	if a, _ := faces.Face(s.VerticalForm()).GlyphAdvance('i'); a == width {
		t.Error("disabled alternate still drawn")
	}
}
