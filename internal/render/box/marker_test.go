package box_test

import (
	"image"
	"image/color"
	"slices"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/render/paint"
)

func TestFirstLine(t *testing.T) {
	const rule = `<style>.g::first-line{color:lime}.b::first-line{color:blue}i{color:red}</style>`
	lime, blue, red, black := color.RGBA{0, 255, 0, 255}, color.RGBA{0, 0, 255, 255}, color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 0, 255}
	for _, tc := range []struct {
		name, markup string
		want         []color.RGBA
	}{
		{"line break", `<div class=g>a<br>b</div>`, []color.RGBA{lime, black}},
		{"own colour", `<div class=g>a <i>b</i></div>`, []color.RGBA{lime, red}},
		{"explicit matching colour", `<div class=g><p>a<span style="color:black"><span>b</span></span></p></div>`, []color.RGBA{lime, black}},
		{"nested block", `<div class=g><div></div><div><p>a</p></div>b</div>`, []color.RGBA{lime, black}},
		{"inner style wins", `<div class=g><p class=b>a</p><p class=b>b</p></div>`, []color.RGBA{blue, blue}},
		{"nested block's colour", `<div class=g><div style="color:red">a<br>b</div></div>`, []color.RGBA{lime, red}},
		{"beside a float", `<div class=g><div style="float:left">a</div>b</div>`, []color.RGBA{black, lime}},
		{"flex container", `<div class=g style="display:flex"><p>a</p></div>`, []color.RGBA{black}},
		{"inline-block", `<div class=g>a<span style="display:inline-block">b</span></div>`, []color.RGBA{lime, black}},
	} {
		var got []color.RGBA
		for _, c := range drawn(t, rule+tc.markup, 300) {
			if c.Text != "" {
				got = append(got, c.Colour)
			}
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: colours %v, want %v", tc.name, got, tc.want)
		}
	}
}

// The background of ::first-line is behind all that is on the line, and no
// further, whichever way its text runs.
func TestFirstLineBackground(t *testing.T) {
	lime := color.RGBA{0, 255, 0, 255}
	const text = "<b dir=rtl>\u05d0\u05d1</b> one <i>two</i>"
	for _, tc := range []struct {
		markup string
		n      int
	}{
		{`<p>` + text + `<br>three`, 1},
		{`<p style="text-align:right;padding-left:20px">` + text + `<br>three`, 1},
		{`<p><br>three`, 0},
	} {
		var line, words image.Rectangle
		n := 0
		for _, c := range drawn(t, `<style>p::first-line{background:lime}</style>`+tc.markup, 300) {
			if c.Text == "" && c.Colour == lime {
				line = c.Bounds
				n++
			} else if c.Text != "" && c.Text != "three" {
				words = words.Union(c.Bounds)
			}
		}
		if n != tc.n || n > 0 && (line.Min.X != words.Min.X || line.Max.X != words.Max.X) {
			t.Errorf("%s: %d backgrounds, the last %v behind words %v", tc.markup, n, line, words)
		}
	}
}

func TestMarkerStyles(t *testing.T) {
	for style, want := range map[string]string{
		"lower-alpha": "c.", "UPPER-ROMAN": "III.", "decimal-leading-zero": "03.", "'A\\2192 '": "A→", "lower-greek inside": "γ.", "disc inside": "•", "none inside": "",
	} {
		got := said(drawn(t, `<ol start=3 style="padding-left:40px;list-style:`+style+`"><li>x</li></ol>`, 300))
		if text := strings.Join(got, "|"); text != strings.TrimPrefix(want+"|x", "|") {
			t.Errorf("%s: painted %q", style, text)
		}
	}
}

func TestMarkerKeepsCase(t *testing.T) {
	for _, position := range []string{"inside", "outside"} {
		got := said(drawn(t, `<ol style="padding-left:40px;text-transform:uppercase;list-style:lower-alpha `+position+`"><li>x</li></ol>`, 300))
		if !slices.Equal(got, []string{"a.", "X"}) {
			t.Errorf("%s: painted %q", position, got)
		}
	}
}

// A marker inside its item pushes the text along, and one outside does not.
func TestMarkerPosition(t *testing.T) {
	left := func(position string) int {
		cmds := drawn(t, `<ol style="padding-left:40px;list-style:decimal `+position+`"><li>x</li></ol>`, 300)
		at := slices.IndexFunc(cmds, func(c paint.Command) bool { return c.Text == "x" })
		return cmds[at].Bounds.Min.X
	}
	if outside, inside := left("outside"), left("inside"); outside != 40 || inside <= 45 {
		t.Errorf("text starts at %d and %d", outside, inside)
	}
}

// A counter() with a string or none for its style is not valid, so the content
// declared before it stays.
func TestInvalidCounterKeepsEarlierContent(t *testing.T) {
	cmds := drawn(t, `<style>#c { counter-reset: c } #c span { counter-increment: c } #c span::before { content: counter(c); content: counter(c, none) "z"; content: counter(c, ".") }</style><div id=c><span></span> <span></span></div>`, 800)
	if got := said(cmds); len(got) != 2 || got[0] != "1" || got[1] != "2" {
		t.Errorf("drawn %q, want 1 and 2", got)
	}
}

// A sheet that ends inside the string of content still gives that content.
func TestContentStringAtTheEndOfASheet(t *testing.T) {
	cmds := drawn(t, "<style>div::before { content: \"Filler\\\n   </style><div></div>", 800)
	if got := said(cmds); len(got) != 1 || got[0] != "Filler" {
		t.Errorf("drawn %q, want Filler", got)
	}
}

// A ::before with no content has no box, so its counter-increment counts nothing.
func TestCounterOnPseudoWithNoContent(t *testing.T) {
	cmds := drawn(t, `<style>div { counter-reset: c } #one::before { counter-increment: c } #two::before { content: counter(c) }</style><div><span id=one></span><span id=two></span></div>`, 800)
	if got := said(cmds); len(got) != 1 || got[0] != "0" {
		t.Errorf("drawn %q, want 0", got)
	}
}

// Lengths in em of an inline box on the first line follow the font of the line,
// and those of its part on the next line its own.
func TestFirstLineBoxLengths(t *testing.T) {
	const rule = `<style>p{font-size:40px;margin:0}p::first-line{font-size:10px}span{border:solid lime;border-width:0 1em}</style>`
	var got []int
	for _, c := range drawn(t, rule+`<p><span>a<br>b</span>`, 300) {
		if c.Box != nil {
			got = append(got, c.Box.Border[3], c.Box.Border[1])
		}
	}
	if want := []int{10, 0, 0, 40}; !slices.Equal(got, want) {
		t.Errorf("borders %v wide, want %v", got, want)
	}
}

// Text on the first line has the font of ::first-line, in inline boxes and
// generated text too, but not where a box has set a font of its own.
func TestPreFirstLineFont(t *testing.T) {
	var sizes []float64
	for _, c := range drawn(t, `<style>div{white-space:pre;font-size:16px}div::first-line{font-size:32px}</style><div>a
b</div>`, 300) {
		if strings.TrimSpace(c.Text) != "" {
			sizes = append(sizes, c.Style.Size)
		}
	}
	if len(sizes) != 2 || sizes[0] != 32 || sizes[1] != 16 {
		t.Errorf("sizes %v", sizes)
	}
}

func TestFirstLineFont(t *testing.T) {
	const rule = `<style>p{font-size:20px}p::first-line{font-size:30px;color:lime}p::before{content:"a ";color:red}i{color:blue}b{font-size:10px}</style>`
	red, lime, blue, black := color.RGBA{255, 0, 0, 255}, color.RGBA{0, 255, 0, 255}, color.RGBA{0, 0, 255, 255}, color.RGBA{0, 0, 0, 255}
	type run struct {
		text   string
		size   float64
		colour color.RGBA
	}
	var got []run
	for _, c := range drawn(t, rule+`<p>b <i>c</i> <b>d</b><br>e <i>f</i>`, 300) {
		if text := strings.TrimSpace(c.Text); text != "" {
			got = append(got, run{text, c.Style.Size, c.Colour})
		}
	}
	want := []run{{"a", 30, red}, {"b", 30, lime}, {"c", 30, blue}, {"d", 10, lime}, {"e", 20, black}, {"f", 20, blue}}
	if !slices.Equal(got, want) {
		t.Errorf("runs %v, want %v", got, want)
	}
}

// An ellipsis is a part of the text that a background is clipped to.
func TestClippedEllipsis(t *testing.T) {
	var texts []string
	for _, c := range drawn(t, `<div style="font-size:20px;width:60px;overflow:hidden;white-space:nowrap;text-overflow:ellipsis;background:green;background-clip:text">AAAAAAAAAA</div>`, 300) {
		if c.Letters != nil {
			for _, l := range c.Letters.Commands {
				texts = append(texts, l.Text)
			}
		}
	}
	if !slices.Contains(texts, "…") {
		t.Errorf("clipped to %q, want an ellipsis too", texts)
	}
}
