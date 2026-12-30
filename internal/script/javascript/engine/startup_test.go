package engine

import (
	"net/url"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/css/selector"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/script/protocol"
	"golang.org/x/net/html"
)

func TestStartupXHR(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<p>start</p>"))
	scripts := protocol.Inline([]string{`
 const p=document.querySelector("p"), x=new XMLHttpRequest(), events=[];
 for(const attempt of [()=>x.open("PUT","/"),()=>x.open("GET","/",false),()=>x.send()]){
   try{attempt();throw Error("accepted")}catch(e){if(!(e instanceof DOMException))throw e}
 }
 x.open("GET","/cancel");
 x.onabort=()=>events.push("abort");
 x.send();
 x.abort();
 if(x.readyState!==x.UNSENT||x.status!==0)throw Error("abort");
 x.onreadystatechange=()=>events.push(x.readyState);
 x.addEventListener("loadstart",()=>events.push("start"));
 x.onprogress=e=>{if(e.loaded!==7)throw Error("progress");events.push("progress")};
 x.onload=()=>{
   if(x.status!==404||x.response.a!==1||x.getResponseHeader("X-Test")!=="ok"||
      x.getAllResponseHeaders()!=="x-test: ok\r\n"||x.responseURL!=="https://example.org/data")throw Error("response");
   events.push("load");
 };
 x.onloadend=()=>{p.textContent=events.join()};
 x.open("get","/data");
 x.responseType="json";
 x.send();
 const y=new XMLHttpRequest();
 y.open("HEAD","/empty");
 y.onload=()=>{if(y.responseText!==""||y.status!==200)throw Error("HEAD");p.id="head"};
 y.send();
 const z=new XMLHttpRequest();
 z.open("GET","/error");
 z.onerror=()=>{if(z.status!==0||z.responseURL!=="")throw Error("error");p.className="error"};
 z.send();
 const post=new XMLHttpRequest();
 post.withCredentials=true;
 post.open("POST","/post");
 post.setRequestHeader("Content-Type","text/x");
 post.send("sent");
 `})
	var calls []string
	err := RunDocument(t.Context(), scripts, doc, protocol.Window{FetchLimit: 5, URL: "https://example.org/"}, func(e error) { t.Error(e) }, func(q protocol.FetchRequest) *content.FetchResponse {
		calls = append(calls, q.Method+" "+q.URL)
		switch q.URL {
		case "/post":
			if string(q.Body) != "sent" || len(q.Headers) != 1 || q.Headers[0] != [2]string{"content-type", "text/x"} {
				t.Errorf("sent %q %v", q.Body, q.Headers)
			}
			return nil
		case "/empty":
			return &content.FetchResponse{Status: 200}
		case "/error":
			return nil
		}
		return &content.FetchResponse{URL: "https://example.org/data", Status: 404, Headers: [][2]string{{"X-Test", "ok"}}, Body: []byte(`{"a":1}`)}
	})
	if err != nil || strings.Join(calls, ",") != "GET /data,HEAD /empty,GET /error,POST /post" {
		t.Fatal(err, calls)
	}
	if got := selector.QueryAll(doc, "p")[0].FirstChild.Data; got != "abort,1,start,2,3,progress,4,load" || len(selector.QueryAll(doc, "p#head.error")) != 1 {
		t.Fatal(got)
	}
}

func TestWrittenScripts(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<body><script></script><p>old</p><script></script>"))
	scripts := []protocol.Script{
		{Element: 1, Code: `
 const order=[];
 document.write("<b>","one</b>");
 document.writeln("<i>two</i>");
 if(document.querySelector("b").nextSibling.localName!=="i")throw Error("write order");
 document.write('<script src="/a.js"><\/script><script>order.push(3)<\/script>');
 document.write('<script src="https://other.org/x.js"><\/script><script nomodule>order.push(9)<\/script>');
 document.write('<template><script>order.push(10)<\/script></template>');
 `},
		{Element: 2, Code: `document.querySelector("p").textContent=order.join();`},
	}
	calls := 0
	err := RunDocument(t.Context(), scripts, doc, protocol.Window{URL: "https://example.org/", ImportLimit: 8}, func(e error) { t.Error(e) }, func(q protocol.FetchRequest) *content.FetchResponse {
		calls++
		if q.URL == "https://other.org/x.js" {
			return nil
		}
		if !q.Classic || q.URL != "https://example.org/a.js" {
			t.Fatal(q)
		}
		return &content.FetchResponse{URL: q.URL, Status: 200, Body: []byte(`order.push(1);document.write("<script>order.push(2)</script>")`)}
	})
	if got := selector.QueryAll(doc, "p")[0].FirstChild.Data; err != nil || got != "1,2,3" || calls != 2 {
		t.Fatal(err, got, calls)
	}
}

func TestImportMap(t *testing.T) {
	base, _ := url.Parse("https://example.org/app/")
	var m importMap
	err := m.add(base, `{"imports":{"pkg/":"./dist/","pkg/sub/":"./inner/","pkg/a":"./exact.js","./old.js":"./new.js","no":null,"invalid":"bare"},"scopes":{"./admin/":{"pkg/a":"./private.js"}}}`)
	if err != nil {
		t.Fatal(err)
	}
	if err = m.add(base, `{"imports":{"pkg/a":"./other.js"}}`); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"pkg/a": "exact.js", "pkg/b": "dist/b", "pkg/sub/x": "inner/x", "./old.js": "new.js", "./local.js": "local.js"} {
		if got, err := m.resolve(base, name); err != nil || got != base.String()+want {
			t.Errorf("%s: %s, %v", name, got, err)
		}
	}
	if got, err := m.resolve(base.JoinPath("admin/main.js"), "pkg/a"); err != nil || got != base.String()+"private.js" {
		t.Fatal(got, err)
	}
	for _, name := range []string{"no", "invalid", "unknown", "pkg/../outside", "pkg/%2e%2e/outside"} {
		if got, err := m.resolve(base, name); err == nil {
			t.Errorf("%s resolved to %s", name, got)
		}
	}
}

func TestInlineErrorBeforeDeferredScript(t *testing.T) {
	for _, recoverable := range []bool{false, true} {
		doc, _ := html.Parse(strings.NewReader(`<script defer src="app.js"></script><script></script><p>pending</p>`))
		scripts := []protocol.Script{{Element: 2, Code: `window.app.localize()`}}
		if recoverable {
			scripts = append(scripts, protocol.Script{Element: 1, Name: "app.js", Code: `window.app={};document.querySelector("p").textContent="ready"`})
		}
		var warnings []error
		err := RunScripts(t.Context(), scripts, doc, protocol.Window{}, func(err error) { warnings = append(warnings, err) })
		if (err == nil) != recoverable || len(warnings) != 1 || !strings.Contains(warnings[0].Error(), "inline-1.js") {
			t.Fatal(err, warnings)
		}
		if recoverable && selector.QueryAll(doc, "p")[0].FirstChild.Data != "ready" {
			t.Fatal("deferred script did not run")
		}
	}
}

func TestInlineBodyScriptSeesParsedPrefix(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<body><main><p>one</p><script></script><p>two</p></main><footer></footer><script></script>"))
	scripts := []protocol.Script{
		{Element: 1, Code: `const main=document.querySelector("main");
 if(document.querySelector("footer") || main.querySelector("p:last-of-type").textContent!=="one") throw Error("future content");
 document.currentScript.remove();
 main.insertAdjacentHTML("beforeend","<b>added</b>");`},
		{Element: 2, Code: `if(!document.querySelector("footer") || main.textContent!=="oneaddedtwo") throw Error("parser did not resume");`},
	}
	if err := RunScripts(t.Context(), scripts, doc, protocol.Window{}, func(err error) { t.Error(err) }); err != nil {
		t.Fatal(err)
	}
}

func TestInlineBodyScriptUpgradesParsedHosts(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<body><script></script><template id="tpl">part</template><div><x-part></x-part></div><script></script>`))
	scripts := []protocol.Script{
		{Element: 1, Code: `let calls=0;
 customElements.define("x-part",class extends HTMLElement {
   constructor(){super();this.attachShadow({mode:"open"}).append(document.getElementById("tpl").content.cloneNode(true))}
   connectedCallback(){calls++}
 });`},
		{Element: 2, Code: `if(calls!==1 || document.querySelector("x-part").shadowRoot.textContent!=="part") throw Error("missing parsed host");`},
	}
	if err := RunScripts(t.Context(), scripts, doc, protocol.Window{}, func(err error) { t.Error(err) }); err != nil {
		t.Fatal(err)
	}
}

func TestInlineBodyScriptFindsNewIDs(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<body><p id="first"></p><script></script><p id="second"></p><script></script><p id="third"></p>`))
	scripts := []protocol.Script{
		{Element: 1, Code: `if(first.id!=="first" || typeof second!=="undefined") throw Error("ids of the first script");`},
		{Element: 2, Code: `if(second.id!=="second" || typeof third!=="undefined") throw Error("ids of the second script");
 setTimeout(()=>{ if(third.id!=="third") throw Error("ids after parsing"); });`},
	}
	if err := RunScripts(t.Context(), scripts, doc, protocol.Window{}, func(err error) { t.Error(err) }); err != nil {
		t.Fatal(err)
	}
}
