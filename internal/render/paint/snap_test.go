package paint

import (
	"image"
	"testing"
)

func TestSnap(t *testing.T) {
	area := func(order, x, y, w, h int, across, down SnapAlign) SnapArea {
		return SnapArea{Order: order, Bounds: image.Rect(x, y, x+w, y+h), Align: [2]SnapAlign{across, down}}
	}
	most := image.Pt(1000, 1000)
	list := SnapPort{Axes: [2]bool{false, true}, Mandatory: true, Size: image.Pt(100, 100), Areas: []SnapArea{
		area(1, 0, 0, 100, 100, SnapNone, SnapStart), area(2, 0, 300, 100, 100, SnapNone, SnapStart), area(3, 0, 600, 100, 100, SnapNone, SnapStart),
	}}
	near := list
	near.Mandatory = false
	stop := list
	stop.Areas = append([]SnapArea(nil), list.Areas...)
	stop.Areas[1].Always = true
	padded := list
	padded.Size, padded.Padding = image.Pt(100, 120), [4]int{20, 0, 0, 0}
	tall := SnapPort{Axes: [2]bool{false, true}, Mandatory: true, Size: image.Pt(100, 100), Areas: []SnapArea{area(1, 0, 0, 100, 800, SnapNone, SnapStart)}}
	// Two places are as near as each other, and the first area gives one.
	pair := SnapPort{Axes: [2]bool{true, true}, Mandatory: true, Size: image.Pt(100, 100), Areas: []SnapArea{
		area(1, 200, 200, 50, 50, SnapStart, SnapStart), area(2, 50, 250, 50, 50, SnapStart, SnapStart),
	}}
	for _, test := range []struct {
		name      string
		port      SnapPort
		start, to image.Point
		directed  bool
		want      image.Point
	}{
		{"nearest", list, image.Point{}, image.Pt(0, 170), false, image.Pt(0, 300)},
		{"no axis across", list, image.Point{}, image.Pt(70, 10), false, image.Pt(70, 0)},
		{"directed", list, image.Point{}, image.Pt(0, 40), true, image.Pt(0, 300)},
		{"too far", near, image.Point{}, image.Pt(0, 170), false, image.Pt(0, 170)},
		{"near enough", near, image.Point{}, image.Pt(0, 280), false, image.Pt(0, 300)},
		{"stop", stop, image.Point{}, image.Pt(0, 590), true, image.Pt(0, 300)},
		{"padding", padded, image.Point{}, image.Pt(0, 310), false, image.Pt(0, 280)},
		{"inside a tall area", tall, image.Point{}, image.Pt(0, 350), false, image.Pt(0, 350)},
		{"tie", pair, image.Point{}, image.Pt(100, 150), false, image.Pt(200, 200)},
		{"nothing", SnapPort{Axes: [2]bool{true, true}, Mandatory: true}, image.Point{}, image.Pt(5, 6), true, image.Pt(5, 6)},
	} {
		if got := test.port.Snap(test.start, test.to, image.Point{}, most, test.directed); got != test.want {
			t.Errorf("%s: %v, want %v", test.name, got, test.want)
		}
	}
}

func TestPairedSnap(t *testing.T) {
	port := SnapPort{Axes: [2]bool{true, true}, Mandatory: true, Pair: true, Size: image.Pt(200, 200)}
	for i, at := range []image.Point{{100, 100}, {350, 100}, {100, 180}} {
		port.Areas = append(port.Areas, SnapArea{Order: i, Bounds: image.Rectangle{Min: at, Max: at.Add(image.Pt(50, 50))}, Align: [2]SnapAlign{SnapStart, SnapStart}})
	}
	start := image.Pt(100, 100)
	for _, tc := range []struct {
		directed bool
		want     image.Point
	}{{true, image.Pt(350, 100)}, {false, image.Pt(100, 100)}} {
		if got := port.Snap(start, image.Pt(150, 110), image.Point{}, image.Pt(500, 500), tc.directed); got != tc.want {
			t.Errorf("paired scroll directed=%v: got %v, want %v", tc.directed, got, tc.want)
		}
	}
}
