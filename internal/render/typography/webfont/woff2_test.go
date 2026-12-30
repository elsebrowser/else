package webfont

import (
	"bytes"
	"encoding/binary"
	"os"
	"testing"
)

// Unmodified https://ghostlinux.dev/assets/raleway-latin.woff2 (see testdata/OFL.txt).
func raleway(t testing.TB) []byte {
	t.Helper()
	data, err := os.ReadFile("../../graphics/testdata/raleway-latin.woff2")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestWOFF2Limits(t *testing.T) {
	data := raleway(t)
	be := binary.BigEndian
	size := int(be.Uint32(data[16:]))
	if f := decodeWOFF2(data, size); f == nil || !f.IsVariable() {
		t.Fatal("valid variable font rejected at limit")
	}
	if decodeWOFF2(data, size-1) != nil {
		t.Fatal("accepted oversized font")
	}
	understated := bytes.Clone(data)
	be.PutUint32(understated[16:], 4096)
	if FitsWOFF2(understated, 4096) {
		t.Fatal("trusted understated header")
	}
	meta := bytes.Clone(data)
	be.PutUint32(meta[36:], 1024)
	if FitsWOFF2(meta, size) {
		t.Fatal("ignored metadata")
	}
	for _, bad := range [][]byte{nil, data[:48], data[:len(data)/2], []byte("broken")} {
		if decodeWOFF2(bad, size) != nil {
			t.Fatal("accepted invalid data")
		}
	}
}
