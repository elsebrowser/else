package engine

import (
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/css/selector"
	"github.com/elsebrowser/else/internal/script/protocol"

	"golang.org/x/net/html"
)

func TestWindow(t *testing.T) {
	for _, width := range []int{390, 1280} {
		err := runInline(t, []string{
			`if(self!==window||window.document!==document||document.location.pathname!=="/book/page") throw Error("window");
 if(navigator.platform!=="MacIntel")throw Error("platform");
 if(navigator.javaEnabled()!==false)throw Error("Java plug-in detection");
 if(navigator.language!=="en" || navigator.languages.length!==1 || navigator.languages[0]!==navigator.language ||
    !Object.isFrozen(navigator.languages) || navigator.languages!==navigator.languages ||
    navigator.hardwareConcurrency!==1 || navigator.vendor!=="")throw Error("navigator defaults");
 if(localStorage.getItem("theme")!==null)throw Error("leaked");
 localStorage.setItem("theme","light"); window.shared=innerWidth;`,
			`if(shared!==innerWidth || localStorage.getItem("theme")!=="light" || matchMedia("(min-width: 900px)").matches!==(innerWidth>=900))throw Error("viewport");`,
		}, nil, protocol.Window{URL: "https://example.invalid/book/page", Width: width})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestStartupPlatform(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<p>start</p>"))
	err := runInline(t, []string{`
 const result=[], p=document.querySelector("p");
 localStorage.a=1;
 localStorage.setItem("b",2);
 if(!(localStorage instanceof Storage)||localStorage.length!==2||localStorage.key(1)!=="b"||
     localStorage.getItem("a")!=="1"||localStorage.b!=="2"||Object.keys(localStorage).join()!=="a,b"||
     sessionStorage.length)throw Error("storage");
 delete localStorage.a;
 if(localStorage.length!==1||localStorage.key(1)!==null)throw Error("delete");
 const first={n:1};
 history.pushState(first,"","#one");
 first.n=4;
 history.pushState({n:2},"","#two");
 onpopstate=e=>result.push("pop"+e.state.n);
 onhashchange=e=>result.push("hash"+e.newURL.split("#")[1]);
 history.back();
 history.forward();
 const obj={v:"original"};
 onmessage=e=>{
    if(e.source!==window || e.origin!==location.origin)throw Error("source");
    result.push(e.data.v);
 };
 postMessage(obj,"https://elsewhere.invalid");
 postMessage(obj,location.origin);
 obj.v="changed";
 const channel=new MessageChannel();
 channel.port1.postMessage(1);
 channel.port1.postMessage(2);
 channel.port1.close();
 channel.port2.onmessage=e=>result.push("port"+e.data);
 const observer=new PerformanceObserver((list,self)=>{
    if(self!==observer || list.getEntriesByName("span")[0].duration!==5)throw Error("timing");
    result.push("measure");
 });
 performance.mark("begin",{startTime:2});
 performance.mark("end",{startTime:7});
 observer.observe({type:"measure"});
 performance.measure("span","begin","end");
 performance.clearMarks();
 if(performance.now()<0 || performance.getEntries().length!==2)throw Error("clock");
 const mo=new MutationObserver(()=>{throw Error("drained")});
 try{mo.observe(p,{childList:true,attributes:false,attributeOldValue:true});throw Error("options")}
 catch(e){if(!(e instanceof TypeError))throw e}
 mo.observe(p,{attributes:true});
 p.id="x";
 if(!(mo.takeRecords()[0] instanceof MutationRecord))throw Error("record");
 setTimeout(()=>setTimeout(()=>{
    if(history.length!==3 || location.hash!=="#two")throw Error("history");
    history.back();
    setTimeout(()=>{
        history.pushState({n:3},"","#three");
        if(history.length!==3)throw Error("forward entries");
        p.textContent=result.join();
    });
 }));
 `}, doc, protocol.Window{URL: "https://example.org/path"})
	if err != nil {
		t.Fatal(err)
	}
	if got := selector.QueryAll(doc, "p")[0].FirstChild.Data; got != "pop1,hashone,pop2,hashtwo,original,port1,measure,port2,pop1,hashone" {
		t.Fatal(got)
	}
}

func TestMediaQueryListeners(t *testing.T) {
	err := runInline(t, []string{`
 const query=matchMedia("(min-width: 400px)");
 if (!(query instanceof MediaQueryList) || query.matches || query.media !== "(min-width: 400px)" ||
     typeof mediaMatches !== "undefined") throw Error("media query");
 const log=[];
 function changed(e) { if(this!==query||e.target!==query) throw Error("receiver"); log.push("listener"); }
 query.addListener(changed);
 query.addEventListener("change",changed);
 query.onchange=()=>log.push("property");
 query.dispatchEvent(new Event("change"));
 query.removeListener(changed);
 query.dispatchEvent(new Event("change"));
 query.onchange=null;
 query.addListener(changed);
 query.removeEventListener("change",changed);
 query.dispatchEvent(new Event("change"));
 if(log.join()!=="listener,property,property")throw Error(log.join());
 `}, nil, protocol.Window{Width: 390})
	if err != nil {
		t.Fatal(err)
	}
}

func TestWindowIdentity(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<iframe name="inner"></iframe>`))
	err := runInline(t, []string{`
 const equal = (got, want) => { if (got !== want) throw Error(got + " is not " + want); };
 equal(navigator.onLine, true);
 equal(window.name, "");
 window.name = 5;
 equal(window.name, "5");
 equal(self.origin, "https://example.org");
 const view = document.querySelector("iframe").contentWindow;
 equal(view.name, "inner");
 equal(view.origin, origin);
 view.name = "other";
 equal(view.name + window.name, "other5");
 const popup = window.open("", "help");
 equal(popup.name, "help");
 equal(popup.origin, origin);
 popup.name = "more";
 equal(popup.name, "more");
 equal(window.open().name, "");
 `, `var name = "page", origin = 1; if (window.name !== "page" || window.origin !== 1) throw Error("replaced");`,
	}, doc, protocol.Window{URL: "https://example.org/"})
	if err != nil {
		t.Fatal(err)
	}
}
