package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/lib/ipc"
)

const concurrentLayout = `{"type":"layout","requestID":1,"generation":1,"url":"about:welcome","width":960,"scale":2,"geometry":"binary-v2","scheduling":"concurrent-v1"}` + "\n"

func readFrame(t testing.TB, rd *bufio.Reader) (event, []byte) {
	t.Helper()
	line, err := rd.ReadBytes('\n')
	if err != nil {
		t.Fatal(err)
	}
	var h event
	if err = json.Unmarshal(line, &h); err != nil {
		t.Fatal(err)
	}
	data := make([]byte, h.Bytes)
	if _, err = io.ReadFull(rd, data); err != nil {
		t.Fatal(err)
	}
	return h, data
}

func TestConcurrentFrames(t *testing.T) {
	var input, output bytes.Buffer
	input.WriteString(concurrentLayout)
	enc := json.NewEncoder(&input)
	for i := range 12 {
		enc.Encode(request{Type: "tile", RequestID: int64(i + 2), LayoutID: 1, Scale: 2, TileSize: 512, Column: i % 2, Row: i / 2 % 2, Priority: i % 3})
	}
	if err := serveFixture(&input, &output); err != nil {
		t.Fatal(err)
	}
	rd := bufio.NewReaderSize(&output, 19)
	layout, _ := readFrame(t, rd)
	if layout.Scheduling != concurrentTiles || layout.Geometry != binaryGeometry {
		t.Fatal("missing negotiation")
	}
	e := welcomeRenderer(t, 1)

	if _, err := e.layoutReply(request{RequestID: 1, Generation: 1, URL: "about:welcome", Width: 960, Scale: 2}); err != nil {
		t.Fatal(err)
	}
	seen := map[int64]bool{}
	for range 12 {
		h, pix := readFrame(t, rd)
		i := int(h.RequestID) - 2
		if i < 0 || i >= 12 || seen[h.RequestID] || h.Type != "tile" {
			t.Fatalf("unexpected reply %+v", h)
		}
		seen[h.RequestID] = true
		_, want, err := e.tileReply(request{RequestID: h.RequestID, LayoutID: 1, Scale: 2, TileSize: 512, Column: i % 2, Row: i / 2 % 2})
		if err != nil || !bytes.Equal(pix, want) {
			t.Fatalf("corrupt tile %d: %v", i, err)
		}
	}
	if _, err := rd.ReadByte(); err != io.EOF {
		t.Fatal("unexpected reply")
	}
}

// Keep the first payload blocked. Read requests through an unbuffered
// pipe so a subsequent line proves the previous control was processed.
func TestBlockedTileWriter(t *testing.T) {
	for _, control := range []string{"cancel", "resize"} {
		t.Run(control, func(t *testing.T) {
			in, send := io.Pipe()
			recv, out := io.Pipe()
			defer recv.Close()
			defer send.Close()
			done := make(chan error, 1)
			go func() { err := serveFixture(in, out); out.Close(); done <- err }()
			rd := bufio.NewReader(recv)
			io.WriteString(send, concurrentLayout)
			readFrame(t, rd)
			enc := json.NewEncoder(send)
			tile := request{Type: "tile", LayoutID: 1, RequestID: 2, Scale: 2, TileSize: 512}
			enc.Encode(tile)
			line, err := rd.ReadBytes('\n')
			if err != nil {
				t.Fatal(err)
			}
			var first event
			if json.Unmarshal(line, &first) != nil || first.Bytes != 4<<20 {
				t.Fatal("expected full tile")
			}
			for id := int64(3); id <= 10; id++ {
				tile.RequestID = id
				enc.Encode(tile)
			}

			if control == "cancel" {
				enc.Encode(request{Type: "cancel", RequestIDs: []int64{2, 3, 4, 5, 6, 7, 8, 9, 10}})
			} else {
				enc.Encode(request{Type: "layout", RequestID: 11, Generation: 1, Width: 480, Scale: 2, Scheduling: concurrentTiles})
			}
			send.Close()
			if _, err = io.CopyN(io.Discard, rd, int64(first.Bytes)); err != nil {
				t.Fatal(err)
			}
			seen := map[int64]bool{}
			n := 8
			if control == "resize" {
				n++
			}
			for range n {
				h, _ := readFrame(t, rd)
				if seen[h.RequestID] {
					t.Fatal("duplicate reply")
				}
				seen[h.RequestID] = true
				if h.Type == "layout" && h.LayoutID == 2 && h.RequestID == 11 {
					continue
				}
				if h.RequestID < 3 || h.RequestID > 10 || h.Code != "cancelled" || h.Bytes != 0 {
					t.Fatalf("unexpected reply %+v", h)
				}
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		})
	}
}

type brokenStream struct{}

func (brokenStream) Read([]byte) (int, error)  { return 0, io.ErrUnexpectedEOF }
func (brokenStream) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestPipeFailures(t *testing.T) {
	if !errors.Is(serveFixture(brokenStream{}, io.Discard), io.ErrUnexpectedEOF) {
		t.Fatal("lost read error")
	}
	if !errors.Is(serveFixture(strings.NewReader(concurrentLayout), brokenStream{}), io.ErrClosedPipe) {
		t.Fatal("lost write error")
	}
}

func TestTrimPreservesLayout(t *testing.T) {
	var input, output bytes.Buffer
	input.WriteString(concurrentLayout)
	enc := json.NewEncoder(&input)
	for id := int64(2); id <= 3; id++ {
		enc.Encode(request{Type: "tile", RequestID: id, LayoutID: 1, Scale: 2, TileSize: 512})
		if id == 2 {
			enc.Encode(request{Type: "trim"})
		}
	}
	if err := serveFixture(&input, &output); err != nil {
		t.Fatal(err)
	}
	rd := bufio.NewReader(&output)
	readFrame(t, rd)
	a, x := readFrame(t, rd)
	b, y := readFrame(t, rd)
	if a.LayoutID != 1 || b.LayoutID != 1 || len(x) == 0 || !bytes.Equal(x, y) {
		t.Fatal("trim changed tiles")
	}
	if _, err := rd.ReadByte(); err != io.EOF {
		t.Fatal("unexpected trim reply")
	}
}

func TestTileStats(t *testing.T) {
	in, send := io.Pipe()
	recv, out := io.Pipe()
	defer recv.Close()
	defer send.Close()
	done := make(chan error, 1)
	go func() { done <- serveFixture(in, out); out.Close() }()
	rd := bufio.NewReader(recv)
	io.WriteString(send, concurrentLayout)
	readFrame(t, rd)
	enc := json.NewEncoder(send)
	enc.Encode(request{Type: "tile", RequestID: 2, LayoutID: 1, Scale: 2, TileSize: 512})
	h, _ := readFrame(t, rd)
	if h.Timing == nil || h.Timing.Queue <= 0 || h.Timing.Paint <= 0 {
		t.Fatal("missing timings")
	}
	enc.Encode(request{Type: "tileStats", RequestID: 3})
	send.Close()
	h, _ = readFrame(t, rd)
	if h.RequestID != 3 || h.Stats == nil || *h.Stats != (tileStats{Painted: 1, PeakReservedBytes: 4 << 20}) {
		t.Fatalf("bad stats %+v", h.Stats)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestScrollReversalsAndRelayout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<style>body{margin:0}section{height:512px;background:#ead}</style>`+strings.Repeat("<section>Scroll test</section>", 40))
	}))
	defer srv.Close()
	var input bytes.Buffer
	input.WriteString(strings.NewReplacer("about:welcome", srv.URL, `"scale":2`, `"scale":1`).Replace(concurrentLayout))
	enc := json.NewEncoder(&input)
	id := int64(1)
	expected := map[int64]string{1: "layout"}
	for pass := range 60 {
		layoutID := int64(pass/2 + 1)
		row := pass % 60
		if row >= 30 {
			row = 59 - row
		}
		var ids []int64
		for i := range 12 {
			id++
			ids = append(ids, id)
			expected[id] = "tile"
			enc.Encode(request{Type: "tile", RequestID: id, LayoutID: layoutID, Scale: 1, TileSize: 512, Column: i % 2, Row: row + i/2, Priority: 2})
		}
		enc.Encode(request{Type: "prioritize", RequestIDs: ids[8:]})
		enc.Encode(request{Type: "cancel", RequestIDs: ids[:8]})
		if pass%5 == 0 {
			enc.Encode(request{Type: "trim"})
		}
		if pass%2 == 0 {
			continue
		}
		id++
		expected[id] = "layout"
		enc.Encode(request{Type: "layout", RequestID: id, Generation: pass/10 + 1, URL: srv.URL, Width: 950 + (pass/2)%2, Scale: 1, Scheduling: concurrentTiles})
	}
	in, send := io.Pipe()
	recv, out := io.Pipe()
	defer recv.Close()
	defer send.Close()
	go func() { io.Copy(send, &input) }()
	go func() { out.CloseWithError(serveFixture(in, out)) }()
	rd := bufio.NewReader(recv)
	var cancelled, delivered int64
	for len(expected) > 0 {
		h, data := readFrame(t, rd)
		kind := expected[h.RequestID]
		delete(expected, h.RequestID)
		switch {
		case kind == "tile" && h.Code == "cancelled" && len(data) == 0:
			cancelled++
		case kind == "tile" && h.Type == "tile" && len(data) == h.Width*h.Height*4:
			delivered++
		case kind == "layout" && h.Type == "layout":
		default:
			t.Fatalf("unexpected response %d %s %s", h.RequestID, h.Type, h.Code)
		}
	}
	json.NewEncoder(send).Encode(request{Type: "tileStats", RequestID: id + 1})
	send.Close()
	h, _ := readFrame(t, rd)
	s := h.Stats
	if s == nil || cancelled == 0 || cancelled != s.CancelledQueued+s.Interrupted+s.Discarded || delivered != s.Painted-s.Discarded || s.PeakReservedBytes > 16<<20 {
		t.Fatalf("inconsistent stats %+v for %d cancelled %d delivered", s, cancelled, delivered)
	}
	if _, err := rd.ReadByte(); err != io.EOF {
		t.Fatal(err)
	}
}

func TestRequestBounds(t *testing.T) {
	if err := serveFixture(strings.NewReader(strings.Repeat(" ", ipc.MaxRequestBytes)), io.Discard); err == nil {
		t.Error("accepted oversized command")
	}
	var buf bytes.Buffer
	if err := serveFixture(strings.NewReader(strings.TrimSpace(concurrentLayout)), &buf); err != nil || buf.Len() != 0 {
		t.Error("executed unterminated command", err)
	}
	for _, r := range []request{{Width: 0, Scale: 1}, {Width: 1 << 30, Scale: 2}, {Width: 300, Scale: 4, Viewport: 1 << 31}} {
		r.Type = "load"
		if h := newTab(t).exchange(r).header; h.Type != "error" || h.Text != "invalid viewport" {
			t.Fatal(h)
		}
	}
}
