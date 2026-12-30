package forms

import (
	"io"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/lib/ipc"
)

func TestPostEncoding(t *testing.T) {
	fields := []Field{{Name: "x", Value: "a\rb\nc\r\nd"}, {Name: "x", Value: "*~.txt", File: &ipc.Upload{Size: 7}}}
	read := func(encoding string) (string, string, error) {
		r, typ, length, err := Post(&ipc.Submission{Fields: fields, Stream: io.NopCloser(strings.NewReader("private"))}, encoding)
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(r)
		if int64(len(b)) != length {
			t.Fatal("incorrect content length", length, len(b))
		}
		return string(b), typ, err
	}
	for _, tc := range []struct{ encoding, typ, want string }{
		{"", "application/x-www-form-urlencoded", "x=a%0D%0Ab%0D%0Ac%0D%0Ad&x=*%7E.txt"},
		{"text/plain", "text/plain", "x=a\r\nb\r\nc\r\nd\r\nx=*~.txt\r\n"},
	} {
		body, typ, err := read(tc.encoding)
		if err != nil || typ != tc.typ || body != tc.want {
			t.Errorf("%s: %q %q %v", tc.encoding, body, typ, err)
		}
	}
	fields[1].Name = "a\"\nb"
	fields[1].Value = "f\r\nInjected: yes"
	body, typ, err := read("multipart/form-data")
	if err != nil || !strings.HasPrefix(typ, "multipart/form-data; boundary=") || !strings.Contains(body, `name="a%22%0D%0Ab"; filename="f%0D%0AInjected: yes"`) || !strings.Contains(body, "\r\n\r\na\r\nb\r\nc\r\nd\r\n") {
		t.Fatalf("%q %q %v", body, typ, err)
	}
}
