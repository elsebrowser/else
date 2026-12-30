package layout_test

import (
	"image/color"
	"slices"
	"testing"
)

// Basic splitting, punctuation and flex exclusions are covered in box.
func TestFirstLetterTextBoundaries(t *testing.T) {
	type piece struct {
		text string
		size float64
	}
	for _, c := range []struct {
		source string
		want   []piece
	}{
		{"<p><b>Ab</b>", []piece{{"A", 40}, {"b", 16}}},
		{"<p>e\u0301a", []piece{{"\u00e9", 40}, {"a", 16}}},
		{"<p>🇬🇧a", []piece{{"🇬🇧", 40}, {"a", 16}}},
		{"<p>- ab", []piece{{"-", 40}, {"a", 40}, {"b", 16}}},
		{"<p><br>ab", []piece{{"ab", 16}}},
		{"<p><i></i>ab", []piece{{"a", 40}, {"b", 16}}},
		{"<p class=x>ab", []piece{{"x", 40}, {"y", 16}, {"ab", 16}}},
		{"<p>&nbsp;a", []piece{{"\u00a0a", 16}}},
		{"<p style='white-space:pre'>\nab", []piece{{"ab", 16}}},
		{"<div><section></section>ab</div>", []piece{{"ab", 16}}},
		{"<div><section>ab</section></div>cd", []piece{{"a", 40}, {"b", 16}, {"cd", 16}}},
	} {
		l := build(t, `<!doctype html><style>p::first-letter,div:first-letter{font-size:40px}.x::before{content:"xy"}</style>`+c.source, 400)
		var got []piece
		for _, cmd := range l.Commands {
			if cmd.Text != "" && cmd.Text != " " {
				got = append(got, piece{cmd.Text, cmd.Style.Size})
			}
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%q: got %v, want %v", c.source, got, c.want)
		}
	}
}

func TestFloatedFirstLetter(t *testing.T) {
	l := build(t, `<!doctype html><style>body{margin:0}p{margin:0}p::first-letter{float:inherit;font-size:60px;padding-right:5px}</style><div style="float:left"><p style="float:inherit">Once upon</div>`, 400)
	var left []int
	for _, cmd := range l.Commands {
		if cmd.Text != "" && cmd.Text != " " {
			left = append(left, cmd.Bounds.Min.X)
		}
	}
	if len(left) != 3 || left[0] != 0 || left[1] < 40 {
		t.Fatal(left)
	}
}

func TestFirstLineAcrossBlocks(t *testing.T) {
	l := build(t, `<!doctype html><style>p,div{color:#010101}p::first-line{color:#020202}div::first-line{color:#030303}i{color:#040404}</style>
<p>a <i>b</i> c<br>d</p><p>e</p><div><section>f<br>g</section>h</div><p><br>i</p>`, 400)
	var got []color.RGBA
	want := []uint8{2, 4, 2, 1, 2, 3, 1, 1, 1}
	for _, cmd := range l.Commands {
		if cmd.Text != "" && cmd.Text != " " {
			got = append(got, cmd.Colour)
		}
	}
	if len(got) != len(want) {
		t.Fatal(got)
	}
	for i := range got {
		if got[i].R != want[i] {
			t.Fatal(got)
		}
	}
}

// Only the first line of a block that wraps has the font of its ::first-line.
func TestFirstLineWraps(t *testing.T) {
	l := build(t, `<!doctype html><style>body{margin:0}p{margin:0;width:100px;font:10px/20px monospace}p::first-line{font-size:30px;line-height:40px}</style><p>one two six ten`, 400)
	for _, cmd := range l.Commands {
		if cmd.Text == "" || cmd.Text == " " {
			continue
		}
		size := 10.
		if cmd.Text == "one" {
			size = 30
		}
		if cmd.Style.Size != size || (cmd.Bounds.Min.Y >= 39) != (size == 10) {
			t.Errorf("%q is %gpx at %v", cmd.Text, cmd.Style.Size, cmd.Bounds)
		}
	}
}
