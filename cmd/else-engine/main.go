package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"runtime/debug"

	"github.com/elsebrowser/else/internal/supervisor/rendererpipe"
)

func failure(id int64, err error) event {
	h := event{Type: "error", RequestID: id, Text: err.Error()}
	switch {
	case errors.Is(err, errStaleLayout):
		h.Code = "staleLayout"
	case errors.Is(err, context.Canceled):
		h.Code = "cancelled"
	}
	return h
}

const tileWorkers = 2

func setLimits() {
	// Leave room for the UI and other tabs. The Go allocator target is soft.
	runtime.GOMAXPROCS(min(runtime.GOMAXPROCS(0), tileWorkers+1))
	debug.SetMemoryLimit(min(debug.SetMemoryLimit(-1), 384<<20))
}

func main() {
	setLimits()
	if err := restricted(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := renderDocument(rendererpipe.Pipe{In: os.Stdin, Out: os.Stdout}); err != nil {
		if err != io.EOF { // The page was closed.
			fmt.Fprintln(os.Stderr, "renderer stopped:", err)
		}
		os.Exit(1)
	}
}
