package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/lib/ipc"
)

func TestBinaryLayoutPipe(t *testing.T) {
	const req = `{"type":"layout","requestID":1,"geometry":"unknown","url":"about:welcome","width":960,"scale":2}
{"type":"layout","requestID":2,"generation":1,"geometry":"binary-v2","url":"about:welcome","width":960,"scale":2}
{"type":"layout","requestID":3,"generation":1,"width":960,"scale":2}
`
	var stream bytes.Buffer
	if err := serveFixture(strings.NewReader(req), &stream); err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(&stream)
	read := func() event {
		t.Helper()
		line, err := reader.ReadBytes('\n')
		if err != nil {
			t.Fatal(err)
		}
		var header event
		if err = json.Unmarshal(line, &header); err != nil {
			t.Fatal(err)
		}
		return header
	}
	if bad := read(); bad.Type != "error" || bad.RequestID != 1 || bad.Bytes != 0 {
		t.Fatal("unknown format accepted")
	}
	binary := read()
	if binary.Type != "layout" || binary.LayoutID != 1 || binary.Geometry != "binary-v2" || binary.Bytes < 12 || binary.Runs != nil || binary.Links != nil || binary.Back {
		t.Fatal("bad binary header")
	}
	payload := make([]byte, binary.Bytes)
	if _, err := io.ReadFull(reader, payload); err != nil {
		t.Fatal(err)
	}
	plain := read()
	expected, err := ipc.EncodeGeometry(plain.Runs, plain.Links, plain.Cursors)
	if err != nil || plain.LayoutID != binary.LayoutID || plain.Bytes != 0 || !bytes.Equal(expected, payload) {
		t.Fatal("binary and JSON geometry differ")
	}
}
