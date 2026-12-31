package runner

import (
	"context"
	"encoding/binary"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"net/url"
	"time"

	"github.com/elsebrowser/else/internal/lib/worker"
	"github.com/elsebrowser/else/internal/network/client"
	"github.com/elsebrowser/else/internal/script/protocol"
	"github.com/elsebrowser/else/internal/script/wire"
)

// Session is the isolated process that a page's scripts go on running in.
// Its page waits for each event, so one that takes too long ends it.
type Session struct {
	pipes     *worker.Pipes
	worker    wire.Conversation
	resources *client.Resources
	base      *url.URL
}

// An event can take this long, run scripts for this long, and wait this long
// for the network in all. What it asks for after that fails, as it would
// offline. The engine spreads work over events, so only one long task or a
// loop takes all of the time.
const (
	startLimit   = 10 * time.Second // for the process itself
	eventLimit   = 5 * time.Second
	eventScript  = 3 * time.Second
	eventNetwork = time.Second
)

func scriptKind(modules bool) worker.Kind {
	if modules {
		return worker.JavaScriptModules
	}
	return worker.JavaScript
}

// Prewarm starts a fresh sandbox while its renderer encodes the page.
// The caller owns it until Supervised claims it on the same goroutine.
// Preserve launch failures for the normal script diagnostics and fallback.
func Prewarm(open worker.Launcher, modules bool) (claim worker.Launcher, discard func()) {
	kind := scriptKind(modules)
	pipes, err := open(kind)
	return func(want worker.Kind) (*worker.Pipes, error) {
			if want != kind || pipes == nil && err == nil {
				return nil, errors.New("unexpected script worker")
			}
			p := pipes
			pipes = nil
			return p, err
		}, func() {
			if pipes != nil {
				pipes.Close()
				pipes = nil
			}
		}
}

// Supervised relays a single renderer request to an isolated JS process.
// Neither the DOM nor script sources are decoded by the supervisor. The
// base resolves relative URLs only. Resources owns the actual origin lock.
// The process is left running for the page's events, and must be closed. What
// its developer would want to know goes to note.
func Supervised(ctx context.Context, open worker.Launcher, resources *client.Resources, base *url.URL, sourceBytes int64, modules bool, payload []byte, note func(protocol.Note)) (*Session, []byte, error) {
	if open == nil || len(payload) == 0 || len(payload) > protocol.MaxRequest || sourceBytes < 0 || sourceBytes > min(int64(len(payload)), client.MaxResourceBytes) {
		return nil, nil, errors.New("invalid supervised script request")
	}
	pipes, err := open(scriptKind(modules))
	if err != nil {
		note(protocol.Note{Level: "error", Text: "The page's scripts couldn't be started: " + err.Error()})
		return nil, nil, err
	}
	s := &Session{pipes: pipes, resources: resources, base: base}
	s.worker = wire.New(pipes.In, pipes.Out, client.MaxFetchRequests, client.MaxResourceRequests)
	s.worker.Note = note
	if err := s.ready(ctx); err != nil {
		return nil, nil, s.stopped(err)
	}
	delta, err := s.exchange(ctx, sourceBytes, 0, func() error {
		if err := binary.Write(pipes.In, binary.BigEndian, uint32(len(payload))); err != nil {
			return err
		}
		_, err := pipes.In.Write(payload)
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	return s, delta, nil
}

// SetReporter redirects subsequent event diagnostics when the session
// attaches to a validated layout after a reload.
func (s *Session) SetReporter(note func(protocol.Note)) { s.worker.Note = note }

// Turn relays an event, which comes from the renderer, and the reply to it.
// The process has ended if there is an error.
func (s *Session) Turn(ctx context.Context, data []byte) ([]byte, error) {
	var event protocol.Event
	if len(data) > protocol.MaxEvent || jsonv2.Unmarshal(data, &event, jsonv2.RejectUnknownMembers(true)) != nil {
		s.Close()
		return nil, errors.New("invalid script event")
	}
	ctx, cancel := context.WithTimeout(ctx, eventLimit)
	defer cancel()
	return s.exchange(ctx, 0, eventNetwork, func() error { return json.NewEncoder(s.pipes.In).Encode(event) })
}

func (s *Session) exchange(ctx context.Context, sourceBytes int64, network time.Duration, send func() error) ([]byte, error) {
	var reply []byte
	err := broker(ctx, s.resources, s.base, sourceBytes, network, func(ctx context.Context, fetch protocol.Fetch) error {
		stop := context.AfterFunc(ctx, s.pipes.Close)
		defer stop()
		err := send()
		if err == nil {
			reply, err = s.worker.Reply(fetch)
		}
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		return err
	})
	if err != nil {
		return nil, s.stopped(err)
	}
	return reply, nil
}

// ready waits for the process to start.
func (s *Session) ready(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, startLimit)
	defer cancel()
	stop := context.AfterFunc(ctx, s.pipes.Close)
	defer stop()
	line, err := s.worker.Line()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err == nil && string(line) != `"`+protocol.Ready+`"` {
		err = errors.New("unexpected worker reply")
	}
	return err
}

// stopped ends the process and says why.
func (s *Session) stopped(err error) error {
	s.Close()
	s.worker.Note(protocol.Note{Level: "error", Text: "The page's scripts were stopped: " + reason(err)})
	return err
}

func reason(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "they took too long"
	case errors.Is(err, context.Canceled):
		return "the page was left"
	}
	return err.Error()
}

func (s *Session) Close() { s.pipes.Close() }
