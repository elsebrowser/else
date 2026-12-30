package main

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/elsebrowser/else/internal/lib/ipc"
	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/render/raster"
)

func (e *engine) layoutReply(r request) (event, error) {
	if r.Zoom == 0 {
		r.Zoom = 1
	}
	if r.RequestID <= 0 || !r.ValidViewport() || (r.FixedLayers && (r.Viewport <= 0 || r.Viewport > 16384)) {
		return event{}, errors.New("invalid layout parameters")
	}
	switch r.Action {
	case "":
		r.Type = "load"
	case "load", "follow", "back", "forward", "reload":
		r.Type = r.Action
	default:
		return event{}, errors.New("invalid layout action")
	}
	old, oldID := e.list, e.layoutID
	if err := e.prepareLayout(r); err != nil {
		return event{}, err
	}
	// Actual image sizes, font metrics and resizing can move placeholders
	// into view. Check once more against the new layout before publishing.
	d := imageDisplay(r)
	images := e.pageResources.ImageRange(e.list, d)
	if images != nil && !e.pageResources.ImagesPending() && e.pageResources.Needed(d) {
		if e.scripts != nil && e.pageResources.Update(context.Background(), d) {
			e.list = nil
		}
		if err := e.prepareLayout(r); err != nil {
			return event{}, err
		}
		images = e.pageResources.ImageRange(e.list, d)
	}
	var videos *[2]int
	pending := e.pageResources.ImagesPending()
	if r.Native && d.OnDemand {
		// Recheck the current viewport after deferred images and fonts reflow.
		span, targets := e.pageResources.VisibleVideos(e.prepared, e.list, d)
		videos = span
		if len(targets) > 0 {
			if r.Initial || !r.PreviewVideos {
				pending = true
			} else if e.remotePreviews(targets) > 0 {
				e.list = nil
				if err := e.prepareLayout(r); err != nil {
					return event{}, err
				}
				// An intrinsic video ratio can move later resources across
				// the viewport edge. Publish ranges for the new layout.
				images = e.pageResources.ImageRange(e.list, d)
				videos, _ = e.pageResources.VisibleVideos(e.prepared, e.list, d)
			}
		}
	}
	reply := e.metadata(r)
	reply.Type, reply.LayoutID, reply.Zoom = "layout", e.layoutID, r.Zoom
	reply.DocumentWidth = e.list.Bounds.Dx()
	factor := r.Zoom * float64(r.Scale)
	reply.Width = int(math.Round(float64(reply.DocumentWidth) * factor))
	reply.Height = int(math.Round(float64(reply.DocumentHeight) * factor))
	grid := ipc.GridFor(e.list.Bounds, factor)
	reply.Grid = &grid
	// Layout always starts with the document canvas fill.
	bg := e.list.Commands[0].Colour
	reply.Background = &[4]uint8{bg.R, bg.G, bg.B, bg.A}
	// After a frame, only what is around the pixels is out of date.
	if e.clock.moved && old == e.list {
		reply.ReuseDocumentFrom = e.layoutID
	}
	e.clock.moved = false
	reply.ResourcesPending = pending
	reply.Backdrop = e.list.Backdrop != nil
	reply.FixedLayers = r.FixedLayers
	reply.ScrollDependent = e.list.ScrollDependent
	if span := e.list.StickyOnly; span != nil {
		if span[0] <= r.Top && r.Top <= span[1] {
			reply.StableScroll = span
		}
		// AtScroll shares the immutable document commands. Any reflow or
		// navigation builds a new list, even when dimensions happen to match.
		if old != nil && oldID != e.layoutID && len(old.Commands) > 0 && &old.Commands[0] == &e.list.Commands[0] {
			reply.ReuseDocumentFrom = oldID
		}
	}
	for _, span := range []*[2]int{images, videos} {
		if span == nil {
			continue
		}
		if !reply.ScrollDependent {
			reply.StableScroll = span
		} else if stable := reply.StableScroll; stable != nil {
			reply.StableScroll = &[2]int{max(stable[0], span[0]), min(stable[1], span[1])}
		}
		reply.ScrollDependent = true
	}
	if fg := e.list.Fixed; fg != nil {
		fixedGrid := ipc.GridFor(fg.Bounds, factor)
		reply.FixedLayer = &event{Sticky: (*ipc.StickyRange)(fg.Sticky), Layer: "fixed", DocumentWidth: fg.Bounds.Dx(), DocumentHeight: fg.Bounds.Dy(), Width: reply.Width, Height: int(math.Round(float64(fg.Bounds.Dy()) * factor)), Grid: &fixedGrid}
		for _, b := range fg.Bands {
			reply.FixedLayer.Bands = append(reply.FixedLayer.Bands, ipc.StickyBand{Start: b.Start, Top: b.Top, Height: b.Height})
		}
	}
	reply.Timing.Paint = 0
	e.addGeometry(&reply)
	return reply, nil
}

var errStaleLayout = errors.New("layout is no longer available")

// tileSource snapshots only the immutable data needed by a paint worker.
type tileSource struct {
	id   int64
	list *paint.List
}

func (e *engine) tiles() tileSource { return tileSource{e.layoutID, e.list} }

func (e *engine) tileReply(r request) (event, []byte, error) {
	return e.tiles().render(context.Background(), &e.painter, r)
}

func (src tileSource) render(ctx context.Context, p *raster.Painter, r request) (event, []byte, error) {
	if r.RequestID <= 0 || r.LayoutID <= 0 || r.Scale < 1 || r.Scale > 4 {
		return event{}, nil, errors.New("invalid tile parameters")
	}
	list := src.list
	if list == nil || src.id != r.LayoutID {
		return event{}, nil, errStaleLayout
	}
	switch r.Layer {
	case "":
	case "backdrop":
		list = list.Backdrop
		if list == nil {
			return event{}, nil, errors.New("missing backdrop layer")
		}
	case "fixed":
		list = list.Fixed
		if list == nil {
			return event{}, nil, errors.New("missing fixed layer")
		}
	default:
		return event{}, nil, errors.New("unknown tile layer")
	}
	factor := list.Zoom * float64(r.Scale)
	css, pixels, ok := ipc.TileBounds(list.Bounds, factor, r)
	if !ok {
		return event{}, nil, errors.New("tile outside layout grid")
	}
	before := time.Now()
	canvas, err := p.PaintContext(ctx, list, css, r.Scale)
	if err != nil {
		return event{}, nil, err
	}
	img := canvas.Image
	info := tileInfo{TileSize: r.TileSize, Column: r.Column, Row: r.Row, CSS: css, Pixels: pixels, Opaque: img.Opaque()}
	reply := event{Type: "tile", Layer: r.Layer, LayoutID: r.LayoutID, Scale: r.Scale, Tile: &info,
		Width: img.Rect.Dx(), Height: img.Rect.Dy(), Bytes: len(img.Pix), Timing: &timing{Paint: time.Since(before)}}
	return reply, img.Pix, nil
}
