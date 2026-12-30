package engine

import (
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/script/protocol"
	"golang.org/x/net/html"
)

func TestNavigationEntries(t *testing.T) {
	interopScript(t, "<body>", `
 const initial=navigation.currentEntry;
 navigation.updateCurrentEntry({state:{x:1}});
 initial.getState().x=2;
 if(initial.getState().x!==1||history.state!==null) throw Error("state isolation");
 history.pushState(3,"","#one");
 const pushed=navigation.currentEntry;
 history.replaceState(4,"","#two");
 if(pushed.index!==-1||pushed.key!==navigation.currentEntry.key||!navigation.canGoBack)throw Error("replace");
 navigation.onnavigate=e=>e.intercept({handler:()=>document.body.id="done"});
 navigation.navigate("#three");
 if(document.body.id!=="done"||navigation.entries().length!==3) throw Error("intercept");
 `)
}

func TestNavigationLoadFragment(t *testing.T) {
	interopScript(t, "<body>", `
 const before=navigation.currentEntry;
 navigation.updateCurrentEntry({state:{x:1}});
 location.href="#during";
 const after=navigation.currentEntry;
 if(after.key!==before.key||after.id===before.id||before.index!==-1||after.getState().x!==1)throw Error("loading replace");
 addEventListener("load",()=>{
 location.hash="after";
 if(navigation.entries().length!==2 || navigation.currentEntry.getState().x!==1)throw Error("push");
 });
 `)
}

func TestNavigationTransitionLifecycle(t *testing.T) {
	interopScript(t, "<body>", `
 const entry=navigation.currentEntry;
 let seen=false;
 entry.ondispose=()=>{seen=navigation.transition?.from===entry && navigation.transition.navigationType==="replace"};
 navigation.onnavigate=e=>e.intercept();
 const replacement=navigation.navigate("?next",{history:"replace"});
 if(!seen||navigation.currentEntry.key!==entry.key) throw Error("replace transition");
 replacement.finished.then(()=>{
   if(navigation.transition)throw Error("still transitioning");
   const current=navigation.currentEntry;
   navigation.reload({state:7});
   if(navigation.currentEntry!==current || current.getState()!==7)throw Error("reload");
 });
 `)
}

func TestChildFrameRenderingOrder(t *testing.T) {
	interopScript(t, `<iframe width="200" srcdoc="<style>html{transition:color 1s}</style>"></iframe>`, `
 window.addEventListener("load",()=>{
 const frame=document.querySelector("iframe"), view=frame.contentWindow, root=view.document.documentElement;
 const events=[];
 view.addEventListener("resize",()=>events.push("resize"));
 view.matchMedia("(max-width:200px)").addEventListener("change",()=>events.push("media"));
 root.addEventListener("transitionrun",()=>events.push("transition"));
 frame.width=400;
 root.style.color="blue";
 view.getComputedStyle(root).color;
 view.requestAnimationFrame(function(){
   if(this!==view || events.join()!=="resize,media,transition") throw Error(events);
 });
 });
 `)
}

// The scheme of a frame's element reaches the pages in it, however deep, and
// follows every change to the element and to the page's meta element.
func TestFrameColorScheme(t *testing.T) {
	doc, err := html.Parse(strings.NewReader(`<meta id="meta" name="color-scheme"><iframe id="outer" srcdoc="<iframe></iframe>"></iframe>`))
	if err != nil {
		t.Fatal(err)
	}
	// An error in a listener does not stop the page, so it is left in the document.
	err = runInline(t, []string{`
 window.addEventListener("load",()=>{ try {
 const inner=outer.contentDocument.querySelector("iframe");
 inner.contentDocument.body.innerHTML="<style>@media (prefers-color-scheme:dark){p{color:rgb(1,2,3)}}</style><p>text";
 const view=inner.contentWindow, p=view.document.querySelector("p");
 const check=(dark,when)=>{
   if(view.matchMedia("(prefers-color-scheme:dark)").matches!==dark) throw Error(when+" media");
   if((view.getComputedStyle(p).color==="rgb(1, 2, 3)")!==dark) throw Error(when+" style");
 };
 check(false,"first");
 outer.style.colorScheme="dark"; check(true,"element");
 inner.style.colorScheme="light"; check(false,"inner element");
 inner.style.colorScheme=""; check(true,"inherited");
 outer.style.colorScheme=""; check(false,"unset");
 meta.content="dark"; check(true,"meta");
 if(!matchMedia("(prefers-color-scheme:dark)").matches) throw Error("page");
 meta.remove(); check(false,"no meta");
 const style=getComputedStyle(outer);
 if(!("color-adjust" in style) || style.colorAdjust!=="economy" || style.webkitPrintColorAdjust!=="economy") throw Error("color-adjust");
 document.body.id="done";
 } catch(e) { document.body.id=String(e); } });
 `}, doc, protocol.Window{URL: "https://example.org/", Base: "https://example.org/", Width: 800, Height: 600, Frames: 8})
	if err != nil {
		t.Fatal(err)
	}
	for n := range doc.Descendants() {
		if id, _ := state.Attr(n, "id"); n.Data == "body" && id != "done" {
			t.Errorf("stopped at %q", id)
		}
	}
}

func TestInitialAuxiliaryNavigation(t *testing.T) {
	interopScript(t, `<body>`, `
 const popup=window.open("about:blank#start");
 if(!popup || popup.opener!==window || popup.top!==popup || popup.document.defaultView!==popup) throw Error("initial window");
 if(popup.navigation.currentEntry!==null || popup.navigation.entries().length) throw Error("initial history");
 popup.navigation.oncurrententrychange=()=>{throw Error("initial entry changed")};
 popup.location.href="about:blank#end";
 if(popup.location.hash!=="#end" || location.hash) throw Error("hash");
 popup.close();
 if(!popup.closed || popup.document.defaultView) throw Error("close");
 `)
}

func TestScopedRegistryInAuxiliaryDocument(t *testing.T) {
	interopScript(t, `<body>`, `
 const view=open("about:blank"), doc=view.document;
 doc.open();
 doc.write("<!doctype html><div><template shadowrootmode=open shadowrootcustom");
 doc.write("elementregistry><x-child></x-child></template></div>");
 doc.close();
 const root=doc.querySelector("div").shadowRoot, child=root.firstElementChild;
 if(root.customElementRegistry!==null || child.customElementRegistry!==null) throw Error("deferred");
 const registry=new CustomElementRegistry();
 registry.initialize(root);
 class Child extends HTMLElement {}
 registry.define("x-child",Child);
 if(!(child instanceof Child) || child.customElementRegistry!==registry) throw Error("auxiliary upgrade");
 view.close();
 `)
}

func TestPageRevealBeforeFrame(t *testing.T) {
	interopScript(t, "<body>", `
 let revealed=false;
 addEventListener("pagereveal",e=>{
   if(revealed || !(e instanceof PageRevealEvent) || e.viewTransition!==null) throw Error("pagereveal");
   revealed=true;
 });
 requestAnimationFrame(()=>{if(!revealed)throw Error("missing reveal")});
 `)
}

// Frames and elements are named on the window as they come and go.
func TestWindowNames(t *testing.T) {
	interopScript(t, `<body><div id="held"></div>`, `
 if(length!==0 || typeof one!=="undefined")throw Error("named early");
 const box=document.createElement("div"), frame=document.createElement("iframe");
 frame.setAttribute("name","one");
 box.append(frame);
 document.body.append(box);
 if(length!==1 || window[0]!==frame.contentWindow || one!==frame.contentWindow)throw Error("missing frame");
 frame.setAttribute("name","two");
 if(typeof one!=="undefined" || two!==frame.contentWindow)throw Error("old name");
 box.remove();
 if(length!==0 || typeof two!=="undefined")throw Error("frame has gone");
 held.append(document.createElement("span"));
 if(held.childNodes.length!==1)throw Error("missing element");
 held.innerHTML="<iframe></iframe><iframe></iframe>";
 if(length!==2)throw Error("frames in markup");
 held.textContent="";
 if(length!==0)throw Error("frames cleared");
 `)
}

func TestBlankFrameCompatibilityMode(t *testing.T) {
	interopScript(t, "<!doctype html><iframe></iframe>", `
 const child=document.querySelector("iframe").contentDocument;
 if(document.compatMode!=="CSS1Compat" || child.compatMode!=="BackCompat") throw Error("document compatibility modes");
 `)
}

// Moving a frame into its own document takes it off the page.
func TestFramesInThemselves(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><iframe id=one></iframe><iframe id=two></iframe><iframe id=three></iframe>`))
	err := runInline(t, []string{`
 const [one, two, three] = document.querySelectorAll("iframe");
 const [first, second, third] = [one, two, three].map(f => f.contentDocument);
 first.body.append(one);
 second.body.append(three);
 third.body.append(two);
 for (const {body} of [first, second, third]) {
  body.scrollIntoView();
  body.getBoundingClientRect();
  getComputedStyle(body).color;
  body.append(document.createElement("script"));
 }
 if (document.querySelector("iframe")) throw Error("a frame is still on the page");
 `}, doc, protocol.Window{Width: 390, Height: 600, Frames: 8})
	if err != nil {
		t.Fatal(err)
	}
}
