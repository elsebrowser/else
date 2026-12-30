package box_test

import (
	"fmt"
	"image"
	"image/color"
	"slices"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/render/typography"
)

// An underline runs on through the spaces in a link but not past its end.
func TestUnderlineIsContinuous(t *testing.T) {
	x, end := 0, 0
	for _, c := range drawn(t, `<a href=x>one two <b>three</b></a> four`, 300) {
		if c.Text != "" {
			if strings.TrimSpace(c.Text) == "three" {
				end = c.Bounds.Max.X
			}
			continue
		}
		if c.Bounds.Min.X != x || c.Bounds.Dy() != 1 {
			t.Errorf("underline piece %v, want one from %d", c.Bounds, x)
		}
		x = c.Bounds.Max.X
	}
	if x == 0 || x != end {
		t.Errorf("underline ends at %d, want %d", x, end)
	}
}

// An underline is as thick and as far below the text as in Chrome, so a box
// that cuts off what overflows it keeps the line under small text.
func TestUnderlineSize(t *testing.T) {
	for _, tc := range []struct{ size, below, thick int }{{10, 1, 1}, {18, 1, 1}, {24, 2, 2}} {
		var baseline int
		var line image.Rectangle
		for _, c := range drawn(t, fmt.Sprintf(`<a href=x style="font-size:%dpx;line-height:normal;display:inline-block;overflow:hidden">reply</a>`, tc.size), 300) {
			if c.Text != "" {
				baseline = c.Dot.Y.Round()
			} else {
				line = c.Bounds
				if c.Clip != nil {
					line = line.Intersect(*c.Clip)
				}
			}
		}
		if line.Min.Y-baseline != tc.below || line.Dy() != tc.thick {
			t.Errorf("%dpx: line %v with the baseline at %d", tc.size, line, baseline)
		}
	}
}

// The lines on text are as far from the baseline and as thick as Chrome draws
// them. The text is 20px unless a case says otherwise.
func TestTextLines(t *testing.T) {
	type line struct{ below, thick int }
	for _, tc := range []struct {
		style, markup string
		want          []line
	}{
		{"text-decoration-thickness:0", "a", []line{{1, 1}}},
		{"text-decoration-thickness:1.6px", "a", []line{{1, 1}}},
		{"text-decoration-thickness:2.4px", "a", []line{{1, 2}}},
		{"text-decoration-thickness:2.5px", "a", []line{{1, 2}}},
		{"text-decoration-thickness:.25em", "a", []line{{3, 5}}},
		{"text-decoration-thickness:10%", "a", []line{{1, 2}}},
		{"text-decoration:underline 4px", "a", []line{{2, 4}}},
		{"text-decoration-thickness:4px;text-decoration:underline", "a", []line{{1, 2}}},
		{"text-decoration-thickness:4px;text-decoration-thickness:initial", "a", []line{{1, 2}}},
		{"text-decoration-thickness:4px;text-decoration-thickness:-1px", "a", []line{{2, 4}}},
		{"text-underline-offset:0", "a", []line{{0, 2}}},
		{"text-underline-offset:4px", "a", []line{{4, 2}}},
		{"text-underline-offset:-5px", "a", []line{{-5, 2}}},
		{"text-underline-offset:calc(1px - 6px)", "a", []line{{-5, 2}}},
		{"text-underline-offset:20%", "a", []line{{4, 2}}},
		{"text-underline-offset:4px;text-underline-offset:auto", "a", []line{{1, 2}}},
		// The bundled font reaches 3.65px below the baseline, and asks for an
		// underline 2.69px below it.
		{"text-underline-position:under", "a", []line{{4, 2}}},
		{"text-underline-position:under;text-decoration-thickness:5px", "a", []line{{4, 5}}},
		{"text-underline-position:under;text-underline-offset:0", "a", []line{{4, 2}}},
		{"text-underline-position:under;text-underline-offset:.4px", "a", []line{{5, 2}}},
		{"text-underline-position:under;text-underline-offset:-3px", "a", []line{{1, 2}}},
		{"text-underline-position:from-font", "a", []line{{3, 2}}},
		{"text-underline-position:from-font;text-underline-offset:.9px", "a", []line{{4, 2}}},
		{"text-underline-position:left", "a", []line{{1, 2}}},
		{"text-underline-position:right under", "a", []line{{4, 2}}},
		{"text-underline-position:under;text-underline-position:under from-font", "a", []line{{4, 2}}},
		{"text-underline-position:under;text-underline-position:initial", "a", []line{{1, 2}}},
		{"text-underline-position:under", "<b style='font-size:40px'>a</b>", []line{{4, 2}}},
		{"text-decoration:none;text-underline-position:under", "<u>a</u>", []line{{4, 2}}},
		// GOV.UK's links.
		{"font-size:19px;text-decoration-thickness:max(1px,.0625rem);text-underline-offset:.1578em", "a", []line{{3, 1}}},
		// The element with the line decides, not what is in it.
		{"text-underline-offset:.25em", "<b style='font-size:40px'>a</b>", []line{{5, 2}}},
		{"text-decoration:none;text-underline-offset:.25em", "<u style='font-size:40px'>a</u>", []line{{5, 4}}},
		{"text-decoration:none;text-underline-offset:25%", "<u style='font-size:40px'>a</u>", []line{{10, 4}}},
		{"text-decoration-thickness:4px;text-underline-offset:4px", "<u style='text-decoration-thickness:1px;text-underline-offset:0'>a</u>", []line{{4, 4}, {0, 1}}},
		{"text-decoration-thickness:4px", "<b style='display:inline-block;text-decoration:underline'>a</b>", []line{{1, 2}}},
	} {
		baseline := 0
		var got []line
		cmds := drawn(t, `<div style="font-size:20px;text-decoration:underline;`+tc.style+`">`+tc.markup+`</div>`, 300)
		for _, c := range cmds {
			if c.Text != "" {
				baseline = c.Dot.Y.Round()
			}
		}
		for _, c := range cmds {
			if c.Text == "" {
				got = append(got, line{c.Bounds.Min.Y - baseline, c.Bounds.Dy()})
			}
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", tc.style, got, tc.want)
		}
	}
}

// An overline stands on the text, so a thicker one is higher. A line through
// the text grows both ways.
func TestThickLines(t *testing.T) {
	at := func(kind, thick string) image.Rectangle {
		for _, c := range drawn(t, `<div style="font-size:20px;text-decoration:`+kind+` `+thick+`">a</div>`, 300) {
			if c.Text == "" {
				return c.Bounds
			}
		}
		return image.Rectangle{}
	}
	if thin, thick := at("overline", "1px"), at("overline", "5px"); thin.Dy() != 1 || thick.Dy() != 5 || thin.Max.Y != thick.Max.Y {
		t.Errorf("overlines at %v and %v", thin, thick)
	}
	if thin, thick := at("line-through", "1px"), at("line-through", "5px"); thin.Dy() != 1 || thick.Dy() != 5 || thin.Min.Y-2 != thick.Min.Y {
		t.Errorf("lines through at %v and %v", thin, thick)
	}
}

// The element that asks for a line gives it its colour and style, whatever is
// inside the element.
func TestLineColours(t *testing.T) {
	type line struct {
		ink   color.RGBA
		style string
	}
	black, red, blue, half := color.RGBA{A: 255}, color.RGBA{R: 255, A: 255}, color.RGBA{B: 255, A: 255}, color.RGBA{R: 128, A: 128}
	for _, tc := range []struct {
		markup string
		want   []line
	}{
		{`<u>a b c</u>`, []line{{black, ""}}},
		{`<u style="-webkit-text-stroke-color:blue;-webkit-text-stroke-width:thin">a</u>`, []line{{blue, ""}}},
		{`<u style="-webkit-text-stroke-color:blue;-webkit-text-stroke-width:2px;text-decoration-color:red">a</u>`, []line{{red, ""}}},
		{`<u style="text-decoration-color:red">a b</u>`, []line{{red, ""}}},
		{`<u style="text-decoration-color:rgb(255 0 0 / 50%)">a</u>`, []line{{half, ""}}},
		{`<u style="text-decoration-color:transparent">a</u>`, nil},
		{`<u style="text-decoration-color:currentcolor;color:blue">a</u>`, []line{{blue, ""}}},
		{`<u style="color:blue">a <b style="color:red">b</b></u>`, []line{{blue, ""}}},
		{`<u style="text-decoration-color:red">a <b style="text-decoration-color:blue">b</b></u>`, []line{{red, ""}}},
		{`<u style="text-decoration-style:wavy">a <b style="text-decoration-style:dotted">b</b></u>`, []line{{black, "wavy"}}},
		{`<i style="text-decoration:underline dotted blue">a</i>`, []line{{blue, "dotted"}}},
		{`<i style="text-decoration:dashed red line-through 2px">a</i>`, []line{{red, "dashed"}}},
		{`<i style="text-decoration-style:wavy;text-decoration-color:red;text-decoration:underline">a</i>`, []line{{black, ""}}},
		{`<i style="text-decoration:underline double;text-decoration:underline dotted dashed">a</i>`, []line{{black, "double"}}},
		{`<u style="text-decoration-color:red;text-decoration-style:double">a<u style="text-decoration-color:inherit;text-decoration-style:inherit">b</u></u>`, []line{{red, "double"}, {red, "double"}}},
		{`<u>a<u style="color:red">b</u></u>`, []line{{black, ""}, {red, ""}}},
	} {
		var got []line
		for _, c := range drawn(t, `<p style="font-size:20px;color:black">`+tc.markup+`</p>`, 300) {
			if c.Text == "" {
				l := line{ink: c.Colour}
				if c.Line != nil {
					l.style = c.Line.Style
				}
				got = append(got, l)
			}
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", tc.markup, got, tc.want)
		}
	}
}

// Lines leave gaps for the letters that cross them.
func TestLinesSkipInk(t *testing.T) {
	for _, tc := range []struct {
		style, markup string
		gaps          int
	}{
		{"", "nan", 0},
		{"", "gap", 2},
		{"", "g g<br>p", 3},
		{"text-decoration-skip-ink:none", "gap", 0},
		{"text-decoration-line:line-through", "gap", 0},
		{"text-underline-position:under", "gap", 0},
		{"text-underline-offset:9px", "gap", 0},
		{"text-decoration-style:wavy", "gap", 2},
		{"text-decoration-style:double", "gap", 2},
		{"", `n<span style="text-decoration-skip-ink:none">g</span>g`, 1},
	} {
		gaps := 0
		for _, c := range drawn(t, `<div style="font-size:20px;text-decoration:underline;`+tc.style+`">`+tc.markup+`</div>`, 300) {
			if c.Line == nil {
				continue
			}
			for _, gap := range c.Line.Gaps {
				if gaps++; gap[1]-gap[0] < 4 || gap[1]-gap[0] > 24 {
					t.Error(tc, "gap", gap)
				}
			}
		}
		if gaps != tc.gaps {
			t.Errorf("%v: %d gaps", tc, gaps)
		}
	}
}

func BenchmarkSkipInk(b *testing.B) {
	c := typography.NewCrossings(typography.Faces{})
	s := typography.Style{Size: 16}
	for b.Loop() {
		c.Append(nil, s, "a typical link going to another page", false, 0, 1.5, 2, false)
	}
}

// Chrome rounds where a line starts and how far down it text is apart, so
// text lowered by under half a pixel stays level with the rest of its line.
func TestTextRoundsWithinLine(t *testing.T) {
	var rows []int
	for _, c := range drawn(t, `<div style="margin-top:0.3px;font:16px/26px Helvetica">base <span style="vertical-align:-0.4px">low</span></div>`, 300) {
		if c.Text != "" {
			rows = append(rows, c.Dot.Y.Round())
		}
	}
	if len(rows) != 2 || rows[0] != rows[1] {
		t.Errorf("text is on rows %v, want two runs on one row", rows)
	}
}

func TestTextDecorationInset(t *testing.T) {
	bounds := func(inset string) image.Rectangle {
		for _, cmd := range drawn(t, `<u style="text-decoration-skip-ink:none;text-decoration-inset:`+inset+`">word</u>`, 300) {
			if cmd.Text == "" {
				return cmd.Bounds
			}
		}
		t.Fatal("missing underline")
		return image.Rectangle{}
	}
	want := bounds("0px")
	want.Min.X += 3
	want.Max.X += 2
	if got := bounds("3px -2px"); got != want {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestUnderlineSkipSpaces(t *testing.T) {
	for _, tc := range []struct {
		skip string
		gaps int
	}{{"none", 0}, {"start end", 0}, {"all", 1}} {
		gaps := 0
		for _, cmd := range drawn(t, `<div style="white-space:pre;text-decoration:underline;text-decoration-skip-ink:none;text-decoration-skip-spaces:`+tc.skip+`">AB CD</div>`, 300) {
			if cmd.Line != nil {
				gaps += len(cmd.Line.Gaps)
			}
		}
		if gaps != tc.gaps {
			t.Errorf("%s: got %d gaps, want %d", tc.skip, gaps, tc.gaps)
		}
	}
}

func TestAuthorScrollbarOverlay(t *testing.T) {
	for _, tc := range []struct {
		width  string
		pixels int
	}{{"thin", 6}, {"none", 0}, {"auto", 12}} {
		got := 0
		for _, cmd := range drawn(t, `<div style="scrollbar-color:red blue;scrollbar-width:`+tc.width+`;width:80px;height:40px;overflow:auto"><div style="height:80px"></div></div>`, 200) {
			if cmd.Colour == (color.RGBA{R: 255, A: 255}) {
				got = cmd.Bounds.Dx()
				if cmd.Bounds.Max.X != 80 || cmd.Bounds.Dy() != 20 {
					t.Errorf("unexpected thumb bounds %v", cmd.Bounds)
				}
			}
		}
		if got != tc.pixels {
			t.Errorf("%s thumb width %d, want %d", tc.width, got, tc.pixels)
		}
	}
}
