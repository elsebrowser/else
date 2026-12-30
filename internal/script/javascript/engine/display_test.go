package engine

import (
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/script/protocol"

	"golang.org/x/net/html"
)

// Tab goes through the items of a container in the order of its reading-flow.
func TestReadingFlow(t *testing.T) {
	const items = `<button id=a style="order:2">a</button><i style="display:contents"><button id=b style="order:1">b</button></i><button id=c>c</button>`
	for _, tc := range []struct{ style, want string }{
		{"display:flex", "abc"},
		{"display:flex;reading-flow:flex-flow", "cba"},
		{"display:flex;flex-direction:row-reverse;reading-flow:flex-visual", "abc"},
		{"display:flex;flex-direction:row-reverse;reading-flow:flex-flow", "cba"},
		{"display:block;reading-flow:flex-flow", "abc"},
		{"display:grid;grid-template-columns:50px 50px;reading-flow:grid-rows", "cba"},
		{"display:grid;grid-template-columns:50px 50px;reading-flow:grid-columns", "cab"},
		{"display:flex;reading-flow:source-order", "abc"},
	} {
		doc, _ := html.Parse(strings.NewReader(`<style>#c{reading-order:0}</style><div style="` + tc.style + `">` + items + `</div>`))
		err := runInline(t, []string{`
 let got = "";
 for (let i = 0; i < 3; i++) { elseDriver.sendKeys(document.activeElement, "\uE004"); got += document.activeElement.id; }
 if (got !== "` + tc.want + `") throw Error("order " + got);`}, doc, protocol.Window{Driver: true})
		if err != nil {
			t.Errorf("%s: %v, want %s", tc.style, err, tc.want)
		}
	}
}

func TestSkippedSVGGeometry(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><div style="content-visibility:hidden"><svg><g transform="translate(10,20)"><path d="M0 0H30V40Z" stroke="red" stroke-width="2"/></g></svg></div>`))
	if err := runInline(t, []string{`
 const path=document.querySelector("path"), svg=path.ownerSVGElement;
 if(path.getTotalLength()!==120 || path.getPointAtLength(45).y!==15) throw Error("path");
 if(!path.isPointInFill({x:20,y:5}) || path.isPointInFill({x:1,y:30})) throw Error("fill");
 if(!path.isPointInStroke({x:20,y:.5}) || path.isPointInStroke({x:20,y:4})) throw Error("stroke");
 if(svg.checkIntersection(path,new DOMRect(10,50,3,3))) throw Error("outside triangle");
 if(!svg.checkIntersection(path,new DOMRect(30,22,2,2))) throw Error("inside triangle");
 if(svg.getEnclosureList(new DOMRect(0,0,80,80),null).length!==1) throw Error("enclosure");
 `}, doc, protocol.Window{}); err != nil {
		t.Error(err)
	}
}

func TestTextCharacters(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<svg><text id=t x=5 y=20>A<tspan id=s dx=100 style="display:contents">BC</tspan></text></svg>`))
	err := runInline(t, []string{`
 const t = document.getElementById("t"), s = document.getElementById("s");
 const near = (a, b) => Math.abs(a - b) < .01;
 if (t.getNumberOfChars() !== 3 || s.getNumberOfChars() !== 2) throw Error("count " + t.getNumberOfChars());
 if (t.getStartPositionOfChar(0).x !== 5 || t.getStartPositionOfChar(0).y !== 20) throw Error("start");
 if (!near(t.getEndPositionOfChar(0).x, t.getStartPositionOfChar(1).x)) throw Error("moved by an element with no box");
 s.style.display = "inline";
 if (!near(t.getEndPositionOfChar(0).x + 100, t.getStartPositionOfChar(1).x)) throw Error("not moved");
 let thrown; try { t.getStartPositionOfChar(3); } catch (e) { thrown = e.name; }
 if (thrown !== "IndexSizeError") throw Error("past the end");`}, doc, protocol.Window{})
	if err != nil {
		t.Error(err)
	}
}

func TestBlobFrameDocuments(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><iframe id=f></iframe>`))
	if err := runInline(t, []string{`
 const frame = document.querySelector("iframe");
 frame.onload = () => {
   const doc = frame.contentDocument;
   document.body.className = doc.documentElement.nodeName + ":" + doc.contentType;
 };
 frame.src = URL.createObjectURL(new Blob(["<example/>"], {type:"application/xml"}));
 `}, doc, protocol.Window{URL: "https://example.com/", Base: "https://example.com/"}); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	html.Render(&out, doc)
	if !strings.Contains(out.String(), `class="example:application/xml"`) {
		t.Error(out.String())
	}
}

func TestSrcdocScriptOrder(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<iframe id=f srcdoc="<script>parent.reportLoad('script')</script>"></iframe><iframe sandbox="allow-same-origin" srcdoc="<script>parent.reportLoad('blocked')</script>"></iframe>`))
	err := runInline(t, []string{`function reportLoad(name){document.body.className+=name+" "}
 document.querySelector("#f").onload=()=>reportLoad("frame");
 window.onload=()=>reportLoad("window");`}, doc, protocol.Window{ImportLimit: 8, URL: "https://example.com/", Base: "https://example.com/"})
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	html.Render(&out, doc)
	if !strings.Contains(out.String(), `class="script frame window "`) {
		t.Fatal(out.String())
	}
}

func TestFrameLoad(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<iframe id=f srcdoc="<p>a"></iframe>`))
	if err := runInline(t, []string{`let order = "";
 document.getElementById("f").addEventListener("load", () => order += "frame ");
 addEventListener("load", () => document.body.className = order + "window");`}, doc, protocol.Window{}); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	html.Render(&out, doc)
	if !strings.Contains(out.String(), `class="frame window"`) {
		t.Error(out.String())
	}
}

// A script can change the document of a frame, unless its sandbox keeps the page out.
func TestFrameDocument(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<iframe id=a srcdoc="<p id=p>one"></iframe><iframe id=b srcdoc="<p>two"></iframe><iframe id=c sandbox srcdoc="<p>three"></iframe><iframe id=d src="https://other.example/"></iframe>`))
	if err := runInline(t, []string{`addEventListener("load", () => {
 const el = id => document.getElementById(id);
 el("a").contentWindow.document.getElementById("p").textContent = "changed";
 document.body.className = [el("b").contentDocument.body.textContent, el("c").contentDocument, el("d").contentWindow].join();
});`}, doc, protocol.Window{URL: "https://example.com/", Base: "https://example.com/"}); err != nil {
		t.Fatal(err)
	}
	for n := range doc.Descendants() {
		id, _ := state.Attr(n, "id")
		text, changed := state.Attr(n, state.FrameMark)
		if changed != (id == "a") || changed && !strings.Contains(text, "changed") {
			t.Errorf("%s %s: %q", n.Data, id, text)
		}
		if class, _ := state.Attr(n, "class"); n.Data == "body" && class != "two,," {
			t.Errorf("class %q", class)
		}
	}
}

func TestShadowTabOrder(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<button id="before" tabindex="1"></button><div id="host"><button id="light"></button></div><button id="after"></button>`))
	err := runInline(t, []string{`
        const root=document.getElementById("host").attachShadow({mode:"closed"});
        root.innerHTML='<slot tabindex="1"></slot><slot name="hidden" tabindex="1" style="visibility:hidden"></slot><button id="inner"></button>';
        const slot=root.querySelector("slot");
        if (slot.checkVisibility()) throw Error("slot has no box");
        const before=document.getElementById("before");
        before.focus();
        for(const expected of [slot,document.getElementById("light"),root.querySelector("button"),document.getElementById("after")]){
            elseDriver.sendKeys(root.activeElement || document.activeElement,"\uE004");
            if((root.activeElement || document.activeElement)!==expected) throw Error("Tab missed "+expected.localName+"#"+expected.id);
        }`}, doc, protocol.Window{Driver: true})
	if err != nil {
		t.Fatal(err)
	}
}

func TestLiveTableCollections(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<table><tfoot><tr></tr></tfoot><tbody></tbody></table>`))
	if err := runInline(t, []string{`
        const table = document.querySelector("table"), rows = table.rows;
        const row = table.tBodies[0].insertRow(), cell = row.insertCell();
        if (rows[0] !== row || row.rowIndex !== 0 || table.tFoot.rows[0].rowIndex !== 1) throw Error("row order");
        cell.colSpan = 2000;
        if (cell.colSpan !== 1000 || cell.cellIndex !== 0) throw Error("cell properties");
        table.deleteRow(0);
        if (rows.length !== 1 || row.rowIndex !== -1) throw Error("stale rows");
    `}, doc, protocol.Window{}); err != nil {
		t.Fatal(err)
	}
}

func TestImageDimensionHints(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><style>img{width:100px;height:auto}</style><body>`))
	if err := runInline(t, []string{`
        const img=new Image();
        img.width=250;
        img.height=100;
        document.body.append(img);
        const style=getComputedStyle(img);
        if (style.aspectRatio!=="auto 250 / 100" || style.height!=="40px") throw Error(style.aspectRatio+" "+style.height);
        img.style.aspectRatio="1/1";
        if (style.height!=="100px") throw Error("CSS override: "+style.height);
    `}, doc, protocol.Window{Width: 800, Height: 600}); err != nil {
		t.Fatal(err)
	}
}

func TestFieldSizingContent(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<input value="i"><select size="4"><option>A</option></select>`))
	err := runInline(t, []string{`
 const input=document.querySelector("input"), list=document.querySelector("select");
 const width=input.offsetWidth, height=list.offsetHeight;
 input.style.fieldSizing=list.style.fieldSizing="content";
 const short=input.offsetWidth, one=list.offsetHeight;
 if(short>=width || one>=height) throw Error("fixed field dimensions retained");
 input.value="much longer";
 list.add(new Option("B"));
 if(input.offsetWidth<=short || list.offsetHeight<=one) throw Error("stale field dimensions");
 `}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestDynamicSVGSize(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<body style="margin:0"><div style="width:400px"></div>`))
	if err := runInline(t, []string{`
 for (const tag of ["img","object"]) {
 const el=document.createElement(tag);
 el.setAttribute(tag==="img"?"src":"data","data:image/svg+xml,"+encodeURIComponent('<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 2 1"></svg>'));
 el.setAttribute("height","100%");
 document.querySelector("div").appendChild(el);
 if(el.offsetWidth!==400||el.offsetHeight!==200)throw Error(tag+" "+el.offsetWidth+"x"+el.offsetHeight);
 }
 `}, doc, protocol.Window{Width: 800, Height: 600}); err != nil {
		t.Fatal(err)
	}
}
