package main

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/elsebrowser/else/internal/lib/ipc"
)

func TestTabChannels(t *testing.T) {
	pair := func() (*os.File, *os.File) {
		fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
		if err != nil {
			t.Fatal(err)
		}
		return os.NewFile(uintptr(fds[0]), "host"), os.NewFile(uintptr(fds[1]), "peer")
	}
	host, peer := pair()
	defer host.Close()
	done := make(chan struct{})
	go func() { serveTabs(t.Context(), peer); close(done) }()
	type tab struct {
		control, in, workers *os.File
		out                  *bufio.Reader
	}
	open := func() tab {
		r, in, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		out, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		workers, broker := pair()
		control, stop := pair()
		for _, f := range []*os.File{in, out, control, workers} {
			t.Cleanup(func() { f.Close() })
		}
		rights := syscall.UnixRights(int(r.Fd()), int(w.Fd()), int(broker.Fd()), int(stop.Fd()))
		if err = syscall.Sendmsg(int(host.Fd()), []byte{1}, rights, nil, 0); err != nil {
			t.Fatal(err)
		}
		var ack [1]byte
		if _, err := io.ReadFull(host, ack[:]); err != nil || ack[0] != 1 {
			t.Fatalf("handoff %v %v", ack, err)
		}
		for _, f := range []*os.File{r, w, broker, stop} {
			f.Close()
		}
		out.SetReadDeadline(time.Now().Add(5 * time.Second))
		return tab{control, in, workers, bufio.NewReader(out)}
	}
	ask := func(p tab, r ipc.Request) {
		t.Helper()
		if err := json.NewEncoder(p.in).Encode(r); err != nil {
			t.Fatal(err)
		}
	}
	read := func(p tab, id int64, kind string) {
		line, err := p.out.ReadBytes('\n')
		var h ipc.Event
		if err != nil || json.Unmarshal(line, &h) != nil || h.Type != kind || h.RequestID != id {
			t.Fatalf("expected %s %d, got %q %v", kind, id, line, err)
		}
		if _, err = io.CopyN(io.Discard, p.out, int64(h.Bytes)); err != nil {
			t.Fatal(err)
		}
	}
	started := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		select {
		case <-r.Context().Done():
		case <-time.After(8 * time.Second):
		}
	}))
	defer srv.Close()
	a, b := open(), open()
	if _, err := io.ReadFull(b.workers, make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
	b.workers.Close() // A broken launcher must not tear down the application.
	ask(a, ipc.Request{Type: "layout", RequestID: 1, OperationID: 1, URL: srv.URL, Width: 400, Viewport: 300, Scale: 1, Native: true})
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("navigation did not start")
	}
	ask(b, ipc.Request{Type: "sessionCookies", RequestID: 1, OperationID: 1})
	read(b, 1, "sessionCookies")
	if err := binary.Write(a.control, binary.BigEndian, int64(1)); err != nil {
		t.Fatal(err)
	}
	read(a, 1, "error")
	a.control.Close()
	if _, err := a.out.ReadByte(); err != io.EOF {
		t.Fatalf("closed tab: %v", err)
	}
	ask(b, ipc.Request{Type: "trim"})
	ask(b, ipc.Request{Type: "sessionCookies", RequestID: 2, OperationID: 2})
	read(b, 2, "sessionCookies")
	host.Close()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("shutdown stuck")
	}
	if _, err := b.out.ReadByte(); err != io.EOF {
		t.Fatalf("closed app: %v", err)
	}
}
