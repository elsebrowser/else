package session

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/elsebrowser/else/internal/network/client"
)

func TestFragments(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<a href="#a%20b">jump</a><a name="a b"></a><h2 id="a b">Found</h2><a name="legacy"></a>`)
	}))
	defer server.Close()
	ctx := context.Background()
	s := New(client.New())
	if err := s.Open(ctx, server.URL+"/?v=1"); err != nil {
		t.Fatal(err)
	}
	initial := s.Page()
	if err := s.Follow(ctx, initial.Body[0].Links[0]); err != nil {
		t.Fatal(err)
	}
	if target := s.Target(); target == nil || target.Data != "h2" || s.Page().DOM != initial.DOM || initial.URL.Fragment != "" {
		t.Fatal("fragment did not reuse document or preserve original URL")
	}
	for _, fragment := range []string{"#legacy", "#absent", "#"} {
		if err := s.Open(ctx, fragment); err != nil {
			t.Fatal(err)
		}
		if (s.Target() != nil) != (fragment == "#legacy") {
			t.Fatalf("unexpected target for %s", fragment)
		}
	}
	if hits.Load() != 1 {
		t.Fatal("fragment navigation fetched again")
	}
	if err := s.Open(ctx, server.URL+"/?v=2#legacy"); err != nil || hits.Load() != 2 || s.Target() == nil {
		t.Fatalf("different query: %v", err)
	}
}
