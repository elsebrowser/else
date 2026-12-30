package content

import (
	"encoding/binary"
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

func TestMovieTrackHeader(t *testing.T) {
	box := func(kind string, body []byte) []byte {
		b := binary.BigEndian.AppendUint32(nil, uint32(8+len(body)))
		return append(append(b, kind...), body...)
	}
	for _, version := range []byte{0, 1, 2} {
		n := 84
		if version == 1 {
			n += 12
		}
		track := make([]byte, n)
		track[0] = version
		binary.BigEndian.PutUint32(track[n-8:], 320<<16)
		binary.BigEndian.PutUint32(track[n-4:], 240<<16)
		data := box("moov", box("trak", box("tkhd", track)))
		for i := range data {
			if MovieSize(data[:i]) != (image.Point{}) {
				t.Fatal("partial track", i)
			}
		}
		want := image.Pt(320, 240)
		if version == 2 {
			want = image.Point{}
		}
		if got := MovieSize(data); got != want {
			t.Errorf("version %d: %v", version, got)
		}
	}
}
