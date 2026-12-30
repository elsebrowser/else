package main

import (
	"bytes"
	"encoding/binary"
	"testing"

	"github.com/elsebrowser/else/internal/script/protocol"
)

func TestSupervisedRequest(t *testing.T) {
	const valid = `{"Window":{"Width":320},"Scripts":[{"Code":"let x=1"}]}`
	for _, tc := range []struct {
		input string
		size  int
	}{
		{valid, len(valid)}, {valid, len(valid) + 1}, {valid, protocol.MaxRequest + 1},
		{`{}{}`, 4}, {`{"Window":{"Driver":true}}`, -1}, {`{"Window":{"Frames":4}}`, -1},
		{`{"Window":{"Driver":true,"Driver":false}}`, -1}, {`{"window":{}}`, -1},
		{`{"unknown":true}`, -1}, {"", 0},
	} {
		var in bytes.Buffer
		size := tc.size
		if size < 0 {
			size = len(tc.input)
		}
		binary.Write(&in, binary.BigEndian, uint32(size))
		in.WriteString(tc.input)
		if tc.input == valid && size == len(valid) {
			in.WriteString("next")
			req, err := readRequest(&in, true)
			if err != nil || req.Window.Width != 320 || in.String() != "next" {
				t.Fatal(err, req.Window.Width, in.String())
			}
		} else if _, err := readRequest(&in, true); err == nil {
			t.Errorf("accepted %q with size %d", tc.input, size)
		}
	}
}
