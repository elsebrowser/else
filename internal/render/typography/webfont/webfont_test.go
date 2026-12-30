package webfont

import (
	"bytes"
	"slices"
	"testing"

	"golang.org/x/image/font/gofont/goregular"
)

// An axis map with nothing in it changes nothing, though the decoder of fonts
// refuses it.
func TestWholeAxisMaps(t *testing.T) {
	head := []byte{0, 1, 0, 0, 0, 0, 0, 2}
	same := []byte{0, 3, 0xc0, 0, 0xc0, 0, 0, 0, 0, 0, 0x40, 0, 0x40, 0}
	empty := slices.Concat(head, []byte{0, 0}, same)
	if got := wholeAxisMaps(empty); !slices.Equal(got, slices.Concat(head, same, same)) {
		t.Errorf("got %x", got)
	}
	for _, cut := range [][]byte{nil, head, empty[:12]} {
		if got := wholeAxisMaps(cut); !slices.Equal(got, cut) {
			t.Errorf("%x became %x", cut, got)
		}
	}
}

// Checksums that are out of date don't stop a font from being used.
func TestStaleChecksums(t *testing.T) {
	for name, at := range map[string]int{"table": 12 + 4, "whole": -1} {
		font := bytes.Clone(goregular.TTF)
		if at < 0 {
			for i := 12; string(font[i:i+4]) != "head"; i += 16 {
				at = i + 16
			}
			at = int(font[at+8])<<24 | int(font[at+9])<<16 | int(font[at+10])<<8 | int(font[at+11]) + 8
		}
		font[at] ^= 0x55
		before := bytes.Clone(font)
		left := 1 << 24
		if Parse(Document(font), &left) == nil {
			t.Errorf("%s: refused", name)
		}
		if !bytes.Equal(font, before) {
			t.Errorf("%s: the font was changed", name)
		}
	}
}
