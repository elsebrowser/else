package service

import (
	"context"
	"io"
	"sync"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/worker"
	"github.com/elsebrowser/else/internal/network/client"
	"github.com/elsebrowser/else/internal/render/media"
)

// Only the standalone adapter uses the process defaults.
type dependencies struct {
	open   worker.Launcher
	images content.ImageDecoder
}

func (d *dependencies) launch() worker.Launcher {
	if d == nil {
		return worker.Open
	}
	return d.open
}

func (d *dependencies) decoder() content.ImageDecoder {
	if d == nil {
		return content.NativeImages
	}
	return d.images
}

// Application owns tab lifetimes. An endpoint is a unique capability for
// one tab, never recycled across closes or supervisor restarts.
type Application struct {
	assets  client.AssetCache
	layouts layoutPool
	mu      sync.Mutex
	tabs    map[*Tab]struct{}
	closed  bool
	wg      sync.WaitGroup
}

type Tab struct {
	close           context.CancelFunc
	done            chan struct{}
	mu              sync.Mutex
	through, active int64
	cancel          context.CancelFunc
}

// Open takes ownership of the streams. Closing a tab also breaks any
// outstanding worker launch, cookie exchange, upload or blocked write.
func (a *Application) Open(parent context.Context, in io.ReadCloser, out io.WriteCloser, open worker.Launcher, channel io.Closer) *Tab {
	ctx, cancel := context.WithCancel(parent)
	h := &Tab{close: cancel, done: make(chan struct{})}
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		cancel()
		in.Close()
		out.Close()
		channel.Close()
		close(h.done)
		return h
	}
	if a.tabs == nil {
		a.tabs = make(map[*Tab]struct{})
	}
	a.tabs[h] = struct{}{}
	a.wg.Add(1)
	a.mu.Unlock()
	released := make(chan struct{})
	context.AfterFunc(ctx, func() {
		channel.Close()
		in.Close()
		out.Close()
		close(released)
	})
	go func() {
		defer a.wg.Done()
		images, shutdown := media.NewDecoder(open)
		t := tab{workers: &dependencies{open, images}, control: h}
		t.layouts.pool = &a.layouts
		t.assets = &a.assets
		t.serve(ctx, in, out)
		cancel()
		<-released
		shutdown()
		a.mu.Lock()
		delete(a.tabs, h)
		a.mu.Unlock()
		close(h.done)
	}()
	return h
}

func (h *Tab) Done() <-chan struct{} { return h.done }
func (h *Tab) Close()                { h.close() }

// A stop may overtake the command or arrive after the next one starts.
func (h *Tab) Interrupt(through int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.through = max(h.through, through)
	if h.cancel != nil && h.active > 0 && h.active <= h.through {
		h.cancel()
	}
}

func (h *Tab) begin(parent context.Context, id int64) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(parent)
	h.mu.Lock()
	h.active, h.cancel = id, cancel
	if id > 0 && id <= h.through {
		cancel()
	}
	h.mu.Unlock()
	return ctx, func() {
		h.mu.Lock()
		h.cancel = nil
		h.mu.Unlock()
		cancel()
	}
}

// Trim drops all parked layouts, even for tabs blocked on host I/O.
func (a *Application) Trim() {
	a.assets.Clear()
	a.layouts.sources.Clear()
	a.layouts.clearDisplays()
	a.layouts.update(nil, 0, savedLayout{})
}

func (a *Application) Close() {
	a.mu.Lock()
	a.closed = true
	tabs := make([]*Tab, 0, len(a.tabs))
	for h := range a.tabs {
		tabs = append(tabs, h)
	}
	a.mu.Unlock()
	for _, h := range tabs {
		h.Close()
	}
	a.wg.Wait()
}
