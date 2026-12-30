package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"image"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// Exercise the serial wire format including a short edge tile, an invalid
// request and a legacy frame after binary data. A newline in the pixels
// must never be interpreted as a header terminator.
func TestTileProtocol(t *testing.T) {
	const commands = `{"type":"layout","requestID":1,"generation":1,"action":"load","url":"about:welcome","initial":true,"width":960,"viewport":400,"scale":2,"zoom":1}
{"type":"tile","requestID":2,"layoutID":1,"tileSize":512,"column":1,"row":1,"scale":2}
{"type":"tile","requestID":3,"layoutID":1,"tileSize":512,"column":200,"row":0,"scale":2}
{"type":"layout","requestID":4,"generation":1,"width":480,"scale":1}
{"type":"tile","requestID":5,"layoutID":1,"scale":2,"tileSize":512,"column":0,"row":0}
{"type":"load","generation":1,"width":480,"scale":1}
`
	var output bytes.Buffer
	if err := serveFixture(strings.NewReader(commands), &output); err != nil {
		t.Fatal(err)
	}
	rd := bufio.NewReaderSize(&output, 17)
	read := func(id int64, kind string) (event, []byte) {
		t.Helper()
		line, err := rd.ReadBytes('\n')
		if err != nil {
			t.Fatal(err)
		}
		var ev event
		if err = json.Unmarshal(line, &ev); err != nil || ev.Type != kind || ev.RequestID != id {
			t.Fatalf("bad reply %d %s %s %v", id, kind, line, err)
		}
		data := make([]byte, ev.Bytes)
		if _, err = io.ReadFull(rd, data); err != nil {
			t.Fatal(err)
		}
		return ev, data
	}
	first, _ := read(1, "layout")
	if first.Bytes != 0 || first.LayoutID != 1 || first.Grid == nil || first.Grid.Rows != 2 || len(first.Links) == 0 {
		t.Fatal("bad initial layout")
	}
	tile, raw := read(2, "tile")
	if tile.Tile == nil || tile.LayoutID != first.LayoutID || tile.Tile.CSS != image.Rect(512, 512, 960, first.DocumentHeight) || tile.Tile.Pixels != image.Rect(1024, 1024, 1920, first.Height) || len(raw) != tile.Width*tile.Height*4 {
		t.Fatal("bad edge tile")
	}
	bad, _ := read(3, "error")
	if bad.Bytes != 0 || bad.Text == "" {
		t.Fatal("missing error")
	}
	second, _ := read(4, "layout")
	if second.LayoutID != 2 || second.Back {
		t.Fatal("resize became navigation")
	}
	stale, _ := read(5, "error")
	if stale.Code != "staleLayout" || stale.Bytes != 0 {
		t.Fatal(stale.Code)
	}
	legacy, data := read(0, "rgba")
	if legacy.Width != 480 || len(data) == 0 || legacy.LayoutID != 0 {
		t.Fatal("legacy frame failed")
	}
	if _, err := rd.ReadByte(); err != io.EOF {
		t.Fatal("trailing bytes")
	}
}

func TestTilesDoNotNavigate(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<style>body{margin:0;background:rgba(20,40,60,.5)}div{height:500px;box-shadow:5px 6px 12px #555}</style>
 <div></div><a href="#target">A wrapped link with a number of words that span multiple lines in this document</a>
 <div></div><h2 id="target">Destination</h2>`)
	}))
	defer srv.Close()
	e := newTab(t)

	req := request{Type: "layout", RequestID: 1, Generation: 1, URL: srv.URL + "/", Width: 300, Scale: 2, Viewport: 100, Initial: true}
	first, err := e.layoutReply(req)
	if err != nil || len(first.Links) < 2 || first.Links[0].Group != first.Links[1].Group {
		t.Fatal("wrapped link", err)
	}

	for row := 0; row < first.Grid.Rows; row++ {
		reply, raw, err := e.render(request{Type: "tile", RequestID: 2, LayoutID: first.LayoutID, Scale: 2, TileSize: first.Grid.TileSize, Row: row})
		if err != nil || reply.Tile.Opaque || len(raw) == 0 || reply.LayoutID != first.LayoutID || hits.Load() != 1 {
			t.Fatal("tile changed document or opacity", err)
		}
	}
	req.Generation++
	req.URL = first.Links[0].Text
	dest, err := e.layoutReply(req)
	if err != nil || dest.Target <= 512 || !dest.Back || dest.LayoutID != first.LayoutID || hits.Load() != 1 {
		t.Fatal("fragment navigation", dest.Target, hits.Load(), err)
	}
}

func TestScrollSnapshotDoesNotNavigate(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<div style="height:600px;background:linear-gradient(red,blue) fixed"></div>`)
	}))
	defer srv.Close()
	e := newTab(t)

	req := request{Type: "layout", RequestID: 1, Generation: 1, URL: srv.URL, Width: 300, Scale: 1, Viewport: 120, FixedLayers: true}
	first, err := e.layoutReply(req)
	if err != nil || !first.ScrollDependent {
		t.Fatal(first, err)
	}

	req.Top = 65
	next, err := e.layoutReply(req)
	if err != nil || next.LayoutID == first.LayoutID || hits.Load() != 1 || next.Target != 65 {
		t.Fatal(next, err)
	}
	same, err := e.layoutReply(req)
	if err != nil || same.LayoutID != next.LayoutID {
		t.Fatal(same, err)
	}
}
