package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/elsebrowser/else/internal/lib/ipc"
	"github.com/elsebrowser/else/internal/supervisor/rendererpipe"
	"github.com/elsebrowser/else/internal/supervisor/tilequeue"
)

const (
	paintWorkers = 2
	pixelSlots   = 4 // Reserve up to 16 MiB through the last UI write.
)

type tileResult struct {
	frame
	job      *tilequeue.Job
	reserved int
}

func tileError(id int64, code string, err error) frame {
	return frame{h: ipc.Event{Type: "error", RequestID: id, Code: code, Text: err.Error()}}
}

func (c *child) sendTile(kind string, r ipc.Request) error {
	c.serial++
	return c.pipe.Send(rendererpipe.Message{Type: kind, Serial: c.serial, Request: &r}, nil)
}

type paintReply struct {
	message rendererpipe.Message
	size    int
	err     error
}

// Only accept pixels for an outstanding serial and the exact trusted grid.
// No resource, script or navigation messages are permitted during paint.
func (c *child) validateTile(j *tilequeue.Job, reply paintReply) (frame, error) {
	m := reply.message
	if j == nil || m.Serial != j.Serial || m.Type != "reply" || m.Request != nil || m.URL != "" || m.Media != "" || m.Event == nil ||
		(m.Event.Type != "tile" && m.Event.Type != "error") || !valid(j.Request, *m.Event, reply.size) {
		return frame{}, errProtocol
	}
	h := *m.Event
	if h.Type == "tile" {
		css, px, err := c.tileBounds(j.Request)
		if err != nil || h.Tile.CSS != css || h.Tile.Pixels != px {
			return frame{}, errProtocol
		}
		if h.Timing != nil {
			h.Timing.Queue = j.Wait
		}
	}
	// Validate even an edge tile before allocating or consuming its body.
	data := make([]byte, reply.size)
	if _, err := io.ReadFull(c.pipe.In, data); err != nil {
		return frame{}, err
	}
	return frame{h, data}, nil
}

// A burst owns the child pipe until all tiles and UI writes have drained.
// The outer loop retains exclusive control of upload and cookie exchanges.
func (t *tab) paintTiles(ctx context.Context, input <-chan ipc.Request, w *ipc.Writer) error {
	c := t.current
	var q tilequeue.Queue
	active := map[uint64]*tilequeue.Job{}
	var pending []tileResult
	var reading <-chan paintReply
	var writing <-chan error
	var releasing int
	slots, reserved := 0, 0
	var timer *time.Timer
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()
	// A renderer failure invalidates this document, not the tab. Finish each
	// accepted request exactly once before the next navigation or reload.
	failed := func(cause error) error {
		t.retire()
		if writing != nil {
			if err := <-writing; err != nil {
				return err
			}
		}
		for _, result := range pending {
			if result.job == nil {
				if err := w.Write(result.h, nil); err != nil {
					return err
				}
			}
		}
		reason := fmt.Errorf("renderer stopped: %w", cause)
		reject := func(id int64) error { return w.Write(tileError(id, "", reason).h, nil) }
		for id := range q.IDs() {
			if err := reject(id); err != nil {
				return err
			}
		}
		for input != nil {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case r, ok := <-input:
				if !ok {
					return nil
				}
				if r.Type == "tile" {
					if err := reject(r.RequestID); err != nil {
						return err
					}
				}
			}
		}
		return nil
	}
	for input != nil || len(active) > 0 || len(pending) > 0 || writing != nil || q.Next() != nil {
		for len(active) < paintWorkers && slots < pixelSlots && q.Next() != nil {
			j := q.Next()
			q.Remove(j)
			if timer == nil {
				timer = time.AfterFunc(30*time.Second, c.kill)
			}
			if err := c.sendTile("paint", j.Request); err != nil {
				return failed(err)
			}
			j.Dispatched(c.serial)
			active[j.Serial] = j
			slots++
			reserved += j.Bytes
			t.stats.PeakReservedBytes = max(t.stats.PeakReservedBytes, reserved)
		}
		if reading == nil && len(active) > 0 {
			ch := make(chan paintReply, 1)
			reading = ch
			go func() {
				m, data, err := c.pipe.ReceiveHeader(64<<10, 4<<20)
				ch <- paintReply{m, data, err}
			}()
		}
		if writing == nil && len(pending) > 0 {
			result := pending[0]
			pending[0] = tileResult{}
			pending = pending[1:]
			if j := result.job; j != nil {
				if j.Cancelled {
					if result.h.Type == "tile" {
						t.stats.Discarded++
					}
					result.frame = tileError(j.Request.RequestID, "cancelled", errors.New("tile cancelled"))
				}
				q.Finish(j)
			}
			releasing = result.reserved
			ch := make(chan error, 1)
			writing = ch
			go func() { ch <- w.Write(result.h, result.data) }()
		}
		receive := input
		if len(pending) >= tilequeue.Limit {
			receive = nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case r, ok := <-receive:
			if !ok {
				input = nil
				continue
			}
			if r.Type != "tile" {
				if r.Type == "resize" {
					for id := range q.IDs() {
						r.RequestIDs = append(r.RequestIDs, id)
					}
				}
				for _, id := range r.RequestIDs {
					if r.Type == "prioritize" {
						q.Prioritize(id, r.Priority)
						continue
					}
					j := q.Lookup(id)
					if j == nil || j.Cancelled {
						continue
					}
					if q.Cancel(id) {
						t.stats.CancelledQueued++
						pending = append(pending, tileResult{job: j})
					} else if active[j.Serial] != nil {
						if err := c.sendTile("cancel", ipc.Request{RequestID: int64(j.Serial)}); err != nil {
							return failed(err)
						}
					}
				}
				continue
			}
			// Construct a new message. Never send cookies, URLs or form data.
			req := ipc.Request{Type: "tile", RequestID: r.RequestID, LayoutID: c.layout, Scale: r.Scale, Layer: r.Layer, TileSize: r.TileSize, Column: r.Column, Row: r.Row, Priority: r.Priority}
			_, px, err := c.tileBounds(req)
			code := ""
			if r.LayoutID != t.layout || c.layout == 0 {
				err, code = errors.New("layout is no longer available"), "staleLayout"
			} else if err == nil {
				err = q.Add(req)
				if err == tilequeue.ErrBusy {
					code = "busy"
				}
			}
			if err != nil {
				pending = append(pending, tileResult{frame: tileError(r.RequestID, code, err)})
				continue
			}
			q.Lookup(r.RequestID).Bytes = px.Dx() * px.Dy() * 4
		case reply := <-reading:
			reading = nil
			if reply.err != nil {
				return failed(reply.err)
			}
			j := active[reply.message.Serial]
			f, err := c.validateTile(j, reply)
			if err != nil {
				return failed(err)
			}
			delete(active, j.Serial)
			if len(active) == 0 {
				timer.Stop()
				timer = nil
			} else {
				timer.Reset(30 * time.Second)
			}
			if f.h.Type == "tile" {
				t.stats.Painted++
				f.h.LayoutID = t.layout
			} else if j.Cancelled {
				t.stats.Interrupted++
			}
			pending = append(pending, tileResult{f, j, j.Bytes})
		case err := <-writing:
			if err != nil {
				return err
			}
			writing = nil
			if releasing > 0 {
				slots--
				reserved -= releasing
			}
		}
	}
	return nil
}
