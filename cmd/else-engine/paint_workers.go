package main

import (
	"context"
	"sync"

	"github.com/elsebrowser/else/internal/render/raster"
	"github.com/elsebrowser/else/internal/supervisor/rendererpipe"
)

// The supervisor dispatches at most two tiles. Hold each painter until its
// output has crossed the private pipe, since the next paint reuses its pixels.
type painters struct {
	free    chan *raster.Painter
	active  sync.Map
	writing sync.Mutex
	running sync.WaitGroup
}

func (w *painters) paint(p rendererpipe.Pipe, serial uint64, src tileSource, r request) {
	if w.free == nil {
		w.free = make(chan *raster.Painter, tileWorkers)
		for range tileWorkers {
			w.free <- new(raster.Painter)
		}
	}
	painter := <-w.free
	ctx, cancel := context.WithCancel(context.Background())
	w.active.Store(serial, cancel)
	w.running.Go(func() {
		defer func() { w.active.Delete(serial); cancel(); w.free <- painter }()
		h, data, err := src.render(ctx, painter, r)
		if err != nil {
			h = failure(r.RequestID, err)
		}
		h.RequestID = r.RequestID
		w.writing.Lock()
		defer w.writing.Unlock()
		if err := p.Send(rendererpipe.Message{Type: "reply", Serial: serial, Event: &h}, data); err != nil {
			// A failed frame makes the stream unusable. Wake the command reader.
			if in, ok := p.In.(interface{ Close() error }); ok {
				in.Close()
			}
		}
	})
}

func (w *painters) cancel(serial uint64) {
	if stop, ok := w.active.Load(serial); ok {
		stop.(context.CancelFunc)()
	}
}

func (w *painters) close() {
	w.running.Wait()
	if w.free != nil {
		close(w.free)
		for painter := range w.free {
			painter.Close()
		}
		w.free = nil
	}
}
