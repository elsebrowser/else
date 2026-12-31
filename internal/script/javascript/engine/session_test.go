package engine

import (
	"image"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/elsebrowser/else/internal/css/selector"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/script/protocol"

	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/net/html"
)

func markup(t *testing.T, root *html.Node) string {
	t.Helper()
	var b strings.Builder
	if err := html.Render(&b, root); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func startSession(t *testing.T, page string, scripts ...string) (*Session, *html.Node) {
	t.Helper()
	root, err := html.Parse(strings.NewReader(page))
	if err != nil {
		t.Fatal(err)
	}
	s, err := Start(t.Context(), protocol.Inline(scripts), root, protocol.Window{URL: "https://example.com/"}, func(err error) { t.Error(err) }, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return s, root
}

func TestLiveAnimationAfterSlowClick(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		root, err := html.Parse(strings.NewReader("<button>Start</button>"))
		if err != nil {
			t.Fatal(err)
		}
		scripts := protocol.Inline([]string{`
const button = document.querySelector("button");
button.onclick = () => {
    console.log("work");
    button.animate({opacity: [0, 1]}, 100).onfinish = () => button.textContent = "Done";
};`})
		s, err := StartParallel(t.Context(), scripts, root, protocol.Window{Live: true},
			func(err error) { t.Error(err) }, func(protocol.Note) { time.Sleep(time.Second) }, nil)
		if err != nil {
			t.Fatal(err)
		}
		button := selector.QueryAll(root, "button")[0]
		turn, err := s.Turn(t.Context(), protocol.Event{Clicked: true}, button)
		if err != nil || turn.Wake <= 0 || button.FirstChild.Data != "Start" {
			t.Fatalf("slow turn: %+v, %v", turn, err)
		}
		turn, err = s.Turn(t.Context(), protocol.Event{Tick: true, Target: -1}, nil)
		if err != nil || button.FirstChild.Data != "Done" {
			t.Fatalf("deferred animation: %+v, %v", turn, err)
		}
	})
}

func TestLiveFrameAfterSlowTimer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		root, err := html.Parse(strings.NewReader("<p>start</p>"))
		if err != nil {
			t.Fatal(err)
		}
		scripts := protocol.Inline([]string{`
const p = document.querySelector("p");
setTimeout(() => {
    p.textContent += " timer";
    requestAnimationFrame(() => p.textContent += " frame");
    console.log("work");
}, 1000);
setTimeout(() => p.textContent += " next", 1000);`})
		s, err := StartParallel(t.Context(), scripts, root, protocol.Window{Live: true},
			func(err error) { t.Error(err) }, func(protocol.Note) { time.Sleep(time.Second) }, nil)
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		p := selector.QueryAll(root, "p")[0]
		for i, want := range []string{"start timer", "start timer frame", "start timer frame next"} {
			turn, err := s.Turn(t.Context(), protocol.Event{Tick: true, Target: -1}, nil)
			if s.FramePending() != (i == 0) {
				t.Fatalf("turn %d: frame pending %v", i, s.FramePending())
			}
			if err != nil || p.FirstChild.Data != want || i < 2 && turn.Wake <= 0 {
				t.Fatalf("turn %d: got %q, want %q, wake %v, error %v", i, p.FirstChild.Data, want, turn.Wake, err)
			}
		}
	})
}

func TestLiveImageLoadSharesTimerSlice(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		root, err := html.Parse(strings.NewReader(`<img src="a.png"><p>start</p>`))
		if err != nil {
			t.Fatal(err)
		}
		scripts := protocol.Inline([]string{`
const p = document.querySelector("p");
document.querySelector("img").onload = () => {
    p.textContent = "loaded";
    console.log("work");
};
setTimeout(() => p.textContent = "timer", 1000);`})
		s, err := StartParallel(t.Context(), scripts, root, protocol.Window{Live: true, URL: "https://example.com/"},
			func(err error) { t.Error(err) }, func(protocol.Note) { time.Sleep(time.Second) }, nil)
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Second)
		event := protocol.Event{Target: -1, Images: map[string]image.Point{"a.png": {X: 20, Y: 30}}}
		turn, err := s.Turn(t.Context(), event, nil)
		if got := selector.QueryAll(root, "p")[0].FirstChild.Data; err != nil || got != "loaded" || !s.FramePending() || turn.Wake <= 0 {
			t.Fatalf("image turn: got %q, wake %v, error %v", got, turn.Wake, err)
		}
	})
}

func TestSlowFirstPaint(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, live := range []bool{false, true} {
			root, err := html.Parse(strings.NewReader("<p>initial</p>"))
			if err != nil {
				t.Fatal(err)
			}
			scripts := protocol.Inline([]string{`
const p = document.querySelector("p");
console.log("work");
p.textContent = "ready";
setTimeout(() => p.textContent += " timer", 0);
requestAnimationFrame(() => p.textContent += " frame");`})
			s, err := StartParallel(t.Context(), scripts, root, protocol.Window{Live: live},
				func(err error) { t.Error(err) }, func(protocol.Note) { time.Sleep(3 * time.Second) }, nil)
			if err != nil {
				t.Fatal(err)
			}
			check := func(want string) {
				t.Helper()
				page, _, err := s.Page(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				if got := selector.QueryAll(page, "p")[0].FirstChild.Data; got != want {
					t.Fatalf("live %v: got %q, want %q", live, got, want)
				}
			}
			if live {
				check("ready")
				if _, err := s.Turn(t.Context(), protocol.Event{Tick: true, Target: -1}, nil); err != nil {
					t.Fatal(err)
				}
			}
			check("ready timer frame")
		}
	})
}

// A copy of a page whose scripts go on is what the page would be left as.
func TestSessionPage(t *testing.T) {
	const page = `<!doctype html><body><template id=t><p>one<template><b>two</b></template></template><div id=h><i slot=s>slotted</i></div><p id=a>text</p>`
	const script = `document.getElementById("h").attachShadow({mode:"open"}).innerHTML="<style>p{color:red}</style><p><slot name=s></slot></p>";
document.getElementById("a").setAttribute("id","b\u00e9");
document.querySelector("p").animate([{opacity:0},{opacity:1}],{duration:60000});`
	s, _ := startSession(t, page, script)
	want, err := html.Parse(strings.NewReader(page))
	if err != nil {
		t.Fatal(err)
	}
	if err := RunScripts(t.Context(), protocol.Inline([]string{script}), want, protocol.Window{URL: "https://example.com/"}, func(err error) { t.Error(err) }); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		got, _, err := s.Page(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if a, b := markup(t, got), markup(t, want); a != b {
			t.Fatalf("copy\n%s\nleft as\n%s", a, b)
		}
	}
}

func TestSessionTurns(t *testing.T) {
	s, root := startSession(t, `<!doctype html><nav id=n><a href=/x id=a>menu</a></nav><p id=out></p>`, `
const nav=document.getElementById("n"), out=document.getElementById("out");
nav.addEventListener("pointerenter",e=>{setTimeout(()=>{const m=document.createElement("div");m.id="m";m.textContent="open";nav.append(m)},100)});
nav.addEventListener("mouseleave",()=>document.getElementById("m")?.remove());
document.getElementById("a").addEventListener("click",e=>{e.preventDefault();out.textContent="clicked at "+e.clientX});`)
	var last protocol.Tree
	baseline := protocol.Snapshot(root).Baseline(root)
	advance := func() (protocol.Tree, string) {
		was := len(protocol.Snapshot(root))
		if len(last) > 0 {
			was = len(last)
		}
		page, from, err := s.Page(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(markup(t, page), state.HoverMark) {
			t.Fatal("the pointer is marked in the copy")
		}
		changes, nodes := baseline.Advance(page, from)
		if last = protocol.Snapshot(page); len(nodes) != len(last) {
			t.Fatal("nodes don't match the tree")
		}
		if len(changes) == 1 && changes[0].Count == was {
			changes = nil
		}
		return changes, markup(t, page)
	}
	if changes, _ := advance(); len(changes) != 0 {
		t.Fatalf("changes before any event: %v", changes)
	}
	link := selector.QueryAll(root, "#a")[0]
	turn, err := s.Turn(t.Context(), protocol.Event{X: 5, Y: 5}, link)
	if err != nil || turn.Wake <= 0 || turn.Wake > 0.1 || s.Hovered() != link {
		t.Fatalf("hover: %+v, %v", turn, err)
	}
	if changes, _ := advance(); len(changes) != 0 {
		t.Fatalf("changes before the timer: %v", changes)
	}
	time.Sleep(time.Duration(turn.Wake*float64(time.Second)) + 5*time.Millisecond)
	if turn, err = s.Turn(t.Context(), protocol.Event{Tick: true}, nil); err != nil || turn.Wake != 0 {
		t.Fatalf("timer: %+v, %v", turn, err)
	}
	changes, page := advance()
	if !strings.Contains(page, `<div id="m">open</div>`) || !slices.ContainsFunc(changes, func(n protocol.Node) bool { return n.Count > 0 }) {
		t.Fatalf("no menu: %v %s", changes, page)
	}
	if turn, err = s.Turn(t.Context(), protocol.Event{X: 7, Y: 5, Clicked: true}, link); err != nil || !turn.Prevented {
		t.Fatalf("click: %+v, %v", turn, err)
	}
	if _, page = advance(); !strings.Contains(page, "clicked at 7") {
		t.Fatal(page)
	}
	if turn, err = s.Turn(t.Context(), protocol.Event{Target: -1}, nil); err != nil || s.Hovered() != nil {
		t.Fatalf("leave: %+v, %v", turn, err)
	}
	if _, page = advance(); strings.Contains(page, "open") {
		t.Fatal(page)
	}
}

// Nothing goes on for long after the reader's last event.
func TestSessionRests(t *testing.T) {
	s, _ := startSession(t, `<!doctype html><p id=p>x</p>`, `
window.runs=0; const loop=()=>{runs++;setTimeout(loop,0)};
document.addEventListener("pointerover",loop);
document.addEventListener("click",()=>setTimeout(loop,60000));`)
	target := selector.QueryAll(s.dom.nodes[1], "#p")[0]
	for _, e := range []protocol.Event{{}, {Tick: true}, {Tick: true}} {
		if _, err := s.Turn(t.Context(), e, target); err != nil {
			t.Fatal(err)
		}
	}
	turn, err := s.Turn(t.Context(), protocol.Event{Clicked: true}, target)
	if err != nil || turn.Wake != 0 {
		t.Fatalf("%+v, %v", turn, err)
	}
	if err := evaluate(t.Context(), &s.vm, "check.js", `if(runs<2||runs>1002) throw Error("ran "+runs)`); err != nil {
		t.Fatal(err)
	}
}

func TestSessionConsole(t *testing.T) {
	root, err := html.Parse(strings.NewReader(`<!doctype html><p id=p>x</p>`))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	add := func(n protocol.Note) { got = append(got, n.String()) }
	report := func(err error) { add(protocol.Note{Level: "error", Text: err.Error()}) }
	s, err := Start(t.Context(), protocol.Inline([]string{`console.log("a",1,{b:[2]},null,undefined,document.getElementById("p"));
const loop={};loop.loop=loop;console.warn(loop);console.assert(false,"no");console.group("g");console.groupEnd();
if(globalThis.consoleWrite)throw Error("exposed");
document.addEventListener("click",()=>missing());`}), root, protocol.Window{URL: "https://example.com/"}, report, add, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Turn(t.Context(), protocol.Event{Clicked: true}, selector.QueryAll(root, "#p")[0]); err != nil {
		t.Fatal(err)
	}
	want := []string{`log a 1 {"b":[2]} null undefined <p>`, "warn [object]", "error Assertion failed no", "log g"}
	if len(got) != 5 || !slices.Equal(got[:4], want) || !strings.Contains(got[4], "missing") {
		t.Fatalf("%q", got)
	}
}

// A page's policy decides what its scripts can run once they are running.
func TestSessionPolicy(t *testing.T) {
	const page = `const said=[];
for(const run of [()=>eval("1"),()=>Function("return 1")(),()=>(()=>{}).constructor("return 1")(),()=>(async()=>{}).constructor("return 1")])
 try{run();said.push("ran")}catch(e){said.push(e.name)}
said.push((()=>{}) instanceof Function);
document.body.setAttribute("onclick","document.title='handled'");document.body.click();said.push(document.title);
console.log(said.join());
const s=document.createElement("script");s.src="/a.js";document.head.append(s);`
	for _, tc := range []struct{ policy, want string }{
		{"", "log ran,ran,ran,ran,true,handled|fetched|"},
		{"script-src 'self' 'unsafe-inline' 'unsafe-eval'", "log ran,ran,ran,ran,true,handled|fetched|"},
		{"script-src 'self' 'nonce-a'", "log EvalError,EvalError,EvalError,EvalError,true,|fetched|"},
		{"script-src 'nonce-a' 'strict-dynamic'", "log EvalError,EvalError,EvalError,EvalError,true,|fetched|"},
		{"script-src 'nonce-a'", "log EvalError,EvalError,EvalError,EvalError,true,|error script blocked by the page's security policy: https://example.com/a.js|"},
	} {
		root, err := html.Parse(strings.NewReader(`<!doctype html><title></title><p>x</p>`))
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		add := func(n protocol.Note) { got += n.String() + "|" }
		report := func(err error) { add(protocol.Note{Level: "error", Text: err.Error()}) }
		fetch := func(q protocol.FetchRequest) *content.FetchResponse {
			got += "fetched|"
			return &content.FetchResponse{URL: q.URL, Status: 200}
		}
		w := protocol.Window{URL: "https://example.com/", Policies: []string{tc.policy}, FetchLimit: 5, ImportLimit: 5}
		if _, err := Start(t.Context(), protocol.Inline([]string{page}), root, w, report, add, fetch); err != nil {
			t.Fatal(err)
		}
		if got != tc.want {
			t.Errorf("%q\n got %s\nwant %s", tc.policy, got, tc.want)
		}
	}
}

// What a page sets off as it loads goes on at the first tick, with no event.
func TestSessionLoads(t *testing.T) {
	s, _ := startSession(t, `<!doctype html><title> a  b </title><nav style="opacity:0"></nav>`, `
const nav=document.querySelector("nav");window.ticks=0;let from;
setTimeout(()=>nav.id="late",80);
const id=setInterval(()=>{if(++ticks===3)clearInterval(id)},10);
const fade=now=>{from??=now;nav.style.opacity=Math.min(1,(now-from)/100);if(now-from<100)requestAnimationFrame(fade)};
requestAnimationFrame(fade);setInterval(()=>{},60000);`)
	turn := protocol.Turn{Wake: 0.001}
	var err error
	for start := time.Now(); turn.Wake > 0 && time.Since(start) < 2*time.Second; {
		time.Sleep(time.Duration(turn.Wake * float64(time.Second)))
		if turn, err = s.Turn(t.Context(), protocol.Event{Tick: true}, nil); err != nil {
			t.Fatal(err)
		}
	}
	if turn.Wake != 0 {
		t.Fatal("still waiting", turn)
	}
	if err := evaluate(t.Context(), &s.vm, "check.js", `if(nav.id!=="late"||ticks!==3||nav.style.opacity!=="1") throw Error([nav.id,ticks,nav.style.opacity].join())`); err != nil {
		t.Fatal(err)
	}
}

func TestDocumentProperties(t *testing.T) {
	startSession(t, `<!doctype html><title> a  b </title><svg></svg><p name=n>x<!--c--></p>`, `
const p=document.querySelector("p"), is=(ok,what)=>{if(!ok)throw Error(what)};
is(p.isSameNode(p)&&!p.isSameNode(document.body)&&!p.isSameNode(null),"same");
is(document.title==="a b","title");document.title="new";is(document.querySelector("title").textContent==="new","set title");
is(document.URL==="https://example.com/"&&p.baseURI===document.URL,"address "+p.baseURI);
is(document.visibilityState==="visible"&&!document.hidden&&document.contentType==="text/html","state");
is(document.getElementsByName("n")[0]===p,"name");
is(document.querySelectorAll("p") instanceof NodeList&&document.body.children instanceof HTMLCollection&&!([] instanceof NodeList),"lists");
is(document.querySelector("svg") instanceof SVGElement&&!(p instanceof SVGElement)&&document.body instanceof HTMLBodyElement&&p instanceof HTMLParagraphElement&&!(p instanceof HTMLSourceElement)&&document.createElement("source") instanceof HTMLSourceElement,"elements");
is(p.firstChild instanceof Text&&p.lastChild instanceof Comment&&!(null instanceof Text),"nodes");
is(screen.width===innerWidth&&devicePixelRatio>0&&isSecureContext,"window");
is(new DOMParser().parseFromString("<title>d</title>","text/html").title==="d","parsed");`)
}

// Work that piles up is spread over turns, so that none of them takes long.
func TestSessionSlices(t *testing.T) {
	s, _ := startSession(t, `<!doctype html><p>x</p>`, `
window.ran=0;for(let i=0;i<12;i++)setTimeout(()=>{const end=Date.now()+40;while(Date.now()<end);ran++},60);`)
	turns := 0
	for turn := (protocol.Turn{Wake: 0.06}); turn.Wake > 0 && turns < 30; turns++ {
		time.Sleep(time.Duration(turn.Wake * float64(time.Second)))
		start := time.Now()
		var err error
		if turn, err = s.Turn(t.Context(), protocol.Event{Tick: true}, nil); err != nil {
			t.Fatal(err)
		}
		if took := time.Since(start); took > 400*time.Millisecond {
			t.Fatal("a turn took", took)
		}
	}
	if err := evaluate(t.Context(), &s.vm, "check.js", `if(ran!==12) throw Error("ran "+ran)`); err != nil || turns < 4 {
		t.Fatal(turns, err)
	}
}

// A script can start an animation by the clock that goes on while the page's
// timeline stands still. The reader mustn't have to wait that long to see it.
func TestSessionAnimations(t *testing.T) {
	s, root := startSession(t, `<!doctype html><style>div{height:9px}</style><a id=a>menu</a>`, `
document.getElementById("a").addEventListener("mouseover",()=>{
 const menu=document.createElement("div");menu.id="menu";menu.style.opacity="0";document.body.append(menu);
 if(performance.now()<30)throw Error("too soon");
 const fade=menu.animate({opacity:[0,1]},{duration:200,fill:"both"});
 fade.startTime=performance.now();
 fade.finished.then(()=>{window.ended=true});
 const later=menu.animate({width:["0px","9px"]},{duration:200,fill:"both"});
 later.startTime=1e6;
});`)
	if _, _, err := s.Page(t.Context()); err != nil {
		t.Fatal(err)
	}
	time.Sleep(40 * time.Millisecond)
	target := selector.QueryAll(root, "#a")[0]
	if _, err := s.Turn(t.Context(), protocol.Event{}, target); err != nil {
		t.Fatal(err)
	}
	if err := evaluate(t.Context(), &s.vm, "check.js", `if(!window.ended) throw Error("still fading")`); err != nil {
		t.Fatal(err)
	}
	for range 2 { // It is the same when the page is sent again.
		page, _, err := s.Page(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		var text strings.Builder
		if err := html.Render(&text, page); err != nil {
			t.Fatal(err)
		}
		if got := text.String(); strings.Count(got, `data-else-animation="1">`) != 1 || !strings.Contains(got, "animation-delay: -200ms, 999800ms") {
			t.Fatal(got)
		}
	}
	if n := len(s.dom.animations); n != 1 || s.dom.animations[s.dom.nodes[1]] != "" {
		t.Fatal("the scripts' document kept the rules", s.dom.animations)
	}
}

// The page hears of the reader's keys and scrolling, and the reader's page
// goes where scripts scroll theirs. A key that isn't typed doesn't bring the
// field into view.
func TestSessionKeysAndScroll(t *testing.T) {
	s, _ := startSession(t, `<!doctype html><body style="margin:0"><p id=out></p><input id=q><div style="height:5000px"></div>`, `
const out=document.getElementById("out"), q=document.getElementById("q");
document.addEventListener("keydown",e=>{out.textContent+=e.key+(e.shiftKey?"+shift ":" ");if(e.key==="s"){e.preventDefault();q.focus()}if(e.key==="G"){e.preventDefault();window.scrollTo(0,300)}});
q.addEventListener("keyup",e=>out.textContent+="["+q.value+"] ");
window.addEventListener("scroll",()=>out.textContent+="at "+window.scrollY+" top "+Math.round(q.getBoundingClientRect().top-q.offsetTop)+" ");`)
	text := func() string {
		page, _, err := s.Page(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(markup(t, page), state.ScrollMark) {
			t.Fatal("the page is marked as scrolled in the copy")
		}
		return selector.QueryAll(page, "#out")[0].FirstChild.Data
	}
	turn, err := s.Turn(t.Context(), protocol.Event{Target: -1, Top: 120}, nil)
	if err != nil || turn.Scroll != nil {
		t.Fatalf("scroll: %+v, %v", turn, err)
	}
	if got := text(); got != "at 120 top -120 " {
		t.Fatalf("scrolled: %q", got)
	}
	// Nothing is said of a place that the page is still at.
	keys := []protocol.Key{{Key: "s"}, {Key: "h"}, {Key: "i"}, {Key: "G", Shift: true}}
	turn, err = s.Turn(t.Context(), protocol.Event{Target: -1, Top: 120, Keys: keys}, nil)
	if err != nil || turn.Scroll == nil || *turn.Scroll != 300 {
		t.Fatalf("keys: %+v, %v", turn, err)
	}
	if got := text(); got != "at 120 top -120 s [] h [h] i [hi] G+shift [hi] at 300 top -300 " {
		t.Fatalf("typed: %q", got)
	}
	if turn, err = s.Turn(t.Context(), protocol.Event{Target: -1, Top: 300}, nil); err != nil || turn.Scroll != nil {
		t.Fatalf("followed: %+v, %v", turn, err)
	}
	if got := text(); !strings.HasSuffix(got, "[hi] at 300 top -300 ") {
		t.Fatalf("told twice: %q", got)
	}
}

// A button handler sees the latest native textarea edit, even when both
// arrive on the same frame.
func TestSessionTextareaThenClick(t *testing.T) {
	s, root := startSession(t, `<!doctype html><textarea></textarea><button>Go</button><p></p>`, `
const field = document.querySelector("textarea");
let typed = "";
field.oninput = () => typed = field.value;
document.querySelector("button").onclick = () => document.querySelector("p").textContent = typed;
`)
	value := "sample query"
	event := protocol.Event{Target: -1, Uses: []protocol.Use{{Value: &value}, {Clicked: true}}}
	if _, err := s.Turn(t.Context(), event, nil, selector.QueryAll(root, "textarea")[0], selector.QueryAll(root, "button")[0]); err != nil {
		t.Fatal(err)
	}
	p := selector.QueryAll(root, "p")[0]
	if p.FirstChild == nil || p.FirstChild.Data != value {
		t.Fatal("button missed the textarea input")
	}
}

func TestSessionSearchButtonSubmit(t *testing.T) {
	s, root := startSession(t, `<!doctype html><form role=search id=find>
<button id=send><span>Find</span></button><button id=cancel>Cancel</button><button id=other>Other</button>
</form><form role=search method=post id=post><button id=write>Post</button></form>`, `
const find = document.querySelector("#find"), post = document.querySelector("#post");
find.submit();
for (const b of document.querySelectorAll("button")) b.onclick = e => {
    e.preventDefault();
    if (b.id !== "cancel") (b.id === "other" ? post : b.form).submit();
};`)
	for _, target := range []string{"#cancel", "span", "#cancel", "#other", "#write"} {
		node := selector.QueryAll(root, target)[0]
		turn, err := s.Turn(t.Context(), protocol.Event{X: 7, Y: 5, Clicked: true}, node)
		if err != nil || turn.Prevented != (target != "span") {
			t.Fatalf("click %s: prevented %v, error %v", target, turn.Prevented, err)
		}
	}
}

func TestSessionSearchAreaReturn(t *testing.T) {
	s, root := startSession(t, `<!doctype html><form role=search><textarea rows=1 role=combobox name=q></textarea><button>Search</button></form><p></p>`, `
const field = document.querySelector("textarea");
field.form.onsubmit = e => {
    e.preventDefault();
    document.querySelector("p").textContent = e.submitter.textContent + " " + field.value;
};`)
	field := selector.QueryAll(root, "textarea")[0]
	value := "sample"
	event := protocol.Event{Target: -1, Uses: []protocol.Use{{Value: &value}, {Clicked: true}}}
	turn, err := s.Turn(t.Context(), event, nil, field, field)
	if err != nil {
		t.Fatal(err)
	}
	p := selector.QueryAll(root, "p")[0]
	if !turn.Prevented || p.FirstChild == nil || p.FirstChild.Data != "Search sample" {
		t.Fatal("Return missed the search form or ignored its cancellation")
	}
}

// The page hears of what the reader does with controls that the browser shows
// as its own, and can stop a form from being sent.
func TestSessionControls(t *testing.T) {
	s, root := startSession(t, `<!doctype html><p id=out></p><button id=b type=button>Menu</button>
<form id=f action=/find><input id=q name=q><button id=go>Find</button></form><form action=/sent><button id=plain>Send</button></form>`, `
const out=document.getElementById("out"), q=document.getElementById("q");
document.getElementById("b").addEventListener("click",()=>out.textContent+="menu ");
q.addEventListener("input",e=>out.textContent+="input "+q.value+" ");
q.addEventListener("keyup",e=>out.textContent+="up "+e.key+" ");
document.getElementById("f").addEventListener("submit",e=>{e.preventDefault();out.textContent+="find "+q.value+" by "+(e.submitter?.id)+" "});`)
	node := func(id string) *html.Node { return selector.QueryAll(root, "#"+id)[0] }
	use := func(id string, value *string, clicked bool) bool {
		t.Helper()
		turn, err := s.Turn(t.Context(), protocol.Event{Target: -1, Uses: []protocol.Use{{Value: value, Clicked: clicked}}}, nil, node(id))
		if err != nil {
			t.Fatal(err)
		}
		return turn.Prevented
	}
	text := func(v string) *string { return &v }
	if use("b", nil, true) || use("q", text("r"), false) || use("q", text("ru"), false) || use("q", text("r"), false) {
		t.Fatal("stopped with nothing to stop")
	}
	if !use("q", nil, true) || !use("go", nil, true) || use("plain", nil, true) {
		t.Fatal("the wrong forms are sent")
	}
	page, _, err := s.Page(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	const want = "menu input r up r input ru up u input r up Backspace find r by go up Enter find r by go "
	if got := selector.QueryAll(page, "#out")[0].FirstChild.Data; got != want {
		t.Fatalf("heard %q", got)
	}
}

// The page hears of a choice from a menu, reads it, and can fill another menu.
func TestSessionMenus(t *testing.T) {
	s, root := startSession(t, `<!doctype html><p id=out></p><form id=f><select id=one name=one><option value=a>A<option>B  b<option value=c disabled>C</select>
<select id=many name=many multiple><option value=x selected>X<option value=y>Y<option value=z>Z</select><select id=next></select></form><button id=r>Reset</button>`, `
const $=id=>document.getElementById(id), out=$("out"), say=t=>out.textContent+=t+"; ";
for(const type of ["input","change"])$("f").addEventListener(type,e=>say(type+" "+e.target.id+" "+e.target.value+" "+e.target.selectedIndex+" "+[...e.target.selectedOptions].map(o=>o.text)));
$("one").onchange=()=>{$("next").add(new Option("N","n"));$("next").add(new Option("M","m",false,true));say($("next").value+$("next").length)};
$("many").onchange=()=>say(new URLSearchParams([...new FormData($("f"))]));
$("r").onclick=()=>{$("f").reset();say($("one").value+" "+$("many").value+" "+$("one").options[1].defaultSelected);
$("next").remove(0);$("one").value="c";say($("next").options.length+" "+$("one").options[2].selected+" "+$("one").type)};`)
	node := func(id string) *html.Node { return selector.QueryAll(root, "#"+id)[0] }
	use := func(id string, u protocol.Use) {
		t.Helper()
		if turn, err := s.Turn(t.Context(), protocol.Event{Target: -1, Uses: []protocol.Use{u}}, nil, node(id)); err != nil || turn.Prevented {
			t.Fatalf("%+v, %v", turn, err)
		}
	}
	// The same choice again is not a change.
	use("one", protocol.Use{Selected: &[]int{0}})
	use("one", protocol.Use{Selected: &[]int{1}})
	use("one", protocol.Use{Selected: &[]int{1}})
	use("many", protocol.Use{Selected: &[]int{1, 2}})
	use("many", protocol.Use{Selected: &[]int{}})
	use("r", protocol.Use{Clicked: true})
	page, _, err := s.Page(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	const want = "input one B b 1 B b; m2; change one B b 1 B b; " +
		"input many y 1 Y,Z; one=B+b&many=y&many=z; change many y 1 Y,Z; input many  -1 ; one=B+b; change many  -1 ; a x false; 1 true select-one; "
	if got := selector.QueryAll(page, "#out")[0].FirstChild.Data; got != want {
		t.Fatalf("heard %q, not %q", got, want)
	}
}

// Pictures and fonts that load once the page is shown are measured from then on.
func TestSessionLoaded(t *testing.T) {
	s, _ := startSession(t, `<!doctype html><style>@font-face { font-family: Web; src: url(web.ttf) } span { font: 100px Web }</style>
<p id=out></p><img id=i src="a.png"><span id=s>iiiiiiiiii</span>`, `
const out=document.getElementById("out"), i=document.getElementById("i"), s=document.getElementById("s");
const say=()=>out.textContent=i.offsetWidth+"x"+i.offsetHeight+" "+i.naturalWidth+" "+(s.offsetWidth>550);
say();document.addEventListener("keydown",say);`)
	text := func() string {
		page, _, err := s.Page(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return selector.QueryAll(page, "#out")[0].FirstChild.Data
	}
	if got := text(); got != "0x0 0 false" {
		t.Fatalf("before: %q", got)
	}
	event := protocol.Event{Target: -1, Keys: []protocol.Key{{Key: "a"}},
		Images: map[string]image.Point{"a.png": {X: 300, Y: 200}},
		Fonts:  map[string]*content.Document{"https://example.com/web.ttf": {MediaType: "font/ttf", Body: gomono.TTF}}}
	if _, err := s.Turn(t.Context(), event, nil); err != nil {
		t.Fatal(err)
	}
	if got := text(); got != "300x200 300 true" {
		t.Fatalf("after: %q", got)
	}
}

// A delegated handler has to cancel the link before the event deadline.
// Focusing a nested arrow must not style the whole discussion on each turn.
func TestDelegatedVoteClick(t *testing.T) {
	root, _ := html.Parse(strings.NewReader(strings.Repeat("<div>", 20) + `<a href="/vote"><div id="arrow"></div></a>`))
	script := `document.addEventListener("click", event => {
		const link = event.target.parentElement;
		link.style.visibility = "hidden";
		const request = new XMLHttpRequest();
		request.open("GET", link.href + "?js=t");
		request.send();
		event.preventDefault();
	});`
	var requests []string
	fetch := func(q protocol.FetchRequest) *content.FetchResponse {
		requests = append(requests, q.URL)
		return &content.FetchResponse{URL: q.URL, Status: 200}
	}
	w := protocol.Window{URL: "https://example.com/", FetchLimit: 2}
	s, err := Start(t.Context(), protocol.Inline([]string{script}), root, w, func(err error) { t.Error(err) }, nil, fetch)
	if err != nil {
		t.Fatal(err)
	}
	arrow := selector.QueryAll(root, "#arrow")[0]
	for _, event := range []protocol.Event{{Pressed: true}, {Clicked: true}} {
		turn, err := s.Turn(t.Context(), event, arrow)
		if err != nil {
			t.Fatal(err)
		}
		if event.Clicked && !turn.Prevented {
			t.Error("vote followed the link")
		}
		if s.dom.styles != nil {
			t.Error("focusing the link styled the whole page")
		}
	}
	if !slices.Equal(requests, []string{"https://example.com/vote?js=t"}) {
		t.Errorf("requests = %v", requests)
	}
}

func TestCrossOriginTabDiagnostics(t *testing.T) {
	root, err := html.Parse(strings.NewReader("<!doctype html><a id=help>Help</a>"))
	if err != nil {
		t.Fatal(err)
	}
	var notes []string
	add := func(n protocol.Note) { notes = append(notes, n.String()) }
	const script = `
 const url="https://developers.cloudflare.com/help";
 open(url);
 for(let i=0;i<2;i++) {
    open("https://other.example/?secret");
    document.createElement("canvas").getContext("webgl2");
 }
 document.getElementById("help").onclick=()=>{
    if (open(url,"_blank")!==null) throw Error("opener handle");
    open("https://challenges.cloudflare.com/");
 };`
	s, err := Start(t.Context(), protocol.Inline([]string{script}), root, protocol.Window{URL: "https://example.com/"}, func(err error) { t.Error(err) }, add, nil)
	if err != nil {
		t.Fatal(err)
	}
	target := selector.QueryAll(root, "#help")[0]
	turn, err := s.Turn(t.Context(), protocol.Event{Clicked: true}, target)
	if err != nil || turn.OpenTab != "https://developers.cloudflare.com/help" {
		t.Fatalf("%+v %v", turn, err)
	}
	if len(notes) != 4 {
		t.Fatalf("diagnostics %q", notes)
	}
	for _, note := range notes {
		if !strings.HasPrefix(note, "warn [Else] ") || strings.Contains(note, "secret") {
			t.Error(note)
		}
	}
	if next, err := s.Turn(t.Context(), protocol.Event{Tick: true}, nil); err != nil || next.OpenTab != "" {
		t.Fatalf("repeated tab %+v %v", next, err)
	}
}

func TestBrowserAPITrace(t *testing.T) {
	const source = `
 if (navigator.userAgent!=="Example/9" || navigator.userAgent!=="Example/9") throw Error("UA");
 if ("subtle" in crypto || crypto.subtle!==undefined) throw Error("subtle");
 if ("WebTransport" in window || window.WebTransport!==undefined) throw Error("missing API");
 if (typeof window.Worker!=="function" || !("Worker" in window)) throw Error("Worker");
 if (!Object.getOwnPropertyDescriptor(navigator,"language")) throw Error("descriptor");
 if (navigator.privateProperty) throw Error("unexpected");
 class Pipeline extends TransformStream {}
 if (!(new Pipeline().readable instanceof ReadableStream)) throw Error("stream");
 const encoder=new TextEncoder();
 if (!(encoder instanceof TextEncoder) || encoder.constructor!==TextEncoder || encoder.encode("privateValue")[0]!==112) throw Error("encoder");
 const bytes = new Uint8Array(4);
 if (crypto.getRandomValues(bytes)!==bytes || typeof crypto.randomUUID()!=="string") throw Error("crypto");
 const sentinel = new Error("privateValue");
 let caught;
 try { structuredClone({get x(){throw sentinel}}) } catch (e) { caught=e; }
 if(caught!==sentinel) throw Error("replaced exception");
 try {new URL("privateValue")} catch(e) {}
 if(new URL("https://example.org").origin!=="https://example.org") throw Error("URL");
 `
	for _, on := range []bool{false, true} {
		var lines []string
		_, err := Start(t.Context(), protocol.Inline([]string{source}), nil, protocol.Window{URL: "https://example.org/", UserAgent: "Example/9", TraceAPIs: on}, func(err error) { t.Error(err) }, func(n protocol.Note) { lines = append(lines, n.Text) }, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !on {
			if len(lines) != 0 {
				t.Fatal(lines)
			}
			continue
		}
		log := strings.Join(lines, "\n")
		for _, want := range []string{"read navigator.userAgent (present)", "checked crypto.subtle (missing)", "read crypto.subtle (missing)", "checked window.WebTransport (missing)", "read window.WebTransport (missing)", "read window.Worker (present)", "own descriptor navigator.language (present)", "read window.TransformStream (present)",
			"new TextEncoder returned object", "call TextEncoder.encode returned object", "call crypto.randomUUID returned string",
			"call crypto.getRandomValues returned object", "call structuredClone threw", "new URL threw", "new URL returned object",
		} {
			if strings.Count(log, want) != 1 {
				t.Errorf("expected one %q in %s", want, log)
			}
		}
		if strings.Contains(log, "Example/9") || strings.Contains(log, "privateProperty") || strings.Contains(log, "privateValue") {
			t.Fatal(log)
		}
	}
}

func TestExceptionTrace(t *testing.T) {
	const source = `
 let reads = 0;
 const inner = Error("inner", {cause:"root"});
 Object.defineProperty(inner, "stack", {get(){ throw Error("read stack"); }});
 const outer = new TypeError("outer", {get cause(){ reads++; return inner; }});
 if (reads !== 1 || outer.cause !== inner || outer.constructor !== TypeError ||
     !(outer instanceof Error) || Object.getPrototypeOf(TypeError) !== Error ||
     "traceError" in globalThis) throw Error("unexpected constructor behaviour");
 console.error(outer);
 try { undefined.noProperty } catch (e) { console.error(e); }
 console.error(Error("hidden", {cause:{get message(){throw Error("read message");}}}));
 `
	for _, trace := range []bool{false, true} {
		var lines []string
		_, err := Start(t.Context(), protocol.Inline([]string{source}), nil,
			protocol.Window{URL: "https://example.org/", TraceAPIs: trace},
			func(err error) { t.Error(err) }, func(n protocol.Note) {
				if n.Level == "error" {
					lines = append(lines, n.Text)
				}
			}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(lines) != 3 || !strings.Contains(lines[0], "TypeError: outer") {
			t.Fatal(lines)
		}
		if !trace {
			if strings.Contains(strings.Join(lines, "\n"), "Caused by:") {
				t.Fatal(lines)
			}
			continue
		}
		if !strings.Contains(lines[0], "Constructed via new TypeError()") ||
			!strings.Contains(lines[0], "Caused by: Error: inner\nCaused by: root") ||
			!strings.Contains(lines[1], "Runtime or untracked exception") ||
			!strings.Contains(lines[2], "non-error cause omitted") {
			t.Fatal(lines)
		}
	}
}

func TestNativePasswordEditCannotBeCancelled(t *testing.T) {
	s, root := startSession(t, `<!doctype html><input type=password><p></p>`, `
 for (const type of ["keydown","beforeinput","paste","input"]) {
 document.addEventListener(type, e => e.preventDefault(), true);
 }
 document.querySelector("input").oninput = e => document.querySelector("p").textContent = e.target.value;
 `)
	value := "sample password"
	turn, err := s.Turn(t.Context(), protocol.Event{Target: -1, Uses: []protocol.Use{{Value: &value}}}, nil, selector.QueryAll(root, "input")[0])
	if err != nil {
		t.Fatal(err)
	}
	p := selector.QueryAll(root, "p")[0]
	if turn.Prevented || p.FirstChild == nil || p.FirstChild.Data != value {
		t.Fatal("password edit did not reach input listener")
	}
}

func TestTrustedScriptExecution(t *testing.T) {
	const source = `const policy = trustedTypes.createPolicy("app", {createScript: text => text});
 const code = policy.createScript("console.log('approved')");
 for (const attempt of [() => eval(code), () => Function(code)]) {
    try { attempt(); throw Error("unexpected execution"); }
    catch (e) { if (!(e instanceof EvalError)) throw e; }
 }
 for (const change of [false, true]) {
    const el = document.createElement("script");
    el.text = code;
    if (change) el.firstChild.data = "console.log('changed')";
    document.head.append(el);
 }`
	root, err := html.Parse(strings.NewReader("<body></body>"))
	if err != nil {
		t.Fatal(err)
	}
	window := protocol.Window{URL: "https://example.org/", ImportLimit: 5, Policies: []string{"script-src 'unsafe-inline'; require-trusted-types-for 'script'"}}
	var got []string
	_, err = Start(t.Context(), protocol.Inline([]string{source}), root, window,
		func(err error) { got = append(got, err.Error()) }, func(note protocol.Note) { got = append(got, note.Text) }, nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, "|") != "approved|inserted inline script requires TrustedScript" {
		t.Error(got)
	}
}

func TestImageLoadHandlerPolicy(t *testing.T) {
	const markup = `<p>start</p><img src="icon.png" width="1" height="1" style="opacity:0"
		data-font="document.querySelector('p').textContent += ' evaluated'"
		onload="document.querySelector('p').textContent += ' handled'; try { eval(this.getAttribute('data-font')) } catch (e) { document.querySelector('p').textContent += ' ' + e.name }">`
	for _, tc := range []struct{ policy, want string }{
		{"", "start handled evaluated"},
		{"script-src-attr 'none'", "start"},
		{"script-src 'self' 'unsafe-eval'", "start"},
		{"default-src 'self'", "start"},
		{"script-src 'unsafe-inline'", "start handled EvalError"},
	} {
		root, err := html.Parse(strings.NewReader(markup))
		if err != nil {
			t.Fatal(err)
		}
		w := protocol.Window{Live: true, URL: "https://example.com/", Policies: []string{tc.policy}}
		s, err := Start(t.Context(), nil, root, w, func(err error) { t.Error(err) }, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		event := protocol.Event{Target: -1, Images: map[string]image.Point{"icon.png": {X: 1, Y: 1}}}
		if _, err := s.Turn(t.Context(), event, nil); err != nil {
			t.Fatal(err)
		}
		if got := selector.QueryAll(root, "p")[0].FirstChild.Data; got != tc.want {
			t.Errorf("%q: got %q, want %q", tc.policy, got, tc.want)
		}
	}
}

func TestScriptRestrictions(t *testing.T) {
	const code = `
const btn = document.querySelector("button");
btn.addEventListener("click", () => console.log("listener"));
btn.click();
btn.setAttribute("onclick", "console.log('changed')");
btn.click();
btn.onclick = () => console.log("property");
btn.click();
const popup = open("");
for (const compile of [
    () => eval("1"), () => Function("return 1")(),
    () => (async () => {}).constructor("return 1"),
    () => (function*(){}).constructor("return 1"),
    () => (async function*(){}).constructor("return 1"),
    () => popup.eval("1"), () => popup.Function("return 1")()
]) {
    try { compile(); console.log("compiled"); }
    catch (e) { console.log(e.name); }
}`
	for _, handlers := range []bool{false, true} {
		for _, dynamic := range []bool{false, true} {
			root, err := html.Parse(strings.NewReader(`<button onclick="console.log('original')">Test</button>`))
			if err != nil {
				t.Fatal(err)
			}
			w := protocol.Window{URL: "https://example.org/", Policies: []string{"script-src 'unsafe-inline' 'unsafe-eval'"},
				ScriptRestrictions: content.ScriptRestrictions{InlineHandlers: handlers, DynamicCode: dynamic}}
			var got []string
			_, err = Start(t.Context(), protocol.Inline([]string{code}), root, w, func(err error) { t.Error(err) }, func(n protocol.Note) { got = append(got, n.Text) }, nil)
			if err != nil {
				t.Fatal(err)
			}
			want := []string{"original", "listener", "changed", "listener", "listener", "property"}
			if handlers {
				want = []string{"listener", "listener", "listener", "property"}
			}
			result := "compiled"
			if dynamic {
				result = "EvalError"
			}
			for range 7 {
				want = append(want, result)
			}
			if !slices.Equal(got, want) {
				t.Errorf("restrictions %+v: got %q, want %q", w.ScriptRestrictions, got, want)
			}
		}
	}
}

func TestDeferredLoadStyles(t *testing.T) {
	s, _ := startSession(t, "<p>article</p>", `document.addEventListener("click", () => {})`)
	if s.dom.styles != nil {
		t.Fatal("listener registration computed the entire document")
	}
	_, root := startSession(t, "<style>p{width:100px;transition:width 100s linear -50s}</style><p>article</p>", `addEventListener("load", () => {
 const p=document.querySelector("p"); p.style.width="300px";
 document.title=getComputedStyle(p).width;
 })`)
	if !strings.Contains(markup(t, root), "<title>200px</title>") {
		t.Fatal(markup(t, root))
	}
}

// A native scroll already fits the rendered page. Only measure the range
// again if scripts change the page while handling the event.
func TestViewportScrollRange(t *testing.T) {
	for _, shrink := range []bool{false, true} {
		s, _ := startSession(t, `<!doctype html><body style="height:5000px">`, `
window.addEventListener("scroll", () => {
	window.heard = window.scrollY;
	if (window.shrink) document.body.style.height = "1px";
});`)
		if shrink {
			if err := evaluate(t.Context(), &s.vm, "setup.js", "window.shrink = true"); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := s.Turn(t.Context(), protocol.Event{Top: 1700, Target: -1}, nil); err != nil {
			t.Fatal(err)
		}
		if _, _, err := s.Page(t.Context()); err != nil {
			t.Fatal(err)
		}
		if err := evaluate(t.Context(), &s.vm, "check.js", `
if (window.heard !== 1700 || window.scrollY !== (window.shrink ? 0 : 1700))
    throw Error("scroll handler saw " + window.heard + ", final offset " + window.scrollY);`); err != nil {
			t.Fatal(err)
		}
		if !shrink && (s.dom.boxes != nil || s.dom.styles != nil) {
			t.Fatal("native scrolling computed document styles or layout")
		}
	}
}

func TestScrollHoverStyles(t *testing.T) {
	s, root := startSession(t, `<!doctype html><style>
p {width:100px;transition:width 100s linear -50s}
p:hover {width:300px}
</style><body style="height:5000px"><div>plain</div><p>hover</p>`, `
document.addEventListener("mouseover", e=>{window.target=e.target.localName})
`)
	for i, tag := range []string{"div", "p"} {
		target := selector.QueryAll(root, tag)[0]
		if _, err := s.Turn(t.Context(), protocol.Event{Top: 100 + i}, target); err != nil {
			t.Fatal(err)
		}
		if _, _, err := s.Page(t.Context()); err != nil {
			t.Fatal(err)
		}
		if s.Hovered() != target {
			t.Fatal("wrong hovered node")
		}
		if err := evaluate(t.Context(), &s.vm, "check.js", `if (window.target !== "`+tag+`" || !document.querySelector("`+tag+`:hover")) throw Error("lost hover")`); err != nil {
			t.Fatal(err)
		}
		if i == 0 && (s.dom.styles != nil || s.dom.boxes != nil) {
			t.Fatal("unmatched hover computed layout")
		}
	}
	if err := evaluate(t.Context(), &s.vm, "check.js", `
const width = getComputedStyle(document.querySelector("p")).width;
if (width !== "200px") throw Error("transition width " + width)`); err != nil {
		t.Fatal(err)
	}
}

func TestAdvanceUnchangedDocument(t *testing.T) {
	s, root := startSession(t, "<body style='height:5000px'><p>a</p><p>a</p>", "window.n=0")
	baseline := protocol.Snapshot(root).Baseline(root)
	var nodes []*html.Node
	check := func(same bool) {
		t.Helper()
		next, delta, err := s.Advance(t.Context(), &baseline, nodes)
		if err != nil {
			t.Fatal(err)
		}
		reused := len(nodes) > 0 && &nodes[0] == &next[0]
		if reused != same || same && (len(delta) != 1 || delta[0].Count != len(nodes)) {
			t.Fatalf("reused=%t delta length=%d", reused, len(delta))
		}
		nodes = next
	}
	check(false)
	if _, err := s.Turn(t.Context(), protocol.Event{Top: 100}, selector.QueryAll(root, "p")[0]); err != nil {
		t.Fatal(err)
	}
	check(true)
	for _, edit := range []string{"document.body.appendChild(document.querySelector('p'))", "document.body.lastChild.textContent='b'", "document.body.setAttribute('id','edited')", "document.body.lastChild.remove()"} {
		if err := evaluate(t.Context(), &s.vm, "edit.js", edit); err != nil {
			t.Fatal(err)
		}
		check(false)
		check(true)
	}
}
