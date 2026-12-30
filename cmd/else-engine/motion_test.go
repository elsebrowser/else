package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/lib/ipc"
	"github.com/elsebrowser/else/internal/network/client"
	"github.com/elsebrowser/else/internal/render/graphics"
	"github.com/elsebrowser/else/internal/render/raster"
	"github.com/elsebrowser/else/internal/supervisor/service"
)

// moving opens a page as the browser would, without loading anything.
func moving(t *testing.T, source string) (*engine, request, event) {
	t.Helper()
	page, err := html.ParseAt([]byte("<!doctype html>"+source), &url.URL{Scheme: "https", Host: "example.invalid"})
	if err != nil {
		t.Fatal(err)
	}
	e := &engine{}
	t.Cleanup(e.painter.Close)
	r := request{Type: "layout", FixedLayers: true, RequestID: 1, Generation: 1, Width: 320, Viewport: 300, Scale: 1, Zoom: 1, Motion: true}
	e.generation = 1
	var s graphics.Session
	if e.prepared, _, _, err = s.PrepareStaged(context.Background(), client.New(), &page, pageDisplay(r), false); err != nil {
		t.Fatal(err)
	}
	h, _, err := e.layoutMessage(r)
	if err != nil {
		t.Fatal(err)
	}
	return e, r, h
}

func frameAt(t *testing.T, e *engine, now float64, at *ipc.Pointer) event {
	t.Helper()
	h, err := e.moveOn(request{Type: "frame", LayoutID: e.layoutID, Generation: 1, Time: now, Pointer: at})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestFrames(t *testing.T) {
	e, r, first := moving(t, `<style>body{margin:0}@keyframes k{from{opacity:0}to{opacity:1}}
 #a{animation:k 1s linear;height:50px;background:red}</style><div style="height:600px">x</div><div id=a></div>`)
	h := frameAt(t, e, 1000, nil)
	if m := h.Motion; h.LayoutID != first.LayoutID || m.Wake == nil || *m.Wake > 1000.1 || m.Pointer || m.Changed != nil {
		t.Fatalf("the first frame differs from the layout: %+v", m)
	}
	old := e.list
	h = frameAt(t, e, 1000.5, nil)
	m := h.Motion
	if h.LayoutID == first.LayoutID || m.Moved || m.Relayout || len(m.Changed) != 1 || !image.Rect(0, 600, 320, 650).In(m.Changed[0]) || m.Changed[0].Min.Y < 500 {
		t.Fatalf("half way: %+v", m)
	}
	// A painter that keeps its letters from the last frame paints the same.
	var p, fresh raster.Painter
	defer p.Close()
	defer fresh.Close()
	p.Paint(old, image.Rect(0, 0, 320, 650), 1)
	a, err := p.Paint(e.list, image.Rect(0, 0, 320, 650), 1)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := fresh.Paint(e.list, image.Rect(0, 0, 320, 650), 1)
	if !bytes.Equal(a.Image.Pix, b.Image.Pix) {
		t.Error("a painter kept something of the last frame")
	}
	if c := a.Image.RGBAAt(10, 620); c.G < 120 || c.G > 135 {
		t.Errorf("half way is %v", c)
	}
	if _, err := e.moveOn(request{Type: "frame", LayoutID: first.LayoutID, Generation: 1, Time: 1001}); err != errStaleLayout {
		t.Error("moved a layout that is gone")
	}
	if m := frameAt(t, e, 1001.5, nil).Motion; m.Wake != nil {
		t.Errorf("still moves at the end: %+v", m)
	}
	// The app's own layouts go on from the last frame.
	id := e.layoutID
	if again, _, err := e.layoutMessage(r); err != nil || again.LayoutID != id {
		t.Error("a layout threw the frame away", err)
	}
}

func TestFrameFollowsPointer(t *testing.T) {
	e, r, _ := moving(t, `<style>body{margin:0}a{display:block;height:20px;color:blue}
 a:hover{background:#eee}a:active{background:#ccc}p:hover{transform:translateX(9px)}h1{margin:0;height:20px}h1:hover{height:90px}
 nav{position:fixed;top:0;height:20px;width:50px;background:red}nav:hover{background:green}</style>
 <a href=x>one</a><p>two</p><h1>three</h1><nav></nav>`)
	if m := frameAt(t, e, 5, nil).Motion; !m.Pointer || m.Wake != nil {
		t.Fatalf("%+v", m)
	}
	away := image.Pt(0, -1)
	link := frameAt(t, e, 6, &ipc.Pointer{Page: image.Pt(100, 5), Fixed: away}).Motion
	if len(link.Changed) != 1 || link.Moved || link.Fixed != nil {
		t.Errorf("over the link: %+v", link)
	}
	if m := frameAt(t, e, 6, &ipc.Pointer{Page: image.Pt(100, 6), Fixed: away}).Motion; m.Changed != nil {
		t.Errorf("still over the link: %+v", m)
	}
	if m := frameAt(t, e, 6, &ipc.Pointer{Page: image.Pt(100, 6), Fixed: away, Pressed: true}).Motion; len(m.Changed) != 1 {
		t.Errorf("on the link: %+v", m)
	}
	nav := frameAt(t, e, 7, &ipc.Pointer{Page: image.Pt(5, 5), Fixed: image.Pt(5, 5)}).Motion
	if len(nav.Fixed) != 1 || len(nav.Changed) != 1 {
		t.Errorf("over the bar: %+v", nav)
	}
	p := e.list.Commands[len(e.list.Commands)-1].Bounds.Min
	for _, c := range e.list.Commands {
		if c.Text == "two" {
			p = c.Bounds.Min.Add(image.Pt(2, 2))
		}
	}
	if m := frameAt(t, e, 8, &ipc.Pointer{Page: p, Fixed: away}).Motion; !m.Moved || m.Relayout {
		t.Errorf("over the paragraph: %+v", m)
	}
	id := e.layoutID
	if h, _, err := e.layoutMessage(r); err != nil || h.LayoutID != id || h.ReuseDocumentFrom != id {
		t.Error("the pixels were not kept for a new geometry", err)
	}
	// A taller heading makes a taller page, which only a layout can show.
	for _, c := range e.list.Commands {
		if c.Text == "three" {
			p = c.Bounds.Min.Add(image.Pt(2, 2))
		}
	}
	// It is short of the viewport, so give the page more to do.
	height := e.list.Bounds.Dy()
	h := frameAt(t, e, 9, &ipc.Pointer{Page: p, Fixed: away})
	if h.Motion.Relayout == (h.LayoutID != id) {
		t.Errorf("a frame that is both kept and replaced: %+v", h.Motion)
	}
	h, _, err := e.layoutMessage(r)
	if err != nil || h.DocumentHeight < height {
		t.Error("no layout after the page grew", err)
	}
}

func TestFrameOutgrowsLayout(t *testing.T) {
	e, r, first := moving(t, `<style>@keyframes k{from{height:400px}to{height:800px}}div{animation:k 1s linear}</style><div>x</div>`)
	frameAt(t, e, 0, nil)
	h := frameAt(t, e, 0.5, nil)
	if !h.Motion.Relayout || h.LayoutID != first.LayoutID {
		t.Fatalf("%+v", h.Motion)
	}
	if _, _, err := e.tileReply(request{Type: "tile", RequestID: 2, LayoutID: first.LayoutID, TileSize: 512, Scale: 1}); err != nil {
		t.Error("the tiles went before the new layout", err)
	}
	now, _, err := e.layoutMessage(r)
	if err != nil || now.DocumentHeight < first.DocumentHeight+190 || now.DocumentHeight > first.DocumentHeight+210 {
		t.Errorf("height went from %d to %d: %v", first.DocumentHeight, now.DocumentHeight, err)
	}
	if h := frameAt(t, e, 0.6, nil); h.LayoutID == 0 {
		t.Error("no frame after the layout")
	}
}

func TestStillFrames(t *testing.T) {
	e, _, first := moving(t, `<style>@keyframes k{from{opacity:0}to{opacity:1}}div{animation:k 1s;transition:color 1s}div:hover{color:red}</style><div>x</div>`)
	ask := func(now float64, at *ipc.Pointer) event {
		h, err := e.moveOn(request{LayoutID: e.layoutID, Generation: 1, Time: now, Pointer: at, ReducedMotion: true})
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	e.prepared.Motion.Still = true
	e.prepared.Styles, e.list = nil, nil
	e.prepareLayout(request{Generation: 1, Width: 320, Viewport: 300, Zoom: 1, FixedLayers: true})
	if h := ask(3, nil); h.Motion.Wake != nil {
		t.Errorf("a still page moves: %+v from %d", h.Motion, first.LayoutID)
	}
	if h := ask(4, &ipc.Pointer{Page: image.Pt(20, 15), Fixed: image.Pt(0, -1)}); h.Motion.Wake != nil || len(h.Motion.Changed) != 1 {
		t.Errorf("hover on a still page: %+v", h.Motion)
	}
}

// The frames that the app asks for are the same through the supervisor.
func TestSupervisedFrames(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<!doctype html><style>@keyframes k{from{background:red}to{background:blue}}div{animation:k 1s linear;height:50px}p:hover{color:red}</style><div></div><p>x`)
	}))
	defer srv.Close()
	var input bytes.Buffer
	enc := json.NewEncoder(&input)
	enc.Encode(request{Type: "layout", RequestID: 1, Generation: 1, URL: srv.URL, Width: 400, Viewport: 300, Scale: 1, Zoom: 1, Native: true, Motion: true, FixedLayers: true, Scheduling: concurrentTiles})
	for i, now := range []float64{50, 50.5, 50.75} {
		enc.Encode(request{Type: "frame", RequestID: int64(i + 2), Generation: 1, LayoutID: max(1, int64(i)), Time: now})
	}
	enc.Encode(request{Type: "tile", RequestID: 5, LayoutID: 3, Scale: 1, TileSize: 512})
	source := input.String()
	var supervised bytes.Buffer
	if err := service.Serve(t.Context(), strings.NewReader(source), &supervised, fixturePeer); err != nil {
		t.Fatal(err)
	}
	rd := bufio.NewReader(&supervised)
	readFrame(t, rd)
	for i := range 3 {
		h, _ := readFrame(t, rd)
		m := h.Motion
		if h.Type != "frame" || h.LayoutID != int64(i+1) || m == nil || m.Wake == nil || !m.Pointer || (i > 0) != (len(m.Changed) == 1) {
			t.Fatalf("frame %d: %s %+v %s", i, h.Type, m, h.Text)
		}
	}
	h, pixels := readFrame(t, rd)
	if at := 4 * (400*30 + 100); h.Type != "tile" || pixels[at] > 70 || pixels[at] < 58 || pixels[at+2] < 185 {
		t.Errorf("%s, %v", h.Type, pixels[4*(400*30+100):][:4])
	}
}

func TestMacMotion(t *testing.T) {
	if os.Getenv("ELSE_MAC_TEST") != "1" {
		t.Skip("requires the native app")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<!doctype html><title>Motion</title><style>body{margin:0;background:white}div,p{margin:0;height:100px}
 @keyframes k{from{background:red}to{background:blue}}div{animation:k 1s linear forwards}
 #a{transition:background .4s linear}#a:hover{background:lime}#b:hover{height:600px}footer{height:1000px}</style>
 <div></div><p id=a>one</p><p id=b>two</p><footer></footer>`)
	}))
	defer srv.Close()
	t.Logf("%s", nativeFixture(t, "--motion-fixture", srv.URL))
}

// A gradient turns with the registered custom property that it refers to.
func TestAnimatedPropertyFrames(t *testing.T) {
	const page = `<style>@property --angle{syntax:"<angle>";inherits:false;initial-value:0deg} body{margin:0}
 div{width:100px;height:100px;background:linear-gradient(var(--angle),red,blue)} @keyframes k{to{--angle:180deg}} `
	for name, rules := range map[string]string{
		"keyframes":  `div{animation:k 1s linear forwards}</style><div></div>`,
		"transition": `div{transition:--angle 1s cubic-bezier(0,0,1,1)} div:hover{--angle:180deg}</style><div></div>`,
		// As the script engine leaves an Element.animate.
		"script": `@keyframes else-animation-1{0%{--angle:0deg;animation-timing-function:linear} 100%{--angle:180deg;animation-timing-function:linear}}
 [data-else-animation="1"]{animation-name:else-animation-1 !important;animation-duration:1000ms !important;animation-fill-mode:both !important}</style><div data-else-animation=1></div>`,
	} {
		e, _, _ := moving(t, page+rules)
		over := &ipc.Pointer{Page: image.Pt(50, 50), Fixed: image.Pt(0, -1)}
		var p raster.Painter
		defer p.Close()
		var red [3][2]uint8
		for i, now := range []float64{10, 10.5, 11.5} {
			frameAt(t, e, now, over)
			c, err := p.Paint(e.list, image.Rect(0, 0, 100, 100), 1)
			if err != nil {
				t.Fatal(err)
			}
			red[i] = [2]uint8{c.Image.RGBAAt(50, 2).R, c.Image.RGBAAt(2, 50).R}
		}
		// Red starts at the bottom, is on the left half way, and ends at the top.
		if red[0][0] > 20 || red[1][1] < 235 || red[2][0] < 235 {
			t.Errorf("%s: red at the top and left is %v", name, red)
		}
	}
}
