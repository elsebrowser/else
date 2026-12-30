package engine

import (
	"reflect"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/css/selector"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/script/protocol"

	"golang.org/x/net/html"
)

func TestFetchPromises(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<p>start</p>"))
	var calls []string
	fetch := func(q protocol.FetchRequest) *content.FetchResponse {
		calls = append(calls, q.Method+" "+q.URL)
		switch q.URL {
		case "bad":
			return nil
		case "json":
			return &content.FetchResponse{Status: 200, Body: []byte(`{"value":"done"}`)}
		default:
			return &content.FetchResponse{Status: 404, StatusText: "Not Found", URL: "https://example.invalid/text", Body: []byte("missing")}
		}
	}
	scripts := protocol.Inline([]string{`
 const p=document.querySelector("p");
 (async()=>{
   const r=await fetch("text");
   if(!(r instanceof Response)||r.ok||r.status!==404||r.statusText!=="Not Found"||r.url!=="https://example.invalid/text"||r.bodyUsed) return;
   if(await r.text()!=="missing"||!r.bodyUsed) return;
   try{await r.json();return}catch(e){if(!(e instanceof TypeError))return}
   const h=await fetch("text",{method:"head"});
   if(await h.text()!==""||h.bodyUsed)return;
   try{await fetch("bad");return}catch(e){if(!(e instanceof TypeError))return}
   try{await fetch("ignored",{method:"TRACE"});return}catch(e){}
   const data=await fetch("json").then(r=>r.json());
   try{await fetch("over");return}catch(e){}
   p.textContent+=data.value;
 })();
 p.textContent="sync-";
 `})
	if err := RunDocument(t.Context(), scripts, doc, protocol.Window{FetchLimit: 4}, func(err error) { t.Error(err) }, fetch); err != nil {
		t.Fatal(err)
	}
	if got := selector.QueryAll(doc, "p")[0].FirstChild.Data; got != "sync-done" || strings.Join(calls, ",") != "GET text,HEAD text,GET bad,GET json" {
		t.Fatal(got, calls)
	}
}

func TestFetchConstructorsWithoutNetwork(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<p>start</p>"))
	err := runInline(t, []string{`
 (async () => {
    const h = new Headers([["Z", " one "], ["a","0"], ["z","two"]]);
    if (h.get("Z") !== "one, two" || [...h.keys()].join() !== "a,z") throw Error("normalize");
    h.set("A", "new");
    h.delete("z");
    h.append("Set-Cookie","a=1");
    h.append("set-cookie","b=2");
    const seen = [];
    h.forEach((v,k,obj) => { if (obj === h) seen.push(k+"="+v); });
    if (seen.join() !== "a=new,set-cookie=a=1,set-cookie=b=2" || h.getSetCookie().length !== 2) throw Error(seen.join());
    for (const invalid of [() => h.get("bad name"), () => h.set("x","a\nb"), () => new Headers([["bad"]]),
        () => new Request("/", {body:"x"}), () => new Response("x",{status:204})]) {
        try { invalid(); throw Error("accepted invalid input"); } catch(e) { if (!(e instanceof TypeError)) throw e; }
    }
    const c = new AbortController();
    const req = new Request("data", {method:"post", headers:{X:"1"}, body:"123", signal:c.signal});
    const copy = req.clone();
    c.abort("stop");
    copy.headers.delete("x");
    if (copy.signal.reason !== "stop" || copy.signal === req.signal || copy.method !== "POST" ||
        req.url !== "https://example.org/path/data" || !req.headers.has("x") ||
        await copy.json() !== 123 || req.bodyUsed || await req.text() !== "123") throw Error("request clone");
    const r = new Response("test", {headers:h, status:201, statusText:"Created"});
    const other = r.clone();
    other.headers.set("a","copy");
    if (r.headers.get("a") !== "new" || other.status !== 201 || other.statusText !== "Created" ||
        await other.text() !== "test" || r.bodyUsed || await r.text() !== "test") throw Error("response clone");
    for (const used of [req,r]) {
        try { used.clone(); throw Error("cloned used body"); } catch(e) { if (!(e instanceof TypeError)) throw e; }
    }
    document.querySelector("p").textContent = "done";
 })();
 `}, doc, protocol.Window{URL: "https://example.org/path/"})
	if err != nil || selector.QueryAll(doc, "p")[0].FirstChild.Data != "done" {
		t.Fatal("constructor checks incomplete", err)
	}
}

func TestFetchRequestClone(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<p>start</p>"))
	scripts := protocol.Inline([]string{`
 (async () => {
    const c = new AbortController();
    const pending = fetch(new Request("/cancel", {signal:c.signal}));
    c.abort("stop");
    try { await pending; return; } catch(e) { if (e !== "stop") throw e; }
    for (const init of [{method:"TRACE",body:"x"}, {redirect:"error"}]) {
        try { await fetch(new Request("/blocked",init)); return; } catch(e) { if (!(e instanceof TypeError)) throw e; }
    }
    const request = new Request("/data");
    if (request.url !== "https://example.org/data") return;
    const r = await fetch(request), copy = r.clone();
    if (copy.url !== request.url || copy.status !== 200 || !(copy.headers instanceof Headers) ||
        await copy.text() !== "42" || r.bodyUsed || await r.json() !== 42) return;
    try { r.clone(); return; } catch(e) { if (!(e instanceof TypeError)) throw e; }
    try { copy.headers.set("x","1"); return; } catch(e) { if (!(e instanceof TypeError)) throw e; }
    for (const body of ["é", new Uint8Array([195,169]), new Blob(["é"])])
        await fetch("/post", {method:"POST", body, headers:{"X-Own":"1","Content-Type":"text/x"}, credentials:"include"});
    const sent = new Request("/post", {method:"POST", body:"é", headers:{"X-Own":"1","Content-Type":"text/x"}});
    await fetch(sent);
    if (!sent.bodyUsed) return;
    const head = await fetch(request,{method:"HEAD"});
    if (await head.clone().text() !== "" || head.bodyUsed) return;
    document.querySelector("p").textContent = "done";
 })();
 `})
	var calls []string
	err := RunDocument(t.Context(), scripts, doc, protocol.Window{URL: "https://example.org/", FetchLimit: 7}, func(err error) { t.Error(err) }, func(q protocol.FetchRequest) *content.FetchResponse {
		if q.Method == "POST" {
			if string(q.Body) != "é" || !reflect.DeepEqual(q.Headers, [][2]string{{"content-type", "text/x"}, {"x-own", "1"}}) {
				t.Errorf("sent %q %v", q.Body, q.Headers)
			}
			return &content.FetchResponse{URL: q.URL, Status: 200}
		}
		calls = append(calls, q.Method+" "+q.URL)
		return &content.FetchResponse{URL: q.URL, Status: 200, Body: []byte("42")}
	})
	if err != nil || selector.QueryAll(doc, "p")[0].FirstChild.Data != "done" || strings.Join(calls, ",") != "GET https://example.org/data,HEAD https://example.org/data" {
		t.Fatal(err, calls)
	}
}

func TestFetchBinaryAndForms(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<form><input name=x value=one><input name=x value=two><input type=checkbox checked name=y><input disabled name=z></form><p>start</p>`))
	scripts := protocol.Inline([]string{`
 (async () => {
    const r = await fetch("/bytes"), clone = r.clone(), blob = await r.blob();
    if (r.type !== "basic" || clone.headers.get("x-test") !== "one, two" ||
        blob.type !== "application/octet-stream" || blob.size !== 6) throw Error("headers");
    const bytes = await clone.bytes();
    if (bytes.join() !== "239,187,191,255,0,65") throw Error("binary fetch");
    bytes.fill(0);
    if (await blob.text() !== "\ufffd\0A" || (await blob.slice(-2).bytes()).join() !== "0,65") throw Error("blob copy");
    try { await clone.arrayBuffer(); throw Error("second read"); } catch (e) { if (!(e instanceof TypeError)) throw e; }
    const form = document.querySelector("form");
    form.addEventListener("formdata", e => e.formData.append("extra", "λ"));
    const entries = new FormData(form);
    if (entries.getAll("x").join() !== "one,two" || entries.get("y") !== "on" || entries.has("z")) throw Error("controls");
    entries.append("file", blob, "data.bin");
    const request = new Request("/post", {method:"POST", body:entries});
    entries.delete("file");
    const parsed = await request.clone().formData();
    if (request.bodyUsed || parsed.get("extra") !== "λ" || parsed.getAll("x").join() !== "one,two") throw Error("multipart");
    const file = parsed.get("file");
    if (!(file instanceof File) || file.name !== "data.bin" || (await file.bytes())[3] !== 255) throw Error("file");
    const params = await new Response(new URLSearchParams("x=a+b&x=c")).formData();
    if (params.getAll("x").join() !== "a b,c") throw Error("urlencoded");
    const view = new Uint8Array([9,8,7]), response = new Response(view.subarray(1));
    view.fill(0);
    if ((await response.bytes()).join() !== "8,7") throw Error("snapshot");
    document.querySelector("p").textContent = "done";
 })();
 `})
	err := RunDocument(t.Context(), scripts, doc, protocol.Window{URL: "https://example.org/", FetchLimit: 1}, func(err error) { t.Error(err) }, func(q protocol.FetchRequest) *content.FetchResponse {
		return &content.FetchResponse{Status: 200, Headers: [][2]string{{"Content-Type", "application/octet-stream"}, {"X-Test", "one"}, {"X-Test", "two"}}, Body: []byte{239, 187, 191, 255, 0, 65}}
	})
	if err != nil || selector.QueryAll(doc, "p")[0].FirstChild.Data != "done" {
		t.Fatal("binary and form checks incomplete", err)
	}
}

func TestFrameClassicScripts(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<iframe src="/one"></iframe><iframe src="/blocked"></iframe><iframe sandbox="allow-same-origin" src="/sandbox"></iframe><iframe src="https://challenges.cloudflare.com/frame"></iframe>`))
	scripts := protocol.Inline([]string{`
        addEventListener("load", () => {
            const [one,blocked,sandbox,challenge]=document.querySelectorAll("iframe");
            if (challenge.contentDocument || challenge.contentWindow?.document) throw Error("foreign frame exposed to parent");
            if (one.contentWindow.dialog === one.contentDocument.querySelector("dialog") &&
                one.contentWindow.dialog.open && !window.dialog &&
                !blocked.contentWindow.dialog && !sandbox.contentWindow.dialog) document.body.id="done";
        });
    `})
	err := RunDocument(t.Context(), scripts, doc, protocol.Window{URL: "https://example.org/", Base: "https://example.org/", FetchLimit: 4}, func(err error) { t.Error(err) }, func(q protocol.FetchRequest) *content.FetchResponse {
		res := &content.FetchResponse{Status: 200, URL: q.URL, Body: []byte(`<dialog></dialog><script>window.dialog=document.querySelector("dialog");dialog.showModal()</script>`)}
		if strings.HasSuffix(q.URL, "/blocked") {
			res.Headers = [][2]string{{"Content-Security-Policy", "script-src 'none'"}}
		}
		return res
	})
	if err != nil || len(selector.QueryAll(doc, "body#done")) != 1 {
		t.Fatalf("frame globals or script policy incorrect: %v", err)
	}
}

func TestChildNavigationHistory(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<iframe src="/one"></iframe>`))
	scripts := protocol.Inline([]string{`
 addEventListener("load",async()=>{
  const f=document.querySelector("iframe"),original=f.contentWindow.navigation;
  let swap;
  f.contentWindow.addEventListener("pageswap",e=>{swap=e});
  original.updateCurrentEntry({state:42});
  const next=await original.navigate("/two").finished;
  if(!(swap instanceof PageSwapEvent) || swap.activation.navigationType!=="push" ||
     swap.activation.from.getState()!==42 || swap.activation.entry.url!==next.url || swap.viewTransition!==null) return;
  const child=f.contentWindow.navigation;
  if(child===original || child.currentEntry!==next || child.entries()[0].sameDocument || child.entries()[0].getState()!==42) return;
  if(child.activation.entry!==next || child.activation.from!==child.entries()[0] || child.activation.navigationType!=="push") return;
  const back=await child.back().finished;
  const activation=f.contentWindow.navigation.activation;
  if(activation.entry!==back || activation.from.url!==next.url || activation.navigationType!=="traverse") return;
  if(back.getState()===42 && back.index===0 && navigation.entries().length===1) document.body.id="done";
 });
 `})
	err := RunDocument(t.Context(), scripts, doc, protocol.Window{URL: "https://example.org/", Base: "https://example.org/", FetchLimit: 4}, func(err error) { t.Error(err) }, func(q protocol.FetchRequest) *content.FetchResponse {
		return &content.FetchResponse{Status: 200, URL: q.URL, Body: []byte("<p>child</p>")}
	})
	if err != nil || len(selector.QueryAll(doc, "body#done")) != 1 {
		t.Fatalf("frame navigation did not restore state: %v", err)
	}
}

func TestChildHistoryPrunesForwardEntries(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<iframe src="/child"></iframe>`))
	scripts := protocol.Inline([]string{`
 addEventListener("load",async()=>{
  const child=document.querySelector("iframe").contentWindow.navigation;
  await child.navigate("#start").finished;
  const top=await navigation.navigate("#away").finished;
  let disposed=false;
  top.ondispose=()=>disposed=true;
  await child.back().finished;
  if(navigation.currentEntry.index!==0 || !navigation.canGoForward || disposed) return;
  await child.navigate("#fork").finished;
  if(disposed && top.index===-1 && !navigation.canGoForward) document.body.id="done";
 });
 `})
	err := RunDocument(t.Context(), scripts, doc, protocol.Window{URL: "https://example.org/", Base: "https://example.org/", FetchLimit: 1, Frames: 8}, func(err error) { t.Error(err) }, func(q protocol.FetchRequest) *content.FetchResponse {
		return &content.FetchResponse{Status: 200, URL: q.URL, Body: []byte("<p>child</p>")}
	})
	if err != nil || len(selector.QueryAll(doc, "body#done")) != 1 {
		t.Fatalf("joint history did not prune forward entries: %v", err)
	}
}

func TestDynamicStylesheetFetch(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<body><p>test</p>"))
	scripts := protocol.Inline([]string{`
 const link=document.createElement("link");
 link.rel="stylesheet";
 link.href="/theme.css";
 link.addEventListener("load",()=>{
   const p=document.querySelector("p");
   if (link.sheet.cssRules.length!==1 || getComputedStyle(p).color!=="rgb(255, 0, 0)") throw Error("unapplied");
   if(performance.getEntriesByName(link.href,"resource").length!==1)throw Error("timing");
   link.remove();
   if(getComputedStyle(p).color==="rgb(255, 0, 0)")throw Error("stale style");
   p.id="done";
 });
 document.head.append(link);
 `})
	err := RunDocument(t.Context(), scripts, doc, protocol.Window{URL: "https://example.org/", Base: "https://example.org/", FetchLimit: 3}, func(err error) { t.Error(err) }, func(q protocol.FetchRequest) *content.FetchResponse {
		if q.URL != "https://example.org/theme.css" {
			t.Errorf("unexpected URL %s", q.URL)
		}
		return &content.FetchResponse{URL: q.URL, Status: 200, Body: []byte("p {color:red}")}
	})
	if err != nil || len(selector.QueryAll(doc, "#done")) != 1 {
		t.Fatalf("sheet load: %v", err)
	}
}

func TestFragmentSheetLoad(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<body><template><div><style>p {color:red}</style></div></template><p>text</p>"))
	scripts := protocol.Inline([]string{`
 const copy=document.querySelector("template").content.cloneNode(true);
 copy.querySelector("style").addEventListener("load",()=>{
   const p=document.querySelector("p");
   if(getComputedStyle(p).color==="rgb(255, 0, 0)") p.id="done";
 });
 document.body.append(copy);
 `})
	err := RunDocument(t.Context(), scripts, doc, protocol.Window{URL: "https://example.org/"}, func(err error) { t.Error(err) }, nil)
	if err != nil || len(selector.QueryAll(doc, "#done")) != 1 {
		t.Fatalf("fragment sheet load: %v", err)
	}
}

func TestStreamUpload(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<p></p>"))
	scripts := protocol.Inline([]string{`
 const stream=new ReadableStream({start(c){c.enqueue(new Uint8Array([1]));c.enqueue(new Uint8Array([2]));c.close()}});
 const request=new Request("/upload",{method:"PATCH",body:stream,duplex:"half"});
 fetch(request).then(async response=>{
   if(request.bodyUsed && await response.text()==="ok") document.querySelector("p").textContent="done";
 });
 `})
	fetch := func(q protocol.FetchRequest) *content.FetchResponse {
		if q.Method != "PATCH" || string(q.Body) != "\x01\x02" {
			t.Errorf("%+v", q)
		}
		return &content.FetchResponse{Status: 200, Body: []byte("ok")}
	}
	if err := RunDocument(t.Context(), scripts, doc, protocol.Window{URL: "https://example.org/", FetchLimit: 1}, func(err error) { t.Error(err) }, fetch); err != nil {
		t.Fatal(err)
	}
	if p := selector.QueryAll(doc, "p")[0]; p.FirstChild == nil || p.FirstChild.Data != "done" {
		t.Fatal("upload incomplete")
	}
}

func TestFrameTransition(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<iframe src="/one"></iframe>`))
	scripts := protocol.Inline([]string{`
 addEventListener("load",async()=>{
 const frame=document.querySelector("iframe");
 let outbound;
 frame.contentWindow.onpageswap=e=>{outbound=e.viewTransition};
 await frame.contentWindow.navigation.navigate("/two").finished;
 frame.contentWindow.onpagereveal=e=>{
 if(outbound?.types.has("slide") && e.viewTransition?.types.has("slide") && !e.viewTransition.types.has("old")) document.body.id="done";
 };
 });
 `})
	err := RunDocument(t.Context(), scripts, doc, protocol.Window{URL: "https://example.org/", Base: "https://example.org/", FetchLimit: 4, Frames: 8}, func(err error) { t.Error(err) }, func(q protocol.FetchRequest) *content.FetchResponse {
		return &content.FetchResponse{Status: 200, URL: q.URL, Body: []byte("<style>@view-transition { types: old } @view-transition {navigation:auto; types: slide}</style><p>child</p>")}
	})
	if err != nil || len(selector.QueryAll(doc, "body#done")) != 1 {
		t.Fatal("missing transition", err)
	}
}

func TestRestoreFrameHistory(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<iframe src="/one"></iframe>`))
	scripts := protocol.Inline([]string{`
 addEventListener("load",async()=>{
 const frame=document.querySelector("iframe"), view=frame.contentWindow, nav=view.navigation;
 const first=nav.currentEntry, events=[];
 await nav.navigate("#next").finished;
 await nav.back().finished;
 const removed=nav.entries()[1];
 removed.ondispose=()=>events.push("dispose");
 view.onpageshow=e=>{if(e.persisted)events.push("show")};
 await nav.navigate("/two").finished;
 await frame.contentWindow.navigation.back().finished;
 if(frame.contentWindow===view && nav.currentEntry===first && nav.entries().length===2 && nav.entries()[1]!==removed &&
 events.join()==="show,dispose") document.body.id="done";
 });
 `})
	err := RunDocument(t.Context(), scripts, doc, protocol.Window{URL: "https://example.org/", Base: "https://example.org/", FetchLimit: 4, Frames: 8}, func(err error) { t.Error(err) }, func(q protocol.FetchRequest) *content.FetchResponse {
		return &content.FetchResponse{Status: 200, URL: q.URL, Body: []byte("<p>child</p>")}
	})
	if err != nil || len(selector.QueryAll(doc, "body#done")) != 1 {
		t.Fatal("history restoration", err)
	}
}

func TestMediaRequestState(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<body><audio></audio></body>"))
	scripts := protocol.Inline([]string{`
 const audio=document.querySelector("audio");
 audio.oncanplay=()=>{audio.currentTime=1};
 audio.onseeking=()=>{if (!audio.matches(":seeking")) throw Error("seek state")};
 audio.onseeked=()=>{if(!audio.seeking && audio.readyState>=3) document.body.id="ready"};
 audio.src="/sound.wav";
 `})
	err := RunDocument(t.Context(), scripts, doc, protocol.Window{URL: "https://example.org/", Base: "https://example.org/", FetchLimit: 2, Frames: 8}, func(err error) { t.Error(err) }, func(q protocol.FetchRequest) *content.FetchResponse {
		body := make([]byte, 48)
		copy(body, "RIFF(.  WAVE")
		return &content.FetchResponse{Status: 206, URL: q.URL, Body: body}
	})
	if err != nil || len(selector.QueryAll(doc, "body#ready")) != 1 {
		t.Fatal("media lifecycle", err)
	}
}

func TestMediaRangeResume(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<body><audio></audio></body>"))
	scripts := protocol.Inline([]string{`
 const audio=document.querySelector("audio");
 audio.onwaiting=()=>{
   if (!audio.matches(":buffering") || audio.readyState!==1) throw Error("expected metadata and buffering");
   fetch("/resume",{method:"POST"});
 };
 audio.src="/sound.wav";
 audio.play().then(()=>{
   if (audio.matches(":stalled,:buffering") || audio.readyState!==3) throw Error("still waiting");
   document.body.id="ready";
 });
 `})
	err := RunDocument(t.Context(), scripts, doc, protocol.Window{URL: "https://example.org/", Base: "https://example.org/", FetchLimit: 3, Frames: 8}, func(err error) { t.Error(err) }, func(q protocol.FetchRequest) *content.FetchResponse {
		if q.Method == "POST" {
			return &content.FetchResponse{URL: "https://example.org/resume", Status: 200}
		}
		for _, h := range q.Headers {
			if strings.EqualFold(h[0], "range") && h[1] == "bytes=48-524287" {
				return &content.FetchResponse{Status: 206, URL: q.URL, Body: make([]byte, 48), WaitFor: "POST https://example.org/resume"}
			}
		}
		body := make([]byte, 48)
		copy(body, "RIFF(.  WAVE")
		return &content.FetchResponse{Status: 206, URL: q.URL, Headers: [][2]string{{"Content-Range", "bytes 0-47/96"}}, Body: body}
	})
	if err != nil || len(selector.QueryAll(doc, "body#ready")) != 1 {
		t.Fatal("media did not resume", err)
	}
}

func TestWindowMessages(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<iframe src="/frame"></iframe>`))
	code := `
	const frame = document.querySelector("iframe");
	window.onmessage = e => {
		if(e.origin !== "https://example.org" || e.source !== frame.contentWindow) throw Error("parent source");
		document.body.id += e.data;
	};
	frame.onload = () => {
		const child=frame.contentWindow;
		child.postMessage("wrong","https://other.example");
		try { child.postMessage(1,"bad url"); throw Error("invalid origin"); }
		catch(e) { if(e.name !== "SyntaxError") throw e; }
		const data={value:"before"};
		child.postMessage(data,{targetOrigin:"https://example.org/path"});
		data.value="after";
		document.body.id="sent-";
	};`
	child := `<script>
	onmessage=e=>{
		if(e.origin!=="https://example.org" || e.source!==parent) throw Error("child source");
		e.source.postMessage(e.data.value || "wrong","/");
	};
	</script>`
	err := RunDocument(t.Context(), protocol.Inline([]string{code}), doc, protocol.Window{URL: "https://example.org/", Base: "https://example.org/", FetchLimit: 2}, func(e error) { t.Error(e) }, func(q protocol.FetchRequest) *content.FetchResponse {
		return &content.FetchResponse{URL: q.URL, Status: 200, Body: []byte(child)}
	})
	if err != nil || len(selector.QueryAll(doc, "body#sent-before")) != 1 {
		t.Fatalf("%v %v", err, selector.QueryAll(doc, "body")[0].Attr)
	}
}

func TestSandboxFrameMessages(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<iframe name="box" sandbox="allow-scripts" style="height:400px"></iframe><iframe sandbox src="/blocked"></iframe>`))
	code := `
 const frame=document.querySelector("iframe"), peer=frame.contentWindow;
 onmessage=e=>{
 if(e.source!==peer || e.origin!=="null" || frame.contentDocument || peer.document || e.data!==400)throw Error("sandbox isolation");
 document.body.id="done";
 };
 frame.onload=()=>{peer.postMessage("wrong","https://example.org");peer.postMessage("height","*")};
 frame.src="/child";`
	child := `<script>
 if(parent.document || document.cookie) throw Error("parent exposed");
 if(origin!=="null" || document.domain!=="" || name!=="box") throw Error("identity");
 onmessage=e=>{if(e.data!=="height")throw Error("target origin"); e.source.postMessage(innerHeight,"*")};
 </script>`
	err := RunDocument(t.Context(), protocol.Inline([]string{code}), doc, protocol.Window{URL: "https://example.org/", Base: "https://example.org/", FetchLimit: 5}, func(err error) { t.Error(err) }, func(q protocol.FetchRequest) *content.FetchResponse {
		if q.URL != "https://example.org/child" || q.Credentials != "omit" {
			t.Error(q)
			return nil
		}
		return &content.FetchResponse{URL: q.URL, Status: 200, Body: []byte(child)}
	})
	if err != nil || len(selector.QueryAll(doc, "body#done")) != 1 {
		t.Fatalf("sandbox messages: %v", err)
	}
}

func TestChallengeFrameMessages(t *testing.T) {
	const src = "https://challenges.cloudflare.com/verify"
	doc, _ := html.Parse(strings.NewReader(`<iframe name="check" src="` + src + `"></iframe>`))
	code := `
	const frame = document.querySelector("iframe");
	window.secret="private";
	window.onmessage=e=>{
		if(e.origin!=="https://challenges.cloudflare.com" || e.source!==frame.contentWindow || e.source.document || frame.contentDocument) throw Error("frame isolation");
		document.body.id+=e.data.step;
		if(e.data.step==="ready"){
			e.source.postMessage({step:"wrong"});
			e.source.postMessage({step:"wrong"},"https://other.example");
			e.source.postMessage({step:"reply"},e.origin);
		}
	};`
	child := `<meta http-equiv="Content-Security-Policy" content="script-src 'nonce-yes'"><script nonce="yes" src="/inside.js"></script><p>verify</p>`
	inside := `
	if(name!=="check" || origin!=="https://challenges.cloudflare.com") throw Error("identity");
	if(parent===self || parent!==top || parent.document || parent.secret || navigator.cookieEnabled || document.cookie) throw Error("parent exposed");
	onmessage=e=>{
		if(e.origin!=="https://example.org" || e.source!==parent) throw Error("sender");
		document.querySelector("p").textContent=e.data.step;
		parent.postMessage(e.data,"https://example.org");
	};
	parent.postMessage({step:"ready"},"*");`
	var hits int
	err := RunDocument(t.Context(), protocol.Inline([]string{code}), doc, protocol.Window{URL: "https://example.org/", Base: "https://example.org/", FetchLimit: 5, Cookies: true}, func(e error) { t.Error(e) }, func(q protocol.FetchRequest) *content.FetchResponse {
		hits++
		body := child
		if q.URL == src {
			if q.Frame != "document" {
				t.Error(q)
			}
		} else if q.URL == "https://challenges.cloudflare.com/inside.js" && q.Classic && q.Frame == src {
			body = inside
		} else {
			t.Error(q)
			return nil
		}
		return &content.FetchResponse{URL: q.URL, Status: 200, Body: []byte(body)}
	})
	markup, _ := state.Attr(selector.QueryAll(doc, "iframe")[0], state.FrameMark)
	if !strings.Contains(markup, "<p>reply</p>") {
		t.Errorf("missing child update %s", markup)
	}
	if err != nil || hits != 2 || len(selector.QueryAll(doc, "body#readyreply")) != 1 {
		t.Fatalf("%v %d %v", err, hits, selector.QueryAll(doc, "body")[0].Attr)
	}
}

func TestNestedSandboxMessages(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<iframe sandbox="allow-scripts" src="/child"></iframe>`))
	code := `onmessage=e=>{ if(e.origin==="null" && e.data==="ok") document.body.id="done" }`
	pages := map[string]string{
		"https://example.org/child": `<iframe src="/nested"></iframe><iframe sandbox src="/blocked"></iframe><script>
 onmessage=e=>{if(e.origin==="null" && !e.source.document && !document.querySelector("iframe").contentDocument) parent.postMessage(e.data,"*")};
 </script>`,
		"https://example.org/nested": `<script>if(origin==="null" && !parent.document && !document.cookie) parent.postMessage("ok","*")</script>`,
	}
	err := RunDocument(t.Context(), protocol.Inline([]string{code}), doc, protocol.Window{URL: "https://example.org/", Base: "https://example.org/", FetchLimit: 5}, func(err error) { t.Error(err) }, func(q protocol.FetchRequest) *content.FetchResponse {
		if pages[q.URL] == "" || q.Credentials != "omit" || q.Cookie != "" {
			t.Error(q)
			return nil
		}
		return &content.FetchResponse{URL: q.URL, Status: 200, Body: []byte(pages[q.URL])}
	})
	if err != nil || len(selector.QueryAll(doc, "body#done")) != 1 {
		t.Fatalf("nested sandbox messages: %v", err)
	}
}

func TestParallelFetchOrder(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<p></p>"))
	var called []string
	fetch := func(q protocol.FetchRequest) *content.FetchResponse {
		if b := q.Batch; b != nil {
			for _, read := range b.Reads {
				called = append(called, read.URL)
			}
			for i := len(b.Reads) - 1; i >= 0; i-- {
				b.Results = append(b.Results, protocol.ReadResult{Index: i, Response: &content.FetchResponse{Status: 200, Body: []byte(b.Reads[i].URL)}})
			}
			return nil
		}
		called = append(called, q.Method+" "+q.URL)
		return &content.FetchResponse{Status: 200}
	}
	scripts := protocol.Inline([]string{`
 const p=document.querySelector("p");
 const read=url=>fetch(url).then(r=>r.text()).then(s=>{p.textContent+=s;return s});
 Promise.all([read("a"),read("b")]).then(names=>fetch(names.join("")));
 fetch("write",{method:"POST"});
 `})
	_, err := StartParallel(t.Context(), scripts, doc, protocol.Window{FetchLimit: 4}, func(err error) { t.Error(err) }, nil, fetch)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(called, ","); got != "a,b,POST write,GET ab" {
		t.Fatal(got)
	}
	if got := selector.QueryAll(doc, "p")[0].FirstChild.Data; got != "ba" {
		t.Fatalf("response order %q", got)
	}
}
