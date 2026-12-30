package graphics

import (
	"math"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/render/paint"
)

func drawnText(t *testing.T, drawing string) []paint.Command {
	t.Helper()
	p := preparedFrames(t, `<body style="margin:0"><svg width="300" height="300" viewBox="0 0 150 150" style="display:block">`+drawing+`</svg>`)
	l, err := p.Layout(400)
	if err != nil {
		t.Fatal(err)
	}
	var out []paint.Command
	picture := false
	for _, c := range l.Commands {
		picture = picture || c.Image != nil
		if c.Text != "" {
			out = append(out, c)
		}
	}
	if !picture {
		t.Errorf("no picture of %s", drawing)
	}
	return out
}

func TestTextInDrawing(t *testing.T) {
	got := drawnText(t, `<rect width="9" height="9"/><g fill="#f00" transform="translate(10,20)"><text x="5" y="10" font-size="20">Two
		words </text></g>`)
	if len(got) != 1 || got[0].Text != "Two words" || got[0].Style.Size != 40 || got[0].Transform != nil {
		t.Fatalf("%+v", got)
	}
	if c := got[0]; c.Dot.X.Round() != 30 || c.Dot.Y.Round() != 60 || c.Colour.R != 255 || c.Colour.G != 0 {
		t.Errorf("at %v in %v", c.Dot, c.Colour)
	}
	start, middle, end := drawnText(t, `<text x="75">Word</text>`), drawnText(t, `<text x="75" text-anchor="middle">Word</text>`), drawnText(t, `<text x="75" text-anchor="end">Word</text>`)
	if a, b, c := start[0].Dot.X, middle[0].Dot.X, end[0].Dot.X; a.Round() != 150 || !(c < b && b < a) || math.Abs(float64(a-b-(b-c))) > 2 {
		t.Errorf("anchored at %v, %v and %v", a, b, c)
	}
	if got := drawnText(t, `<rect width="9" height="9"/><text style="display:none">a</text><text fill="none">b</text><defs><text>c</text></defs>`); len(got) != 0 {
		t.Errorf("hidden text shows: %+v", got)
	}
}

func TestTextBaselines(t *testing.T) {
	at := func(attrs string) float64 {
		return float64(drawnText(t, `<rect width="9" height="9"/><text y="50" font-size="20" font-family="sans-serif" `+attrs+`>x</text>`)[0].Dot.Y) / 64
	}
	plain, central, middle, hanging, after := at(""), at(`dominant-baseline="central"`), at(`dominant-baseline="middle"`), at(`dominant-baseline="hanging"`), at(`dominant-baseline="text-after-edge"`)
	if plain != 100 || !(after < plain && plain < middle && middle < central && central < hanging) {
		t.Errorf("at %v, middle %v, central %v, hanging %v and after %v", plain, middle, central, hanging, after)
	}
	if got := at(`dominant-baseline="hanging" alignment-baseline="central"`); got != central {
		t.Errorf("its own alignment is at %v, want %v", got, central)
	}
}

// Text in a drawing of a fraction of a pixel is the size of its shapes, which
// is the same both ways, so it needs no matrix.
func TestTextAtExactSize(t *testing.T) {
	p := preparedFrames(t, `<body style="margin:0"><div style="width:333.4px"><svg viewBox="0 0 100.3 70.7" style="display:block"><rect width="9" height="9"/><text x="50" y="40">Word</text></svg></div>`)
	l, err := p.Layout(400)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range l.Commands {
		if c.Text == "Word" {
			if want := 40 * 333.4 / 100.3; c.Transform != nil || math.Abs(float64(c.Dot.Y)/64-want) > .1 {
				t.Errorf("at %v with %v, want %v", float64(c.Dot.Y)/64, c.Transform, want)
			}
			return
		}
	}
	t.Error("no text")
}

func TestTextAlongPath(t *testing.T) {
	const paths = `<defs><path id="down" d="M50 10V110"/></defs>`
	got := drawnText(t, paths+`<text dy="-5"><textPath href="#down"> abc </textPath></text>`)
	var text strings.Builder
	for _, c := range got {
		text.WriteString(c.Text)
		// Down the page, so turned a quarter to the right.
		if m := c.Transform; m == nil || math.Abs(m[0]) > 1e-6 || math.Abs(m[3]-1) > 1e-6 {
			t.Errorf("%q is turned by %v", c.Text, m)
		}
	}
	if text.String() != "abc" {
		t.Errorf("draws %q", text.String())
	}
	// The letters past the end of the path don't show.
	if got := drawnText(t, paths+`<text><textPath href="#down" startOffset="95%">abc</textPath></text>`); len(got) != 1 {
		t.Errorf("%d letters at the end", len(got))
	}
	if got := drawnText(t, `<text><textPath href="#none">abc</textPath></text>`); len(got) != 0 {
		t.Errorf("%d letters along no path", len(got))
	}
	// The last letter ends where the text is to.
	stretched := drawnText(t, `<text x="10" textLength="100">ab a </text>`)
	if n := len(stretched); n != 3 || stretched[0].Dot.X.Round() != 20 || stretched[2].Bounds.Max.X < 218 || stretched[2].Bounds.Max.X > 222 {
		t.Errorf("%d letters: %+v", n, stretched)
	}
}

// Text that keeps a distance from a circle goes round it evenly.
func TestTextRoundCircle(t *testing.T) {
	got := drawnText(t, `<g transform="scale(.25)"><path fill="none" id="ring" d="M20 300a280 280 0 1 1 560 0a280 280 0 1 1-560 0"/><text dy="200" textLength="1700"><textPath href="#ring">`+strings.Repeat("o", 60)+`</textPath></text></g>`)
	last := math.NaN()
	for i, c := range got {
		// The matrix is about the corner of the bounds, which is above the letter.
		m, x, y := c.Transform, float64(c.Bounds.Min.X), float64(c.Bounds.Min.Y)
		half := float64(c.Bounds.Dx()-1) / 2
		cx, cy := m[2]+x+m[0]*(half-x)-m[1]*y, m[5]+y+m[3]*(half-x)-m[4]*y
		turn := math.Atan2(cy-150, cx-150) * 180 / math.Pi
		if step := math.Mod(turn-last+720, 360); i > 0 && math.Abs(step-5.9) > 0.8 {
			t.Errorf("letter %d is %.1f degrees round from the last", i, step)
		}
		last = turn
	}
	if len(got) != 60 {
		t.Errorf("%d letters", len(got))
	}
}
