package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestNavigationProgress(t *testing.T) {
	// Hold each subresource until the previous completion reaches the reader.
	release := make(chan struct{}, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, `<link rel="stylesheet" href="/s.css"><p>Article</p><img src="/missing.png">`)
		case "/second":
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, "<p>Second page</p>")
		case "/s.css":
			<-release
			w.Header().Set("Content-Type", "text/css")
			io.WriteString(w, "p {color: blue}")
		default:
			<-release
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	defer close(release)
	var input bytes.Buffer
	enc := json.NewEncoder(&input)
	r := request{Type: "layout", RequestID: 7, Generation: 1, URL: srv.URL + "/", Width: 480, Scale: 1, Native: true, Progress: true, Scheduling: concurrentTiles, Geometry: binaryGeometry}
	enc.Encode(r)
	// The next navigation uses the original single-response protocol.
	r.RequestID, r.Generation, r.Progress = 8, 2, false
	r.URL = srv.URL + "/second"
	enc.Encode(r)
	recv, out := io.Pipe()
	defer recv.Close()
	timer := time.AfterFunc(5*time.Second, func() { recv.Close() })
	defer timer.Stop()
	go func() { out.CloseWithError(serveFixture(&input, out)) }()
	rd := bufio.NewReader(recv)
	for i := 1; i <= 3; i++ {
		h, data := readFrame(t, rd)
		if h.Type != "progress" || h.RequestID != 7 || h.Completed != i || len(data) != 0 {
			t.Fatalf("expected progress %d, got %+v", i, h)
		}
		if h.Exchange == nil || h.Exchange.Status != []int{200, 200, 404}[i-1] {
			t.Fatalf("missing live request %d: %+v", i, h.Exchange)
		}
		if i < 3 {
			release <- struct{}{}
		}
	}
	for _, id := range []int64{7, 8} {
		h, data := readFrame(t, rd)
		if h.Type != "layout" || h.RequestID != id || len(data) == 0 {
			t.Fatalf("expected layout %d, got %+v", id, h)
		}
	}
	if _, err := rd.ReadByte(); err != io.EOF {
		t.Fatalf("unexpected trailing frame or error: %v", err)
	}
}
