//go:build jsfixture

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"

	"github.com/elsebrowser/else/internal/lib/ipc"
	"github.com/elsebrowser/else/internal/lib/worker"
	"github.com/elsebrowser/else/internal/supervisor/service"
	"github.com/elsebrowser/else/test/benchmarks"
)

func TestScrollReplay(t *testing.T) {
	path := os.Getenv("ELSE_SCROLL_ARCHIVE")
	if path == "" {
		t.Skip("run test/benchmarks/scroll.sh")
	}
	archive, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	launches := scriptWorkers(t)
	if os.Getenv("SHARED") == "1" {
		var app service.Application
		defer app.Close()
		var geometry, tiles, controls []byte
		for i := range 2 {
			_, tab := applicationTab(t, &app, worker.Open)
			var pixels []byte
			benchmarks.Scroll(t, archive, os.Getenv("ELSE_SCROLL_URL"), os.Getenv("POINTER") == "1", func(r ipc.Request) (ipc.Event, []byte) {
				r.ShareSource = true
				f := tab.exchange(r)
				if r.Type == "layout" && r.Generation == 1 {
					if i == 1 && (!bytes.Equal(geometry, f.data) || f.header.ReloadLayout != "hit · shared") {
						t.Errorf("shared layout %q geometry equal %v", f.header.ReloadLayout, bytes.Equal(geometry, f.data))
					}
					next, err := json.Marshal([]any{f.header.Forms, f.header.Controls})
					if err != nil || i == 1 && !bytes.Equal(next, controls) {
						t.Fatal("control mismatch")
					}
					controls = next
					geometry = f.data
				}
				if r.Type == "tile" && r.Generation == 1 {
					pixels = append(pixels, f.data...)
				}
				return f.header, f.data
			})
			if i == 1 && !bytes.Equal(pixels, tiles) {
				t.Error("tile mismatch")
			}
			tiles = pixels
		}
		if len(*launches) < 2 {
			t.Fatal("missing JavaScript workers")
		}
		return
	}
	tab := newTab(t)
	benchmarks.Scroll(t, archive, os.Getenv("ELSE_SCROLL_URL"), os.Getenv("POINTER") == "1", func(r ipc.Request) (ipc.Event, []byte) {
		f := tab.exchange(r)
		return f.header, f.data
	})
	if len(*launches) == 0 {
		t.Fatal("no JS worker launched")
	}
}
