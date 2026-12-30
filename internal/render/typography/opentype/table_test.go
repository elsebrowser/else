package opentype

import "testing"

func TestOffsets(t *testing.T) {
	data := Table{0, 0, 0, 4, 0, 42}
	if data.Offset32(0).U16(0) != 42 || data.At(0) != nil || data.At0(0).U32(0) != 4 {
		t.Fatal("relative offset")
	}
	for _, i := range []int{-1, 3, 4, 5, 6, 7} {
		if data.Offset32(i) != nil || data.U32(i) != 0 {
			t.Fatal(i)
		}
	}
	for i := range len(data) {
		if data[:i].Offset32(0).U16(0) != 0 {
			t.Fatal(i)
		}
	}
}
