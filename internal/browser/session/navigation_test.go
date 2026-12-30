package session

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/elsebrowser/else/internal/network/client"
)

func TestStop(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	started := make(chan struct{})
	stopped := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			close(started)
			select {
			case <-r.Context().Done():
				close(stopped)
			case <-ctx.Done():
			}
			return
		}
		io.WriteString(w, "ready")
	}))
	defer server.Close()
	s := New(client.New())
	if err := s.Open(ctx, server.URL); err != nil {
		t.Fatal(err)
	}
	first := s.Page()
	done := make(chan error, 1)
	go func() { done <- s.Open(ctx, server.URL+"/slow") }()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("request never started")
	}
	s.Stop()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("Stop: %v", err)
	}
	select {
	case <-stopped:
	case <-ctx.Done():
		t.Fatal("request not cancelled")
	}
	if s.Page() != first || s.CanGoBack() {
		t.Fatal("Stop changed the current page or history")
	}
	s.Stop()
	if err := s.Reload(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestSupersededNavigation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "<title>"+r.URL.Path+"</title>")
	}))
	defer server.Close()
	started := make(chan context.Context, 1)
	release := make(chan struct{})
	c := client.New()
	c.OnResponse = func(resp *http.Response) {
		if resp.Request.URL.Path == "/old" {
			started <- resp.Request.Context()
			select {
			case <-release:
			case <-ctx.Done():
			}
		}
	}
	s := New(c)
	done := make(chan error, 1)
	go func() { done <- s.Open(ctx, server.URL+"/old") }()
	var old context.Context
	select {
	case old = <-started:
	case <-ctx.Done():
		t.Fatal("first response never arrived")
	}
	if err := s.Open(ctx, server.URL+"/new"); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(old.Err(), context.Canceled) {
		t.Error("old request still active")
	}
	close(release)
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("old navigation: %v", err)
	}
	if s.Page().Title != "/new" || s.CanGoBack() || s.CanGoForward() {
		t.Fatal("stale completion changed current page or history")
	}
}
