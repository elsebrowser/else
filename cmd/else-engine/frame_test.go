package main

import (
	"bytes"
	"math"
	"testing"
)

func TestScrollRegion(t *testing.T) {
	e := newTab(t)
	r := request{URL: "about:welcome", Type: "load", Width: 480, Scale: 2}
	full, pix, err := e.render(r)
	if err != nil {
		t.Fatal(err)
	}
	r.Top, r.Viewport = 400, 100
	part, data, err := e.render(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(part.Links) == 0 || part.Links[0].Text != "https://github.com/elsebrowser/else" {
		t.Fatal("missing link")
	}
	start := part.Top * r.Scale * part.Width * 4
	if part.Top != 300 || part.Height != 600 || part.DocumentHeight != full.Height/r.Scale || !bytes.Equal(data, pix[start:start+len(data)]) {
		t.Fatal("scroll region differs from full paint")
	}
}

func TestHistoryOnlyChangesOnNavigation(t *testing.T) {
	e := newTab(t)
	r := request{URL: "about:welcome", Type: "load", Width: 480, Scale: 1}
	for _, tc := range []struct {
		action        string
		generation    int
		back, forward bool
	}{
		{"load", 1, false, false}, {"load", 1, false, false}, {"load", 2, true, false}, {"back", 3, false, true},
		{"back", 3, false, true}, {"forward", 4, true, false}, {"reload", 5, true, false}, {"back", 6, false, true},
	} {
		r.Generation = tc.generation
		r.Type = tc.action
		r.Width += 10
		f, _, err := e.render(r)
		if err != nil || f.Back != tc.back || f.Forward != tc.forward {
			t.Fatalf("%+v: back=%v forward=%v err=%v", tc, f.Back, f.Forward, err)
		}
	}
}

func TestZoomRegion(t *testing.T) {
	e := newTab(t)
	// Keep the CSS width and generation fixed so only zoom can invalidate layout.
	r := request{Type: "load", URL: "about:welcome", Width: 477, Scale: 2}
	for _, zoom := range []float64{0.5, 0.67, 1.1, 1.25, 1.5, 1} {
		r.Zoom = zoom
		full, pixels, err := e.render(r)
		if err != nil {
			t.Fatal(err)
		}
		factor := zoom * float64(r.Scale)
		if full.Width != int(math.Round(float64(r.Width)*factor)) || full.Back || len(full.Links) == 0 {
			t.Fatalf("zoom %g: width %d, history %t, links %d", zoom, full.Width, full.Back, len(full.Links))
		}
		scroll := r
		scroll.PixelsOnly, scroll.Top, scroll.Viewport = true, 333, 90
		part, data, err := e.render(scroll)
		if err != nil {
			t.Fatal(err)
		}
		start := int(math.Round(float64(part.Top)*factor)) * full.Width * 4
		if part.Top == 0 || part.Width != full.Width || part.DocumentHeight != full.DocumentHeight ||
			!bytes.Equal(data, pixels[start:start+len(data)]) {
			t.Fatalf("zoom %g: scrolled region differs from page", zoom)
		}
	}
}

func TestLayoutLifetime(t *testing.T) {
	e := newTab(t)

	r := request{URL: "about:welcome", Type: "layout", RequestID: 1, Width: 641, Scale: 1, Zoom: 1}
	var id int64
	for _, change := range []string{"initial", "scale", "resize", "zoom", "reload"} {

		switch change {
		case "scale":
			r.Scale = 2
		case "resize":
			r.Width--
		case "zoom":
			r.Zoom = 1.25
		case "reload":
			r.Generation++
			r.Action = "reload"
		}
		h, err := e.layoutReply(r)
		if err != nil {
			t.Fatal(err)
		}
		if change == "scale" {
			if id != h.LayoutID {
				t.Fatal("backing scale changed layout")
			}
		} else if h.LayoutID <= id {
			t.Fatalf("%s did not replace layout", change)
		}
		id = h.LayoutID
		if h.Timing.Paint != 0 {
			t.Fatal("layout painted a frame")
		}
	}
}
