package engine

import (
	"image/color"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/css/selector"
	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/script/protocol"
	"golang.org/x/net/html"
)

func TestSelectionTextTransform(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<p style="text-transform:capitalize">hello world</p><b style="text-transform:full-size-kana">ぁ</b>`))
	err := runInline(t, []string{`
        const selection = window.getSelection();
        const word = document.querySelector("p").firstChild;
        selection.setBaseAndExtent(word, 1, word, 8);
        if (String(selection) !== "ello Wo" || String(selection.getRangeAt(0)) !== "ello wo") throw Error("partial word " + selection);
        const kana = document.querySelector("b").firstChild;
        selection.setBaseAndExtent(kana, 0, kana, 1);
        if (String(selection) !== "あ" || String(selection.getRangeAt(0)) !== "ぁ") throw Error("kana " + selection);
    `}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestRangeLineFragments(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<p style="width:55px">one two three four</p><div>first<b>second</b>third</div>`))
	err := runInline(t, []string{`
 const range=document.createRange(), p=document.querySelector("p");
 range.selectNodeContents(p);
 const boxes=range.getClientRects();
 if(!(range instanceof Range)||boxes.length<2||boxes.item(0).width<=0||range.getBoundingClientRect().height<=boxes[0].height)throw Error("line fragments "+JSON.stringify(boxes));
 const div=document.querySelector("div");
 range.setStart(div.firstChild,2);
 range.setEnd(div.lastChild,3);
 if(range.toString()!=="rstsecondthi"||range.commonAncestorContainer!==div)throw Error("mixed selection "+range);
 const copy=range.cloneRange();
 const fragment=range.createContextualFragment("<b>one</b>two");
 if(!(fragment instanceof DocumentFragment)||fragment.childNodes.length!==2||fragment.firstChild.localName!=="b")throw Error("fragment");
 range.collapse(true);
 if(!range.collapsed||copy.collapsed||range.toString()!=="")throw Error("collapse");
 range.selectNode(div.querySelector("b"));
 if(range.toString()!=="second"||range.intersectsNode(div.firstChild))throw Error("edges");
 let caught=false;
 try{range.setStart(p,10)}catch(e){caught=e.name==="IndexSizeError"}
 if(!caught)throw Error("invalid offset");
 `}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestIntl(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<p></p>"))
	err := runInline(t, []string{`
 if(new Intl.NumberFormat('de-DE').format(1234.5)!=="1.234,5")throw Error("locale");
 if(new Intl.DateTimeFormat('en-US',{timeZone:'UTC',month:'long'}).format(new Date(0))!=="January")throw Error("date");
 if(new Intl.PluralRules("en-US").select(1)!=="one")throw Error("plural");
 `}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestAbortStartup(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<p></p>"))
	scripts := protocol.Inline([]string{`
 const controller=new AbortController(), signal=controller.signal, p=document.querySelector("p");
 const combined=AbortSignal.any([signal]);
 let events=0;
 signal.addEventListener("abort",()=>events++);
 p.addEventListener("test",()=>events++,{signal});
 const reason=new Error("cancelled");
 fetch("/queued",{signal}).catch(e=>{if(e===reason)p.id="done"});
 controller.abort(reason); controller.abort();
 p.dispatchEvent(new Event("test"));
 if(!(signal instanceof AbortSignal)||!signal.aborted||combined.reason!==reason||events!==1)throw Error("abort event");
 fetch("/never",{signal:AbortSignal.abort()}).catch(e=>{if(e.name!=="AbortError")throw e});
 `})
	err := RunDocument(t.Context(), scripts, doc, protocol.Window{FetchLimit: 3}, func(e error) { t.Error(e) }, func(q protocol.FetchRequest) *content.FetchResponse {
		t.Errorf("sent aborted request %v", q)
		return nil
	})
	if err != nil || len(selector.QueryAll(doc, "#done")) != 1 {
		t.Fatal(err)
	}
}

func TestIntersectionStartup(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<body style="margin:0"><div style="height:80px"></div><p style="height:40px;margin:0"></p><b>offscreen</b>`))
	err := runInline(t, []string{`
 const p=document.querySelector("p"), b=document.querySelector("b");
 const observer=new IntersectionObserver((entries, self)=>{
   const [a,z]=entries;
   if(self!==observer||entries.length!==2||!(a instanceof IntersectionObserverEntry)||!a.isIntersecting||a.intersectionRatio!==0.75||z.isIntersecting)throw Error(JSON.stringify(entries.map(e=>e.intersectionRatio)));
   p.id="seen";self.disconnect();
 },{rootMargin:"0px 0px 10% 0px",threshold:[1,0,.5]});
 if(observer.thresholds.join()!=="0,0.5,1")throw Error("threshold");
 observer.observe(document.body); observer.unobserve(document.body);
 observer.observe(p);observer.observe(p);observer.observe(b);
 `}, doc, protocol.Window{Width: 100, Height: 100})
	if err != nil || len(selector.QueryAll(doc, "#seen")) != 1 {
		t.Fatal(err)
	}
}

func TestForwardedSlotStartup(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<x-panel><b slot="title">Welcome</b></x-panel>`))
	err := runInline(t, []string{`
 customElements.define("x-wrapper", class extends HTMLElement {
   constructor(){super();this.attachShadow({mode:"open"}).innerHTML='<style>:host([active]) strong{color:red}</style><strong><slot></slot></strong>'}
   connectedCallback(){ this.setAttribute("active",""); }
 });
 const host=document.querySelector("x-panel");
 const root=host.attachShadow({mode:"open"});
 const template=document.createElement("template");
 template.innerHTML='<x-wrapper><slot name="title"></slot></x-wrapper>';
 const fragment=document.importNode(template.content,true);
 const inner=fragment.firstChild;
 if(!inner.shadowRoot||inner.hasAttribute("active"))throw Error("upgrade");
 root.appendChild(fragment);
 inner.firstChild.addEventListener("slotchange",e=>{
   if(e.target.assignedElements()[0].textContent==="Welcome")host.id="assigned";
 });
 `}, doc, protocol.Window{})
	found := selector.QueryAll(doc, "#assigned x-wrapper[active] strong b")
	if err != nil || len(found) != 1 || style.Compute(doc)[found[0]].Colour != (color.RGBA{255, 0, 0, 255}) {
		t.Fatal(err)
	}
}

func TestStartupLocationAndControls(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<input value="initial"><img src="/art.gif">`))
	err := runInline(t, []string{`
 const el=document.querySelector("input"), img=document.querySelector("img");
 if(!(el instanceof HTMLInputElement)||el.value!=="initial"||!(img instanceof HTMLImageElement)||img.src!=="https://example.org/art.gif")throw Error("controls");
 el.value="edited";
 if(el.value!=="edited"||el.getAttribute("value")!=="initial")throw Error("live input");
 history.pushState({a:1},"","#first"); history.replaceState({a:2},"","#second");
 if(location.hash!=="#second"||history.length!==2||history.state.a!==2)throw Error("history");
 try{history.pushState(null,"","https://other.org");throw Error("accepted URL")}catch(e){if(e.name!=="SecurityError")throw e}
 `}, doc, protocol.Window{URL: "https://example.org/path"})
	if err != nil {
		t.Fatal(err)
	}
}

func TestInsertedStartupScripts(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<main></main>"))
	scripts := protocol.Inline([]string{`
 const main=document.querySelector("main");
 main.innerHTML='<script src="/inert.js"></script>';
 for(const url of ["/first.js","https://other.org/no.js","/check.js","https://other.org/checked.js"]){
 const s=document.createElement("script");
 s.src=url;
 if(url.includes("check"))s.integrity="sha256-invalid";
 s.onerror=()=>{main.className+="x"};
 s.onload=()=>{main.id=main.textContent};
 document.head.appendChild(s);
 }
 `})
	hits := 0
	err := RunDocument(t.Context(), scripts, doc, protocol.Window{URL: "https://example.org/", ImportLimit: 5}, func(err error) {
		if !strings.Contains(err.Error(), "integrity") {
			t.Error(err)
		}
	}, func(q protocol.FetchRequest) *content.FetchResponse {
		hits++
		// Another origin has to allow a script that is checked, as for a module.
		if q.Module != (q.URL == "https://other.org/checked.js") || q.Classic == q.Module {
			t.Errorf("unexpected script %v", q)
		}
		if q.URL == "https://other.org/no.js" {
			return nil
		}
		return &content.FetchResponse{Status: 200, URL: q.URL, Body: []byte(`main.textContent="loaded"`)}
	})
	if err != nil || hits != 4 || len(selector.QueryAll(doc, "main#loaded.xxx")) != 1 {
		t.Fatalf("startup %v, %d requests", err, hits)
	}
}

func TestRepeatedStyleMeasurement(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<style>main {width:84px}main[compact]{width:36px}main.wide{width:250px}</style><main></main>`))
	err := runInline(t, []string{`
 const main=document.querySelector("main");
 for(const width of [84,36,84,36]){
 if(main.offsetWidth!==width) throw Error("stale selector "+main.offsetWidth);
 if(width===84)main.setAttribute("compact","");else main.removeAttribute("compact");
 }
 main.className="wide";
 if(main.offsetWidth!==250) throw Error("stale index");
 `}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestComposedObserverRange(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<x-panel><span>one two three four five</span></x-panel>`))
	err := runInline(t, []string{`
 const host=document.querySelector("x-panel");
 const root=host.attachShadow({mode:"open"});
 root.innerHTML='<style>:host{display:block} :host::part(content){width:55px} .box ::slotted(span){color:red} .box::after{content:"";position:absolute}</style><div class="box" part="content"><slot></slot></div>';
 const box=root.querySelector("div");
 new ResizeObserver(([entry])=>{
    const range=document.createRange();
    range.selectNodeContents(host.firstChild);
    if(entry.contentRect.width!==55||range.getClientRects().length<2||host.querySelector("div"))throw Error("wrong tree");
    host.id="measured";
 }).observe(box);
 `}, doc, protocol.Window{Width: 400, Height: 400})
	found := selector.QueryAll(doc, "#measured div span")
	if err != nil || len(found) != 1 || style.Compute(doc)[found[0]].Colour != (color.RGBA{255, 0, 0, 255}) {
		t.Fatal(err)
	}
}

// A page often waits for a size to settle before it acts on it.
func TestTimerFromResize(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><p>text</p>`))
	err := runInline(t, []string{`
 if(!document.implementation.hasFeature("CSS2","2.0")) throw Error("no feature");
 const image=new Image(20);
 if(!(image instanceof Image)||image.localName!=="img"||image.getAttribute("width")!=="20"||image.hasAttribute("height")) throw Error("no image");
 const p=document.querySelector("p");
 setTimeout(()=>p.id="late",100);
 new ResizeObserver(()=>setTimeout(()=>p.className="settled",100)).observe(p);
 `}, doc, protocol.Window{Width: 400, Height: 400})
	if err != nil || len(selector.QueryAll(doc, ".settled:not(#late)")) != 1 {
		t.Fatal("the timer of a resize observer did not run", err)
	}
}

// A class that no element had when the rules were compiled can matter within
// :not() and the like.
func TestClassWithinFunction(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><style>p{width:10px} p:not(.wide){width:20px} p:is(.wide,.other){width:30px}</style><p>text</p>`))
	err := runInline(t, []string{`
 const p=document.querySelector("p"), width=()=>getComputedStyle(p).width;
 if(width()!=="20px") throw Error("before "+width());
 p.className="wide";
 if(width()!=="30px") throw Error("after "+width());
 `}, doc, protocol.Window{Width: 400, Height: 400})
	if err != nil {
		t.Fatal(err)
	}
}

func TestHydrationAPIs(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><section style="width:100px;height:50px;overflow:auto"><div style="width:300px;height:150px"></div></section>`))
	err := runInline(t, []string{`
 "use strict";
 performance.mark("beforeRender",{startTime:42});
 const span=performance.measure("hydration","navigationStart","beforeRender");
 if(span.startTime!==0 || span.duration!==42) throw Error("navigation origin");
 if(performance.timing.navigationStart!==Math.round(performance.timeOrigin) || performance.timing.redirectEnd!==0) throw Error("timing");
 let missing;
 try { performance.measure("broken","missing"); } catch (e) { missing=e.name; }
 if(missing!=="SyntaxError") throw Error("missing mark");
 const a=document.createElement("div"), b=document.createElement("div");
 a.innerHTML='<span id="a" title="x">hello</span><!--end-->';
 b.innerHTML='<span title="x" id="a">hello</span><!--end-->';
 if(!a.isEqualNode(b)||!a.isEqualNode(a.cloneNode(true))||a.isEqualNode(null)) throw Error("equal trees");
 b.firstChild.firstChild.data="changed";
 if(a.isEqualNode(b)) throw Error("text change");
 b.firstChild.firstChild.data="hello";
 b.lastChild.remove();
 if(a.isEqualNode(b)||b.isEqualNode(a)) throw Error("missing sibling");
 const box=document.querySelector("section");
 box.scrollLeft=32;
 box.scrollTo({top:20});
 box.scrollBy(8,-5);
 if(box.scrollLeft!==40||box.scrollTop!==15) throw Error("scroll offsets "+box.scrollLeft+" "+box.scrollTop);
 box.scroll(1000,-1);
 if(box.scrollLeft!==200||box.scrollTop!==0) throw Error("scroll bounds");
 if(box.attributes.length!==1) throw Error("visible mark");
 `}, doc, protocol.Window{Width: 800, Height: 600})
	if err != nil {
		t.Fatal(err)
	}
	// The page is laid out with the box where the script left it.
	if at, _ := state.Attr(selector.QueryAll(doc, "section")[0], state.ScrollMark); at != "200 0" {
		t.Errorf("scrolled to %q", at)
	}
}

func TestComputedTransformMatrix(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<div style="transform:translate(12px, 8px)"></div>`))
	err := runInline(t, []string{`
 const m=new DOMMatrix(getComputedStyle(document.querySelector("div")).transform);
 if(!m.is2D || m.isIdentity || m.m41!==12 || m.f!==8 || m.m33!==1)throw Error("computed "+m);
 const a=new DOMMatrix([1,2,3,4,5,6]);
 a.e=7;
 if(a.m41!==7 || a.toString()!=="matrix(1, 2, 3, 4, 7, 6)") throw Error("aliases");
 a.m43=9;
 const b=new DOMMatrix(a.toString());
 if(b.is2D || b.m43!==9 || b.toFloat32Array()[14]!==9)throw Error("3d");
 if(!new DOMMatrix("none").isIdentity||!new DOMMatrix("").isIdentity)throw Error("identity");
 let failure;
 try{new DOMMatrix("matrix(1,2,bad,4,5,6)")}catch(e){failure=e.name}
 if(failure!=="SyntaxError")throw Error("syntax");
 `}, doc, protocol.Window{Width: 390, Height: 844})
	if err != nil {
		t.Fatal(err)
	}
}

func TestRevealStickyOnBothAxes(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><body style="margin:0;width:800px;height:900px"><div style="margin-left:700px;width:100px;position:sticky;right:0;top:0;height:20px"></div></body>`))
	err := runInline(t, []string{`
		window.scrollTo(0, 200);
		document.querySelector("div").scrollIntoView();
		if (window.scrollX !== 400 || window.scrollY !== 0) throw Error(window.scrollX+" "+window.scrollY);
	`}, doc, protocol.Window{Width: 400, Height: 300})
	if err != nil {
		t.Fatal(err)
	}
}

func TestIntersectionAfterStartup(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<div style="height:40px"></div>`))
	err := runInline(t, []string{`
 const target=document.querySelector("div");
 requestAnimationFrame(()=>requestAnimationFrame(()=>{
    new IntersectionObserver(entries=>{
        if(entries[0].isIntersecting) target.id=target.id?"duplicate":"seen";
    }).observe(target);
    requestAnimationFrame(()=>requestAnimationFrame(()=>{}));
 }));
 `}, doc, protocol.Window{Width: 100, Height: 100, Frames: 6})
	if err != nil || len(selector.QueryAll(doc, "#seen")) != 1 {
		t.Fatalf("late observation failed: %v", err)
	}
}

func TestInsertedScriptNonce(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<script nonce="aB1"></script><main></main>`))
	scripts := protocol.Inline([]string{`
	const main = document.querySelector("main"), original = document.querySelector("script");
	if(original.getAttribute("nonce") !== "" || original.cloneNode().nonce !== "aB1") throw Error("nonce visibility");
	for(const nonce of ["ab1", original.nonce]) {
		const s = document.createElement("script");
		s.nonce = nonce;
		s.src = "/" + nonce;
		s.onload = () => main.className += "loaded";
		document.head.appendChild(s);
	}
	const inline = document.createElement("script");
	inline.setAttribute("nonce", original.nonce);
	inline.text = 'main.id += "inline"';
	document.head.append(inline);
	`})
	var blocked, hits int
	w := protocol.Window{URL: "https://example.org/", ImportLimit: 5, Policies: []string{"script-src 'nonce-aB1'"}}
	err := RunDocument(t.Context(), scripts, doc, w, func(err error) {
		if strings.Contains(err.Error(), "blocked") {
			blocked++
		} else {
			t.Error(err)
		}
	}, func(q protocol.FetchRequest) *content.FetchResponse {
		hits++
		if q.URL != "https://example.org/aB1" {
			t.Error(q.URL)
		}
		return &content.FetchResponse{Status: 200, URL: q.URL, Body: []byte(`main.id = document.currentScript.nonce`)}
	})
	if err != nil || hits != 1 || blocked != 1 || len(selector.QueryAll(doc, "main#aB1inline.loaded")) != 1 {
		t.Fatalf("startup %v, %d requests, %d blocked, main %v", err, hits, blocked, selector.QueryAll(doc, "main")[0].Attr)
	}
}

func TestDocumentCookieAndCredentials(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<main></main>"))
	scripts := protocol.Inline([]string{`
	if(!navigator.cookieEnabled || new Request("/").credentials !== "same-origin") throw Error("defaults");
	document.cookie="test=yes";
	if(document.cookie!=="test=yes") throw Error("cookie");
	fetch("/default");
	fetch(new Request("/omit",{credentials:"omit"}));
	const x = new XMLHttpRequest();
	x.open("GET","/xhr");
	x.withCredentials=true;
	x.send();
	`})
	var cookie, modes string
	err := RunDocument(t.Context(), scripts, doc, protocol.Window{Cookies: true, URL: "https://example.org/", FetchLimit: 3}, func(err error) { t.Error(err) }, func(q protocol.FetchRequest) *content.FetchResponse {
		switch q.Cookie {
		case "set":
			cookie = string(q.Body)
		case "get":
			return &content.FetchResponse{Body: []byte(cookie)}
		default:
			modes += q.Credentials + " "
		}
		return &content.FetchResponse{Status: 200, URL: q.URL}
	})
	if err != nil || cookie != "test=yes" || modes != "same-origin omit include " {
		t.Fatalf("%v: %q %q", err, cookie, modes)
	}
}
