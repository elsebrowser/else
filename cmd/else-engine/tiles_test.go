package main

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/draw"
	"math"
	"reflect"
	"testing"

	"github.com/elsebrowser/else/internal/lib/ipc"
	"github.com/elsebrowser/else/internal/render/raster"
)

func TestGrid(t *testing.T) {
	for _, test := range []struct {
		width, height int
		factor        float64
		want          tileGrid
	}{
		{1024, 513, 1, tileGrid{TileSize: 512, Columns: 2, Rows: 2}},
		{513, 700, 0.63, tileGrid{TileSize: 512, Columns: 1, Rows: 2}},
		{1280, 800, 2, tileGrid{TileSize: 512, Columns: 3, Rows: 2}},
		{1280, 800, 2.5, tileGrid{TileSize: 256, Columns: 5, Rows: 4}},
		{1280, 800, 16, tileGrid{TileSize: 64, Columns: 20, Rows: 13}},
	} {
		if got := ipc.GridFor(image.Rect(0, 0, test.width, test.height), test.factor); got != test.want {
			t.Fatalf("%+v: got %+v", test, got)
		}
	}
}

func TestLayoutReply(t *testing.T) {
	e := welcomeRenderer(t, 1)

	r := request{Type: "layout", RequestID: 1, URL: "about:welcome", Generation: 1, Width: 960, Scale: 2}
	a, err := e.layoutReply(r)
	if err != nil {
		t.Fatal(err)
	}
	if a.LayoutID == 0 || a.Type != "layout" || a.Width != 1920 || a.DocumentWidth != 960 || a.Height != a.DocumentHeight*2 || a.Grid == nil || a.Grid.Columns != 2 || a.Bytes != 0 || a.Timing.Paint != 0 || *a.Background != [4]byte{32, 38, 52, 255} || len(a.Runs) == 0 || len(a.Links) == 0 {
		t.Fatalf("bad layout header: %+v", a.Grid)
	}
	r.Type = "load"
	legacy, _, err := e.render(r)
	if err != nil || !reflect.DeepEqual(legacy.Links, a.Links) || !reflect.DeepEqual(legacy.Runs, a.Runs) || legacy.Height != a.Height {
		t.Fatal("geometry differs from rgba", err)
	}
	r.Scale = 1
	b, err := e.layoutReply(r)
	if err != nil || b.LayoutID != a.LayoutID || b.Width != 960 || b.Timing.Paint != 0 || b.Back {
		t.Fatal("scale change should retain layout", err)
	}
	r.Action = "reload"
	r.Generation++
	r.Width = 0
	if _, err := e.layoutReply(r); err == nil || e.generation != 1 || e.layoutID != a.LayoutID {
		t.Fatal("bad layout changed active page")
	}
}

func TestStitchedTiles(t *testing.T) {
	e := welcomeRenderer(t, 0)

	for _, cfg := range []struct {
		width, scale int
		zoom         float64
	}{{960, 1, 1}, {960, 2, 1}, {513, 1, .63}, {773, 1, 1.1}, {693, 2, 1.33}, {257, 2, 2.25}} {
		layout, err := e.layoutReply(request{RequestID: 1, Width: cfg.width, Scale: cfg.scale, Zoom: cfg.zoom, URL: "about:welcome"})
		if err != nil {
			t.Fatal(err)
		}
		full, err := raster.Paint(e.list, e.list.Bounds, cfg.scale)
		if err != nil {
			t.Fatal(err)
		}
		stitched := image.NewRGBA(full.Image.Bounds())
		grid := layout.Grid
		var area int
		for row := grid.Rows - 1; row >= 0; row-- {
			for col := grid.Columns - 1; col >= 0; col-- {
				reply, raw, err := e.tileReply(request{RequestID: 2, LayoutID: layout.LayoutID, Scale: cfg.scale, TileSize: grid.TileSize, Column: col, Row: row})
				if err != nil {
					t.Fatal(err)
				}
				tile := reply.Tile
				if tile == nil || tile.Row != row || tile.Column != col || !tile.Opaque || !tile.CSS.In(e.list.Bounds) || !tile.Pixels.In(stitched.Bounds()) || reply.Width != tile.Pixels.Dx() || reply.Height != tile.Pixels.Dy() || reply.Bytes != len(raw) || len(raw) != reply.Width*reply.Height*4 || len(raw) > 4<<20 || len(reply.Runs)+len(reply.Links) != 0 {
					t.Fatalf("bad tile %+v", tile)
				}
				area += reply.Width * reply.Height
				src := &image.RGBA{Pix: raw, Stride: 4 * reply.Width, Rect: tile.Pixels}
				draw.Draw(stitched, tile.Pixels, src, tile.Pixels.Min, draw.Src)
			}
		}
		if area != layout.Width*layout.Height || !bytes.Equal(stitched.Pix, full.Image.Pix) {
			t.Fatalf("tiles differ for %+v", cfg)
		}
	}
}

func TestTileValidation(t *testing.T) {
	e := welcomeRenderer(t, 0)

	req := request{RequestID: 7, LayoutID: 1, TileSize: 512, Scale: 2}
	if _, _, err := e.tileReply(req); !errors.Is(err, errStaleLayout) {
		t.Fatal(err)
	}
	r := request{RequestID: 1, URL: "about:welcome", Width: 800, Scale: 2}
	layout, err := e.layoutReply(r)
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*request){
		func(v *request) { v.RequestID = 0 }, func(v *request) { v.Row = -1 }, func(v *request) { v.Column = -1 },
		func(v *request) { v.Row = math.MaxInt }, func(v *request) { v.Column = layout.Grid.Columns },
		func(v *request) { v.TileSize = math.MaxInt }, func(v *request) { v.Scale = 5 }, func(v *request) { v.Scale = 0 },
	} {
		v := req
		change(&v)
		if _, data, err := e.tileReply(v); err == nil || len(data) != 0 {
			t.Fatalf("accepted %+v", v)
		}
	}
	if _, _, err := e.tileReply(req); err != nil {
		t.Fatal(err)
	}
	r.Width++
	if _, err := e.layoutReply(r); err != nil {
		t.Fatal(err)
	}
	if _, data, err := e.tileReply(req); !errors.Is(err, errStaleLayout) || len(data) > 0 {
		t.Fatal("stale layout accepted")
	}
}

func TestTileSnapshotSurvivesRelayout(t *testing.T) {
	e := welcomeRenderer(t, 1)

	r := request{RequestID: 1, Generation: 1, URL: "about:welcome", Width: 960, Scale: 1}
	if _, err := e.layoutReply(r); err != nil {
		t.Fatal(err)
	}
	src := e.tiles()
	tile := request{RequestID: 2, LayoutID: src.id, Scale: 1, TileSize: 512}
	_, want, err := e.tileReply(tile)
	if err != nil {
		t.Fatal(err)
	}
	r.Width = 480
	if _, err := e.layoutReply(r); err != nil {
		t.Fatal(err)
	}
	var worker raster.Painter
	defer worker.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, data, err := src.render(ctx, &worker, tile); !errors.Is(err, context.Canceled) || data != nil {
		t.Fatal("cancelled tile returned pixels")
	}
	_, got, err := src.render(context.Background(), &worker, tile)
	if err != nil || !bytes.Equal(got, want) || e.layoutID == src.id {
		t.Fatalf("snapshot changed after resize: %v", err)
	}
}
