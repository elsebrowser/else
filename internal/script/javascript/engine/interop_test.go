package engine

import (
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/script/protocol"
	"golang.org/x/net/html"
)

func interopScript(t *testing.T, markup, script string) {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(markup))
	if err != nil {
		t.Fatal(err)
	}
	err = runInline(t, []string{script}, doc, protocol.Window{URL: "https://example.org/", Base: "https://example.org/", Width: 800, Height: 600, Frames: 8})
	if err != nil {
		t.Fatal(err)
	}
}

func TestLocalFormDataAndBlob(t *testing.T) {
	interopScript(t, "<body>", `
 const url=URL.createObjectURL(new Blob(["hello"]));
 if(!url.startsWith("blob:")) throw Error("blob scheme");
 URL.revokeObjectURL(url);
 const req=new Request(location.href,{method:"POST",body:new FormData()});
 req.formData().then(form=>{if(!(form instanceof FormData))throw Error("form")});
 const res=new Response(new FormData()), boundary=res.headers.get("content-type").split("boundary=")[1];
 res.text().then(text=>{if(text!=="--"+boundary+"--\r\n")throw Error("empty form "+text)});
 `)
}

func TestScopedCustomElements(t *testing.T) {
	interopScript(t, "<body><div></div>", `
 const registry = new CustomElementRegistry();
 class Local extends HTMLElement {}
 class Global extends HTMLElement {}
 registry.define("x-test",Local);
 customElements.define("x-test",Global);
 const root=document.querySelector("div").attachShadow({mode:"open",customElementRegistry:registry});
 root.innerHTML="<x-test></x-test>";
 if(!(root.firstChild instanceof Local)||!(document.createElement("x-test") instanceof Global))throw Error("scope");
 const delayed=document.createElement("x-test",{customElementRegistry:null});
 registry.initialize(delayed);
 if(!(delayed instanceof Local)) throw Error("initialize");
 `)
}

func TestEditableMoveCharacter(t *testing.T) {
	interopScript(t, "<body><div contenteditable>abc<span style='user-select:none'>XYZ</span></div>", `
 const sel=getSelection();
 sel.collapse(document.querySelector("div"),1);
 sel.modify("move","forward","character");
 sel.modify("extend","forward","character");
 if(sel.toString()!=="Y") throw Error("movement");
 `)
}

func TestCustomHighlightRegistry(t *testing.T) {
	interopScript(t, "<body>hello", `
 const r=document.createRange(), h=new Highlight(r,r);
 if(HighlightRegistry.length || h.forEach.length!==1 || CSS.highlights.forEach.length!==1) throw Error("arity");
 if(Object.prototype.propertyIsEnumerable.call(window,"Highlight") || !Object.keys(Highlight.prototype).includes("priority")) throw Error("descriptors");
 CSS.highlights.set("match",h);
 if(h.size!==1 || CSS.highlights.get("match")!==h || [...h][0]!==r) throw Error("registry");
 `)
}

func TestIndexedDBKeyRanges(t *testing.T) {
	interopScript(t, "<body>", `
 const range=IDBKeyRange.bound("a","c",true);
 if(range.includes("a")||!range.includes("c")||indexedDB.cmp([1,2],[1,3])!==-1)throw Error("range");
 `)
}

func TestMediaSelectorState(t *testing.T) {
	interopScript(t, "<body><video muted></video>", `
 const video=document.querySelector("video");
 video.muted=false;
 video.volume=0;
 video.currentTime=7;
 if(video.currentTime!==7 || video.matches(":muted,:seeking"))throw Error("preload");
 video.onplay=()=>{throw Error("event from discarded load")};
 video.play().catch(e=>{if(e.name!=="AbortError")throw e});
 if(!video.matches(":playing"))throw Error("play");
 video.src="movie";
 if(video.currentTime!==0||!video.matches(":paused"))throw Error("reset");
 video.muted=true;
 if(!video.matches(":muted"))throw Error("mute");
 `)
}

func TestDeferredCustomElements(t *testing.T) {
	interopScript(t, `<div id="host"><template shadowrootmode="open" shadowrootclonable shadowrootcustomelementregistry><x-item></x-item></template></div>`, `
 const local=new CustomElementRegistry();
 class Item extends HTMLElement {}
 local.define("x-item",Item);
 const host=document.querySelector("#host").cloneNode(true), shadow=host.shadowRoot;
 if(shadow.customElementRegistry!==null || shadow.firstChild.customElementRegistry!==null) throw Error("lost deferred scope");
 const copy=document.importNode(shadow.firstChild,{customElementRegistry:local});
 if(!(copy instanceof Item) || shadow.firstChild instanceof Item) throw Error("import scope");
 local.initialize(shadow);
 if(!(shadow.firstChild instanceof Item)) throw Error("initialize");
 `)
}

func TestScopedDefinitionOrder(t *testing.T) {
	interopScript(t, "<body><iframe></iframe><div></div>", `
 const log=[], local=new CustomElementRegistry();
 const frame=document.querySelector("iframe");
 const child=frame.contentDocument;
 const host=child.body.appendChild(child.createElement("div"));
 host.attachShadow({mode:"closed",customElementRegistry:local}).innerHTML="<x-part id='inner'></x-part>";
 document.querySelector("div").attachShadow({mode:"open",customElementRegistry:local}).innerHTML="<x-part id='outer'></x-part>";
 local.define("x-part",class extends HTMLElement {constructor(){super();log.push(this.id);}});
 if(log.join()!=="inner,outer") throw Error("order "+log);
 `)
}

func TestMovedStyle(t *testing.T) {
	interopScript(t, "<body><div id=original></div>", `
		const frame = document.createElement("iframe");
		document.body.append(frame);
		const doc = frame.contentDocument;
		const div = doc.createElement("div");
		div.style.backgroundColor = "red";
		doc.body.append(div);
		const cs = getComputedStyle(div);
		if (cs.backgroundColor !== "rgb(255, 0, 0)") throw Error("frame style");
		document.body.insertBefore(div, document.getElementById("original"));
		div.style.backgroundColor = "blue";
		if (cs.backgroundColor !== "rgb(0, 0, 255)") throw Error("adopted style");
		frame.remove();
		div.style.backgroundColor = "green";
		if (cs.backgroundColor !== "rgb(0, 128, 0)") throw Error("live style");
	`)
}

func TestCaretPositionFromPoint(t *testing.T) {
	interopScript(t, `<span style="display:inline-block;user-select:none">aaaa</span>`, `
		const span = document.querySelector("span");
		const rect = span.getBoundingClientRect();
		const pos = document.caretPositionFromPoint(rect.x+rect.width/2, rect.y+rect.height/2);
		if (!(pos instanceof CaretPosition) || pos.offsetNode !== span.firstChild || pos.offset !== 2)
			throw Error("text position");
		const box = pos.getClientRect();
		if (!box || box.width !== 0 || box === pos.getClientRect()) throw Error("caret rectangle");
		if (document.caretPositionFromPoint(-1, 0) !== null ||
		    document.implementation.createHTMLDocument("").caretPositionFromPoint(1, 1) !== null)
			throw Error("outside viewport");
	`)
}

func TestRegistryAcrossDocuments(t *testing.T) {
	interopScript(t, "<body></body>", `
 const frame = document.body.appendChild(document.createElement("iframe"));
 const other = frame.contentDocument;
 const node = document.createElement("span");
 if (other.importNode(node).customElementRegistry !== frame.contentWindow.customElements) throw Error("foreign registry");
 let error;
 try { other.createElement("div", {customElementRegistry: customElements}); } catch (e) { error=e; }
 if (error?.name!=="NotSupportedError") throw Error("wrong global");
 const host = document.createElement("div");
 host.attachShadow({mode:"closed", serializable:true, customElementRegistry:null});
 if (!host.getHTML({serializableShadowRoots:true}).includes("shadowrootcustomelementregistry")) throw Error("serialized registry");
 `)
}

// Boxes keep the fractions of their sizes and places, so that the last of a
// row ends where the row does.
func TestExactBounds(t *testing.T) {
	interopScript(t, `<!doctype html><style>#flex{display:flex;flex-wrap:wrap;width:10px;height:40.1px}#flex>div{width:10px;min-height:5px}</style>
<div id=flex><div></div><div></div><div></div><div></div><div></div><div></div><div id=last></div></div>`, `
 const end=id=>document.getElementById(id).getBoundingClientRect().bottom;
 if(end("last")!==end("flex")||Number.isInteger(end("flex")))throw Error(end("last")+" "+end("flex"));
 `)
}

// What unset does to a property goes by whether it inherits.
func TestUnsetContainment(t *testing.T) {
	interopScript(t, `<!doctype html><div style="content-visibility:auto;contain:paint;container-type:size"><p style="content-visibility:unset;contain:unset;container-type:unset"><b style="content-visibility:inherit">`, `
 const s=getComputedStyle(document.querySelector("p")), got=[s.contentVisibility,s.contain,s.containerType].join();
 if(got!=="visible,none,normal")throw Error(got);
 `)
}

// What is below a heading with fractional margins still scrolls to the top.
func TestScrolledToWholePixel(t *testing.T) {
	interopScript(t, `<!doctype html><h1>Title</h1><p id=a>Text</p><div style="height:3000px">`, `
 const a=document.getElementById("a"); a.scrollIntoView();
 if(a.getBoundingClientRect().top!==0)throw Error(a.getBoundingClientRect().top);
 `)
}

// A row inside a row starts where scripts see its first item start.
func TestNestedRowPlace(t *testing.T) {
	interopScript(t, `<!doctype html><style>div{display:flex}</style><div><div style="width:20.4px"></div><div id=row><div id=a style="width:10.4px"></div><div id=b style="width:10px"></div></div></div>`, `
 const box=id=>document.getElementById(id).getBoundingClientRect();
 if(box("a").left!==box("row").left||Math.abs(box("a").right-box("b").left)>.02||Math.abs(box("b").right-box("row").right)>.02)throw Error([box("row").left,box("a").left,box("a").right,box("b").left,box("b").right,box("row").right]);
 `)
}

// Pages look at the shape of these to see what a browser can do.
func TestViewInterfaces(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><style media="screen">p { color: red } @media print { a { color: blue } }</style><p>x</p>`))
	err := runInline(t, []string{`
 const same = (got, want) => { if (got !== want) throw Error(JSON.stringify(got) + " is not " + JSON.stringify(want)); };
 const throws = f => { try { f(); } catch (e) { return same(e.name, "TypeError"); } throw Error("did not throw: " + f); };
 const p = document.querySelector("p"), text = p.firstChild, [sheet] = document.styleSheets, mql = matchMedia("print");
 same(String(mql), "[object MediaQueryList]");
 same(mql.media, "print");
 same(Object.keys(window).includes("MediaQueryList"), false);
 same(visualViewport instanceof VisualViewport, true);
 same(visualViewport.width, 390);
 same(visualViewport.onresize, null);
 same(innerWidth, 390);
 innerWidth = 5;
 same(innerWidth, 5);
 same(screen.width, 390);
 same(document.styleSheets, document.styleSheets);
 same(document.styleSheets.length, 1);
 same(Array.isArray(sheet.cssRules), false);
 same([...sheet.cssRules].length, 2);
 same(sheet.cssRules[1].cssRules.item(0).selectorText, "a");
 const {cssRules} = sheet;
 sheet.insertRule("b { color: green }", 0);
 same(cssRules.length, 3);
 same(cssRules[0].style instanceof CSSStyleDeclaration, true);
 same(String(p.style), "[object CSSStyleProperties]");
 same(String(getComputedStyle(p)), "[object CSSStyleProperties]");
 same(getComputedStyle(p) instanceof CSSStyleDeclaration, true);
 same("getBoundingClientRect" in text || "style" in text || "offsetParent" in document, false);
 for (const bad of [() => StyleSheet.prototype.href, () => Screen.prototype.width, () => HTMLElement.prototype.offsetWidth, () => cssRules.item(), () => p.style.getPropertyValue(), () => matchMedia(), () => new Screen()]) throws(bad);
 `}, doc, protocol.Window{Width: 390, Height: 600})
	if err != nil {
		t.Fatal(err)
	}
}
