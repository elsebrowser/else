package main

import (
	"encoding/json"
	"fmt"
	"image"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	markup "github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/network/client"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/render/paint"
	"golang.org/x/net/html"
)

func TestInspection(t *testing.T) {
	const source = "<!doctype html>\n<!-- unchanged -->\n<link rel=stylesheet href=/style.css><p id='intro'>Café &amp; tea<img src=/missing></p>"
	const sheet = "p { color:#112233; font-size:14.5px } @media (max-width: 600px) { p { color:#ff0000 } }"
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case "/":
			time.Sleep(5 * time.Millisecond)
			http.Redirect(w, r, "/article", http.StatusFound)
		case "/article":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, source)
		case "/style.css":
			w.Header().Set("Content-Type", "text/css")
			fmt.Fprint(w, sheet)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	e := newTab(t)
	req := request{Generation: 1, Type: "load", URL: server.URL, Width: 900, Scale: 1}
	f, _, err := e.render(req)
	if err != nil {
		t.Fatal(err)
	}
	if f.Timing == nil || f.Timing.Fetch <= 0 || f.Timing.Parse <= 0 || f.Timing.Prepare <= 0 || f.Timing.Layout <= 0 || f.Timing.Paint <= 0 || f.Timing.Geometry <= 0 {
		t.Fatalf("missing timings: %+v", f.Timing)
	}
	inspect := func(kind string) []byte {
		t.Helper()
		r := req
		r.Type = kind
		data, err := e.inspect(r)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	var original sourceView
	if err := json.Unmarshal(inspect("source"), &original); err != nil || original.Text != source {
		t.Fatalf("source was changed: %q, %v", original.Text, err)
	}
	var tree []treeNode
	if err := json.Unmarshal(inspect("dom"), &tree); err != nil {
		t.Fatal(err)
	}
	req.Node = -1
	found := false
	for i, n := range tree {
		if strings.HasPrefix(n.Label, "<p ") {
			req.Node = i
		}
		if n.Label == "Café & tea" && n.Parent == req.Node {
			found = true
		}
	}
	if !found || req.Node < 0 {
		t.Fatalf("missing paragraph: %+v", tree)
	}
	var boxes []elementBox
	if err := json.Unmarshal(inspect("boxes"), &boxes); err != nil || !slices.ContainsFunc(boxes, func(b elementBox) bool { return b.Node == req.Node && b.Model != nil }) {
		t.Fatalf("missing paragraph fragments: %+v, %v", boxes, err)
	}
	if spans := tree[req.Node].Spans; len(spans) < 4 || spans[1].Kind != "attribute" || spans[3].Kind != "value" {
		t.Fatalf("missing DOM colours: %+v", spans)
	}
	computedCSS := func() string {
		t.Helper()
		var result sourceView
		if err := json.Unmarshal(inspect("styles"), &result); err != nil {
			t.Fatal(err)
		}
		if len(result.Spans) < 2 || !slices.ContainsFunc(result.Spans, func(s sourceSpan) bool { return s.Kind == "property" }) {
			t.Fatalf("missing CSS colours: %+v", result.Spans)
		}
		return result.Text
	}
	styles := computedCSS()
	if !strings.Contains(styles, "/style.css:1") || !strings.Contains(styles, "color: #112233; /* winner */") {
		t.Fatal(styles)
	}
	if !strings.Contains(styles, "color: #112233;") || !strings.Contains(styles, "font-size: 14.5px;") {
		t.Fatalf("unexpected desktop style: %s", styles)
	}
	req.Width = 480
	if _, _, err = e.render(req); err != nil {
		t.Fatal(err)
	}
	if styles := computedCSS(); !strings.Contains(styles, "color: #ff0000; /* winner */") || strings.Contains(styles, "color: #112233; /* winner */") {
		t.Fatalf("stale style: %s", styles)
	}
	var rows []client.RequestInfo
	if err := json.Unmarshal(inspect("network"), &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 4 || rows[0].Status != 302 || rows[1].Bytes != int64(len(source)) || rows[2].Bytes != int64(len(sheet)) || rows[3].Status != 404 || rows[3].Error == "" || rows[1].Duration <= 0 || hits.Load() != 4 {
		t.Fatalf("network: %+v, hits %d", rows, hits.Load())
	}
	if rows[0].Start < 0 || rows[0].Duration < 5*time.Millisecond || rows[1].Start < rows[0].Start+rows[0].Duration ||
		rows[2].Start < rows[1].Start+rows[1].Duration || rows[3].Start < rows[1].Start+rows[1].Duration {
		t.Fatalf("wrong offsets for redirect, document or subresources: %+v", rows)
	}
	req.Generation++
	req.URL = "http://example.com"
	if _, _, err = e.render(req); err == nil {
		t.Fatal("expected error")
	}
	if err := json.Unmarshal(inspect("network"), &rows); err != nil || len(rows) != 1 ||
		!strings.Contains(rows[0].Error, "HTTPS required") || rows[0].Start != 0 || rows[0].Duration != 0 {
		t.Fatalf("expected a single policy failure with no transport time: %+v, %v", rows, err)
	}
	req.Type = "source"
	if _, err = e.inspect(req); err == nil {
		t.Fatal("stale source")
	}
}

func TestElementBoxes(t *testing.T) {
	link := &html.Node{Type: html.ElementNode, Data: "a"}
	text := &html.Node{Type: html.TextNode, Parent: link}
	imageNode := &html.Node{Type: html.ElementNode, Data: "img"}
	clip := image.Rect(5, 5, 80, 40)
	e := engine{nodes: []*html.Node{link, text, imageNode}, list: &paint.List{
		Bounds:   image.Rect(0, 0, 100, 100),
		Commands: []paint.Command{{Node: imageNode, Bounds: image.Rect(0, 0, 100, 100)}},
		Boxes: []paint.ElementBox{
			{Node: link, Bounds: image.Rect(0, 0, 85, 20), Clip: &clip, Border: [4]int{1, 1, 1, 1}, Padding: [4]int{4, 4, 4, 9}},
			{Node: text, Bounds: image.Rect(10, 5, 80, 15), Clip: &clip, Content: true},
			{Node: link, Bounds: image.Rect(0, 20, 30, 40), Clip: &clip},
			{Node: link, Bounds: image.Rect(0, 40, 30, 60), Clip: &clip},
			{Node: imageNode, Bounds: image.Rect(20, 10, 110, 110), Margin: [4]int{5, 5, 5, 5}},
		},
	}}
	got := e.elementBoxes()
	if len(got) != 3 || got[0].Node != 0 || got[0].Bounds != image.Rect(5, 5, 80, 20) || got[0].Model.Content != image.Rect(10, 5, 80, 15) ||
		got[1].Node != 0 || got[1].Bounds != image.Rect(5, 20, 30, 40) ||
		got[2].Node != 2 || got[2].Bounds != image.Rect(20, 10, 100, 100) || got[2].Model.Margin != image.Rect(15, 5, 100, 100) {
		t.Fatalf("wrong clip, edges or order: %+v", got)
	}
}

func TestNetworkDomainBlocks(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/site.css" {
			w.Header().Set("Content-Type", "text/css")
			fmt.Fprint(w, "body{}")
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<link rel="stylesheet" href="https://ads.doubleclick.net/style.css?secret=1">
			<link rel="stylesheet" href="/site.css">
			<img src="https://www.facebook.com/tr?id=secret#private">`)
	}))
	defer srv.Close()
	e := newTab(t)

	data, err := e.inspect(request{Type: "defaultDenyRules"})
	var defaults string
	if err != nil || json.Unmarshal(data, &defaults) != nil || !strings.Contains(defaults, "facebook.com/tr") {
		t.Fatalf("default rules: %s %v", data, err)
	}
	completed := 0
	var live []client.RequestInfo
	e.progress = func(ev event) {
		if ev.Exchange == nil {
			t.Fatal("missing live exchange")
		}
		live = append(live, *ev.Exchange)
		if ev.Exchange.BlockedBy != "" {
			if ev.Completed != 0 {
				t.Error("blocked request advanced the load bar")
			}
			return
		}
		completed++
		if ev.Completed != completed {
			t.Errorf("progress %d, want %d", ev.Completed, completed)
		}
	}
	req := request{Generation: 1, Type: "load", URL: srv.URL, Width: 900, Scale: 1, Native: true, Progress: true}
	load := func() []client.RequestInfo {
		t.Helper()
		if _, _, err := e.render(req); err != nil {
			t.Fatal(err)
		}
		q := req
		q.Type = "network"
		data, err := e.inspect(q)
		if err != nil {
			t.Fatal(err)
		}
		var rows []client.RequestInfo
		if err := json.Unmarshal(data, &rows); err != nil {
			t.Fatal(err)
		}
		return rows
	}
	rows := load()
	if !slices.Equal(live, rows) {
		t.Errorf("live network %+v, final %+v", live, rows)
	}
	// Preloading can start the local stylesheet before the blocked link is reported.
	byURL := make(map[string]client.RequestInfo)
	for _, row := range rows {
		byURL[row.URL] = row
	}
	if len(rows) != 4 || completed != 2 || byURL[srv.URL+"/site.css"].Status != 200 {
		t.Fatalf("progress %d, rows %+v", completed, rows)
	}
	css := byURL["https://ads.doubleclick.net/style.css"]
	pixel := byURL["https://www.facebook.com/tr"]
	if css.BlockedBy != "doubleclick.net" || css.Kind != "Stylesheet" ||
		pixel.BlockedBy != "facebook.com/tr" || pixel.Kind != "Image" {
		t.Fatalf("wrong blocked entries: %+v", rows)
	}
	for _, row := range []client.RequestInfo{css, pixel} {
		if row.Start <= 0 || row.Duration != 0 || row.Status != 0 || row.Bytes != 0 || row.Error != "" {
			t.Fatalf("blocked request reported as a transfer: %+v", row)
		}
	}
	req.Generation++
	req.Progress = false
	req.DisableDomainBlocking = true
	if rows := load(); len(rows) != 2 || rows[0].BlockedBy != "" || rows[1].BlockedBy != "" {
		t.Fatalf("unexpected blocks after disabling: %+v", rows)
	}
}

func TestUnpaintedBoxModel(t *testing.T) {
	page, err := markup.Parse([]byte(`<body style="margin:0"><section style="height:200px;padding:20px"><div style="width:80px;height:30px;padding:3px 7px;border:2px solid transparent;margin:4px 8px"></div></section>`))
	if err != nil {
		t.Fatal(err)
	}
	e := engine{prepared: &layout.Prepared{Page: &page}}
	e.list, err = e.prepared.Layout(400)
	if err != nil {
		t.Fatal(err)
	}
	for n := range page.DOM.Descendants() {
		if n.Data == "div" {
			e.nodes = append(e.nodes, n)
		}
	}
	boxes := e.elementBoxes()
	if len(boxes) != 1 || boxes[0].Model == nil {
		t.Fatalf("missing model: %+v", boxes)
	}
	b := boxes[0]
	if b.Bounds.Size() != image.Pt(98, 40) || b.Model.Content.Size() != image.Pt(80, 30) || b.Model.Padding != b.Bounds.Inset(2) || b.Model.Margin.Min != b.Bounds.Min.Sub(image.Pt(8, 4)) || b.Model.Margin.Max != b.Bounds.Max.Add(image.Pt(8, 4)) {
		t.Fatalf("border %v, model %+v", b.Bounds, b.Model)
	}
}

func TestInlineBoxModel(t *testing.T) {
	page, err := markup.Parse([]byte(`<div style="padding:20px"><a style="padding:4px 8px;margin:0 5px"><b>one</b> two</a></div>`))
	if err != nil {
		t.Fatal(err)
	}
	e := engine{prepared: &layout.Prepared{Page: &page}}
	e.list, err = e.prepared.LayoutZoom(400, 1.25)
	if err != nil {
		t.Fatal(err)
	}
	for n := range page.DOM.Descendants() {
		if n.Data == "a" || n.Data == "b" {
			e.nodes = append(e.nodes, n)
		}
	}
	boxes := e.elementBoxes()
	if len(boxes) != 2 || boxes[0].Model == nil || boxes[0].Node != 0 || boxes[1].Node != 1 {
		t.Fatalf("missing inline boxes: %+v", boxes)
	}
	b := boxes[0]
	if b.Model.Content.Min != b.Bounds.Min.Add(image.Pt(8, 4)) || b.Model.Margin.Min != b.Bounds.Min.Sub(image.Pt(5, 0)) || !boxes[1].Bounds.In(b.Model.Content) {
		t.Fatalf("inline border %v, model %+v, child %+v", b.Bounds, b.Model, boxes[1])
	}
}
