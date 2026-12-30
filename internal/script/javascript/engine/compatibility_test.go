package engine

import (
	"slices"
	"testing"
	"time"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/script/protocol"
)

func TestBrowserInterfaceTags(t *testing.T) {
	const js = `
 const objects = [crypto, performance, new PerformanceObserver(()=>{}),new TextEncoder(),new TextDecoder(),
 new URL("https://example.org/"),new BroadcastChannel("demo"),new Blob(),new ReadableStream(),
 new ReadableStream().getReader(),new XMLHttpRequest(),new XMLHttpRequest().upload];
 const names = ["Crypto","Performance","PerformanceObserver","TextEncoder","TextDecoder","URL","BroadcastChannel",
 "Blob","ReadableStream","ReadableStreamDefaultReader","XMLHttpRequest","XMLHttpRequestUpload"];
 for(const [i,obj] of objects.entries()){
  if(Object.prototype.toString.call(obj)!=="[object "+names[i]+"]"||!(obj instanceof globalThis[names[i]])) throw Error(names[i]);
  const d=Object.getOwnPropertyDescriptor(Object.getPrototypeOf(obj),Symbol.toStringTag);
  if(!d?.configurable||d.enumerable||d.writable)throw Error("tag "+names[i]);
 }
 const fake=new Float32Array(1);
 Object.defineProperty(fake,Symbol.toStringTag,{value:"Uint8Array"});
 for(const [v,name,code] of [[fake,"TypeMismatchError",17],[new DataView(new ArrayBuffer(8)),"TypeMismatchError",17],
 [new Uint8Array(65537),"QuotaExceededError",22]]){
  try{crypto.getRandomValues(v);throw Error("accepted "+name)}
  catch(e){if(!(e instanceof DOMException)||e.name!==name||e.code!==code)throw e}
 }
 const a=new Uint8ClampedArray(65536);
 if(crypto.getRandomValues(a)!==a)throw Error("identity");
 console.log("ok");`
	logged, reported, _ := workerPage(t, js, nil)
	if !slices.Equal(logged, []string{"ok"}) || len(reported) != 0 {
		t.Fatal(logged, reported)
	}
}

func TestBrowserNavigationTiming(t *testing.T) {
	const js = `
 const nav=performance.getEntriesByType("navigation")[0];
 if(!(nav instanceof PerformanceNavigationTiming)||!(nav instanceof PerformanceResourceTiming)||
 nav.name!==location.href||nav.type!=="reload"||nav.responseStatus!==403||nav.responseStart!==2||nav.responseEnd!==5||
 nav.decodedBodySize!==30||nav.loadEventEnd!==0||nav.encodedBodySize!==20||nav.transferSize!==320||nav.nextHopProtocol!=="h2"||
 nav.connectStart!==1||nav.secureConnectionStart!==1||nav.requestStart!==2||nav.redirectCount!==0)throw Error(JSON.stringify(nav));
 const old=performance.timing, zero=performance.timeOrigin;
 if(old.fetchStart!==zero||old.domainLookupStart!==zero||old.connectStart!==zero+1||old.redirectStart!==0||old.loadEventEnd!==0)throw Error(JSON.stringify(old));
 if(!PerformanceObserver.supportedEntryTypes.includes("navigation"))throw Error("unsupported");
 const collect=list=>console.log(list.getEntriesByType("navigation").length);
 new PerformanceObserver(collect).observe({type:"navigation",buffered:true});
 window.onload=()=>{if(nav.loadEventEnd!==0||nav.domInteractive<5||nav.domComplete<nav.domContentLoadedEventEnd)throw Error("load order")};
 setTimeout(()=>{
 if(nav.duration!==nav.loadEventEnd||nav.loadEventEnd<nav.loadEventStart||nav.loadEventStart<nav.domComplete||
 performance.timing.responseEnd!==performance.timeOrigin+5)throw Error("duration");
 new PerformanceObserver(collect).observe({type:"navigation",buffered:true});
 },0);`
	w := protocol.Window{URL: "https://example.org/demo", Navigation: content.NavigationTiming{Start: time.Now().UnixMilli() - 10, ConnectStart: 1, SecureConnectionStart: 1, ConnectEnd: 2, RequestStart: 2, ResponseStart: 2, ResponseEnd: 5, BodySize: 30, EncodedSize: 20, TransferSize: 320, Secure: true, Protocol: "h2", Status: 403, Type: "reload"}}
	var logs []string
	_, err := Start(t.Context(), protocol.Inline([]string{js}), nil, w, func(e error) { t.Error(e) }, func(n protocol.Note) { logs = append(logs, n.Text) }, nil)
	if err != nil || !slices.Equal(logs, []string{"1", "1"}) {
		t.Fatal(err, logs)
	}
}

func TestBrowserXHRUploadAndTimeout(t *testing.T) {
	const js = `
 const x=new XMLHttpRequest(), y=new XMLHttpRequest();
 if(x.timeout!==0||x.upload!==x.upload||!(x.upload instanceof XMLHttpRequestEventTarget))throw Error("defaults");
 for(const name of ["loadstart","progress","load","loadend"]) x.upload["on"+name]=e=>console.log(name+" "+e.loaded+"/"+e.total);
 x.onload=()=>console.log("done");
 x.open("POST","/upload");x.send("Aé");
 y.open("POST","/timeout");y.timeout=2;
 y.upload.ontimeout=()=>console.log("upload timeout");
 y.ontimeout=()=>console.log("timeout "+y.status);
 y.send("x");`
	var logs []string
	_, err := Start(t.Context(), protocol.Inline([]string{js}), nil, protocol.Window{URL: "https://example.org/", FetchLimit: 4}, func(e error) { t.Error(e) }, func(n protocol.Note) { logs = append(logs, n.Text) }, func(q protocol.FetchRequest) *content.FetchResponse {
		if q.URL == "/timeout" {
			if q.TimeoutMS != 2 {
				t.Error(q)
			}
			time.Sleep(5 * time.Millisecond)
		} else if string(q.Body) != "Aé" {
			t.Error(q)
		}
		return &content.FetchResponse{Status: 200, URL: q.URL}
	})
	if err != nil || !slices.Equal(logs, []string{"loadstart 0/3", "progress 3/3", "load 3/3", "loadend 3/3", "done", "upload timeout", "timeout 0"}) {
		t.Fatal(err, logs)
	}
}

func TestBrowserStreamPipes(t *testing.T) {
	logged, reported, _ := workerPage(t, `
 (async()=>{
 const b=new Blob(["Aé"]), [a,c]=b.stream().tee();
 const out=[];
 await a.pipeTo(new WritableStream({write(bytes){out.push(...bytes)},close(){out.push("closed")}}));
 if(a.locked||out.join()!=="65,195,169,closed")throw Error("sink "+out);
 const r=c.getReader(); (await r.read()).value[0]=90;
 if(!(await r.read()).done||await b.text()!=="Aé")throw Error("blob changed");
 let reasons;
 const [left,right]=new ReadableStream({cancel(r){reasons=r}}).tee();
 await Promise.all([right.cancel(2),left.cancel(1)]);
 if(reasons.join()!=="1,2")throw Error("cancel");
 let error;
 const failed=new ReadableStream({start(c){c.error("bad")}});
 const sink=new WritableStream({abort(e){error=e}});
 try{await failed.pipeTo(sink); throw Error("resolved")}catch(e){if(e!=="bad"||error!==e||sink.locked||failed.locked)throw e}
 let stopped;
 const src=new ReadableStream({start(c){c.enqueue(1)},cancel(e){stopped=e}});
 try{await src.pipeTo(new WritableStream({write(){throw "stop"}}))}catch(e){if(e!=="stop"||stopped!==e)throw e}
 const controller=new AbortController(), blocked=new ReadableStream(), dest=new WritableStream();
 const p=blocked.pipeTo(dest,{signal:controller.signal,preventCancel:true});
 controller.abort("quit");
 try{await p;throw Error("abort")}catch(e){if(e!=="quit"||blocked.locked||dest.locked)throw e}
 console.log("ok");
 })().catch(e=>console.error(String(e)));
 `, nil)
	if !slices.Equal(logged, []string{"ok"}) || len(reported) > 0 {
		t.Fatal(logged, reported)
	}
}

func TestTransformStream(t *testing.T) {
	logged, reported, _ := workerPage(t, `
 class Decode extends TransformStream {
   constructor() {
     super({
       async start(c) {
         if (!(c instanceof TransformStreamDefaultController)) throw Error("controller");
         await Promise.resolve();
         this.decoder = new TextDecoder();
       },
       async transform(chunk, c) { await Promise.resolve(); c.enqueue(this.decoder.decode(chunk)); },
       flush(c) { c.enqueue("!"); }
     });
   }
 }
 (async () => {
   const body = new Blob(["hello"]).stream().pipeThrough(new TransformStream()).pipeThrough(new Decode());
   let text = "";
   for await (const chunk of body) text += chunk;
   console.log(text);
 })().catch(e => console.error(String(e)));
 `, nil)
	expectLog(t, logged, reported, "hello!")
}

func TestTransformStreamPressure(t *testing.T) {
	logged, reported, _ := workerPage(t, `
 (async () => {
   const seen = [];
   const pair = new TransformStream({
     transform(v, c) {
       seen.push(v);
       if (v) { c.enqueue(v); c.enqueue(v + 1); }
     }
   });
   const w = pair.writable.getWriter(), r = pair.readable.getReader();
   const writes = Promise.all([w.write(0), w.write(1), w.write(3), w.close()]);
   await new Promise(resolve => setTimeout(resolve, 0));
   if (seen.length) throw Error("transformed before demand");
   const values = [(await r.read()).value, (await r.read()).value];
   if (seen.join() !== "0,1") throw Error("backpressure " + seen);
   values.push((await r.read()).value, (await r.read()).value);
   await writes;
   if (!(await r.read()).done) throw Error("not closed");
   console.log(values.join());
 })().catch(e => console.error(String(e)));
 `, nil)
	expectLog(t, logged, reported, "1,2,3,4")
}

func TestTransformStreamErrors(t *testing.T) {
	logged, reported, _ := workerPage(t, `
 (async () => {
   const reason = Error("failed");
   async function rejected(p) {
     try { await p; } catch (e) { if (e === reason) return; throw e; }
     throw Error("unexpected success");
   }
   for (const method of ["transform", "flush", "start"]) {
     const pair = new TransformStream({async [method]() { throw reason; }});
     const w = pair.writable.getWriter();
     await Promise.all([rejected(pair.readable.getReader().read()),
                        rejected(method === "flush" ? w.close() : w.write(1))]);
   }
   const broken = new TransformStream({flush(c) { c.error(reason); }});
   const writer = broken.writable.getWriter();
   await rejected(writer.close());
   if (writer.desiredSize !== null) throw Error("errored writer");
   for (const abort of [true, false]) {
     let cancelled;
     const pair = new TransformStream({cancel(e) { cancelled = e; }});
     const w = pair.writable.getWriter();
     const write = rejected(w.write("blocked"));
     await new Promise(resolve => setTimeout(resolve, 0));
     if (abort) {
       await w.abort(reason);
       await rejected(pair.readable.getReader().read());
     } else await pair.readable.cancel(reason);
     await write;
     if (cancelled !== reason || w.desiredSize !== null) throw Error("cancel");
   }
   console.log("ok");
 })().catch(e => console.error(String(e)));
 `, nil)
	expectLog(t, logged, reported, "ok")
}

func TestTransformStreamWorker(t *testing.T) {
	logged, reported, _ := workerPage(t, pageLog+`
 const w = blobWorker("const t = new TransformStream(); t.readable.getReader().read().then(r => postMessage(r.value)); t.writable.getWriter().write('ok');");
 w.onmessage = e => { log(e.data); w.terminate(); };`, nil)
	expectLog(t, logged, reported, "ok")
}

func TestTransformStreamBuffer(t *testing.T) {
	logged, reported, _ := workerPage(t, `
 (async () => {
   let controller;
   const pair = new TransformStream({start(c) { controller = c; }}, {highWaterMark: 2}, {highWaterMark: 1});
   try { structuredClone(pair); throw Error("cloned"); }
   catch (e) { if (e.name !== "DataCloneError") throw e; }
   const w = pair.writable.getWriter();
   const first = w.write("first");
   if (w.desiredSize !== 1) throw Error("queue");
   await first;
   if (controller.desiredSize !== 0 || w.desiredSize !== 2) throw Error("buffer");
   const next = w.write("next");
   controller.terminate();
   try { await next; throw Error("accepted"); }
   catch (e) { if (!(e instanceof TypeError)) throw e; }
   const r = pair.readable.getReader();
   if ((await r.read()).value !== "first" || !(await r.read()).done) throw Error("terminate");
   console.log("ok");
 })().catch(e => console.error(String(e)));
 `, nil)
	expectLog(t, logged, reported, "ok")
}

func TestIndexedDBNameLists(t *testing.T) {
	const js = `
 const open = indexedDB.open("names", 1);
 open.onupgradeneeded = () => {
   const db = open.result;
   if (!db.objectStoreNames.contains("posts")) {
     const store = db.createObjectStore("posts");
     store.createIndex("title","title");
     if (!store.indexNames.contains("title")) throw Error("missing index");
   }
   db.createObjectStore("authors");
   const names = open.transaction.objectStoreNames;
   if (!(names instanceof DOMStringList) || Array.isArray(names) || names.length !== 2 ||
       names.item(0) !== "authors" || names[1] !== "posts" || names.item(2) !== null) throw Error("upgrade names");
   console.log("upgraded");
 };
 open.onsuccess = () => {
   const db = open.result;
   const tx = db.transaction(["posts","authors","posts"]);
   if (!db.objectStoreNames.contains("posts") || db.objectStoreNames.contains("Posts") ||
       [...tx.objectStoreNames].join() !== "authors,posts" ||
       tx.objectStore("posts").indexNames.item(0) !== "title") throw Error("stored names");
   const limited = db.transaction("authors");
   try { limited.objectStore("posts"); throw Error("scope"); }
   catch (e) { if (e.name !== "NotFoundError") throw e; }
   db.close();
   const upgrade = indexedDB.open("names", 2);
   upgrade.onupgradeneeded = () => {
     upgrade.result.createObjectStore("comments");
     if (db.objectStoreNames.contains("comments") || !upgrade.transaction.objectStoreNames.contains("comments"))
       throw Error("connection names");
     console.log("upgraded again");
   };
   console.log("opened");
 };`
	logged, reported, _ := workerPage(t, js, nil)
	if !slices.Equal(logged, []string{"upgraded", "opened", "upgraded again"}) || len(reported) != 0 {
		t.Fatal(logged, reported)
	}
}

// A page creates a stream before its later scripts deliver the startup data.
func TestTextEncoderStream(t *testing.T) {
	logged, reported, _ := workerPage(t, `
 const encoder = new TextEncoderStream();
 if (encoder.encoding !== "utf-8" || Object.prototype.toString.call(encoder) !== "[object TextEncoderStream]") throw Error("interface");
 let source;
 const data = new ReadableStream({start(c) { source = c; }}).pipeThrough(encoder);
 source.enqueue("A\uD83D");
 source.enqueue("");
 source.enqueue("\uDC99B");
 source.enqueue(7);
 source.enqueue("\uD800");
 source.close();
 (async () => {
   const chunks = [];
   for await (const bytes of data) {
     if (!(bytes instanceof Uint8Array)) throw Error("chunk type");
     chunks.push([...bytes].join(","));
   }
   console.log(chunks.join("|"));
 })();`, nil)
	expectLog(t, logged, reported, "65|240,159,146,153,66|55|239,191,189")
}

func TestTextEncoderStreamWorker(t *testing.T) {
	logged, reported, _ := workerPage(t, pageLog+`
 const w = blobWorker("const t = new TextEncoderStream(); new Response(t.readable).text().then(s=>postMessage(s)); const writer=t.writable.getWriter(); writer.write('hello'); writer.close();");
 w.onmessage = e => { log(e.data); w.terminate(); };`, nil)
	expectLog(t, logged, reported, "hello")
}
