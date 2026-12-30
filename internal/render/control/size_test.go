package control_test

import (
	"image"
	"math"
	"testing"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/forms"
	"github.com/elsebrowser/else/internal/render/control"
	"github.com/elsebrowser/else/internal/render/typography"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func element(tag atom.Atom, attrs ...string) *html.Node {
	n := &html.Node{Type: html.ElementNode, Data: tag.String(), DataAtom: tag}
	for i := 0; i < len(attrs); i += 2 {
		n.Attr = append(n.Attr, html.Attribute{Key: attrs[i], Val: attrs[i+1]})
	}
	return n
}

func setup(t *testing.T) (*styles.Computed, typography.Faces) {
	faces := typography.Faces{}
	t.Cleanup(faces.Close)
	return &styles.Computed{Inherited: styles.Initial()}, faces
}

func TestTextareaFollowsRowsAndColumns(t *testing.T) {
	c, faces := setup(t)
	c.Line = styles.Length{Set: true, Value: 16}
	auto := control.Textarea(element(atom.Textarea), c, faces)
	zero := control.Textarea(element(atom.Textarea, "cols", "0", "rows", "0"), c, faces)
	wide := control.Textarea(element(atom.Textarea, "cols", "40", "rows", "5"), c, faces)
	if auto.Y != 32 || zero != auto || wide.Y != 80 || wide.X-16 < 2*(auto.X-16)-1 || wide.X-16 > 2*(auto.X-16) {
		t.Fatal(auto, zero, wide)
	}
}

func TestTextInput(t *testing.T) {
	c, faces := setup(t)
	c.Size = 10
	short, below, ok := control.TextInput(element(atom.Input, "size", "5"), c, faces)
	if !ok || short.X != 29 || below <= 0 || below >= short.Y {
		t.Fatal(short, below, ok)
	}
}

// Chrome counts columns in the width of an x, or a whole number of pixels if
// that is more, and has the first as wide as the font is high. It counts zeros
// in fonts that it says have no average, if the page names one first.
func TestTextColumns(t *testing.T) {
	c, faces := setup(t)
	width := func(families string, size float64, cols string) int {
		c.Families, c.Size = families, size
		field, _, _ := control.TextInput(element(atom.Input, "size", cols), c, faces)
		return field.X
	}
	x, zero := faces.Advance(c.Style, 'x'), faces.Advance(c.Style, '0')
	if x == zero {
		t.Fatal(x, zero)
	}
	for _, size := range []float64{40.0 / 3, 16, 100} {
		up, _ := faces.Extent(typography.Style{Size: size})
		c.Size = size
		x, zero := faces.Advance(c.Style, 'x'), faces.Advance(c.Style, '0')
		x = max(x, math.Round(x))
		for families, want := range map[string]float64{"Arial": float64(up) + 19*x, "helvetica": float64(up) + 19*x, "Arial, Helvetica": float64(up) + 19*x, "Helvetica, Arial": 20 * zero, `"Lucida Grande"`: 20 * zero} {
			if got := width(families, size, "20"); math.Abs(float64(got)-want) > 1 {
				t.Errorf("%s at %.1f: %d, not %.1f", families, size, got, want)
			}
		}
	}
	c.LetterSpacing = 5
	if spaced := width("Arial", 16, "20"); spaced > 180 {
		t.Error("letter spacing widens a field", spaced)
	}
}

// Every input is either a text field, a box of its own or hidden.
func TestInputKinds(t *testing.T) {
	c, faces := setup(t)
	_, fileWidth := faces.Measure(c.Style, "Choose File – No file chosen")
	for kind, want := range map[string]image.Point{"checkbox": {X: 13, Y: 13}, "RANGE": {X: 129, Y: 16}, "color": {X: 44, Y: 23}, "file": {X: fileWidth.Ceil() + 16, Y: 21}, "hidden": {}, "text": {}, "date": {}} {
		n := element(atom.Input, "type", kind)
		size, box := control.Input(n, c, faces)
		_, _, text := control.TextInput(n, c, faces)
		if size != want || box != (want != image.Point{}) || text != (kind == "text" || kind == "date") {
			t.Fatal(kind, size, box, text)
		}
	}
	submit, _ := control.Input(element(atom.Input, "type", "submit"), c, faces)
	named, _ := control.Input(element(atom.Input, "type", "submit", "value", "Submit"), c, faces)
	empty, _ := control.Input(element(atom.Input, "type", "button"), c, faces)
	if submit != named || empty != image.Pt(16, 21) {
		t.Fatal(submit, named, empty)
	}
	if _, _, ok := control.TextInput(element(atom.Textarea), c, faces); ok {
		t.Fatal("a text area is not a text input")
	}
}

func TestSelectSizes(t *testing.T) {
	c, faces := setup(t)
	n := element(atom.Select)
	for _, label := range []string{"Short", "A much longer label"} {
		n.AppendChild(element(atom.Option, "label", label))
	}
	_, long := faces.Measure(c.Style, "A much longer label")
	if w := control.SelectWidth(n, c, faces); w != long.Ceil()+control.SelectInset {
		t.Fatal(w)
	}
	c.NoAppearance = true
	if w := control.SelectWidth(n, c, faces); w != long.Ceil() {
		t.Fatal(w)
	}
	field := &forms.Control{Kind: "select"}
	if !control.PageMenu(field) {
		t.Fatal("the page does not draw a menu")
	}
	field.Multiple = true
	if size := control.Native(field, c, faces); size != image.Pt(180, 28) || control.PageMenu(field) {
		t.Fatal(size)
	}
}

func TestFileLabelOrder(t *testing.T) {
	n := element(atom.Input, "type", "file", "multiple", "")
	if got := control.FileLabel(n, true); got != "No files chosen – Choose Files" {
		t.Errorf("RTL label %q", got)
	}
	if got := control.ButtonLabel(n); got != "Choose Files – No files chosen" {
		t.Errorf("LTR label %q", got)
	}
}
