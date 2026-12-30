package main

import (
	"net/url"
	"testing"
	"testing/fstest"
)

func TestRangeTransport(t *testing.T) {
	base, _ := url.Parse(origin + "/fetch/range/")
	f := &files{root: fstest.MapFS{"media/sine440.mp3": {Data: []byte("abcdef")}}}
	s := newRangeServer(f, base)
	defer s.resources.Close()
	u, _ := base.Parse("resources/video-with-aged-proxy-cache.py")
	resp := s.resources.Send(t.Context(), "GET", u, [][2]string{{"Range", "bytes=1-3"}}, nil)
	if resp == nil || resp.Status != 206 || string(resp.Body) != "bcd" {
		t.Fatal(resp)
	}
	u, _ = base.Parse("resources/long-wav.py?accept-encoding-key=key")
	resp = s.resources.Send(t.Context(), "GET", u, [][2]string{{"Range", "bytes=0-3"}}, nil)
	if resp == nil || string(resp.Body) != "RIFF" || s.stash["key"] != "identity" {
		t.Fatal(resp)
	}
}
