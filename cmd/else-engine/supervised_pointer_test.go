package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"image"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/elsebrowser/else/internal/lib/ipc"
	"github.com/elsebrowser/else/internal/supervisor/service"
)

// Scripts hear of the pointer once a page is shown, and what they change is
// shown too.
func TestSupervisedPointer(t *testing.T) {
	checkPointer(t, fixturePeer)
}

// Only TestRendererPeer installs the fresh-layout comparison hook. Exercise
// the same interactions separately without giving the signed renderer a file.
func TestSupervisedPointerRelayout(t *testing.T) {
	checks := filepath.Join(t.TempDir(), "relayout")
	if err := os.WriteFile(checks, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ELSE_TEST_RELAYOUT", checks)
	checkPointer(t, localPeer)
	data, err := os.ReadFile(checks)
	if err != nil {
		t.Fatal(err)
	}
	relaid, kept := 0, 0
	for line := range strings.Lines(string(data)) {
		var same bool
		var laid, fresh int
		if _, err := fmt.Sscan(line, &same, &laid, &fresh); err != nil || !same {
			t.Errorf("a layout after a change is unlike a fresh one: %q", line)
		}
		relaid++
		if laid < fresh {
			kept++
		}
	}
	t.Logf("%d layouts after changes, %d with less laid out than a fresh one", relaid, kept)
	if relaid < 5 || kept == 0 {
		t.Errorf("%d layouts after changes, %d with less laid out: %s", relaid, kept, data)
	}
}

func checkPointer(t *testing.T, peer func() (*exec.Cmd, error)) {
	t.Helper()
	launches := scriptWorkers(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/late.css" {
			w.Header().Set("Content-Type", "text/css")
			fmt.Fprint(w, "#menu a{display:block;height:40px}")
			return
		}
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<!doctype html><style>body{margin:0;height:900px}nav{height:50px;width:300px;background:#eee}
#menu{position:absolute;top:50px;left:0;width:300px;height:100px;background:#0a0}</style>
<nav><a href="/next" style="display:block;height:50px">Products</a></nav>
<div id=late style="position:absolute;top:200px;width:50px;height:50px;background:#00a;opacity:0"></div>
<form action="/sent" style="position:absolute;top:600px"><input name=q><button type=button id=b>Menu</button><select><option>A<option>B</select></form>
<script>const nav=document.querySelector("nav");
nav.addEventListener("mouseenter",()=>setTimeout(()=>{
 const l=document.createElement("link");l.rel="stylesheet";l.href="/late.css";document.head.append(l);
 const m=document.createElement("div");m.id="menu";m.innerHTML='<a href="/inside">Inside</a>';nav.append(m)},50));
console.warn("menu ready");
setTimeout(()=>{if(nav.closest("nav").isSameNode(nav))document.getElementById("late").style.opacity=1},80);
nav.addEventListener("mouseleave",()=>document.getElementById("menu")?.remove());
nav.addEventListener("click",e=>{e.preventDefault();missing()});
const late=document.getElementById("late");
addEventListener("scroll",()=>late.style.left=scrollY/2+"px");
document.getElementById("b").addEventListener("click",()=>late.style.top="300px");
document.querySelector("form").addEventListener("submit",e=>{e.preventDefault();late.style.top="400px"});
document.querySelector("input").addEventListener("input",e=>late.style.width=e.target.value.length*100+"px");
document.querySelector("select").addEventListener("change",e=>{if(e.target.value==="B")late.style.top="500px";else e.target.value="B"});
addEventListener("keydown",e=>{if(e.key==="g")scrollTo(0,400);if(e.key==="G"&&e.shiftKey)late.style.left="300px"});</script>`)
	}))
	defer srv.Close()
	in, input := io.Pipe()
	output, out := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := service.Serve(t.Context(), in, out, peer)
		out.CloseWithError(io.EOF)
		done <- err
	}()
	rd := bufio.NewReader(output)
	id, enc := int64(0), json.NewEncoder(input)
	ask := func(r request) event {
		t.Helper()
		id++
		r.RequestID, r.Generation, r.Scale = id, 1, 1
		if err := enc.Encode(r); err != nil {
			t.Fatal(err)
		}
		h, _ := readFrame(t, rd)
		if h.Type == "error" {
			t.Fatalf("%s: %s", r.Type, h.Text)
		}
		return h
	}
	page := request{Type: "layout", URL: srv.URL + "/", Width: 400, Viewport: 300, Native: true, Motion: true}
	layout := ask(page).LayoutID
	frame := func(at float64, p *ipc.Pointer) *ipc.Motion {
		t.Helper()
		h := ask(request{Type: "frame", LayoutID: layout, Time: at, Pointer: p})
		layout = h.LayoutID
		if h.Motion == nil {
			t.Fatal("no motion")
		}
		return h.Motion
	}
	on := func(x, y int, clicked bool) *ipc.Pointer {
		return &ipc.Pointer{Page: image.Pt(x, y), Fixed: image.Pt(x, -1), Clicked: clicked}
	}
	green := func(m *ipc.Motion) bool {
		for _, r := range m.Changed {
			if image.Pt(150, 100).In(r) {
				return true
			}
		}
		return false
	}
	// What the page still waits for as it is shown needs no pointer.
	if m := frame(9, nil); m.Wake == nil || *m.Wake <= 9 || *m.Wake > 9.1 {
		t.Fatalf("shown: %+v", m)
	}
	time.Sleep(90 * time.Millisecond)
	if m := frame(9.2, nil); !slices.ContainsFunc(m.Changed, image.Pt(20, 220).In) || m.Wake != nil {
		t.Fatalf("late: %+v", m)
	}
	if m := frame(10, nil); !m.Pointer || m.Wake != nil || len(m.Changed) != 0 {
		t.Fatalf("at rest: %+v, workers %v", m, *launches)
	}
	m := frame(11, on(20, 20, false))
	if m.Wake == nil || *m.Wake <= 11 || *m.Wake > 11.1 || len(m.Changed) != 0 {
		t.Fatalf("hover: %+v", m)
	}
	time.Sleep(60 * time.Millisecond)
	if m = frame(11.06, on(20, 20, false)); !green(m) || !m.Moved || m.Relayout || m.Wake != nil {
		t.Fatalf("menu: %+v", m)
	}
	h := ask(page)
	layout = h.LayoutID
	if m = frame(12, on(20, 80, false)); len(m.Changed) != 0 {
		t.Fatalf("into the menu: %+v", m)
	}
	if m = frame(13, on(20, 20, true)); !m.Prevented {
		t.Fatalf("click: %+v", m)
	}
	if m = frame(14, on(20, 250, true)); !green(m) || m.Prevented {
		t.Fatalf("leave: %+v", m)
	}
	// The scripts hear of scrolling and of keys, and can scroll the page.
	told := func(at float64, top int, keys ...ipc.Key) *ipc.Motion {
		t.Helper()
		h := ask(request{Type: "frame", LayoutID: layout, Time: at, Top: top, Keys: keys})
		layout = h.LayoutID
		return h.Motion
	}
	if m = told(15, 100); !m.Scripted || m.Scroll != nil || !slices.ContainsFunc(m.Changed, image.Pt(70, 220).In) {
		t.Fatalf("scrolled: %+v", m)
	}
	if m = told(16, 100); len(m.Changed) != 0 {
		t.Fatalf("still: %+v", m)
	}
	if m = told(17, 100, ipc.Key{Key: "G", Shift: true}); !slices.ContainsFunc(m.Changed, image.Pt(320, 220).In) || m.Scroll != nil {
		t.Fatalf("key: %+v", m)
	}
	if m = told(18, 100, ipc.Key{Key: "g"}); m.Scroll == nil || *m.Scroll != 400 || !slices.ContainsFunc(m.Changed, image.Pt(220, 220).In) {
		t.Fatalf("scrolled by a key: %+v", m)
	}
	if m = told(19, 400); m.Scroll != nil || len(m.Changed) != 0 {
		t.Fatalf("followed: %+v", m)
	}
	// They hear of what is done with the browser's own form controls too.
	h = ask(page)
	layout = h.LayoutID
	if len(h.Controls) != 3 || h.Controls[0].Kind != "text" || h.Controls[1].Kind != "button" {
		t.Fatalf("controls: %+v", h.Controls)
	}
	used := func(at float64, u ipc.Use) *ipc.Motion {
		t.Helper()
		h := ask(request{Type: "frame", LayoutID: layout, Time: at, Top: 400, Uses: []ipc.Use{u}})
		layout = h.LayoutID
		return h.Motion
	}
	if m = used(20, ipc.Use{ID: 1, Clicked: true}); m.Prevented || !slices.ContainsFunc(m.Changed, image.Pt(220, 320).In) {
		t.Fatalf("button: %+v", m)
	}
	two := "ab"
	if m = used(21, ipc.Use{ID: 0, Value: &two}); m.Prevented || !slices.ContainsFunc(m.Changed, image.Pt(380, 320).In) {
		t.Fatalf("typed: %+v", m)
	}
	if m = used(22, ipc.Use{ID: 0, Clicked: true}); !m.Prevented || !slices.ContainsFunc(m.Changed, image.Pt(220, 420).In) {
		t.Fatalf("return: %+v", m)
	}
	if m = used(23, ipc.Use{ID: 2, Selected: &[]int{1}}); m.Prevented || !slices.ContainsFunc(m.Changed, image.Pt(220, 520).In) {
		t.Fatalf("chosen: %+v", m)
	}
	// This page puts its menu back, which the reader's has to follow.
	if m = used(24, ipc.Use{ID: 2, Selected: &[]int{0}}); !m.Relayout {
		t.Fatalf("put back: %+v", m)
	}
	if h = ask(page); h.Controls[2].Selected != 1 {
		t.Fatalf("menu: %+v", h.Controls[2])
	}
	id++
	if err := enc.Encode(request{Type: "console", RequestID: id, Generation: 1, Scale: 1}); err != nil {
		t.Fatal(err)
	}
	_, data := readFrame(t, rd)
	var view ipc.SourceView
	if err := json.Unmarshal(data, &view); err != nil || len(view.Spans) != 2 || !strings.Contains(view.Text, "warn  menu ready\n") || !strings.Contains(view.Text, "missing") {
		t.Fatalf("console: %+v, %v", view, err)
	}
	input.Close()
	if err := <-done; err != nil || len(*launches) != 1 {
		t.Fatalf("%v, workers %v", err, *launches)
	}
}
