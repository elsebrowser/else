package main

import (
	"encoding/json"
	"fmt"
	"image"
	"io"
	"math"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/dom/forms"
	document "github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/ipc"
	"github.com/elsebrowser/else/internal/network/client"
	"github.com/elsebrowser/else/internal/render/graphics"
	"github.com/elsebrowser/else/internal/render/layout"
	js "github.com/elsebrowser/else/internal/script/javascript/engine"
	"github.com/elsebrowser/else/internal/script/protocol"
	"github.com/elsebrowser/else/internal/supervisor/rendererpipe"

	"golang.org/x/net/html"
)

const listPage = `<style>body{margin:0;font:14px sans-serif}li{height:30px;list-style:none;display:flex;align-items:center}li:hover{background:#eee}
ul{margin:0;padding:0}button{background:#ddd;border:1px solid #999}header{position:sticky;top:0;height:40px;background:#fff}li i{width:9px;height:9px;background:red}</style>
<header><button id=add>Add</button> <b id=n></b> items</header><ul id=list>%s</ul>`

// listScript is how a page usually keeps a list.
const listScript = `
const list = document.querySelector("#list"), count = () => document.querySelector("#n").textContent = list.children.length;
let made = 0;
document.querySelector("#add").onclick = () => {
	const li = document.createElement("li");
	li.innerHTML = "<i></i>New " + (++made) + " <button>x</button>";
	list.prepend(li);
	count();
};
list.onclick = e => { if (e.target.tagName == "BUTTON") { e.target.closest("li").remove(); count(); } };
count();`

func listRows(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, `<li><i></i>Row %d <button>x</button></li>`, i)
	}
	return fmt.Sprintf(listPage, b.String())
}

// withScripts runs scripts on a page as their own process does, and returns the
// page once it is shown.
func withScripts(t testing.TB, source, script string) (*engine, request) {
	t.Helper()
	root, err := html.Parse(strings.NewReader("<!doctype html>" + source))
	if err != nil {
		t.Fatal(err)
	}
	tree := protocol.Snapshot(root)
	baseline, nodes := tree.LiveBaseline(root)
	page, err := js.StartParallel(t.Context(), protocol.Inline([]string{script}), root, protocol.Window{Live: true, URL: "https://example.invalid/", Width: 320, Height: 300},
		func(err error) { t.Error(err) }, func(protocol.Note) {}, nil)
	if err != nil {
		t.Fatal(err)
	}
	nodes, changes, err := page.Advance(t.Context(), &baseline, nodes)
	if err != nil {
		t.Fatal(err)
	}
	if tree, err = changes.Expand(tree); err != nil {
		t.Fatal(err)
	}
	// The renderer sends events, and gets what each of them changed.
	events, toPage := io.Pipe()
	replies, toRenderer := io.Pipe()
	t.Cleanup(func() { toPage.Close(); toRenderer.Close() })
	go func() {
		pipe := rendererpipe.Pipe{In: events, Out: toRenderer}
		for {
			m, data, err := pipe.Receive(rendererpipe.MaxHeader, rendererpipe.MaxPayload)
			if err != nil {
				return
			}
			var event protocol.Event
			if err := json.Unmarshal(data, &event); err != nil {
				t.Error(err)
				return
			}
			var target *html.Node
			if event.Target >= 0 {
				target = page.Node(nodes[event.Target])
			}
			turn, err := page.Turn(t.Context(), event, target)
			if err != nil {
				t.Error(err)
				return
			}
			var changes protocol.Tree
			if nodes, changes, err = page.Advance(t.Context(), &baseline, nodes); err != nil {
				t.Error(err)
				return
			}
			turn.Over = slices.Index(nodes, page.Hovered())
			reply, err := json.Marshal([]any{turn, changes})
			if err == nil {
				err = pipe.Send(rendererpipe.Message{Type: "snapshot", Serial: m.Serial}, reply)
			}
			if err != nil {
				return
			}
		}
	}()
	doc, err := tree.Document()
	if err != nil {
		t.Fatal(err)
	}
	e, r := shownTree(t, doc)
	e.scripts = &remoteLoader{pipe: rendererpipe.Pipe{In: replies, Out: toPage}}
	e.live = follow(tree, doc)
	return e, r
}

// shownTree lays out the document that scripts made.
func shownTree(t testing.TB, doc *html.Node) (*engine, request) {
	t.Helper()
	page, err := document.FromTree(doc, &url.URL{Scheme: "https", Host: "example.invalid"}, true)
	if err != nil {
		t.Fatal(err)
	}
	e := &engine{generation: 1}
	t.Cleanup(e.painter.Close)
	r := request{Type: "layout", FixedLayers: true, StickyLayers: true, Native: true, RequestID: 1, Generation: 1, Width: 320, Viewport: 300, Scale: 1, Zoom: 1, Motion: true, DisableDomainBlocking: true}
	var s graphics.Session
	if e.prepared, _, _, err = s.PrepareStaged(t.Context(), client.New(), &page, pageDisplay(r), false); err != nil {
		t.Fatal(err)
	}
	if e.prepared.Controls, err = forms.Parse(&page); err != nil {
		t.Fatal(err)
	}
	e.prepared.Scripted, e.shown = true, r
	if _, _, err := e.layoutMessage(r); err != nil {
		t.Fatal(err)
	}
	return e, r
}

// click presses the mouse on a point of the page and lets it go. It returns what
// was logged.
func click(t testing.TB, e *engine, now *float64, at image.Point) string {
	t.Helper()
	told := ""
	for _, p := range []ipc.Pointer{{Page: at, Fixed: at, Pressed: true}, {Page: at, Fixed: at, Clicked: true}} {
		*now += 0.02
		h, err := e.moveOn(request{Type: "frame", LayoutID: e.layoutID, Generation: 1, Time: *now, Pointer: &p})
		if err != nil {
			t.Fatal(err)
		}
		if e.live == nil {
			t.Fatal("the scripts have ended:", e.scripts.note)
		}
		told = h.Motion.Told
	}
	return told
}

// TestScriptedListChangesInPlace clicks the buttons of a list that its scripts
// keep, and checks that every frame is that of a new page with the same contents.
func TestScriptedListChangesInPlace(t *testing.T) {
	e, _ := withScripts(t, listRows(12), listScript)
	checked := 0
	layout.RelayoutCheck = func(same bool, laid, fresh int) {
		checked++
		if !same || laid >= fresh {
			t.Errorf("like a fresh layout: %v, with %d boxes laid out of %d", same, laid, fresh)
		}
	}
	defer func() { layout.RelayoutCheck = nil }()
	now := 1000.
	add, second := image.Pt(20, 10), 0
	for i := range 40 {
		at := add
		if i%3 == 2 {
			// The button of a row that has moved there.
			second++
			for _, hit := range e.list.Hits {
				if hit.Node.Data == "button" && hit.Bounds.Min.Y > 40+30*(second%4) {
					at = hit.Bounds.Min.Add(image.Pt(4, 4))
					break
				}
			}
		}
		rows := len(e.live.tree)
		if told := click(t, e, &now, at); !strings.Contains(told, "changed in place") {
			t.Fatalf("click %d at %v: %s", i, at, told)
		}
		if grown := len(e.live.tree) > rows; grown != (at == add) {
			t.Fatalf("click %d: %d nodes, which were %d", i, len(e.live.tree), rows)
		}
		doc, err := e.live.tree.Document()
		if err != nil {
			t.Fatal(err)
		}
		// A new page doesn't have the pointer on it.
		now += 0.02
		if _, err := e.moveOn(request{Type: "frame", LayoutID: e.layoutID, Generation: 1, Time: now}); err != nil {
			t.Fatal(err)
		}
		fresh, _ := shownTree(t, doc)
		sameLists(t, e.list, fresh.list)
		if got, want := len(e.prepared.Controls.Controls), len(fresh.prepared.Controls.Controls); got != want {
			t.Fatalf("click %d: %d controls, want %d", i, got, want)
		}
	}
	if checked != 40 {
		t.Errorf("checked %d layouts", checked)
	}
}

// TestScriptedClassStartsAnimation checks that a class that scripts give an
// element starts its animation when they do, however long the page was at rest.
func TestScriptedClassStartsAnimation(t *testing.T) {
	const css = `<style>#p{height:20px;background:red;}@keyframes out{to{opacity:0}}#p.off{animation:out 1s linear forwards}</style><button id=b>x</button><p id=p>text</p>`
	e, _ := withScripts(t, css, `document.querySelector("#b").onmousedown = () => document.querySelector("#p").classList.add("off")`)
	now := 1000.
	frame := func(at float64) float64 {
		if _, err := e.moveOn(request{Type: "frame", LayoutID: e.layoutID, Generation: 1, Time: at}); err != nil {
			t.Fatal(err)
		}
		for n, c := range e.prepared.Styles {
			if id, _ := state.Attr(n, "id"); id == "p" {
				return c.Fade
			}
		}
		t.Fatal("no paragraph")
		return 0
	}
	frame(now)
	now += 50
	at := now + 0.02 // when the button is pressed
	click(t, e, &now, image.Pt(8, 12))
	for _, tt := range []struct{ after, fade float64 }{{0.25, 0.25}, {0.5, 0.5}, {2, 1}} {
		if fade := frame(at + tt.after); math.Abs(fade-tt.fade) > 0.05 {
			t.Errorf("after %v s it is faded by %.2f, want %v", tt.after, fade, tt.fade)
		}
	}
}

// BenchmarkScriptedList measures a click that adds a row, from the pointer to the
// next list of what to paint, with the time that the scripts take.
func BenchmarkScriptedList(b *testing.B) {
	for _, rows := range []int{50, 400, 5000} {
		b.Run(fmt.Sprint(rows), func(b *testing.B) {
			source := listRows(rows)
			if rows > forms.MaxControls-10 {
				source = strings.ReplaceAll(source, " <button>x</button>", "")
			}
			e, _ := withScripts(b, source, strings.ReplaceAll(listScript, " <button>x</button>", ""))
			now, told := 1000., ""
			for b.Loop() {
				told = click(b, e, &now, image.Pt(20, 10))
			}
			b.Log(told)
		})
	}
}

// BenchmarkScriptedClass measures a click that gives an element another class, or
// takes that away.
func BenchmarkScriptedClass(b *testing.B) {
	const css = `<style>li.on{background:red;height:60px}ul.on li{color:blue}ul.on{padding:9px}`
	for _, rows := range []int{50, 400, 5000} {
		for _, tt := range [][2]string{{"row", "#list li:nth-child(3)"}, {"list", "#list"}} {
			b.Run(fmt.Sprint(rows, tt[0]), func(b *testing.B) {
				source := strings.Replace(listRows(rows), "<style>", css, 1)
				if rows > forms.MaxControls-10 {
					source = strings.ReplaceAll(source, " <button>x</button>", "")
				}
				e, _ := withScripts(b, source, `document.querySelector("#add").onclick = () => document.querySelector("`+tt[1]+`").classList.toggle("on")`)
				now, told := 1000., ""
				for b.Loop() {
					told = click(b, e, &now, image.Pt(20, 10))
				}
				b.Log(told)
			})
		}
	}
}
