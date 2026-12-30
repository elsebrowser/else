package engine

import (
	"slices"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/script/protocol"

	"golang.org/x/net/html"
)

// The page in a foreign frame hears what the pointer does there, and the page
// around it only that the pointer is on the frame.
func TestForeignFramePointer(t *testing.T) {
	const address = "https://challenges.cloudflare.com/frame"
	const child = `<!doctype html><meta charset=utf-8><style>body{margin:0} div,p{height:30px;margin:0} p:hover{color:red} input{display:block;margin:0;width:20px;height:20px}</style><div></div><p>text</p><script>
 const box = document.createElement("input"); box.type = "checkbox";
 document.querySelector("div").attachShadow({mode: "closed"}).append(box);
 const say = text => parent.postMessage(text, "*");
 box.onchange = () => say("checked " + box.checked);
 box.onclick = e => say(["click", e.clientX, e.clientY, e.isTrusted, innerWidth, innerHeight].join(" "));
 const p = document.querySelector("p");
 p.setAttribute("\uFFFDcanvas", "x");
 for (const type of ["mouseenter", "mouseleave", "mousemove", "click"]) p.addEventListener(type, () => say(type));
</script>`
	doc, err := html.Parse(strings.NewReader(`<!doctype html><style>body{margin:0} b{display:block;height:50px} iframe{display:block;margin-left:100px;border:2px solid;padding:3px;width:200px;height:65px}</style>
<b>above</b><iframe src="` + address + `"></iframe><script></script>`))
	if err != nil {
		t.Fatal(err)
	}
	var said []string
	const src = `onmessage = e => console.log(e.data);
 const frame = document.querySelector("iframe");
 for (const type of ["mouseover", "mouseout", "mousemove", "mousedown", "click", "focus"]) frame.addEventListener(type, () => console.log("page " + type));
 document.querySelector("b").addEventListener("click", () => console.log("page b"));`
	s, err := Start(t.Context(), protocol.Inline([]string{src}), doc,
		protocol.Window{URL: "https://example.org/", Base: "https://example.org/", FetchLimit: 8, Width: 800, Height: 600},
		func(err error) { t.Error(err) }, func(n protocol.Note) { said = append(said, n.Text) },
		func(q protocol.FetchRequest) *content.FetchResponse {
			return &content.FetchResponse{URL: q.URL, Status: 200, Body: []byte(child)}
		})
	if err != nil {
		t.Fatal(err)
	}
	var frame, above *html.Node
	for n := range s.dom.nodes[1].Descendants() {
		switch n.Data {
		case "iframe":
			frame = n
		case "b":
			above = n
		}
	}
	link := s.dom.challenges[frame]
	if link == nil {
		t.Fatal("the frame did not load")
	}
	step := func(name string, target *html.Node, e protocol.Event, want string) {
		t.Helper()
		said = nil
		if _, err := s.Turn(t.Context(), e, target); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Turn(t.Context(), protocol.Event{Tick: true}, nil); err != nil {
			t.Fatal(err)
		}
		slices.Sort(said)
		if got := strings.Join(said, ","); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	// The frame's contents start at 105, 55.
	step("hover", frame, protocol.Event{X: 115, Y: 95}, "mouseenter,mousemove,page mouseover")
	// The renderer reads the frame from its markup.
	drawn, err := html.Parse(strings.NewReader(link.markup))
	if err != nil {
		t.Fatal(err)
	}
	state.RestoreMarks(drawn)
	hovered := false
	for n := range drawn.Descendants() {
		if _, ok := state.Attr(n, state.HoverMark); ok && n.Data == "p" {
			hovered = true
		}
	}
	if !hovered {
		t.Error("the hover is not drawn")
	}
	step("still", frame, protocol.Event{X: 115, Y: 95}, "")
	step("press", frame, protocol.Event{X: 110, Y: 60, Pressed: true}, "mouseleave,page focus")
	step("click", frame, protocol.Event{X: 110, Y: 60, Clicked: true}, "checked true,click 5 5 true 200 65")
	if drawn, err = html.Parse(strings.NewReader(link.markup)); err != nil {
		t.Fatal(err)
	}
	state.RestoreMarks(drawn)
	ticked := false
	for n := range drawn.Descendants() {
		if _, ok := state.Attr(n, "checked"); ok && n.Data == "input" {
			ticked = true
		}
		if _, ok := state.Attr(n, state.CanvasMark); ok {
			t.Error("the page forged a mark")
		}
	}
	if !ticked {
		t.Error("the tick is not drawn")
	}
	step("quick click", frame, protocol.Event{X: 110, Y: 60, Clicked: true}, "checked false,click 5 5 true 200 65")
	step("press outside", above, protocol.Event{X: 10, Y: 10, Pressed: true}, "page mouseout")
	step("release inside", frame, protocol.Event{X: 115, Y: 95, Clicked: true}, "mouseenter,mousemove,page mouseover")
	step("press inside", frame, protocol.Event{X: 115, Y: 95, Pressed: true}, "mousemove,page focus")
	step("release outside", above, protocol.Event{X: 10, Y: 10, Clicked: true}, "mouseleave,page mouseout")
	if strings.Contains(link.markup, state.HoverMark) {
		t.Error("the hover is still drawn")
	}
}

// A slider owns its press when the pointer leaves both the handle and the
// iframe. Releasing outside must end capture without clicking the outer page.
func TestFrameSliderCapture(t *testing.T) {
	const frameURL = "https://widgets.example.org/slider"
	const slider = `<link rel="stylesheet" href="https://assets.example.org/widget.css"><button>Drag</button>
 <script>
 const handle=document.querySelector("button");
 let events=[];
 handle.onpointerdown=e=>{
   handle.setPointerCapture(e.pointerId);
   events.push("down "+handle.hasPointerCapture(e.pointerId));
 };
 for (const type of ["gotpointercapture","pointermove","pointerup","mouseup","lostpointercapture"]) {
  handle.addEventListener(type,e=>{
   if (!events.length) return;
   events.push(type+" "+e.clientX+" "+e.buttons);
   if (type==="lostpointercapture") {
    events.push("held "+handle.hasPointerCapture(e.pointerId));
    parent.postMessage(events.join("|"),"*");
   }
  });
 }
 </script>`
	root, err := html.Parse(strings.NewReader(`<style>body{margin:0}iframe{display:block;border:0;width:200px;height:80px}</style><iframe src="` + frameURL + `"></iframe><div>outside</div>`))
	if err != nil {
		t.Fatal(err)
	}
	var logs []string
	s, err := Start(t.Context(), protocol.Inline([]string{"onmessage=e=>console.log(e.data);onclick=()=>console.log('outer click')"}), root, protocol.Window{URL: "https://example.org/", Base: "https://example.org/", ChallengeHosts: []string{"widgets.example.org", "assets.example.org"}, FetchLimit: 4, Width: 600, Height: 400}, func(err error) { t.Error(err) }, func(n protocol.Note) { logs = append(logs, n.Text) }, func(q protocol.FetchRequest) *content.FetchResponse {
		if q.URL == "https://assets.example.org/widget.css" {
			if q.Frame != frameURL || !q.FrameSheet || q.Credentials != "omit" {
				t.Error("unscoped stylesheet")
			}
			return &content.FetchResponse{URL: q.URL, Status: 200, Body: []byte("body{margin:0}button{width:60px;height:40px;user-select:none}")}
		}
		if q.URL != frameURL {
			t.Error("unexpected request", q.URL)
		}
		return &content.FetchResponse{URL: q.URL, Status: 200, Body: []byte(slider)}
	})
	if err != nil {
		t.Fatal(err)
	}
	var frame *html.Node
	for n := range s.dom.challenges {
		frame = n
	}
	if frame == nil {
		t.Fatal("missing frame")
	}
	for _, e := range []protocol.Event{{X: 54, Y: 36, Pressed: true}, {X: 150, Y: 12, Pressed: true}, {X: 210, Y: 12, Pressed: true}, {X: 230, Y: 12}, {Tick: true}} {
		target := frame
		if e.X >= 200 || e.Tick {
			target = nil
		}
		if _, err := s.Turn(t.Context(), e, target); err != nil {
			t.Fatal(err)
		}
	}
	if got := strings.Join(logs, ","); got != "down true|gotpointercapture 150 1|pointermove 150 1|pointermove 210 1|pointermove 230 1|pointerup 230 0|mouseup 230 0|lostpointercapture 230 0|held false" {
		t.Fatal(got)
	}
}
