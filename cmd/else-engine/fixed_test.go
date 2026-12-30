package main

import (
	"bytes"
	"errors"
	"net/url"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/lib/ipc"
	"github.com/elsebrowser/else/internal/render/layout"
)

func layerEngine(t *testing.T, markup string) *engine {
	t.Helper()
	page, err := html.ParseAt([]byte(markup), &url.URL{Scheme: "https", Host: "example.invalid"})
	if err != nil {
		t.Fatal(err)
	}
	e := &engine{generation: 1, prepared: &layout.Prepared{Page: &page}}
	t.Cleanup(e.painter.Close)
	return e
}

func TestFixedTiles(t *testing.T) {
	e := layerEngine(t, `<body style="margin:0"><div style="height:1600px;background:white">Article</div>
 <div style="position:fixed;bottom:0;left:0;width:320px;height:50px;background:#ff0000"><a href="/next">Next</a></div>`)
	r := request{Type: "layout", FixedLayers: true, RequestID: 1, Generation: 1, Width: 320, Viewport: 300, Scale: 2, Zoom: 1.25}
	h, _, err := e.layoutMessage(r)
	if err != nil || !h.FixedLayers || h.FixedLayer == nil {
		t.Fatal(h, err)
	}
	fg := h.FixedLayer
	if fg.Height != 750 || fg.Grid.TileSize != 256 || len(fg.Links) != 1 || fg.Links[0].Bounds.Min.Y != 250 || len(h.Links) != 0 || len(h.Runs) != 1 || len(fg.Runs) != 1 {
		t.Fatal(fg, h.Links)
	}
	e.nodes = append(e.nodes, e.list.Fixed.Commands[0].Node)
	if boxes := e.elementBoxes(); len(boxes) == 0 || !boxes[0].Fixed {
		t.Fatal(boxes)
	}
	r.Geometry = binaryGeometry
	r.Top = 900
	b, data, err := e.layoutMessage(r)
	base, _ := ipc.EncodeGeometry(h.Runs, h.Links, h.Cursors)
	suffix, _ := ipc.EncodeGeometry(fg.Runs, fg.Links, fg.Cursors)
	if err != nil || b.LayoutID != h.LayoutID || b.FixedLayer.Bytes != len(suffix) || b.Bytes != len(data) || !bytes.Equal(data, append(base, suffix...)) {
		t.Fatal("invalid split geometry", err)
	}
	tile := request{Type: "tile", Layer: "fixed", RequestID: 2, LayoutID: h.LayoutID, TileSize: 256, Scale: 2}
	top, pix, err := e.tileReply(tile)
	if err != nil || top.Layer != "fixed" || top.Tile.Opaque || pix[3] != 0 || !bytes.Equal(pix[len(pix)-4:], []byte{255, 0, 0, 255}) {
		t.Fatal("transparent tile or footer missing", err)
	}
	tile.Row = 1
	edge, pix, err := e.tileReply(tile)
	if err != nil || edge.Height != 110 || !bytes.Equal(pix[len(pix)-4:], []byte{255, 0, 0, 255}) {
		t.Fatal("bad fixed edge", err)
	}
	tile.Layer = ""
	_, pix, err = e.tileReply(tile)
	if err != nil || !bytes.Equal(pix[len(pix)-4:], []byte{255, 255, 255, 255}) {
		t.Fatal("footer leaked onto document", err)
	}
	r.Viewport = 400
	resized, _, err := e.layoutMessage(r)
	if err != nil || resized.LayoutID == h.LayoutID || resized.FixedLayer.Height != 1000 {
		t.Fatal("height change ignored", err)
	}
	tile.Layer = "fixed"
	if _, _, err := e.tileReply(tile); !errors.Is(err, errStaleLayout) {
		t.Fatal("accepted stale tile", err)
	}
	r.FixedLayers = false
	flat, _, err := e.layoutMessage(r)
	if err != nil || flat.FixedLayer != nil || flat.FixedLayers || len(e.list.Links) != 1 {
		t.Fatal("legacy layout", err)
	}
	tile.LayoutID = flat.LayoutID
	if _, _, err := e.tileReply(tile); err == nil {
		t.Fatal("missing foreground accepted")
	}
}

func TestStickyLayerNegotiation(t *testing.T) {
	e := layerEngine(t, `<!doctype html><body style="margin:0"><div style="height:60px"></div><header style="position:sticky;top:4px;height:32px;background:green"><a href="/a">Nav</a></header><div style="height:800px">Article</div>`)
	r := request{Type: "layout", FixedLayers: true, RequestID: 1, Generation: 1, Width: 390, Viewport: 300, Scale: 2, Zoom: 1}
	flat, _, err := e.layoutMessage(r)
	if err != nil || flat.FixedLayer != nil || len(flat.Links) != 1 {
		t.Fatal("legacy layout", err)
	}
	r.StickyLayers = true
	h, _, err := e.layoutMessage(r)
	if err != nil || h.LayoutID == flat.LayoutID || h.FixedLayer == nil || h.FixedLayer.Sticky == nil {
		t.Fatal("sticky layout", err)
	}
	b := h.FixedLayer.Sticky
	if b.Start != 60 || b.End != 860 || b.Top != 4 || len(h.Links) != 0 || len(h.FixedLayer.Links) != 1 {
		t.Fatal(b, h.Links, h.FixedLayer.Links)
	}
	r.Top = 300
	next, _, err := e.layoutMessage(r)
	if err != nil || next.LayoutID != h.LayoutID {
		t.Fatal("scroll invalidated sticky tiles", err)
	}
}

func TestStickyDocumentReuse(t *testing.T) {
	for _, bg := range []string{"", "background:linear-gradient(red,blue) fixed"} {
		e := layerEngine(t, `<!doctype html><body style="margin:0;`+bg+`"><header style="position:sticky;top:0;height:30px">One</header><div style="height:80px"></div><nav style="position:sticky;top:30px;height:30px">Two</nav><div style="height:900px">Article</div>`)
		r := request{Type: "layout", FixedLayers: true, StickyLayers: true, RequestID: 1, Generation: 1, Width: 390, Viewport: 300, Scale: 2, Zoom: 1}
		get := func(top int) event {
			r.Top = top
			h, err := e.layoutReply(r)
			if err != nil || !h.ScrollDependent {
				t.Fatal(err, h)
			}
			return h
		}
		first := get(0)
		if first.StableScroll != nil || first.ReuseDocumentFrom != 0 {
			t.Fatal(first)
		}
		moving := get(79)
		pinned := get(80)
		if moving.StableScroll != nil {
			t.Fatal("pinned too soon")
		}
		if bg == "" {
			if moving.ReuseDocumentFrom != first.LayoutID || pinned.ReuseDocumentFrom != moving.LayoutID || pinned.StableScroll == nil || *pinned.StableScroll != [2]int{80, 980} {
				t.Fatal(moving.ReuseDocumentFrom, pinned.ReuseDocumentFrom, pinned.StableScroll)
			}
		} else if pinned.ReuseDocumentFrom != 0 || pinned.StableScroll != nil {
			t.Fatal("reused fixed background")
		}
		r.Width++
		if get(81).ReuseDocumentFrom != 0 {
			t.Fatal("reused after resize")
		}
	}
}

func TestBackdropTiles(t *testing.T) {
	e := layerEngine(t, `<!doctype html><body style="margin:0;background:linear-gradient(red,blue) fixed"><div style="height:900px"></div><aside style="position:fixed;top:0">Pinned</aside>`)
	r := request{Type: "layout", FixedLayers: true, BackdropLayers: true, RequestID: 1, Generation: 1, Width: 390, Viewport: 300, Scale: 1, Zoom: 1}
	first, err := e.layoutReply(r)
	if err != nil || !first.Backdrop || first.FixedLayer == nil || first.ScrollDependent {
		t.Fatal(first, err)
	}
	r.Top = 125
	next, err := e.layoutReply(r)
	if err != nil || next.LayoutID != first.LayoutID {
		t.Fatal("invalidated on scroll", err)
	}
	tile := request{Type: "tile", RequestID: 2, LayoutID: first.LayoutID, Scale: 1, TileSize: first.Grid.TileSize, Layer: "backdrop"}
	h, b, err := e.tileReply(tile)
	if err != nil || h.Layer != "backdrop" || h.Height != 300 || b[0] < 250 || b[len(b)-2] < 250 {
		t.Fatal(h, err)
	}
	tile.Layer = ""
	_, b, err = e.tileReply(tile)
	if err != nil || b[3] != 0 {
		t.Fatal("opaque canvas", err)
	}
	r.BackdropLayers = false
	legacy, err := e.layoutReply(r)
	if err != nil || legacy.Backdrop || !legacy.ScrollDependent || legacy.LayoutID == first.LayoutID {
		t.Fatal(legacy, err)
	}
	tile.Layer = "backdrop"
	tile.LayoutID = legacy.LayoutID
	if _, _, err := e.tileReply(tile); err == nil {
		t.Fatal("unnegotiated layer")
	}
}

func TestMovingStickyBands(t *testing.T) {
	e := layerEngine(t, `<!doctype html><body style="margin:0"><header style="position:sticky;top:0;height:32px">Title</header><div style="height:960px"></div><nav style="position:sticky;top:32px;height:32px"><a href="/next">Menu</a></nav><div style="height:1900px">Body</div>`)
	r := request{Type: "layout", FixedLayers: true, StickyLayers: true, RequestID: 1, Generation: 1, Width: 390, Viewport: 300, Scale: 2, Zoom: 1}
	old, err := e.layoutReply(r)
	if err != nil || !old.ScrollDependent {
		t.Fatal("legacy", err)
	}
	r.StickyBands = true
	h, err := e.layoutReply(r)
	if err != nil || h.ScrollDependent || h.LayoutID == old.LayoutID || h.FixedLayer == nil {
		t.Fatal("moving", err)
	}
	fg := h.FixedLayer
	if len(fg.Bands) != 2 || fg.Bands[1] != (ipc.StickyBand{Start: 992, Top: 32, Height: 32}) || len(fg.Links) != 1 || fg.Links[0].Bounds.Min.Y != 32 {
		t.Fatal(fg.Bands, fg.Links)
	}
	for _, top := range []int{800, 960, 1100, 20, 0} {
		r.Top = top
		next, err := e.layoutReply(r)
		if err != nil || next.LayoutID != h.LayoutID {
			t.Fatalf("invalidated at %d", top)
		}
	}
}
