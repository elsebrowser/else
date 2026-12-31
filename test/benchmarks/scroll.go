package benchmarks

import (
	"crypto/sha256"
	"encoding/json"
	"image"
	"slices"
	"testing"
	"time"

	"github.com/elsebrowser/else/internal/lib/ipc"
)

// Scroll measures supervisor round trips, including worker and renderer IPC.
// Warm representative tile rows separately so painting is outside both timers.
func Scroll(t *testing.T, archive []byte, url string, pointer bool, exchange func(ipc.Request) (ipc.Event, []byte)) {
	var id int64
	ask := func(r ipc.Request) (ipc.Event, []byte) {
		t.Helper()
		id++
		r.RequestID, r.Scale = id, 1
		h, data := exchange(r)
		if h.Type != r.Type {
			t.Fatalf("%s: %s %s", r.Type, h.Type, h.Text)
		}
		return h, data
	}
	for chunk := range slices.Chunk(archive, 256<<10) {
		ask(ipc.Request{Type: "snapshotChunk", Snapshot: chunk})
	}
	ask(ipc.Request{Type: "snapshotStart", Action: "replay"})
	r := ipc.Request{Type: "layout", URL: url, Action: "load", Native: true, Initial: true, Motion: true, Staged: true,
		FixedLayers: true, StickyLayers: true, StickyBands: true, BackdropLayers: true, Zoom: 1.25, Width: 1050, Viewport: 519,
		Geometry: ipc.BinaryGeometry, Cookies: true, Scheduling: ipc.ConcurrentTiles}
	for i := 1; i <= 3; i++ {
		r.Generation = i
		start := time.Now()
		h, data := ask(r)
		elapsed := time.Since(start)
		if h.Grid == nil || h.Timing == nil || h.Grid.Rows < 1 {
			t.Fatal("missing native layout")
		}
		t.Logf("%s %d elapsed=%v parse=%v prepare=%v layout=%v geometry=%v height=%d %s", r.Action, i, elapsed, h.Timing.Parse, h.Timing.Prepare, h.Timing.Layout, h.Timing.Geometry, h.DocumentHeight, h.ReloadLayout)
		controls, err := json.Marshal([]any{h.Forms, h.Controls})
		if err != nil {
			t.Fatal(err)
		}
		pixels := sha256.New()
		for _, row := range slices.Compact([]int{0, min(1, h.Grid.Rows-1), h.Grid.Rows / 2, h.Grid.Rows - 1}) {
			for col := 0; col < h.Grid.Columns; col++ {
				_, tile := ask(ipc.Request{Type: "tile", Generation: i, LayoutID: h.LayoutID, TileSize: h.Grid.TileSize, Row: row, Column: col})
				pixels.Write(tile)
			}
		}
		t.Logf("geometry=%x controls=%x tiles=%x", sha256.Sum256(data), sha256.Sum256(controls), pixels.Sum(nil))
		layout := h.LayoutID
		if h.DocumentHeight < 1900+r.Viewport {
			t.Fatal("use a longer page for the 1900 px scroll")
		}
		for _, step := range []struct {
			at  float64
			top int
		}{{.016, 0}, {.1, 0}, {.5, 0}, {1, 1700}, {1.1, 1800}, {1.2, 1900}, {3, 0}} {
			frame := ipc.Request{Type: "frame", Generation: i, LayoutID: layout, Time: step.at, Top: step.top}
			if pointer && step.at >= 1 {
				frame.Pointer = &ipc.Pointer{Page: image.Pt(310, step.top+120), Fixed: image.Pt(310, 120)}
			}
			start := time.Now()
			x, _ := ask(frame)
			elapsed := time.Since(start)
			if x.Motion == nil {
				t.Fatal("missing frame motion")
			}
			layout = x.LayoutID
			t.Logf("top=%d elapsed=%v changes=%d moved=%t relayout=%t", step.top, elapsed, len(x.Motion.Changed), x.Motion.Moved, x.Motion.Relayout)
		}
		r.Action = "reload"
	}
	ask(ipc.Request{Type: "snapshotFinish"})
}
