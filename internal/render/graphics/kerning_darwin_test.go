package graphics

import (
	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/network/client"
	"github.com/elsebrowser/else/internal/render/typography"
	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
	"image"
	"testing"
)

func TestHelveticaPairPlacement(t *testing.T) {
	faces := typography.Faces{}
	defer faces.Close()
	for _, tc := range []struct {
		weight int
		text   string
	}{{400, "Tools"}, {700, "STARTED"}, {300, "efficient"}} {
		// A page with letter spacing has no ligatures.
		s := typography.Style{Size: 32, LetterSpacing: .5, Features: `"clig" 0,"liga" 0`}
		for _, fr := range (style.FontKey{Family: "helvetica"}).SystemFace() {
			if fr.Min == tc.weight {
				s.Web = fr.Font
				break
			}
		}
		if s.Web == nil {
			t.Fatal("Helvetica missing", tc.weight)
		}
		_, auto := faces.Measure(s, tc.text)
		s.Kerning = "normal"
		_, normal := faces.Measure(s, tc.text)
		s.Kerning = "none"
		_, off := faces.Measure(s, tc.text)
		if auto != normal || off <= normal {
			t.Fatalf("%s auto %v normal %v none %v", tc.text, auto, normal, off)
		}
		plain := s
		plain.LetterSpacing = 0
		_, bare := faces.Measure(plain, tc.text)
		if off-bare != fixed.Int26_6(len(tc.text)*32) {
			t.Fatal("lost letter spacing")
		}
		for _, mode := range []string{"", "normal", "none"} {
			s.Kerning = mode
			_, w := faces.Measure(s, tc.text)
			d := font.Drawer{Dst: image.NewAlpha(image.Rect(0, 0, 250, 50)), Src: image.Black, Dot: fixed.P(0, 35), Face: faces.Face(s)}
			typography.DrawString(&d, s, tc.text, false)
			if d.Dot.X != faces.PlacementWidth(s, tc.text, w) {
				t.Fatal("measurement and paint disagree")
			}
		}
	}
}

// Words are spaced from the spaces beside them as their font says, so that a
// line is as wide as its whole text.
func TestSpacesAreKerned(t *testing.T) {
	const text = "To, simple, secure, AV, T A"
	page, err := html.Parse([]byte(`<body style="margin:0"><span style="font:40px system-ui;background:red">` + text + `</span>`))
	if err != nil {
		t.Fatal(err)
	}
	ready, err := Prepare(t.Context(), client.New(), &page)
	if err != nil {
		t.Fatal(err)
	}
	l, err := ready.Layout(1000)
	if err != nil {
		t.Fatal(err)
	}
	faces := typography.Faces{}
	defer faces.Close()
	s := typography.Style{Web: typography.SystemFont("system-ui", false), Size: 40, OpticalSize: 40, WebWeight: 400}
	_, want := faces.Measure(s, text)
	s.Kerning = "none"
	_, loose := faces.Measure(s, text)
	for _, c := range l.Commands {
		if c.Text == "" && c.Bounds.Dx() > 100 && c.Bounds.Dx() < 900 {
			if got := c.Bounds.Dx(); got < want.Floor() || got > want.Ceil() || want.Ceil() >= loose.Floor() {
				t.Errorf("line is %dpx wide, want %v (%v with no kerning)", got, want, loose)
			}
			return
		}
	}
	t.Fatal("no background")
}
