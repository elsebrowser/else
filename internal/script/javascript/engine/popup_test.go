package engine

import (
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/script/protocol"
	"golang.org/x/net/html"
)

func runPopup(t *testing.T, script, check string, fetch protocol.Fetch) {
	t.Helper()
	root, err := html.Parse(strings.NewReader("<body>"))
	if err != nil {
		t.Fatal(err)
	}
	w := protocol.Window{URL: "https://example.org/", FetchLimit: 20, ImportLimit: 10}
	s, err := Start(t.Context(), protocol.Inline([]string{script}), root, w, func(err error) { t.Error(err) }, nil, fetch)
	if err != nil {
		t.Fatal(err)
	}
	if err = evaluate(t.Context(), &s.vm, "check.js", check); err != nil {
		t.Fatal(err)
	}
}

func TestPopupNavigation(t *testing.T) {
	runPopup(t, `
 const local="parent", p=open("?old"), blank=p.document;
 if(blank.URL!=="about:blank" || p.Array===Array) throw Error("initial document");
 let ok=false;
 function done(view){
   if(view!==p || p.document===blank || blank.defaultView || p.document.defaultView!==p || p.old ||
      p.Array===Array || p.opener!==window || local!=="parent" ||
      p.location.search!=="?new" || p.history.length!==1) throw Error("isolation");
   ok=true;
   p.close();
 }
 `, `if(!ok || !p.closed) throw Error(p.location.href)`, func(req protocol.FetchRequest) *content.FetchResponse {
		src := `<style>@view-transition{navigation:auto}</style><script>
 const local=location.search;
 if(local==="?old"){
   window.old=true;
   onload=()=>requestAnimationFrame(()=>requestAnimationFrame(()=>location.replace("?new")));
 }else onpagereveal=e=>e.viewTransition.ready.then(()=>opener.done(window));
 </script>`
		return &content.FetchResponse{Status: 200, URL: req.URL, Body: []byte(src)}
	})
}

func TestPopupClose(t *testing.T) {
	runPopup(t, `
 const cancelled=open("cancel");
 cancelled.setTimeout(()=>{throw Error("blank timer")},0);
 cancelled.close();
 const p=open("child"), frame=open("frame");
 `, `if(!frame.closed || !p.closed || !p.started) throw Error("child did not close")`, func(req protocol.FetchRequest) *content.FetchResponse {
		if req.URL == "https://example.org/frame" {
			return &content.FetchResponse{Status: 200, URL: req.URL, Body: []byte(`<script>
   requestAnimationFrame(()=>close());
   requestAnimationFrame(()=>{throw Error("second callback after close")});
   </script>`)}
		}
		if req.URL != "https://example.org/child" {
			t.Errorf("unexpected request %s", req.URL)
		}
		src := `<script>
 window.started=true;
 const fail=()=>{throw Error("closed task")};
 setInterval(fail,4);
 setTimeout(fail);
 requestAnimationFrame(fail);
 fetch("late").then(fail);
 location.assign("cancel");
 close();
 </script><script>throw Error("later script")</script>`
		return &content.FetchResponse{Status: 200, URL: req.URL, Body: []byte(src)}
	})
}

func TestPopupRestore(t *testing.T) {
	runPopup(t, `
 const p=open("/a");
 var original,returned=false;
 `, `if(!returned || !p.closed)throw Error("not restored")`, func(req protocol.FetchRequest) *content.FetchResponse {
		src := `<style>@view-transition{navigation:auto}</style><script>
 if(location.pathname==="/a"){
   const results=[];
   onpageswap=e=>{
     e.viewTransition.updateCallbackDone.then(()=>results.push("updated"));
     e.viewTransition.ready.catch(()=>results.push("skipped"));
     e.viewTransition.finished.then(()=>results.push("finished"));
   };
   onpageshow=e=>{
     if(e.persisted){
       if(document!==opener.original || results.join()!=="updated,skipped,finished") throw Error(results);
       opener.returned=true;
       history.forward();
     }else{
       opener.original=document;
       requestAnimationFrame(()=>location.assign("/b"));
     }
   };
 }else onpageshow=e=>e.persisted ? close() : history.back();
 </script>`
		return &content.FetchResponse{Status: 200, URL: req.URL, Body: []byte(src)}
	})
}

func TestPopupPolicies(t *testing.T) {
	runPopup(t, `
 if(open("/detached","_blank","noopener")!==null)throw Error("noopener");
 if(open("https://other.example/")!==null)throw Error("origin");
 const p=open("/dir/child"), redirected=open("/redirect");
 `, `if(!p.allowed || p.blocked || redirected.document.URL!=="about:blank") throw Error("policy")`, func(req protocol.FetchRequest) *content.FetchResponse {
		res := &content.FetchResponse{Status: 200, URL: req.URL}
		switch req.URL {
		case "https://example.org/redirect":
			res.URL = "https://other.example/"
			res.Body = []byte(`<script>throw Error("redirect")</script>`)
		case "https://example.org/detached":
			res.Body = []byte(`<script>if(opener!==null)throw Error("opener");close()</script>`)
		case "https://example.org/dir/child":
			res.Headers = [][2]string{{"Content-Security-Policy", "script-src 'self'; connect-src 'none'"}}
			res.Body = []byte(`<script>window.blocked=true</script><script src="child.js"></script>`)
		case "https://example.org/dir/child.js":
			res.Body = []byte(`window.allowed=true;fetch("blocked").catch(()=>{})`)
		default:
			t.Errorf("unexpected request %s", req.URL)
		}
		return res
	})
}

func TestPopupTextFragment(t *testing.T) {
	for _, hidden := range []string{"style='content-visibility:auto'", "hidden=until-found"} {
		for fragment, want := range map[string]string{"#:~:text=Second": "b:b", "#:~:text=first,second": "a:both", "#b:~:text=missing": "b:b"} {
			runPopup(t, `var got; open("/a`+fragment+`");`, `if(got!=="`+want+`") throw Error(got+", want `+want+`")`, func(req protocol.FetchRequest) *content.FetchResponse {
				src := `<body><div style="height:5000px"></div><div id=both><div ` + hidden + `><p id=a>first</p></div>
 <div style="height:5000px"></div><div ` + hidden + `><p id=b>second</p></div></div><div style="height:5000px"></div><script>
 onload=()=>requestAnimationFrame(()=>requestAnimationFrame(()=>{
   const seen=["a","b"].filter(id=>{const r=document.getElementById(id).getBoundingClientRect();return r.height&&r.top>=0&&r.top<innerHeight});
   opener.got=seen+":"+document.querySelector(":target")?.id;
   close();
 }));</script>`
				return &content.FetchResponse{Status: 200, URL: req.URL, Body: []byte(src)}
			})
		}
	}
}

func TestHiddenPageTransitions(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<!doctype html><body>"))
	s, err := Start(t.Context(), protocol.Inline([]string{`
 const events=[], turn=()=>new Promise(r=>setTimeout(r,0));
 document.addEventListener("visibilitychange",()=>events.push(document.visibilityState));
 (async()=>{
   const shown=document.startViewTransition(()=>events.push("updated"));
   shown.ready.catch(e=>events.push(e.name));
   elseDriver.show(false);
   await turn();
   await shown.finished;
   if(!document.hidden) throw Error("not hidden");
   const unseen=document.startViewTransition(()=>events.push("unseen"));
   await unseen.ready.catch(e=>events.push(e.name));
   await unseen.finished;
   elseDriver.show(true);
   events.push("done");
 })();`}), doc, protocol.Window{URL: "https://example.org/", Driver: true}, func(err error) { t.Error(err) }, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := "hidden,InvalidStateError,updated,InvalidStateError,unseen,visible,done"
	if err = evaluate(t.Context(), &s.vm, "check.js", `if(events.join()!=="`+want+`") throw Error(events)`); err != nil {
		t.Fatal(err)
	}
}

// The text that the page's own address quotes is marked for the painter.
func TestPageTextFragment(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<!doctype html><body><p id=a>first</p>"))
	s, err := Start(t.Context(), protocol.Inline([]string{"1"}), doc, protocol.Window{URL: "https://example.org/#:~:text=first"}, func(err error) { t.Error(err) }, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = evaluate(t.Context(), &s.vm, "check.js", `if(document.querySelector(":target")?.id!=="a") throw Error("no target")`); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Turn(t.Context(), protocol.Event{Tick: true}, nil); err != nil {
		t.Fatal(err)
	}
}
