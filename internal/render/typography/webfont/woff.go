package webfont

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"io"
)

// expandWOFF returns the plain font in a WOFF 1 file, whose tables are each
// compressed on their own. It is nil for a broken file, or a font of more than
// limit bytes.
func expandWOFF(data []byte, limit int) []byte {
	be := binary.BigEndian
	if len(data) < 44 || string(data[:4]) != "wOFF" || uint64(be.Uint32(data[8:])) != uint64(len(data)) {
		return nil
	}
	count := int(be.Uint16(data[12:]))
	first := 44 + 20*count
	if count == 0 || first > len(data) {
		return nil
	}
	total := 12 + 16*count
	for i := range count {
		size := uint64(be.Uint32(data[44+20*i+12:]))
		if size > uint64(limit) {
			return nil
		}
		if total += int(size+3) &^ 3; total > limit {
			return nil
		}
	}
	out := make([]byte, 12+16*count, total)
	copy(out, data[4:8])
	be.PutUint16(out[4:], uint16(count))
	search, power := 16, 0
	for search*2 <= 16*count {
		search, power = search*2, power+1
	}
	be.PutUint16(out[6:], uint16(search))
	be.PutUint16(out[8:], uint16(power))
	be.PutUint16(out[10:], uint16(16*count-search))
	head := 0
	for i := range count {
		entry := data[44+20*i:]
		offset, packed, size := uint64(be.Uint32(entry[4:])), uint64(be.Uint32(entry[8:])), int(be.Uint32(entry[12:]))
		if offset < uint64(first) || offset+packed > uint64(len(data)) || packed > uint64(size) {
			return nil
		}
		record := out[12+16*i:]
		copy(record, entry[:4])
		copy(record[4:], entry[16:20])
		be.PutUint32(record[8:], uint32(len(out)))
		be.PutUint32(record[12:], uint32(size))
		table := data[offset : offset+packed]
		start := len(out)
		out = out[:start+size]
		if int(packed) < size {
			if !inflateTable(table, out[start:]) {
				return nil
			}
		} else {
			copy(out[start:], table)
		}
		if string(entry[:4]) == "head" && size >= 12 {
			head = start
		}
		out = append(out, make([]byte, -size&3)...)
	}
	// The sum of the file covers where its tables are, which may have changed.
	if head > 0 {
		be.PutUint32(out[head+8:], 0)
		var sum uint32
		for i := 0; i < len(out); i += 4 {
			sum += be.Uint32(out[i:])
		}
		be.PutUint32(out[head+8:], 0xb1b0afba-sum)
	}
	return out
}

func inflateTable(packed, dst []byte) bool {
	r, err := zlib.NewReader(bytes.NewReader(packed))
	if err != nil {
		return false
	}
	defer r.Close()
	if _, err := io.ReadFull(r, dst); err != nil {
		return false
	}
	// Read through the checksum even if ReadFull got the requested size.
	var extra [1]byte
	n, err := r.Read(extra[:])
	return n == 0 && err == io.EOF
}
