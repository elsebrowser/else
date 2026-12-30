package engine

import (
	"encoding/base64"
	"testing"
)

func TestSniffedBlobImage(t *testing.T) {
	for _, tc := range []struct{ header, media string }{
		{"\x89PNG\r\n\x1a\n", "image/png"},
		{"\xff\xd8\xff", "image/jpeg"},
		{"GIF87a", "image/gif"},
		{"GIF89a", "image/gif"},
		{"RIFF\x30\x00\x00\x00WEBPVP8L", "image/webp"},
		{"BM", "image/bmp"},
		{"\x00\x00\x01\x00", "image/x-icon"},
		{"\x00\x00\x02\x00", "image/x-icon"},
		{"RIFF", "application/octet-stream"},
		{"RIFF1234WAVE", "application/octet-stream"},
		{"<html>", "application/octet-stream"},
	} {
		body := ";base64," + base64.StdEncoding.EncodeToString([]byte(tc.header))
		if got, want := sniffed("data:application/octet-stream"+body), "data:"+tc.media+body; got != want {
			t.Errorf("%q: got %q, want %q", tc.header, got, want)
		}
	}
}
