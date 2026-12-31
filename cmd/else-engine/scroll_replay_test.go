//go:build jsfixture

package main

import (
	"os"
	"testing"

	"github.com/elsebrowser/else/internal/lib/ipc"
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
	tab := newTab(t)
	benchmarks.Scroll(t, archive, os.Getenv("ELSE_SCROLL_URL"), os.Getenv("POINTER") == "1", func(r ipc.Request) (ipc.Event, []byte) {
		f := tab.exchange(r)
		return f.header, f.data
	})
	if len(*launches) == 0 {
		t.Fatal("no JS worker launched")
	}
}
