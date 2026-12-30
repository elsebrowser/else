package main

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"testing"

	"github.com/elsebrowser/else/internal/supervisor/rendererpipe"
	"github.com/elsebrowser/else/internal/supervisor/service"
)

type response struct {
	header event
	data   []byte
}

func serveFixture(in io.Reader, out io.Writer) error {
	return service.Serve(context.Background(), in, out, fixturePeer)
}

// Wire tests navigate through the supervisor. Unit tests that need direct
// display-list access bind a single document without navigation authority.
func welcomeRenderer(t testing.TB, generation int) *engine {
	t.Helper()
	return bindWelcome(t, request{Generation: generation})
}

func bindWelcome(t testing.TB, r request) *engine {
	t.Helper()
	e := &engine{generation: r.Generation}
	if err := e.bind(rendererpipe.Message{URL: "about:welcome", Media: "text/html", Request: &r}, nil, &remoteLoader{}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.painter.Close)
	return e
}

type testTab struct {
	t        *testing.T
	send     *io.PipeWriter
	rd       *bufio.Reader
	progress func(event)
}

func newTab(t *testing.T) *testTab {
	in, send := io.Pipe()
	recv, out := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := serveFixture(in, out)
		in.Close()
		out.CloseWithError(err)
		done <- err
	}()
	t.Cleanup(func() {
		send.Close()
		recv.Close()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	return &testTab{t: t, send: send, rd: bufio.NewReader(recv)}
}

func (e *testTab) exchange(r request) response {
	e.t.Helper()
	if err := json.NewEncoder(e.send).Encode(r); err != nil {
		e.t.Fatal(err)
	}
	if r.Submission != nil && r.Submission.Stream != nil {
		data, err := io.ReadAll(r.Submission.Stream)
		r.Submission.CloseUpload()
		if err != nil {
			e.t.Fatal(err)
		}
		if _, err = e.send.Write(append(binary.BigEndian.AppendUint32(nil, uint32(len(data))), data...)); err != nil {
			e.t.Fatal(err)
		}
	}
	for {
		h, data := readFrame(e.t, e.rd)
		if h.Type != "progress" {
			return response{header: h, data: data}
		}
		if e.progress != nil {
			e.progress(h)
		}
	}
}

func (e *testTab) render(r request) (event, []byte, error) {
	f := e.exchange(r)
	if f.header.Type == "error" {
		return f.header, nil, errors.New(f.header.Text)
	}
	return f.header, f.data, nil
}

func (e *testTab) layoutReply(r request) (event, error) {
	r.Type = "layout"
	h, _, err := e.render(r)
	return h, err
}

func (e *testTab) inspect(r request) ([]byte, error) {
	_, data, err := e.render(r)
	return data, err
}
