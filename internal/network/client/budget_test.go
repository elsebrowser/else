package client

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
)

// An unrelated transfer can still own the rest of the page budget when
// a shorter-lived request is canceled. It shouldn't have to finish first.
func TestCancelWaitingReservation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pool := transferPool{room: sync.NewCond(&sync.Mutex{}), free: 10}
		held := pool.reserve(t.Context(), 10, false)
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan int64, 1)
		go func() { done <- pool.reserve(ctx, 5, true) }()
		synctest.Wait()
		cancel()
		synctest.Wait()
		select {
		case n := <-done:
			if n != 0 {
				t.Errorf("reserved %d bytes after cancellation", n)
			}
		default:
			t.Error("canceled reservation still waiting")
		}
		pool.release(held, 3)
		if n := pool.reserve(t.Context(), 7, false); n != 7 {
			t.Errorf("next reservation got %d bytes", n)
		}
	})
}

func TestMixedTransferBudget(t *testing.T) {
	origin, _ := url.Parse("https://example.invalid/")
	r := New().Resources(origin)
	defer r.Close()
	r.http.Transport = cannedTransport(func(req *http.Request) (*http.Response, error) {
		media, body := "text/css", "a{}"
		switch req.URL.Path {
		case "/movie":
			media, body = "video/mp4", "incomplete"
		case "/fetch":
			media, body = "text/plain", "done"
		}
		return &http.Response{Request: req, StatusCode: 200, Header: http.Header{"Content-Type": {media}}, ContentLength: -1, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	r.Charge(1, 5) // Work done by the initial script loader.
	sheet := origin.JoinPath("style")
	r.Start(t.Context(), []Transfer{{URL: sheet, Kind: Sheet}})
	if r.Load(t.Context(), sheet, Sheet) == nil {
		t.Fatal("missing prefetched sheet")
	}
	if r.Load(t.Context(), origin.JoinPath("movie"), VideoSize) != nil {
		t.Fatal("unexpected video dimensions")
	}
	if r.pool.free != r.bytes || r.pool.reserved != 0 {
		t.Errorf("pool free=%d reserved=%d, page remaining=%d", r.pool.free, r.pool.reserved, r.bytes)
	}
	if r.Fetch(t.Context(), "GET", origin.JoinPath("fetch")) == nil || r.Load(t.Context(), sheet, Sheet) == nil {
		t.Fatal("missing fetch or cached sheet")
	}
	if n, bytes := r.Usage(); n != 4 || bytes != 5+3+10+4 {
		t.Fatalf("charged %d requests, %d bytes", n, bytes)
	}
}

func TestTransferReservationLimits(t *testing.T) {
	for _, tc := range []struct {
		free, request int64
		streamed      bool
		want          int64
	}{
		{0, 1, false, 0}, {10, 0, false, 0}, {10, 10, false, 10}, {10, 11, false, 0},
		{0, 10, true, 0}, {1, 10, true, 0}, {10, 10, true, 10}, {10, 11, true, 10},
	} {
		pool := transferPool{room: sync.NewCond(&sync.Mutex{}), free: tc.free}
		got := pool.reserve(t.Context(), tc.request, tc.streamed)
		if got != tc.want || pool.reserved != tc.want || pool.free != tc.free-tc.want {
			t.Fatalf("%+v: got %d, reserved %d, free %d", tc, got, pool.reserved, pool.free)
		}
		used := got / 2
		pool.release(got, used)
		if pool.reserved != 0 || pool.free != tc.free-used {
			t.Errorf("%+v: after using %d, reserved %d, free %d", tc, used, pool.reserved, pool.free)
		}
	}
}
