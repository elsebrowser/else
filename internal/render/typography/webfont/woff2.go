package webfont

import (
	"bytes"
	"encoding/binary"

	"github.com/coalaura/fonts"
	"github.com/coalaura/fonts/woff2"
)

// MaxPageBytes limits the decoded fonts of one page.
const MaxPageBytes = 16 << 20

// MaxPageFaces limits the font files of one page. A family split by script and
// weight easily has a dozen.
const MaxPageFaces = 32

// MaxDecodedBytes limits a single web font independently of the HTTP limit.
var MaxDecodedBytes = 8 << 20

func decodeWOFF2(data []byte, limit int) *fonts.Font {
	if !FitsWOFF2(data, limit) {
		return nil
	}
	f, err := woff2.Decode(data)
	if err != nil || f.DataSize() > limit {
		return nil
	}
	return f
}

// FitsWOFF2 reports whether a font decodes to no more than limit bytes.
// The decoder sizes its Brotli buffer from the table directory, not
// totalSfntSize, which is only advisory. Check the directory sizes and the
// separate metadata stream first, then that the blocks fill the file exactly.
func FitsWOFF2(data []byte, limit int) bool {
	if limit <= 0 || len(data) < 48 || string(data[:4]) != "wOF2" || string(data[4:8]) == "ttcf" {
		return false
	}
	be := binary.BigEndian
	count := int(be.Uint16(data[12:]))
	metadata := uint64(be.Uint32(data[36:]))
	original := uint64(12 + 16*count)
	if count == 0 || count > 4095 || uint64(be.Uint32(data[16:]))+metadata > uint64(limit) || int(be.Uint32(data[8:])) != len(data) {
		return false
	}
	dir := bytes.NewReader(data[48:])
	var transformed uint64
	for range count {
		flags, err := dir.ReadByte()
		if err != nil {
			return false
		}
		index := flags & 63
		glyph := index == 10 || index == 11
		if index == 63 {
			var tag [4]byte
			if n, _ := dir.Read(tag[:]); n != 4 {
				return false
			}
			glyph = string(tag[:]) == "glyf" || string(tag[:]) == "loca"
		}
		size, ok := base128(dir)
		if !ok {
			return false
		}
		original += (size + 3) &^ 3
		if glyph == (flags>>6 == 0) {
			size, ok = base128(dir)
			if !ok {
				return false
			}
		}
		transformed += size
		if max(original, transformed)+metadata > uint64(limit) {
			return false
		}
	}
	// Reject data between or after the blocks: the compressed tables, then
	// optional metadata and private data, each starting on a 4-byte boundary.
	end := uint64(len(data)-dir.Len()) + uint64(be.Uint32(data[20:]))
	for _, at := range []int{28, 40} {
		offset, size := uint64(be.Uint32(data[at:])), uint64(be.Uint32(data[at+4:]))
		if offset == 0 && size == 0 {
			continue
		}
		if offset != (end+3)&^3 || size == 0 {
			return false
		}
		end = offset + size
	}
	return end == uint64(len(data)) || (end+3)&^3 == uint64(len(data))
}

// WOFF2 UIntBase128 uses the most significant group first.
func base128(r *bytes.Reader) (uint64, bool) {
	var x uint64
	for i := 0; i < 5; i++ {
		b, err := r.ReadByte()
		if err != nil || i == 0 && b == 0x80 {
			return 0, false
		}
		x = x<<7 | uint64(b&127)
		if b < 128 {
			return x, x <= 0xffffffff
		}
	}
	return 0, false
}
