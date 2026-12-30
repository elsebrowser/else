package decoration

import (
	"image"
	"testing"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/render/paint"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func TestCoverScaleDown(t *testing.T) {
	c := &styles.Computed{ObjectFit: "cover scale-down"}
	src := image.Rect(0, 0, 100, 50)
	for _, side := range []int{25, 150} {
		box := image.Rect(0, 0, side, side)
		dst, _ := fit(box, edges(box), src, c, 1)
		dst = dst.Intersect(box)
		if dst.Dx() != min(100, side) || dst.Dy() != min(50, side) {
			t.Errorf("fit into %v: %v", box, dst)
		}
	}
}

// The part of a picture that object-view-box names fits the box, and the rest
// shows where there is room.
func TestViewBox(t *testing.T) {
	img := &html.Node{Type: html.ElementNode, Data: "img", DataAtom: atom.Img}
	half := &styles.Shape{Kind: "inset", Insets: [4]paint.Extent{{Pixels: 50}}} // the lower half
	for _, tc := range []struct {
		fit  string
		box  image.Rectangle
		want image.Rectangle
	}{
		{"fill", image.Rect(0, 0, 50, 100), image.Rect(0, -100, 50, 100)},
		{"contain", image.Rect(0, 0, 50, 50), image.Rect(0, -50, 50, 50)},
		{"cover", image.Rect(10, 10, 110, 60), image.Rect(10, -115, 110, 85)},
	} {
		c := &styles.Computed{ObjectFit: tc.fit, ViewBox: half}
		cmd, ok := Picture(img, c, image.NewRGBA(image.Rect(0, 0, 50, 100)), 1, tc.box, edges(tc.box))
		if !ok || cmd.Bounds != tc.want || cmd.Clip == nil || *cmd.Clip != tc.box {
			t.Errorf("%s: got %v in %v, want %v in %v", tc.fit, cmd.Bounds, cmd.Clip, tc.want, tc.box)
		}
	}
}

func edges(r image.Rectangle) [4]float64 {
	return [4]float64{float64(r.Min.X), float64(r.Min.Y), float64(r.Max.X), float64(r.Max.Y)}
}

// A picture as wide as its box fills it when the box isn't a whole number of
// pixels high, and one that covers the box is cropped evenly.
func TestPictureInExactBox(t *testing.T) {
	img := &html.Node{Type: html.ElementNode, Data: "img", DataAtom: atom.Img}
	box, exact := image.Rect(0, 10, 390, 229), [4]float64{0, 10, 390, 229.375}
	for _, tc := range []struct {
		fit          string
		size         image.Point
		want, source image.Rectangle
	}{
		{"contain", image.Pt(640, 360), box, image.Rect(0, 0, 640, 360)},
		{"cover", image.Pt(640, 360), box, image.Rect(0, 0, 640, 360)},
		{"contain", image.Pt(100, 100), image.Rect(85, 10, 305, 229), image.Rect(0, 0, 100, 100)},
	} {
		c := &styles.Computed{ObjectFit: tc.fit}
		cmd, ok := Picture(img, c, image.NewRGBA(image.Rectangle{Max: tc.size}), 1, box, exact)
		if !ok || cmd.Bounds != tc.want || cmd.ImageSource() != tc.source {
			t.Errorf("%s: drew %v in %v, want %v in %v", tc.fit, cmd.ImageSource(), cmd.Bounds, tc.source, tc.want)
		}
	}
}

// A picture that is larger than its box is cropped to it, unless the page lets
// it overflow.
func TestPictureOverflow(t *testing.T) {
	canvas := &html.Node{Type: html.ElementNode, Data: "canvas", DataAtom: atom.Canvas}
	box, whole := image.Rect(0, 0, 30, 60), image.Rect(0, 0, 50, 100)
	for _, spills := range []bool{false, true} {
		want, source := box, image.Rect(10, 20, 40, 80)
		if spills {
			want, source = whole.Sub(image.Pt(10, 20)), whole
		}
		cmd, ok := Picture(canvas, &styles.Computed{ObjectFit: "none", Spills: spills}, image.NewRGBA(whole), 1, box, edges(box))
		if !ok || cmd.Bounds != want || cmd.ImageSource() != source {
			t.Errorf("overflow %v: drew %v in %v, want %v in %v", spills, cmd.ImageSource(), cmd.Bounds, source, want)
		}
	}
}

// Lengths in object-position move a picture that fills its box, and a crop
// between two pixels of a picture clips it so that no part of it moves.
func TestPicturePlacedExactly(t *testing.T) {
	img := &html.Node{Type: html.ElementNode, Data: "img", DataAtom: atom.Img}
	picture := image.NewRGBA(image.Rect(0, 0, 16, 8))
	box := image.Rect(10, 10, 42, 58)
	for _, tc := range []struct {
		fit  string
		at   styles.ObjectPosition
		want image.Rectangle
		clip bool
	}{
		{"fill", styles.ObjectPosition{}, box, false},
		{"fill", styles.ObjectPosition{{Set: true, Value: -2}, {Set: true, Value: 3}}, box.Add(image.Pt(-2, 3)), true},
		{"cover", styles.ObjectPosition{{Set: true, Value: -15}, {Set: true}}, image.Rect(-5, 10, 91, 58), true},
	} {
		cmd, ok := Picture(img, &styles.Computed{ObjectFit: tc.fit, ObjectPosition: tc.at}, picture, 1, box, edges(box))
		if !ok || cmd.Bounds != tc.want || cmd.Source != nil || (cmd.Clip != nil && *cmd.Clip == box) != tc.clip {
			t.Errorf("%s at %v: %v from %v, clipped to %v", tc.fit, tc.at, cmd.Bounds, cmd.Source, cmd.Clip)
		}
	}
}

// A picture inside a border and padding is cut to the curve of its content
// edge, which is that of the border less both.
func TestPictureCorners(t *testing.T) {
	half := styles.Length{Set: true, Percent: true, Value: 50}
	c := &styles.Computed{}
	c.Corners = &styles.Corners{{half, half}, {half, half}, {half, half}, {half, half}}
	box := Box{Bounds: image.Rect(0, 0, 160, 160), Border: [4]int{20, 20, 20, 20}, Padding: [4]int{10, 10, 10, 10}}
	got := Rounded(c, box, "content-box", image.Pt(30, 30))
	r := image.Pt(50, 50)
	if got == nil || got.Bounds != image.Rect(0, 0, 100, 100) || got.Corners != [4]image.Point{r, r, r, r} {
		t.Errorf("clipped to %v", got)
	}
}
