package engine

import (
	"github.com/elsebrowser/else/internal/css/selector"
	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/script/protocol"
	"golang.org/x/net/html"
	"image/color"
	"strings"
	"testing"
)

func TestShadowComposition(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<x-card>Body<b slot="title">Title</b><i slot="other">hidden</i></x-card><h2>outside</h2>`))
	err := runInline(t, []string{`
 const host=document.querySelector("x-card"), title=host.querySelector("b");
 const root=host.attachShadow({mode:"open"});
 root.innerHTML='<style>:host{display:block}h2{color:red}</style><h2 id="inside"><slot name="title"></slot></h2><slot></slot><slot name="title">fallback</slot>';
 const slot=root.querySelector("slot");
 if (!(document instanceof Document)||!(root instanceof ShadowRoot)||!(root instanceof DocumentFragment)||root.host!==host||root!==host.shadowRoot||!slot.isConnected||slot.getRootNode()!==root||slot.getRootNode({composed:true})!==document)throw Error("root");
 if(document.querySelector("#inside")||root.querySelector("b")||host.children.length!==2)throw Error("leak");
 if(title.assignedSlot!==slot||slot.assignedElements()[0]!==title||slot.assignedNodes().length!==1)throw Error("assignment");
 const sheet=new CSSStyleSheet(); root.adoptedStyleSheets=[sheet];
 sheet.replaceSync("::slotted(b){color:blue}");
 let failed=false;try{root.append(host)}catch(e){failed=true}
 if(!failed)throw Error("cycle");
 const child=document.createElement('span');root.append(child)
 const closed=child.attachShadow({mode:"closed"});closed.innerHTML="<em>nested</em>"
 if(child.shadowRoot!==null||closed.mode!=="closed")throw Error("closed");
 `}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
	styles := style.Compute(doc)
	red, blue := color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}
	for q, want := range map[string]color.RGBA{"x-card h2": red, "x-card h2 b": blue, "x-card span em": {A: 255}, "body > h2": {A: 255}} {
		found := selector.QueryAll(doc, q)
		if len(found) != 1 || styles[found[0]].Colour != want {
			var b strings.Builder
			html.Render(&b, doc)
			t.Fatal(q, b.String())
		}
	}
	var text strings.Builder
	for n := range doc.Descendants() {
		if n.Type == html.TextNode && n.Parent.Data != "style" && n.Parent.Data != "i" {
			text.WriteString(n.Data)
		}
	}
	if text.String() != "TitleBodyfallbacknestedoutside" {
		t.Fatal(text.String())
	}
}

func TestModuleComponentStartup(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<x-card title="hello"></x-card>`))
	scripts := []protocol.Script{{Module: true, Code: `
 const host=document.querySelector("x-card");
 const changes=[];
 const observer=new MutationObserver(records=>changes.push(...records));
 observer.observe(host,{subtree:true,childList:true});
 customElements.whenDefined("x-card").then(ctor=>{
   if(ctor!==Card||changes.length)throw Error("definition or boundary");
   const text=document.createTextNode("before");
   const watcher=new MutationObserver(records=>{
     if(records[0].oldValue!=="before")throw Error("old data");
     host.shadowRoot.querySelector("b").textContent=text.data;
     watcher.disconnect();
   });
   watcher.observe(text,{characterDataOldValue:true});
   text.data="after";
 });
 class Card extends HTMLElement {
   static get observedAttributes(){return ["title"]}
   attributeChangedCallback(name,old,value){this.label=value}
   connectedCallback(){
      const root=this.attachShadow({mode:"open"});
      root.innerHTML="<b>"+this.label+"</b>";
      host.addEventListener("changed",e=>host.setAttribute("result",e.detail));
      requestAnimationFrame(()=>root.firstChild.dispatchEvent(new CustomEvent("changed",{
          composed:true,bubbles:true,detail:root.firstChild.textContent
      })));
   }
 }
 customElements.define("x-card",Card);
 `}}
	err := RunScripts(t.Context(), scripts, doc, protocol.Window{}, func(err error) { t.Error(err) })
	if err != nil || len(selector.QueryAll(doc, `x-card[result="after"] b`)) != 1 {
		t.Fatal("missing startup update", err)
	}
}

func TestStartupCallbacks(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<div style='width:70px;height:50px'></div>"))
	err := runInline(t, []string{`
 const el=document.querySelector("div");
 const bytes=new Uint8Array(16);
 if(crypto.getRandomValues(bytes)!==bytes||!/^.{8}-.{4}-4...-[89ab]...-.{12}$/.test(crypto.randomUUID()))throw Error("random");
 const id=requestAnimationFrame(()=>{throw Error("cancelled")});cancelAnimationFrame(id);
 const resize=new ResizeObserver(([entry])=>{
   if(entry.target!==el||entry.contentRect.width!==70)throw Error("resize");
   el.id="seen";resize.disconnect();
 });
 resize.observe(el);
 `}, doc, protocol.Window{})
	if err != nil || len(selector.QueryAll(doc, "#seen")) != 1 {
		t.Fatal("resize callback missing", err)
	}
}

// A script sees the styles of a shadow tree as soon as it makes one, and an
// element inside it only through its host.
func TestShadowStylesDuringScripts(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><style>
 .on x-card::part(label){color:rgb(1,2,3)} x-card{color:rgb(9,9,9)}
 </style><main><x-card><b>light</b></x-card></main>
 <div id="declared"><template shadowrootmode="open"><style>:host{color:rgb(7,8,9)}</style><i></i><slot></slot></template></div>`))
	err := runInline(t, []string{`
 const is = (el, want) => { const got = getComputedStyle(el).color; if (got !== want) throw Error(want + " expected, got " + got); };
 const main = document.querySelector("main"), host = main.firstChild;
 const root = host.attachShadow({mode:"open"});
 root.innerHTML = '<style>:host{color:rgb(1,1,1)} :host-context(.on) i{color:rgb(4,5,6)} ::slotted(b){color:rgb(6,6,6)} p{color:rgb(2,2,2)} p[clickable]{color:rgb(1,2,8)}</style><p part="label">x</p><i>y</i><slot></slot>';
 const p = root.querySelector("p"), i = root.querySelector("i");
 is(host, "rgb(9, 9, 9)"); is(p, "rgb(2, 2, 2)"); is(i, "rgb(9, 9, 9)"); is(host.firstChild, "rgb(6, 6, 6)");
 p.setAttribute("clickable", "");
 is(p, "rgb(1, 2, 8)");
 p.removeAttribute("clickable");
 is(p, "rgb(2, 2, 2)");
 const observer = new MutationObserver(() => {});
 observer.observe(p, {attributes:true});
 p.setAttribute("style", "color:red;width:42px");
 is(p, "rgb(255, 0, 0)");
 if (p.offsetWidth !== 42) throw Error("shadow width");
 p.setAttribute("style", "color:red;width:42px");
 if (observer.takeRecords().length !== 2) throw Error("identical style write");
 p.removeAttribute("style");
 is(p, "rgb(2, 2, 2)");
 if (p.offsetWidth === 42) throw Error("stale shadow width");
 main.className = "on";
 is(p, "rgb(1, 2, 3)"); is(i, "rgb(4, 5, 6)");
 p.className = "late"; root.querySelector("style").textContent += ".late{color:rgb(3,3,3)!important}";
 is(p, "rgb(3, 3, 3)");
 const declared = document.getElementById("declared");
 if (declared.children.length || declared.shadowRoot?.host !== declared) throw Error("declared root");
 is(declared.shadowRoot.querySelector("i"), "rgb(7, 8, 9)");
 const targets = [];
 document.addEventListener("ping", e => targets.push(e.target)); root.addEventListener("ping", e => targets.push(e.target));
 p.dispatchEvent(new Event("ping", {bubbles:true, composed:true}));
 if (targets[0] !== p || targets[1] !== host || targets.length !== 2) throw Error("event targets");
 `}, doc, protocol.Window{Width: 400, Height: 400})
	if err != nil {
		t.Fatal(err)
	}
}

func TestDeclaredByScript(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!DOCTYPE html><style>#m{display:list-item} #m::marker{color:rgb(1,2,3)}</style><div id="a"></div><p id="m">x</p><section><style>@scope{:scope{color:rgb(4,5,6)}}</style></section>`))
	err := runInline(t, []string{`
 const is = (got, want) => { if (got !== want) throw Error(want + " expected, got " + got); };
 const a = document.getElementById("a"), section = document.querySelector("section");
 a.setHTMLUnsafe('<div><template shadowrootmode="open"><style>:host{color:rgb(7,8,9)}</style></template></div>');
 is(getComputedStyle(a.firstChild).color, "rgb(7, 8, 9)");
 a.firstChild.shadowRoot.setHTMLUnsafe("<style>:host{color:rgb(9,9,9)}</style>");
 is(getComputedStyle(a.firstChild).color, "rgb(9, 9, 9)");
 is(getComputedStyle(document.getElementById("m"), "::marker").color, "rgb(1, 2, 3)");
 section.attachShadow({mode:"open"}); // its style has no slot
 is(getComputedStyle(section).color, "rgb(4, 5, 6)");
 a.firstChild.shadowRoot.innerHTML = "<x-late></x-late>";
 let joined = 0;
 customElements.define("x-late", class extends HTMLElement { connectedCallback() { joined++; } });
 is(joined, 1);
 const sheet = new CSSStyleSheet();
 sheet.replaceSync("@scope { :scope > html { width: 77px } :scope { height: 5px } }");
 document.adoptedStyleSheets = [sheet];
 is(getComputedStyle(document.documentElement).width, "77px");
 `}, doc, protocol.Window{Width: 400, Height: 400})
	if err != nil {
		t.Fatal(err)
	}
}
