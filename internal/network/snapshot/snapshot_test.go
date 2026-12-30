package snapshot

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/lib/resource"
)

func TestReplayNeverFallsThrough(t *testing.T) {
	live := Record()
	url := "https://example.org/asset?v=1"
	req, _ := http.NewRequest("GET", url, nil)
	transport := live.Wrap("Image", roundTrip(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, ContentLength: 5, Body: io.NopCloser(strings.NewReader("image")), Header: http.Header{"Set-Cookie": {"private"}, "Content-Type": {"image/png"}}}, nil
	}))
	resp, err := transport.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	raw, err := live.Finish()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Replay(raw[:len(raw)/2]); err == nil {
		t.Fatal("accepted truncated snapshot")
	}
	offline, err := Replay(raw)
	if err != nil {
		t.Fatal(err)
	}
	tr := offline.Wrap("Image", roundTrip(func(*http.Request) (*http.Response, error) {
		t.Fatal("replay reached network")
		return nil, nil
	}))
	got, err := tr.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(got.Body)
	got.Body.Close()
	if string(body) != "image" || got.Header.Get("Content-Type") != "image/png" || got.Header.Get("Set-Cookie") != "" {
		t.Fatal(got.Header, string(body))
	}
	req.URL.RawQuery = "v=2"
	if _, err := tr.RoundTrip(req); err == nil {
		t.Fatal("unknown resource was served")
	}
	if _, err := offline.Finish(); err == nil {
		t.Fatal("missing resource should prevent scoring")
	}
}

func TestReplayWithoutMovies(t *testing.T) {
	live := Record()
	page, _ := http.NewRequest("GET", "https://example.org/", nil)
	resp, err := live.Wrap("Document", roundTrip(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("<!doctype html>")), Header: http.Header{"Content-Type": {"text/html"}}}, nil
	})).RoundTrip(page)
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	raw, err := live.Finish()
	if err != nil {
		t.Fatal(err)
	}
	for _, skip := range []bool{false, true} {
		s, err := Replay(raw)
		if err != nil {
			t.Fatal(err)
		}
		s.NoVideo = skip
		req, _ := http.NewRequest("GET", "https://example.org/a.mp4", nil)
		resp, err := s.Wrap("Video", nil).RoundTrip(req)
		if skip && (err != nil || resp.StatusCode != 404) || !skip && err == nil {
			t.Fatal(skip, resp, err)
		}
		if _, err := s.Finish(); (err == nil) != skip {
			t.Fatal(skip, err)
		}
	}
}

func TestCloneReplay(t *testing.T) {
	req, _ := http.NewRequest("GET", "https://example.org/", nil)
	key := requestKey("Document", req.URL, "")
	original := &Session{changed: true, har: true, replay: map[string][]entry{key: {
		{Status: 200, body: []byte("first")}, {Status: 200, body: []byte("second")},
	}}}
	clone := original.CloneReplay()
	if !clone.Changed() || !clone.har {
		t.Fatal("lost replay settings")
	}
	for _, s := range []*Session{original, clone} {
		tr := s.Wrap("Document", nil)
		for _, want := range []string{"first", "second"} {
			resp, err := tr.RoundTrip(req)
			if err != nil {
				t.Fatal(err)
			}
			body, err := io.ReadAll(resp.Body)
			resp.Body.Close()
			if err != nil || string(body) != want {
				t.Fatalf("got %q, %v, want %q", body, err, want)
			}
		}
	}
	missing, _ := http.NewRequest("GET", "https://example.org/missing", nil)
	if _, err := clone.Wrap("Document", nil).RoundTrip(missing); err == nil {
		t.Fatal("expected a miss")
	}
	if _, err := original.Finish(); err != nil {
		t.Fatal("clone changed original", err)
	}
}

func TestReplayChallenge(t *testing.T) {
	live := Record()
	req, _ := http.NewRequest("GET", "https://example.org/", nil)
	resp, err := live.Wrap("Document", roundTrip(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: 403,
			Header:     http.Header{"Content-Type": {"text/html"}, "Cf-Mitigated": {"challenge"}},
			Body:       io.NopCloser(strings.NewReader("<!doctype html><p>Verify</p>")),
		}, nil
	})).RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	raw, err := live.Finish()
	if err != nil {
		t.Fatal(err)
	}
	offline, err := Replay(raw)
	if err != nil {
		t.Fatal(err)
	}
	got, err := offline.Wrap("Document", nil).RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	defer got.Body.Close()
	if got.StatusCode != 403 || got.Header.Get("Cf-Mitigated") != "challenge" {
		t.Fatal(got.StatusCode, got.Header)
	}
}

func TestRecordingBudgetWhileReading(t *testing.T) {
	s := Record()
	s.captured = MaxBytes - 4
	req, _ := http.NewRequest("GET", "https://localhost/", nil)
	transport := s.Wrap("Image", roundTrip(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("image"))}, nil
	}))
	resp, err := transport.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || string(data) != "image" {
		t.Fatal("recording changed the response", err)
	}
	if _, err = s.Finish(); err == nil || len(s.entries[0].body) != 0 || s.captured != MaxBytes-4 {
		t.Fatal("retained oversized recording")
	}
}

func TestFrameInspectionBudget(t *testing.T) {
	req, _ := http.NewRequest("GET", "https://localhost/", nil)
	src := strings.NewReader(strings.Repeat("x", int(resource.MaxFrameBytes)+100))
	resp, err := Record().Wrap("Frame", roundTrip(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, ContentLength: -1, Body: io.NopCloser(src)}, nil
	})).RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if src.Len() != 99 {
		t.Fatalf("frame inspection left %d bytes", src.Len())
	}
}
