package session

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/elsebrowser/else/internal/network/client"
)

func TestHistory(t *testing.T) {
	var hits atomic.Int32
	var failA atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path == "/missing" || (r.URL.Path == "/a" && failA.Load()) {
			http.NotFound(w, r)
			return
		}
		fmt.Fprintf(w, "<title>%s</title><p id='x'>Text</p>", r.URL.Path)
	}))
	defer server.Close()
	ctx := context.Background()
	s := New(client.New())
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	if s.CanGoBack() || s.CanGoForward() || s.Back(ctx) == nil || s.Forward(ctx) == nil || s.Reload(ctx) == nil {
		t.Fatal("empty history allowed navigation")
	}
	must(s.Open(ctx, server.URL+"/a"))
	must(s.Open(ctx, "#x"))
	must(s.Back(ctx))
	if s.Target() != nil || s.CanGoBack() || !s.CanGoForward() {
		t.Fatal("bad fragment back")
	}
	must(s.Forward(ctx))
	if s.Target() == nil || hits.Load() != 1 {
		t.Fatal("fragment traversal refetched")
	}
	must(s.Open(ctx, server.URL+"/b"))
	b := s.Page()
	failA.Store(true)
	if s.Back(ctx) == nil || s.Page() != b || s.CanGoForward() {
		t.Fatal("failed back moved cursor")
	}
	failA.Store(false)
	must(s.Back(ctx))
	a := s.Page()
	if a.Title != "/a" || s.Target() == nil || !s.CanGoForward() {
		t.Fatal("back failed to restore fragment")
	}
	if s.Open(ctx, server.URL+"/missing") == nil || s.Page() != a || !s.CanGoForward() {
		t.Fatal("failed open discarded forward history")
	}
	must(s.Reload(ctx))
	if s.Page() == a || s.Page().DOM == a.DOM || !s.CanGoForward() || s.Target() == nil {
		t.Fatal("reload did not replace current page")
	}
	must(s.Forward(ctx))
	if s.Page().Title != "/b" {
		t.Fatal("wrong forward destination")
	}
	must(s.Back(ctx))
	must(s.Open(ctx, server.URL+"/c"))
	if s.CanGoForward() || s.Forward(ctx) == nil || len(s.history) != 3 {
		t.Fatal("opening new branch retained forward history")
	}
}

func TestHistoryBound(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "hello") }))
	defer server.Close()
	s := New(client.New())
	ctx := context.Background()
	if err := s.Open(ctx, server.URL); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= historyLimit; i++ {
		if err := s.Open(ctx, fmt.Sprintf("#%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	if len(s.history) != historyLimit || s.history[0].address != server.URL+"#1" || s.cursor != historyLimit-1 {
		t.Fatal("oldest entry not evicted")
	}
}

// A visit keeps the page it was opened from, so that loading it again is
// still a request from that page.
func TestOpener(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "hello") }))
	defer server.Close()
	s := New(client.New())
	ctx := context.Background()
	if _, ok := s.Opener("reload"); ok {
		t.Fatal("opener without a page")
	}
	for _, path := range []string{"/a", "/b"} {
		if err := s.Open(ctx, server.URL+path); err != nil {
			t.Fatal(err)
		}
	}
	for action, want := range map[string]string{"reload": server.URL + "/a", "back": "", "load": "none", "forward": "none"} {
		opener, ok := s.Opener(action)
		got := "none"
		if ok && opener == nil {
			got = ""
		} else if ok {
			got = opener.String()
		}
		if got != want {
			t.Errorf("%s: opener is %q, not %q", action, got, want)
		}
	}
	if err := s.Reload(ctx); err != nil {
		t.Fatal(err)
	}
	if opener, _ := s.Opener("reload"); opener == nil || opener.Path != "/a" {
		t.Error("reload lost the opener")
	}
}

func TestDiscardDocument(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "<title>%s</title>", r.URL.Path)
	}))
	defer srv.Close()
	s := New(client.New())
	for _, path := range []string{"/a", "/b"} {
		if err := s.Open(t.Context(), srv.URL+path); err != nil {
			t.Fatal(err)
		}
	}
	s.DiscardDocument()
	if s.Page() != nil || !s.CanGoBack() || s.CanGoForward() {
		t.Fatal("discard changed history or retained page")
	}
	for _, e := range s.history {
		if e.Source != nil {
			t.Fatal("retained source")
		}
	}
	if opener, ok := s.Opener("reload"); !ok || opener == nil || opener.Path != "/a" {
		t.Fatal("lost opener")
	}
	if err := s.Reload(t.Context()); err != nil || s.Page().Title != "/b" || !s.CanGoBack() {
		t.Fatalf("reload: %v", err)
	}
}
