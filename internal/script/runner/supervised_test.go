package runner

import (
	"bufio"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/elsebrowser/else/internal/lib/worker"
	"github.com/elsebrowser/else/internal/script/protocol"
)

func TestSupervisedInterruptedReply(t *testing.T) {
	prior := worker.Open
	defer func() { worker.Open = prior }()
	request, input := io.Pipe()
	output, reply := io.Pipe()
	lease := &testLease{}
	defer request.Close()
	defer reply.Close()

	worker.Open = func(worker.Kind) (*worker.Pipes, error) {
		return worker.NewPipes(input, output, lease), nil
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, delta, err := Supervised(ctx, worker.Open, nil, nil, 0, false, []byte("{}"), func(protocol.Note) {})
		if delta != nil {
			t.Error("published interrupted delta")
		}
		done <- err
	}()
	io.WriteString(reply, "\"ready\"\n")
	if _, err := io.CopyN(io.Discard, request, 6); err != nil {
		t.Fatal(err)
	}
	// A reply is only one once its line has ended.
	if _, err := io.WriteString(reply, "[]"); err != nil {
		t.Fatal(err)
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("worker still blocked after cancellation")
	}
	if lease.closed != 1 {
		t.Fatalf("lease closed %d times", lease.closed)
	}
}

// The process stays for events, and an event that goes on for too long or that
// isn't one ends it.
func TestSupervisedTurns(t *testing.T) {
	prior := worker.Open
	defer func() { worker.Open = prior }()
	for _, tc := range []struct {
		event, reply string
		ok           bool
	}{
		{`{"Target":3,"X":1}`, "[{},[]]\n", true},
		{`{"Target":3,"Other":1}`, "", false},
		{`{"Target":3}`, "[{},[]]\n[]\n", false},
		{`{"Target":3}`, "", false},
	} {
		request, input := io.Pipe()
		output, reply := io.Pipe()
		lease := &testLease{}
		worker.Open = func(worker.Kind) (*worker.Pipes, error) { return worker.NewPipes(input, output, lease), nil }
		go func() {
			if tc.ok {
				// Starting the process doesn't use up the scripts' time.
				time.Sleep(1200 * time.Millisecond)
			}
			io.WriteString(reply, "\"ready\"\n")
			in := bufio.NewReader(request)
			io.CopyN(io.Discard, in, 6)
			io.WriteString(reply, "[]\n")
			if line, _ := in.ReadString('\n'); line != "" {
				if !strings.HasPrefix(line, `{"Target":3,`) {
					t.Errorf("sent %q", line)
				}
				if tc.reply == "" {
					reply.Close()
					return
				}
				io.WriteString(reply, tc.reply)
			}
		}()
		s, delta, err := Supervised(t.Context(), worker.Open, nil, nil, 0, false, []byte("{}"), func(protocol.Note) {})
		if err != nil || string(delta) != "[]" || lease.closed != 0 {
			t.Fatalf("start: %q, %v, closed %d", delta, err, lease.closed)
		}
		got, err := s.Turn(t.Context(), []byte(tc.event))
		if tc.ok != (err == nil) || tc.ok && string(got)+"\n" != tc.reply || tc.ok == (lease.closed == 1) {
			t.Errorf("%s: %q, %v, closed %d", tc.event, got, err, lease.closed)
		}
		s.Close()
		request.Close()
	}
}

type testLease struct{ closed int }

func (l *testLease) Close() error { l.closed++; return nil }

// What a worker says of its scripts is passed on, up to a limit, and so is why
// they were stopped.
func TestSupervisedNotes(t *testing.T) {
	prior := worker.Open
	defer func() { worker.Open = prior }()
	for _, tc := range []struct{ wire, want string }{
		{"\"error one\\u202e\"\n\"log two\"\n[]\n", "error one|log two|"},
		{"\"error one\"\n", "error one|error The page's scripts were stopped: incomplete worker reply|"},
		{"\"other one\"\n[]\n", "error The page's scripts were stopped: invalid worker note|"},
		{strings.Repeat("\"log x\"\n", protocol.MaxNotes+1) + "[]\n", strings.Repeat("log x|", protocol.MaxNotes) + "error The page's scripts were stopped: unexpected worker request|"},
	} {
		request, input := io.Pipe()
		go io.Copy(io.Discard, request)
		worker.Open = func(worker.Kind) (*worker.Pipes, error) {
			return worker.NewPipes(input, io.NopCloser(strings.NewReader("\"ready\"\n"+tc.wire)), &testLease{}), nil
		}
		got := ""
		s, _, err := Supervised(t.Context(), worker.Open, nil, nil, 0, false, []byte("{}"), func(n protocol.Note) { got += n.String() + "|" })
		if got != tc.want {
			t.Errorf("%.40q: %.200q, %v", tc.wire, got, err)
		}
		if s != nil {
			s.Close()
		}
	}
}

func TestPrewarmOwnership(t *testing.T) {
	for _, use := range []bool{false, true} {
		lease := &testLease{}
		reader, input := io.Pipe()
		pipes := worker.NewPipes(input, io.NopCloser(strings.NewReader("")), lease)
		claim, discard := Prewarm(func(kind worker.Kind) (*worker.Pipes, error) {
			if kind != worker.JavaScriptModules {
				t.Fatalf("wrong sandbox %v", kind)
			}
			return pipes, nil
		}, true)
		if use {
			got, err := claim(worker.JavaScriptModules)
			if err != nil || got != pipes {
				t.Fatal("worker unavailable", err)
			}
			if _, err := claim(worker.JavaScriptModules); err == nil {
				t.Fatal("claimed twice")
			}
		}
		discard()
		if use {
			if lease.closed != 0 {
				t.Fatal("claimed worker closed early")
			}
			pipes.Close()
		}
		if lease.closed != 1 {
			t.Fatal("worker was not released")
		}
		reader.Close()
	}
}
