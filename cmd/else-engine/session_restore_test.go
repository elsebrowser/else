package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
)

func TestMacSessionRestore(t *testing.T) {
	if os.Getenv("ELSE_MAC_TEST") != "1" {
		t.Skip("requires the native app")
	}
	var pages, submissions atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/submit" {
			if r.Method != "POST" || r.FormValue("q") != "sensitive" {
				t.Errorf("unexpected submission %s", r.Method)
			}
			submissions.Add(1)
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, "<p>Submitted</p>")
			return
		}
		if r.Method != "GET" || r.URL.Path != "/article" || r.URL.RawQuery != "" || r.Header.Get("Cookie") != "" {
			t.Errorf("unexpected session request %s %s", r.Method, r.URL)
		}
		pages.Add(1)
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<title>Private title</title><form method=post action=/submit><input name=q><button>Submit</button></form><form><input type=password name=password></form><div style="height:4800px">Article</div>`)
	}))
	defer srv.Close()
	nativeFixture(t, "--session-fixture", srv.URL)
	if pages.Load() != 4 || submissions.Load() != 1 {
		t.Fatalf("got %d page loads and %d submissions, want 2 initial, 1 lazy, 1 automatic and a single POST", pages.Load(), submissions.Load())
	}
}
