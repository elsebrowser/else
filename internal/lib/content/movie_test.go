package content

import (
	"image"
	"testing"
)

func TestWebMTrackDimensions(t *testing.T) {
	// Unknown segment size and a tracks element extending beyond the buffer.
	header := []byte{0x1a, 0x45, 0xdf, 0xa3, 0x80, 0x18, 0x53, 0x80, 0x67, 0xff, 0x16, 0x54, 0xae, 0x6b, 0x40, 0xbe, 0xae, 0x89, 0xe0, 0x87, 0xb0, 0x82, 1, 64, 0xba, 0x81, 240}
	for i := range header {
		if p := MovieSize(header[:i]); p != (image.Point{}) {
			t.Fatalf("prefix %d: %v", i, p)
		}
	}
	if p := MovieSize(header); p != image.Pt(320, 240) {
		t.Fatal(p)
	}
}
