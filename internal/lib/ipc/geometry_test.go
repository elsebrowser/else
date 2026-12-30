package ipc

import (
	"encoding/hex"
	"image"
	"math"
	"strconv"
	"testing"
)

func TestGeometryWireBytes(t *testing.T) {
	runs := []Run{{Bounds: image.Rect(-3, 4, 5, 6), Text: "a🙂", Ends: []int{-1, 5, 5}, Inert: true, Joined: true, Paragraph: true}}
	links := []Run{{Bounds: image.Rect(3, 4, 5, 6), Text: "url", Group: 7}}
	cursors := []Run{{Bounds: image.Rect(1, 2, 3, 4), Text: "grab"}}
	data, err := EncodeGeometry(runs, links, cursors)
	if err != nil {
		t.Fatal(err)
	}
	// Five UTF-8 bytes, three UTF-16 positions, then an unaligned link and cursor.
	const want = "010000000100000001000000" +
		"fdffffff040000000500000006000000000000000b0000000500000003000000" +
		"ffffffff050000000500000061f09f9982" +
		"030000000400000005000000060000000700000000000000030000000000000075726c" +
		"010000000200000003000000040000000000000000000000040000000000000067726162"
	if hex.EncodeToString(data) != want {
		t.Fatalf("%x", data)
	}
	if strconv.IntSize == 32 {
		return
	}
	runs[0].Ends[0] = math.MaxInt
	if _, err := EncodeGeometry(runs, nil, nil); err == nil {
		t.Fatal("silently truncated text position")
	}
}
