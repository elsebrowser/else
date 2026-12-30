package snapshot

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestAddDoctype(t *testing.T) {
	const added = "<!DOCTYPE html>"
	for _, tc := range []struct{ kind, body, want string }{
		{"text/html; charset=utf-8", "<html><p>One", added + "<html><p>One"},
		{"text/html", "\ufeff<p>One", "\ufeff" + added + "<p>One"},
		{"", "<html><p>One", added + "<html><p>One"},
		{"text/html", "One <!doctype html>", added + "One <!doctype html>"},
		{"text/html", "\n<!-- note --> <!DocType html><p>One", ""},
		{"text/html", "\ufeff<!doctype html><p>One", ""},
		{"text/html", "", ""},
		{"text/html", "\xff\xfe<\x00p\x00>\x00", ""},
		{"text/plain", "One", ""},
		{"application/xhtml+xml", "<html/>", ""},
	} {
		if tc.want == "" {
			tc.want = tc.body
		}
		if got := string(AddDoctype(tc.kind, []byte(tc.body))); got != tc.want {
			t.Errorf("%s %q: got %q", tc.kind, tc.body, got)
		}
	}
}

func TestRecordingsHaveDoctypes(t *testing.T) {
	const page = "<p>One"
	req, _ := http.NewRequest("GET", "https://example.org/", nil)
	fetch := func(s *Session, kind string) string {
		t.Helper()
		resp, err := s.Wrap(kind, roundTrip(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, ContentLength: int64(len(page)), Body: io.NopCloser(strings.NewReader(page)), Header: http.Header{"Content-Type": {"text/html; charset=utf-8"}}}, nil
		})).RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || resp.ContentLength != int64(len(body)) {
			t.Fatal(resp.ContentLength, len(body), err)
		}
		return string(body)
	}
	live := Record()
	if got := fetch(live, "Document"); got != "<!DOCTYPE html>"+page {
		t.Fatal(got)
	}
	raw, err := live.Finish()
	if err != nil {
		t.Fatal(err)
	}
	s, err := Replay(raw)
	if err != nil || s.Changed() || fetch(s, "Document") != "<!DOCTYPE html>"+page {
		t.Fatal("new recording", err)
	}
	// An older recording holds the page as the site sent it.
	old := Record()
	fetch(old, "Document")
	old.entries[0].body, old.entries[0].Length = []byte(page), int64(len(page))
	if raw, err = old.Finish(); err != nil {
		t.Fatal(err)
	}
	s, err = Replay(raw)
	if err != nil || !s.Changed() || fetch(s, "Document") != "<!DOCTYPE html>"+page {
		t.Fatal("older recording", err)
	}
}

func TestAddCharset(t *testing.T) {
	const added = "text/html; charset=utf-8"
	for _, tc := range []struct{ kind, body, want string }{
		{"text/html", "<p>ß", added},
		{"text/html; charset=", "<p>ß", added},
		{"text/html; charset=windows-1252", "<p>One", ""},
		{"text/html", `<META http-equiv=Content-Type content="text/html; charset=windows-1252"><p>One`, ""},
		{"text/html", "<p>\xdf", ""},
		{"text/css", "p{}", ""},
	} {
		header := http.Header{"Content-Type": {tc.kind}}
		changed := AddCharset(header, []byte(tc.body))
		if tc.want == "" {
			tc.want = tc.kind
		}
		if got := header.Get("Content-Type"); got != tc.want || changed != (tc.want != tc.kind) {
			t.Errorf("%s %q: got %q, %t", tc.kind, tc.body, got, changed)
		}
	}
}

// Recordings imported from a browser export can have lost their encoding.
func TestReplayAddsCharset(t *testing.T) {
	req, _ := http.NewRequest("GET", "https://example.org/", nil)
	old := Record()
	resp, err := old.Wrap("Document", roundTrip(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, ContentLength: -1, Body: io.NopCloser(strings.NewReader("<!doctype html><p>ß")), Header: http.Header{"Content-Type": {"text/html"}}}, nil
	})).RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	raw, err := old.Finish()
	if err != nil {
		t.Fatal(err)
	}
	s, err := Replay(raw)
	if err != nil || !s.Changed() {
		t.Fatal("recording not changed", err)
	}
	if resp, err = s.Wrap("Document", nil).RoundTrip(req); err != nil || resp.Header.Get("Content-Type") != "text/html; charset=utf-8" {
		t.Fatal(resp, err)
	}
}
