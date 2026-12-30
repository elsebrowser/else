package ipc

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

func TestSwiftCommands(t *testing.T) {
	// A malformed line is recoverable. Even a complete JSON object at EOF
	// does not count as a command without its newline.
	const stream = `{
{"type":"layout","action":"load","requestID":9,"geometry":"binary-v2","scheduling":"concurrent-v1","submission":{"form":2,"fields":[{"name":"q","value":"a\nb"}]}}
{"type":"cancel","requestIDs":[9]}
{"type":"load","submission":{"form":2}}`
	r := NewReader(iotest.OneByteReader(strings.NewReader(stream)))
	var bad, layout, control Request
	if !r.Next() || r.Decode(&bad) == nil {
		t.Fatal("accepted malformed request")
	}
	if !r.Next() || r.Decode(&layout) != nil || layout.Type != "layout" || layout.Action != "load" || layout.RequestID != 9 || layout.Geometry != BinaryGeometry || layout.Scheduling != ConcurrentTiles {
		t.Fatalf("layout: %+v", layout)
	}
	s := layout.Submission
	if s == nil || s.Form != 2 || len(s.Fields) != 1 || s.Fields[0] != (Field{Name: "q", Value: "a\nb"}) {
		t.Fatalf("form: %+v", s)
	}
	if !r.Next() || r.Decode(&control) != nil || control.Type != "cancel" || len(control.RequestIDs) != 1 || control.RequestIDs[0] != 9 {
		t.Fatalf("control: %+v", control)
	}
	if r.Next() || r.Err() != nil {
		t.Fatalf("partial last command or unexpected error: %v", r.Err())
	}
}

func TestReplyFraming(t *testing.T) {
	var out bytes.Buffer
	w := NewWriter(&out)
	for _, h := range []Event{{Type: "progress", Completed: 1, RequestID: 7}, {Type: "rgba", Width: 1, Height: 1, Scale: 1, Bytes: 4, RequestID: 7}, {Type: "clearData"}} {
		if err := w.Write(h, []byte{10, 0, 255, 10}[:h.Bytes]); err != nil {
			t.Fatal(err)
		}
	}
	const want = `{"completed":1,"requestID":7,"target":0,"top":0,"documentHeight":0,"width":0,"height":0,"back":false,"forward":false,"url":"","title":"","type":"progress"}
{"requestID":7,"target":0,"top":0,"documentHeight":0,"width":1,"height":1,"back":false,"forward":false,"url":"","title":"","type":"rgba","bytes":4,"scale":1}
` + "\n\x00\xff\n" + `{"target":0,"top":0,"documentHeight":0,"width":0,"height":0,"back":false,"forward":false,"url":"","title":"","type":"clearData"}
`
	if out.String() != want {
		t.Fatalf("unexpected framing: %q", out.Bytes())
	}
}

type shortPayload struct{}

func (shortPayload) Write(p []byte) (int, error) {
	if len(p) == 4 {
		return 3, nil
	}
	return len(p), nil
}
func TestShortPayload(t *testing.T) {
	if err := NewWriter(shortPayload{}).Write(Event{Type: "tile", Bytes: 4}, make([]byte, 4)); err != io.ErrShortWrite {
		t.Fatalf("got %v", err)
	}
}

func TestLegacyTypeErrors(t *testing.T) {
	for input, want := range map[string]string{
		`[]`:                              "main.request",
		`{"width":"bad"}`:                 "request.width of type int",
		`{"submission":true}`:             "request.submission of type main.submission",
		`{"submission":{"fields":false}}`: "request.submission.fields of type []forms.Field",
	} {
		r := NewReader(strings.NewReader(input + "\n"))
		if !r.Next() {
			t.Fatal("missing command")
		}
		if err := r.Decode(&Request{}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want %q", input, err, want)
		}
	}
}
