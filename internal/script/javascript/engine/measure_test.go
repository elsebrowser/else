package engine

import (
	"net/url"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/script/protocol"

	"golang.org/x/net/html"
)

func TestMeasurementAfterEdits(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<!DOCTYPE html><link rel=stylesheet href="layout.css"><body style="margin:0"><section><div></div></section><p style="width:48px"><span>one two three four</span></p>`))
	if err != nil {
		t.Fatal(err)
	}
	w := protocol.Window{URL: "https://example.invalid/", Width: 390, Height: 600, Sheets: map[string]*content.Document{
		"https://example.invalid/layout.css": {Body: []byte(`section{position:relative;margin-left:20px;width:100px;height:60px;padding:5px;border:2px solid;overflow:auto}div{width:160px;height:90px}section.large{width:220px}`)},
	}}
	err = runInline(t, []string{`
 const box=document.querySelector("section"), child=box.firstChild;
 const before=box.getBoundingClientRect();
 if(!(before instanceof DOMRect)||before.x!==20||before.left!==20||before.top!==0||before.width!==114||before.height!==74||before.right!==134||before.bottom!==74)throw Error(JSON.stringify(before));
 if(box.clientWidth!==110||box.clientHeight!==70||box.clientTop!==2||box.clientLeft!==2||box.offsetWidth!==114||box.offsetHeight!==74||box.scrollWidth!==170||box.scrollHeight!==100)throw Error("box sizes");
 if(child.offsetParent!==box||child.offsetLeft!==5||child.offsetTop!==5) throw Error("offset");
 if(document.documentElement.clientHeight!==600||document.documentElement.scrollHeight!==600||window.scrollY!==0)throw Error("root");
 box.classList.add("large");
 if(before.width!==114||box.getBoundingClientRect().width!==234)throw Error("stale after class change");
 child.remove();
 if(child.getBoundingClientRect().width!==0||child.getClientRects().length!==0||box.scrollHeight!==70)throw Error("detached");
 const span=document.querySelector("span");
 if(span.getClientRects().length<2||span.getClientRects().item(0).height>=span.getBoundingClientRect().height)throw Error("fragments");
 span.textContent="ok";
 if(span.getClientRects().length!==1)throw Error("stale after text change");
 box.setAttribute("hidden","");
 if(box.offsetWidth!==0)throw Error("hidden");
 `}, doc, w)
	if err != nil {
		t.Fatal(err)
	}
}

// The worker has no pictures of drawings, but it knows their sizes.
func TestMeasureSVG(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<style>div{width:600px}</style><div><svg></svg><svg height=40 viewBox="0 0 4 1"></svg><svg width="1em" height="1em"></svg><svg viewBox="0 0 4 1"></svg></div>`))
	err := runInline(t, []string{`
 const got=[...document.querySelectorAll("svg")].map(n=>{const r=n.getBoundingClientRect();return r.width+"x"+r.height}).join();
 if(got!=="300x150,160x40,16x16,600x150")throw Error(got);
 `}, doc, protocol.Window{URL: "https://example.invalid/", Width: 800, Height: 600})
	if err != nil {
		t.Fatal(err)
	}
}

func TestStyleAPI(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<style>.large{font-size:24px;background-color:#abcdef}</style><div style="width:20px;color:red!important"></div>`))
	err := runInline(t, []string{`
 const box=document.querySelector("div"), s=box.style, computed=getComputedStyle(box);
 if(s.width!=="20px"||computed.display!=="block"||s.getPropertyPriority("color")!=="important")throw Error("initial");
 box.classList.add("large");
 if(computed.fontSize!=="24px"||computed.getPropertyValue("background-color")!=="rgb(171, 205, 239)")throw Error("cascade "+computed.fontSize+" "+computed.backgroundColor);
 s.width="32px";s.paddingLeft="4px";
 if(box.offsetWidth!==36||computed.width!=="32px"||s.getPropertyPriority("color")!=="important")throw Error("edit");
 if(s.removeProperty("padding-left")!=="4px"||box.offsetWidth!==32)throw Error("remove");
 s.cssText="display:none";
 if(computed.display!=="none"||s.width!=="")throw Error("reset");
 let caught=false;try{computed.width="5px"}catch(e){caught=true}
 if(!caught)throw Error("readonly");
 `}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
}

// Scripts read the sheets of links, and what they change outlives them.
func TestLinkedSheetRules(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<link rel="stylesheet" href="a/b.css"><link rel="stylesheet" href="https://other.invalid/c.css"><link rel="stylesheet" href="data:text/css,i%7Bcolor:lime%7D"><p>x</p>`))
	own, _ := url.Parse("https://example.invalid/a/b.css")
	other, _ := url.Parse("https://other.invalid/c.css")
	w := protocol.Window{URL: "https://example.invalid/", Base: "https://example.invalid/", Width: 390, Height: 600, Sheets: map[string]*content.Document{
		own.String():   {URL: own, Body: []byte(`p { color: red; background-image: url(c.png) }`)},
		other.String(): {URL: other, Body: []byte(`b { color: red }`)},
	}}
	err := runInline(t, []string{`
 function same(got, want) { if (got !== want) throw Error(JSON.stringify(got) + " is not " + JSON.stringify(want)); }
 const [own, other, data] = document.styleSheets;
 same(document.styleSheets.length, 3);
 same(own.cssRules[0].style.color, "red");
 same(data.cssRules[0].cssText, "i { color: lime; }");
 let name;
 for (const read of [() => other.cssRules, () => other.insertRule("a {}"), () => other.deleteRule(0)]) {
  try { read(); name = "nothing"; } catch (e) { name = e.name; }
  same(name, "SecurityError");
 }
 // A page can change what the check above reads, so the text is withheld too.
 const get = WeakMap.prototype.get;
 WeakMap.prototype.get = function (key) { const v = get.call(this, key); return v && v.closed ? {...v, closed: false} : v; };
 let leaked = "";
 try { leaked = [...other.cssRules].map(rule => rule.cssText).join(""); } catch (e) {}
 WeakMap.prototype.get = get;
 same(leaked, "");
 own.cssRules[0].style.color = "green";
 same(getComputedStyle(document.querySelector("p")).color, "rgb(0, 128, 0)");
`}, doc, w)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	if err := html.Render(&b, doc); err != nil {
		t.Fatal(err)
	}
	if got := b.String(); !strings.Contains(got, `color: green`) || !strings.Contains(got, `url("https://example.invalid/a/c.png")`) || strings.Count(got, "<link") != 2 {
		t.Errorf("page is %s", got)
	}
}

func TestComputedDirection(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><style>
		html, #scroll {direction:rtl}
		body {direction:ltr}
		#scroll {width:100px;overflow:auto}
		#scroll div {width:300px;height:20px}
	</style><div id=scroll dir=ltr><div></div><input type=tel></div><p dir=auto>אב</p>`))
	err := runInline(t, []string{`
 const scroll = document.querySelector("#scroll"), child = getComputedStyle(scroll.firstChild);
 const directions = ["html", "body", "#scroll", "input", "p"].map(s => getComputedStyle(document.querySelector(s)).direction);
 if (directions.join() !== "rtl,ltr,rtl,ltr,rtl" || child.direction !== "rtl") throw Error(directions + " child " + child.direction);
 scroll.scrollLeft = -40;
 if (scroll.scrollLeft !== -40) throw Error("RTL scroll " + scroll.scrollLeft);
 scroll.style.direction = "ltr";
 if (child.direction !== "ltr") throw Error("stale inherited direction");
 scroll.scrollLeft = 40;
 if (scroll.scrollLeft !== 40) throw Error("LTR scroll " + scroll.scrollLeft);
 `}, doc, protocol.Window{Width: 390, Height: 600})
	if err != nil {
		t.Fatal(err)
	}
}

func TestComputedLogicalSides(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><style>
		div {margin:1px 13px 3px 7px; padding-right:5px; right:9px; left:4px;
		     border-right:2px solid red; border-radius:1px 2px 3px 4px}
	</style><div dir=rtl></div>`))
	err := runInline(t, []string{`
 const el = document.querySelector("div"), s = getComputedStyle(el);
 const check = (name, value) => { if (s[name] !== value) throw Error(name + " " + s[name] + " expected " + value); };
 check("marginInlineStart", "13px");
 check("marginInline", "13px 7px");
 check("marginBlock", "1px 3px");
 check("paddingInlineStart", "5px");
 check("insetInlineEnd", "4px");
 check("borderInlineStartWidth", "2px");
 check("borderInlineStartColor", "rgb(255, 0, 0)");
 check("borderStartStartRadius", "2px");
 check("borderEndEndRadius", "4px");
 el.dir = "ltr";
 check("marginInline", "7px 13px");
 check("borderStartStartRadius", "1px");
 check("borderEndEndRadius", "3px");
 el.style.cssText = "writing-mode:vertical-rl;width:50px;height:80px";
 check("inlineSize", "80px");
 check("blockSize", "50px");
 check("marginInline", "1px 3px");
 check("marginBlock", "13px 7px");
 check("borderStartStartRadius", "2px");
 el.style.writingMode = "sideways-lr";
 check("marginInline", "3px 1px");
 check("borderStartStartRadius", "4px");
 el.dir = "rtl";
 check("marginInline", "1px 3px");
 check("borderStartStartRadius", "1px");
 `}, doc, protocol.Window{Width: 390, Height: 600})
	if err != nil {
		t.Fatal(err)
	}
}

func TestComputedLogicalOverflow(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><style>
		div {overflow-block:hidden; overflow-inline:scroll}
	</style><section><div></div></section>`))
	err := runInline(t, []string{`
 const el = document.querySelector("div"), s = getComputedStyle(el);
 const check = want => {
   const got = [s.overflowX, s.overflowY, s.overflowInline, s.overflowBlock].join();
   if (got !== want) throw Error(got + " expected " + want);
 };
 check("scroll,hidden,scroll,hidden");
 el.parentElement.style.writingMode = "vertical-lr";
 check("hidden,scroll,scroll,hidden");
 el.style.cssText = "overflow:visible; overflow-block:scroll; writing-mode:horizontal-tb";
 check("auto,scroll,auto,scroll");
 el.style.overflowInline = "clip";
 check("clip,scroll,clip,scroll");
 if (el.style.overflowInline !== "clip") throw Error("lost specified value");
 `}, doc, protocol.Window{Width: 390, Height: 600})
	if err != nil {
		t.Fatal(err)
	}
}

func TestComputedInsets(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><style>#box{position:relative;width:200px;height:100px;padding:10px;border:5px solid}#box div{width:20px;height:10px}</style><div id="box"><div></div></div>`))
	err := runInline(t, []string{`
 const el=document.querySelector("#box div");
 const same=(css,want)=>{el.style.cssText=css;const s=getComputedStyle(el),got=[s.top,s.right,s.bottom,s.left].join(" ");if(got!==want)throw Error(css+": "+got)};
 same("position:static;top:10%","10% auto auto auto");
 same("position:relative;top:10%;left:calc(25% - 2px)","10px -48px -10px 48px");
 same("position:relative;bottom:-3px","3px 0px -3px 0px");
 same("position:absolute;top:10%;left:5px","12px 195px 98px 5px");
 same("position:absolute;right:0;bottom:0;margin:3px","104px 0px 0px 194px");
 same("position:fixed;top:10%;left:0","60px 370px 530px 0px");
 same("display:none;position:absolute;top:10%","10% auto auto auto");
 `}, doc, protocol.Window{Width: 390, Height: 600})
	if err != nil {
		t.Fatal(err)
	}
}

func TestToggleStyleAfterLayout(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<style>div{height:30px!important}</style><div style="height:10px"></div>`))
	err := runInline(t, []string{`
 const style=document.querySelector("style"), box=document.querySelector("div");
 if(box.offsetHeight!==30)throw Error("initial height");
 style.disabled=true;
 if(box.offsetHeight!==10)throw Error("disabled height");
 style.sheet.disabled=false;
 if(box.offsetHeight!==30)throw Error("restored height");
 `}, doc, protocol.Window{Width: 390, Height: 600})
	if err != nil {
		t.Fatal(err)
	}
}

func TestStyleSheetsThatScriptsTurnOn(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<link rel="alternate stylesheet" title="b" disabled href="data:text/css,p%7Bcolor:lime%7D"><p>x</p>`))
	err := runInline(t, []string{`
 const link=document.querySelector("link"), colour=()=>getComputedStyle(document.querySelector("p")).color;
 if(link.sheet||colour()!=="rgb(0, 0, 0)")throw Error("starts on");
 link.disabled=false;
 const sheet=link.sheet;
 if(sheet.ownerNode!==link||colour()!=="rgb(0, 255, 0)")throw Error("turned on "+colour());
 link.disabled=true;
 if(sheet.ownerNode||link.sheet||colour()!=="rgb(0, 0, 0)")throw Error("turned off");
 try{document.adoptedStyleSheets=[sheet];throw Error("adopted")}catch(e){if(e.name!=="NotAllowedError")throw e}
 `}, doc, protocol.Window{Width: 390, Height: 600})
	if err != nil {
		t.Fatal(err)
	}
}

// A table row has a box, as in the view.
func TestTableRowHeight(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<table style="border-spacing:0"><tr><td style="padding:0;height:30px"></table>`))
	if err != nil {
		t.Fatal(err)
	}
	err = runInline(t, []string{`const height=document.querySelector("tr").offsetHeight; if(height!==30)throw Error("row is "+height)`}, doc, protocol.Window{URL: "https://example.invalid/", Width: 390, Height: 600})
	if err != nil {
		t.Error(err)
	}
}

func TestFixedEdgesAvoidLayout(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><section style="width:200px"><div style="margin-right:-2.5px;padding-left:3px;padding-right:10%"></div></section>`))
	d := newDOM(doc, protocol.Window{Width: 390, Height: 600})
	n := doc.LastChild.LastChild.FirstChild.FirstChild
	for property, want := range map[string]string{"margin-right": "-2.5px", "padding-left": "3px"} {
		if got, err := d.used(n, property); err != nil || got != want || d.boxes != nil {
			t.Fatalf("%s = %v, %v, boxes %d", property, got, err, len(d.boxes))
		}
	}
	if got, err := d.used(n, "padding-right"); err != nil || got != "20px" || d.boxes == nil {
		t.Fatalf("relative padding = %v, %v", got, err)
	}
}

// Edits that only need part of the page styled again must measure as if all
// of it had been.
func TestMeasureRestyled(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><style>div{width:100px}.wide{width:200px}[data-fit] i{width:7px}i{display:block;height:1em}.on+p{width:50px}</style>
<div id=a><i></i></div><p>x</p><section></section>`))
	err := runInline(t, []string{`
 document.querySelector("section").attachShadow({mode:"open"}).innerHTML="<b>1</b>";
 const box=document.querySelector("#a"), inner=box.firstChild, next=document.querySelector("p");
 const is=(what,got,want)=>{if(got!==want)throw Error(what+" "+got)};
 is("start",box.offsetWidth,100);
 box.style.width="60px"; is("style",inner.offsetWidth,60);
 box.style.fontSize="30px"; is("inherited",inner.offsetHeight,30);
 box.dataset.fit=""; is("attribute",inner.offsetWidth,7);
 delete box.dataset.fit; is("attribute removed",inner.offsetWidth,60);
 box.removeAttribute("style"); box.className="wide"; is("class",inner.offsetWidth,200);
 box.className="on"; is("sibling",next.offsetWidth,50);
 box.style.width="30px"; box.remove(); document.body.append(box); is("moved",box.offsetWidth,30);
 box.style.display="none"; is("hidden",inner.offsetWidth,0);
 box.style.display=""; is("shown",getComputedStyle(inner).width,"30px");
 `}, doc, protocol.Window{URL: "https://example.invalid/", Width: 800, Height: 600})
	if err != nil {
		t.Fatal(err)
	}
}

func TestVariableStyleMeasurements(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<div style="width:200px;height:80px;--x:25%;perspective-origin:var(--x) center;transition:opacity var(--t);--t:2s"></div>
    <svg><rect stroke-width="var(--w)" style="--w:7px"/></svg>
    <iframe srcdoc="<style>p { --c: green; color: var(--c) }</style><p>inner</p>"></iframe>`))
	if err != nil {
		t.Fatal(err)
	}
	err = runInline(t, []string{`
        const style = getComputedStyle(document.querySelector("div"));
        if (style.perspectiveOrigin !== "50px 40px" || style.transitionDuration !== "2s") throw Error("substituted measurements");
        if (getComputedStyle(document.querySelector("rect")).strokeWidth !== "7px") throw Error("stroke");
        addEventListener("load", () => {
            const frame = document.querySelector("iframe").contentWindow;
            document.body.id = frame.getComputedStyle(frame.document.querySelector("p")).getPropertyValue("--c");
        });
    `}, doc, protocol.Window{URL: "https://example.invalid/", Width: 800, Height: 600})
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	html.Render(&out, doc)
	if !strings.Contains(out.String(), `<body id="green">`) {
		t.Error(out.String())
	}
}

// Scripts find the shapes of an SVG where they are painted, not where the box
// around them is, and a fixed box stays put when it is brought into view.
func TestShapesAndFixedBoxes(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<!doctype html><style>body{margin:0;height:5000px}svg{display:block}#fixed{position:fixed;top:0;left:0;width:9px;height:9px}</style>
<svg width="200" height="200"><circle id="circle" cx="100" cy="100" r="50"/><rect id="none" x="0" y="0" width="20" height="20" pointer-events="none"/></svg><div id="fixed"></div>
<svg id="every" viewBox="0 0 90 90"><defs><path id="p" d="M0 0h9v9z"/></defs><g pointer-events="bounding-box"><rect width="30" height="5"/></g><a><ellipse rx="3" ry="4"/></a>
<switch><line x2="9"/></switch><polyline points="1,2 3,4"/><polygon points="1,2 3,4 5,1"/><path d="bad"/><path/><image width="9" height="9"/><foreignObject width="9" height="9"><p>x</p></foreignObject>
<text x="5" y="9">word<tspan>s</tspan></text><use href="#p"/><use id="self" href="#self"/><use href="#missing"/><svg width="5" height="5"><circle r="0"/></svg></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	err = runInline(t, []string{`
 const is=(what,got,want)=>{if(got!==want)throw Error(what+" "+got)};
 const at=(x,y)=>document.elementFromPoint(x,y).id||document.elementFromPoint(x,y).localName;
 is("middle",at(100,100),"circle"); is("corner of the bounds",at(55,55),"svg"); is("no pointer",at(15,15),"svg");
 const b=document.querySelector("#circle").getBBox();
 is("bounds",[b.x,b.y,b.width,b.height].join(),"50,50,100,100");
 const every=document.querySelectorAll("#every, #every *");
 if(every.length<15) throw Error("elements "+every.length);
 for(const n of every) if(n.getBBox) { const r=n.getBBox(); if(![r.x,r.y,r.width,r.height].every(Number.isFinite)) throw Error(n.localName); }
 is("group",document.querySelector("#every g").getBBox().width,30);
 scrollTo(0,1000); document.querySelector("#fixed").scrollIntoView(); is("scroll",scrollY,1000);
 `}, doc, protocol.Window{URL: "https://example.invalid/", Width: 800, Height: 600})
	if err != nil {
		t.Fatal(err)
	}
}

// Going back returns to where the page was before it went to a fragment, which
// can be the name of a link.
func TestHistoryScrolls(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<!doctype html><style>body{margin:0;height:9000px}a{position:absolute;top:3000px}</style><a name="there">x</a>`))
	if err != nil {
		t.Fatal(err)
	}
	err = runInline(t, []string{`
 // A fragment change before load replaces the initial entry.
 addEventListener("load",()=>{
 scrollTo(0,50); location.hash="there";
 if(scrollY!==3000) throw Error("fragment "+scrollY);
 let went=0;
 addEventListener("popstate",()=>{ if(scrollY!==(went++?3000:50)) throw Error("back "+scrollY); if(went===1) history.forward(); else document.body.id="done"; });
 history.back();
 });
 `}, doc, protocol.Window{URL: "https://example.invalid/", Width: 800, Height: 600})
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	html.Render(&out, doc)
	if !strings.Contains(out.String(), `id="done"`) {
		t.Error("did not go back and forward")
	}
}

// The areas of an image map and the corners of a box are where they look to be,
// and a table's captions are outside the height it is given.
func TestAreasCornersAndCaptions(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<!doctype html><style>body{margin:0}img{display:block;width:200px;height:100px}#round{width:60px;height:60px;border-radius:100px}</style>
<img id="img" usemap="#map"><div id="round"></div><table id="table" style="width:20px;height:30px"><caption style="height:20px"></table>
<map name="map"><area id="rect" coords="0,0,50,50"><area id="under" shape="rect" coords="0,0,60,50"><area id="circle" shape="circle" coords="100,50,20"><area id="bad" shape="poly" coords="1,x"></map>`))
	if err != nil {
		t.Fatal(err)
	}
	err = runInline(t, []string{`
 const is=(what,got,want)=>{if(got!==want)throw Error(what+" "+got)};
 const at=(x,y)=>document.elementFromPoint(x,y).id||document.elementFromPoint(x,y).localName;
 is("first",at(10,10),"rect"); is("second",at(55,10),"under"); is("circle",at(100,50),"circle");
 is("outside the circle",at(83,33),"img"); is("picture",at(180,80),"img");
 is("round",at(30,130),"round"); is("corner",at(2,102),"body");
 is("captions",table.offsetHeight,50); is("scrolls",table.scrollHeight,50);
 `}, doc, protocol.Window{URL: "https://example.invalid/", Width: 800, Height: 600})
	if err != nil {
		t.Fatal(err)
	}
}

// A point that a clip path leaves out is on what is behind the element.
func TestHitsInsideClips(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<!doctype html><style>body{margin:0}</style>
<div id="half" style="width:100px;height:100px;zoom:2;clip-path:shape(from 0px 0px, line to 100px 0px, line to 0px 100px, close)"><p id="in" style="margin:0;height:100px"></p></div>
<div id="ring" style="width:100px;height:100px;translate:50px 0;clip-path:polygon(evenodd, 0 0, 100% 0, 100% 100%, 0 100%, 0 0, 25% 25%, 75% 25%, 75% 75%, 25% 75%, 25% 25%)"></div>`))
	if err != nil {
		t.Fatal(err)
	}
	err = runInline(t, []string{`
 const is=(x,y,want)=>{const n=document.elementFromPoint(x,y), got=n.id||n.localName; if(got!==want)throw Error([x,y,got,want].join(" "))};
 is(20,20,"in"); is(150,20,"in"); is(180,180,"body");
 is(60,210,"ring"); is(100,250,"body"); is(145,295,"ring"); is(20,250,"body");
 `}, doc, protocol.Window{URL: "https://example.invalid/", Width: 800, Height: 600})
	if err != nil {
		t.Fatal(err)
	}
}

func TestListBoxBlockScroll(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><select multiple size=3><option>One<option>Two<option>Three<option>Four<option>Five<option>Six</select>`))
	err := runInline(t, []string{`
 const list=document.querySelector("select");
 for (const mode of ["horizontal-tb","vertical-rl","vertical-lr","sideways-lr","sideways-rl"]) {
   list.style.writingMode=mode;
   list.size=3;
   const horizontal=mode==="horizontal-tb", sign=mode.endsWith("-rl")?-1:1;
   const block=horizontal?"clientHeight":"clientWidth", inline=horizontal?"clientWidth":"clientHeight";
   const scroll=horizontal?"scrollTop":"scrollLeft";
   const before=list[block], width=list[inline];
   const row=list.options[0][block];
   if(Math.abs(row*list.size-before)>1) throw Error([mode,"option size",row,before]);
   list[scroll]=sign*100;
   if(list[scroll]*sign<=0) throw Error([mode,list.clientWidth,list.clientHeight,list.scrollWidth,list.scrollHeight,list[scroll]]);
   list[scroll]=0;
   list.size=5;
   if(list.size!==5 || list[block]<=before || list[inline]!==width) throw Error("resize "+mode);
 }
 `}, doc, protocol.Window{Width: 600, Height: 600})
	if err != nil {
		t.Fatal(err)
	}
}

func TestTextFieldScrollOnBlur(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><input style="inline-size:80px" value="abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ">`))
	err := runInline(t, []string{`
 const input=document.querySelector("input");
 for (const mode of ["horizontal-tb","vertical-lr","sideways-lr","vertical-rl","sideways-rl"]) {
   input.style.writingMode=mode;
   for (const dir of ["ltr","rtl"]) {
     input.style.direction=dir;
     input.focus();
     input.setSelectionRange(input.value.length,input.value.length);
     const pos=mode==="horizontal-tb"?"scrollLeft":"scrollTop";
     if(!input[pos]) throw Error([mode,dir,input.clientWidth,input.clientHeight,input.scrollWidth,input.scrollHeight,input[pos]]);
     input.blur();
     if(input[pos]) throw Error("blur "+mode);
   }
 }
 `}, doc, protocol.Window{Width: 600, Height: 600})
	if err != nil {
		t.Fatal(err)
	}
}

func TestVerticalFieldDimensions(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><input><input style="writing-mode:vertical-rl"><textarea style="writing-mode:vertical-lr"></textarea>`))
	err := runInline(t, []string{`
 const [h,v]=document.querySelectorAll("input");
 if (h.offsetHeight !== v.offsetWidth || h.offsetWidth !== v.offsetHeight) throw Error("input padding");
 const area=document.querySelector("textarea");
 if(area.rows!==2 || area.cols!==20) throw Error("default dimensions");
 const before=area.getBoundingClientRect();
 area.rows=4;
 if(area.getAttribute("rows")!=="4" || area.offsetWidth<=before.width || area.offsetHeight!==before.height) throw Error("rows");
 area.cols=40;
 if(area.getAttribute("cols")!=="40" || area.offsetHeight<=before.height) throw Error("cols");
 `}, doc, protocol.Window{Width: 600, Height: 600})
	if err != nil {
		t.Fatal(err)
	}
}

func TestSkippedContentHitsAndText(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<!doctype html><body style="margin:0">visible<div id="outer" style="content-visibility:hidden;width:80px;height:80px"><div id="child" style="height:80px">hidden</div></div>`))
	if err != nil {
		t.Fatal(err)
	}
	err = runInline(t, []string{`
 if(document.body.innerText!=="visible") throw Error(document.body.innerText);
 if(document.elementFromPoint(30,40).id!=="outer") throw Error("hit skipped content");
 if(document.getElementById("child").offsetHeight!==80) throw Error("missing geometry");
 `}, doc, protocol.Window{URL: "https://example.invalid/", Width: 800, Height: 600})
	if err != nil {
		t.Fatal(err)
	}
}

func TestGridTemplatePreservesExplicitTracks(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<div style="display:grid;grid-template:auto / 50px;width:50px"><p style="height:30px;margin:0"></p></div>`))
	if err != nil {
		t.Fatal(err)
	}
	err = runInline(t, []string{`
 const grid=getComputedStyle(document.querySelector("div"));
 if(grid.gridTemplate!=="auto / 50px" || grid.gridTemplateRows!=="30px")throw Error([grid.gridTemplate,grid.gridTemplateRows]);
 `}, doc, protocol.Window{URL: "https://example.invalid/", Width: 800, Height: 600})
	if err != nil {
		t.Fatal(err)
	}
}

func TestRepeatedRowGeometry(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<!doctype html><table border=1 cellspacing=3 cellpadding=2>
<tr><td rowspan=100>A<td rowspan=0>B<td>C` + strings.Repeat("<tr><td>", 200) + `<tr><td>D<td>E</table>`))
	if err != nil {
		t.Fatal(err)
	}
	w := protocol.Window{URL: "https://example.invalid/", Width: 640, Height: 480, SkipDistant: true}
	err = runInline(t, []string{`
	const table = document.querySelector("table");
	const rows = table.rows;
	function geometry() {
	  return [table, rows[0].cells[0], rows[0].cells[1], rows[1], rows[45].cells[0],
	    rows[99].cells[0], rows[100].cells[0], rows[180], rows[201].cells[1]].map(el => {
	      const b = el.getBoundingClientRect();
	      return [b.left,b.top,b.width,b.height,el.offsetTop,el.offsetLeft,el.offsetHeight];
	  });
	}
	function compare() {
	  const sample = JSON.stringify(geometry());
	  // Any stylesheet forces the ordinary cascade and full layout.
	  const style = document.createElement("style");
	  style.textContent = ".unused { color: red }";
	  document.head.appendChild(style);
	  const full = JSON.stringify(geometry());
	  if (sample !== full) throw Error(sample + " vs " + full);
	  style.remove();
	}
	compare();
	rows[48].cells[0].textContent = "after an edit";
	rows[0].cells[0].rowSpan = 121;
	compare();
	if (rows.length !== 202) throw Error("missing DOM rows");
	const style = document.createElement("style");
	style.textContent = "tr:nth-child(50) { height: 70px }";
	document.head.appendChild(style);
	if (rows[49].offsetHeight !== 70) throw Error("ignored row selector");
	`}, doc, w)
	if err != nil {
		t.Fatal(err)
	}
}

func TestDeferredPseudoStyle(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<style>
 *::before,*::after{box-sizing:border-box}
 main{width:200px}
 div{margin-right:7px;padding-left:10%}
 div::before{--tag:original}
 div.changed::before{--tag:edited;content:"visible"}
 div.changed::after{--tag:after}
 </style><main><div></div></main>`))
	err := runInline(t, []string{`
 const box=document.querySelector("div");
 const css=part=>getComputedStyle(box,part);
 if(css("").marginRight!=="7px"||css("").paddingLeft!=="20px")throw Error("edges");
 for(const active of [false,true,false]){
 box.classList.toggle("changed",active);
 void box.offsetWidth;
 const before=css("::before"),after=css("::after");
 if(before.boxSizing!=="border-box"||after.boxSizing!=="border-box")throw Error("sizing");
 if(before.content!==(active?'"visible"':"none"))throw Error("content "+before.content);
 if(before.getPropertyValue("--tag")!==(active?"edited":"original"))throw Error("before");
 if(after.getPropertyValue("--tag")!==(active?"after":""))throw Error("after");
 }
 `}, doc, protocol.Window{Width: 390, Height: 600})
	if err != nil {
		t.Fatal(err)
	}
}

func TestRangeProbeHeight(t *testing.T) {
	for _, tc := range []struct {
		name, css string
		fast      bool
	}{
		{"intrinsic", "", true},
		{"hidden", "body{display:none}", true},
		{"override", "input{height:37px}", false},
		{"minimum", "input{min-height:45px}", false},
		{"insets", "input{padding-top:5px;border-bottom:2px solid}", false},
		{"zoom", "body{zoom:2}", false},
		{"rotation", "input{writing-mode:vertical-rl}", false},
		{"flow", "input{position:static}", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := html.Parse(strings.NewReader(`<!doctype html><style>input{position:absolute;visibility:hidden}` + tc.css + `</style><body><input type=range><p>content</p>`))
			if err != nil {
				t.Fatal(err)
			}
			d := newDOM(doc, protocol.Window{Width: 390, Height: 600})
			n := doc.LastChild.LastChild.FirstChild
			got, err := d.measure(n, "offsetHeight")
			if err != nil {
				t.Fatal(err)
			}
			if (d.styles == nil) != tc.fast {
				t.Fatalf("unexpected style pass, fast = %v", d.styles == nil)
			}
			if err := d.layout(nil); err != nil {
				t.Fatal(err)
			}
			want, err := d.measure(n, "offsetHeight")
			if err != nil || got != want || tc.name == "intrinsic" && got != 16 || tc.name == "hidden" && got != 0 {
				t.Fatalf("probe %v, full %v, error %v", got, want, err)
			}
		})
	}
}
