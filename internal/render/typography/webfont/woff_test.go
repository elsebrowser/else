package webfont

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"testing"

	"github.com/elsebrowser/else/internal/lib/content"
	"golang.org/x/image/font/gofont/goregular"
)

// packWOFF makes a WOFF 1 file of a plain font.
func packWOFF(plain []byte) []byte {
	be := binary.BigEndian
	count := int(be.Uint16(plain[4:]))
	out := make([]byte, 44+20*count)
	copy(out, "wOFF")
	copy(out[4:], plain[:4])
	be.PutUint16(out[12:], uint16(count))
	be.PutUint32(out[16:], uint32(len(plain)))
	for i := range count {
		record, entry := plain[12+16*i:], out[44+20*i:44+20*i+20]
		offset, size := be.Uint32(record[8:]), be.Uint32(record[12:])
		table := plain[offset : offset+size]
		var packed bytes.Buffer
		w := zlib.NewWriter(&packed)
		w.Write(table)
		w.Close()
		if packed.Len() < len(table) {
			table = packed.Bytes()
		}
		copy(entry, record[:4])
		be.PutUint32(entry[4:], uint32(len(out)))
		be.PutUint32(entry[8:], uint32(len(table)))
		be.PutUint32(entry[12:], size)
		copy(entry[16:], record[4:8])
		out = append(out, table...)
		out = append(out, make([]byte, -len(table)&3)...)
	}
	be.PutUint32(out[8:], uint32(len(out)))
	return out
}

func TestWOFF(t *testing.T) {
	data := packWOFF(goregular.TTF)
	remaining := MaxPageBytes
	if Parse(&content.Document{Body: data, MediaType: "font/woff"}, &remaining) == nil {
		t.Fatal("valid font rejected")
	}
	size := MaxPageBytes - remaining
	if size < len(goregular.TTF)-64 || size > len(goregular.TTF)+64 {
		t.Fatalf("counted %d bytes for a font of %d", size, len(goregular.TTF))
	}
	if expandWOFF(data, size) == nil || expandWOFF(data, size-1) != nil {
		t.Fatal("the limit isn't the size of the plain font")
	}
	understated := bytes.Clone(data)
	binary.BigEndian.PutUint32(understated[44+12:], 1)
	outside := bytes.Clone(data)
	binary.BigEndian.PutUint32(outside[44+4:], uint32(len(data)))
	for _, bad := range [][]byte{nil, data[:44], data[:len(data)/2], understated, outside} {
		if expandWOFF(bad, MaxDecodedBytes) != nil {
			t.Fatal("accepted invalid data")
		}
	}
}

func TestWOFFTableIntegrity(t *testing.T) {
	data := packWOFF(goregular.TTF)
	be := binary.BigEndian
	for i := range int(be.Uint16(data[12:])) {
		entry := data[44+20*i:]
		offset, packed, size := be.Uint32(entry[4:]), be.Uint32(entry[8:]), be.Uint32(entry[12:])
		if packed >= size {
			continue
		}
		bad := bytes.Clone(data)
		bad[offset+packed-1] ^= 1
		if expandWOFF(bad, MaxDecodedBytes) != nil {
			t.Error("accepted a failed table checksum")
		}
		if expandWOFF(data, MaxDecodedBytes) == nil {
			t.Fatal("valid font failed after rejected table")
		}
		return
	}
	t.Fatal("fixture has no compressed table")
}
