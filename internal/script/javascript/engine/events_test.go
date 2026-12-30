package engine

import (
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/script/protocol"
	"golang.org/x/net/html"
)

func TestEventTarget(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<p></p>"))
	err := runInline(t, []string{`
 const target = new EventTarget(), controller = new AbortController();
 if (![window, document, document.body, controller.signal, matchMedia("screen")].every(t => t instanceof EventTarget))
    throw Error("EventTarget inheritance");
 const calls = [], event = new Event("ping", {cancelable:true});
 const listener = {handleEvent(e) { calls.push(e.eventPhase); }};
 target.addEventListener("ping", listener, true);
 target.addEventListener("ping", listener, {capture:true});
 target.addEventListener("ping", listener, {signal:controller.signal});
 target.addEventListener("ping", function(e) {
    if (this !== target || e.currentTarget !== target || e.composedPath()[0] !== target) throw Error("target");
    e.preventDefault();
    try { target.dispatchEvent(e); throw Error("nested dispatch"); }
    catch (err) { if (err.name !== "InvalidStateError") throw err; }
    calls.push("once");
 }, {once:true, passive:true});
 if (!target.dispatchEvent(event) || event.defaultPrevented) throw Error("passive");
 controller.abort();
 target.dispatchEvent(event);
 target.removeEventListener("ping", listener, true);
 target.dispatchEvent(event);
 if (calls.join() !== "2,2,once,2") throw Error(calls.join());
 const later = () => calls.push("later");
 target.addEventListener("change", () => {
    target.removeEventListener("change", later);
    target.addEventListener("change", later);
 }, {once:true});
 target.addEventListener("change", later);
 target.dispatchEvent(new Event("change"));
 target.dispatchEvent(new Event("change"));
 if (calls.join() !== "2,2,once,2,later") throw Error("snapshot");
 `}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestEventPropagation(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<main><p></p></main>"))
	err := runInline(t, []string{`
 const p = document.querySelector("p"), main = p.parentNode, calls = [];
 const event = new Event("ping", {bubbles:true, cancelable:true});
 const record = e => calls.push(e.currentTarget === window ? "window"+e.eventPhase : e.currentTarget.localName+e.eventPhase);
 for (const node of [window, main, p]) {
    node.addEventListener("ping", record, true);
    node.addEventListener("ping", record);
 }
 p.addEventListener("ping", e => {
    e.preventDefault();
    e.stopImmediatePropagation();
 }, {once:true});
 p.onping = () => calls.push("handler");
 if (p.dispatchEvent(event) || event.cancelBubble || event.currentTarget !== null ||
     event.eventPhase !== Event.NONE || event.composedPath().length) throw Error("cleanup");
 p.dispatchEvent(event);
 if (calls.join() !== "window1,main1,p2,p2,window1,main1,p2,p2,handler,main3,window3") throw Error(calls.join());
 const root = main.attachShadow({mode:"closed"}), inner = document.createElement("span");
 root.append(inner);
 inner.addEventListener("test", e => {
    const path = e.composedPath();
    if (path[0] !== inner || path[1] !== root || path[2] !== main || path.at(-1) !== window) throw Error("inside");
 });
 main.addEventListener("test", e => {
    if (e.target !== main || e.eventPhase !== Event.AT_TARGET || e.composedPath()[0] !== main) throw Error("outside");
    calls.push("host");
 });
 inner.dispatchEvent(new Event("test", {composed:true}));
 if (calls.at(-1) !== "host") throw Error("host");
 `}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
}

func TestEventActivationAndRelatedTarget(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<main></main><form><input type=checkbox><button>Go</button></form>`))
	err := runInline(t, []string{`
 const box=document.querySelector("input"), order=[];
 box.addEventListener("click",()=>order.push("a"));
 box.onclick=()=>order.push("old");
 box.addEventListener("click",()=>order.push("b"));
 box.onclick=e=>{order.push(box.checked);return false};
 box.onchange=()=>order.push("change");
 box.click();
 if(box.checked || order.join()!=="a,true,b")throw Error("cancel "+order.join());
 box.onclick=null;
 box.onclick=()=>{box.click();order.push("last")};
 box.click();
 if(!box.checked || order.join()!=="a,true,b,a,b,last,change")throw Error("order "+order.join());
 box.onclick=null;
 box.dispatchEvent(new MouseEvent("click",{bubbles:true,cancelable:true}));
 if(box.checked)throw Error("synthetic activation");
 const button=document.querySelector("button");
 let submitter;
 document.querySelector("form").onsubmit=e=>{submitter=e.submitter;e.preventDefault()};
 button.click();
 if(submitter!==button)throw Error("submitter");
 const host=document.querySelector("main"), root=host.attachShadow({mode:"closed"});
 const first=document.createElement("span"), second=document.createElement("span");
 root.append(first,second);
 const targets=[];
 host.addEventListener("mouseover",e=>targets.push(e.relatedTarget));
 first.dispatchEvent(new MouseEvent("mouseover",{bubbles:true,composed:true,relatedTarget:second}));
 first.dispatchEvent(new MouseEvent("mouseover",{bubbles:true,composed:true,relatedTarget:box}));
 if(targets.length!==1 || targets[0]!==box)throw Error("related target");
 let related;
 box.addEventListener("focusin",e=>related=e.relatedTarget);
 box.dispatchEvent(new FocusEvent("focusin",{relatedTarget:first}));
 if(related!==host)throw Error("exposed closed tree");
 `}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
}
