package decoration

import (
	"image"
	"slices"
	"testing"

	styles "github.com/elsebrowser/else/internal/css/style"
)

func TestBorderImageTiles(t *testing.T) {
	for _, tc := range []struct {
		repeat string
		length int
		size   float64
		want   []span
	}{
		{"stretch", 25, 10, []span{{5, 30}}},
		{"repeat", 25, 10, []span{{3, 13}, {13, 23}, {23, 33}}},
		{"repeat", 6, 10, []span{{3, 13}}},
		{"round", 24, 10, []span{{5, 17}, {17, 29}}},
		{"space", 26, 10, []span{{7, 17}, {19, 29}}},
		{"space", 6, 10, nil},
		{"round", 5000, 1, []span{{5, 5005}}}, // too many
	} {
		if got := tiles(span{5, 5 + tc.length}, tc.size, tc.repeat); !slices.Equal(got, tc.want) {
			t.Errorf("%s of %v in %d: %v, want %v", tc.repeat, tc.size, tc.length, got, tc.want)
		}
	}
}

// The sides of a border image have widths of their own, which are made smaller
// alike when they don't fit, and it can reach outside the box.
func TestBorderSlices(t *testing.T) {
	px := func(v float64) styles.BorderImageSize {
		return styles.BorderImageSize{Length: styles.Length{Set: true, Value: v}}
	}
	slice := styles.Length{Set: true, Value: 4}
	border := &styles.BorderImage{Slice: [4]styles.Length{slice, slice, slice, slice}, Repeat: [2]string{"stretch", "stretch"}, Fill: true}
	box := Box{Bounds: image.Rect(10, 10, 50, 50), Border: [4]int{2, 2, 2, 2}}
	picture := image.NewRGBA(image.Rect(0, 0, 12, 12))
	for _, tc := range []struct {
		width, outset styles.BorderImageSize
		corner, last  image.Rectangle
		pieces        int
	}{
		{styles.BorderImageSize{Times: 1}, px(0), image.Rect(10, 10, 12, 12), image.Rect(48, 48, 50, 50), 9},
		{px(16), px(0), image.Rect(10, 10, 26, 26), image.Rect(34, 34, 50, 50), 9},
		{px(16), styles.BorderImageSize{Times: 2}, image.Rect(6, 6, 22, 22), image.Rect(38, 38, 54, 54), 9},
		{px(100), px(0), image.Rect(10, 10, 30, 30), image.Rect(30, 30, 50, 50), 4},
	} {
		for i := range 4 {
			border.Width[i], border.Outset[i] = tc.width, tc.outset
		}
		out := BorderSlices(nil, box, BorderImageArea(box, border), picture, border, false)
		if len(out) != tc.pieces || out[0].Bounds != tc.corner || out[len(out)-1].Bounds != tc.last {
			t.Errorf("%v: %d pieces, %v", tc.width, len(out), out)
		}
	}
}
