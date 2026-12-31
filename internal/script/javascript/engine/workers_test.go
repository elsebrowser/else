package engine

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/script/protocol"
)

// workerPage runs a page's script, with the files its workers can load, until
// nothing is left to do. It gives what was logged and what was reported.
func workerPage(t *testing.T, script string, files map[string]string, policies ...string) (logged, reported, asked []string) {
	t.Helper()
	fetch := func(r protocol.FetchRequest) *content.FetchResponse {
		asked = append(asked, r.URL)
		body, ok := files[r.URL]
		if !ok {
			return nil
		}
		response := &content.FetchResponse{URL: r.URL, Status: 200}
		if to, ok := strings.CutPrefix(body, "redirect:"); ok {
			response.URL, body = to, files[to]
		}
		if policy, rest, ok := strings.Cut(body, "\npolicy\n"); ok {
			body = rest
			response.Headers = [][2]string{{"Content-Security-Policy", policy}}
		}
		response.Body = []byte(body)
		return response
	}
	window := protocol.Window{URL: "https://example.org/dir/page", Base: "https://example.org/dir/page", FetchLimit: 16, ImportLimit: 16, Policies: policies}
	s, err := Start(t.Context(), protocol.Inline([]string{script}), nil, window, func(err error) { reported = append(reported, err.Error()) },
		func(n protocol.Note) { logged = append(logged, n.Text) }, fetch)
	if err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(workerPageTimeout); time.Now().Before(end); {
		turn, err := s.Turn(t.Context(), protocol.Event{Tick: true}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if turn.Wake == 0 {
			return logged, reported, asked
		}
		time.Sleep(time.Duration(turn.Wake * float64(time.Second)))
	}
	t.Fatal("the page never came to rest", logged, reported)
	return
}

const pageLog = `const log = (...v) => console.log(...v);
const blobWorker = (code, options) => new Worker(URL.createObjectURL(new Blob([code])), options);
`

func expectLog(t *testing.T, logged, reported []string, want ...string) {
	t.Helper()
	if !slices.Equal(logged, want) || len(reported) > 0 {
		t.Fatalf("logged %q, want %q\nreported %q", logged, want, reported)
	}
}

func TestBrowserLocale(t *testing.T) {
	t.Setenv("LC_ALL", "fr_FR.UTF-8")
	logged, reported, _ := workerPage(t, pageLog+`
 const locales = () => [navigator.language, new Intl.NumberFormat().resolvedOptions().locale,
    new Intl.DateTimeFormat().resolvedOptions().locale, new Intl.NumberFormat("de").resolvedOptions().locale].join();
 Reflect.set(navigator, "language", "fr");
 log(locales());
 const w = blobWorker("postMessage((" + locales.toString() + ")())");
 w.onmessage = e => log(e.data);`, nil)
	expectLog(t, logged, reported, "en,en,en,de", "en,en,en,de")
}

func TestWorkerMessages(t *testing.T) {
	logged, reported, asked := workerPage(t, pageLog+`
 const w = new Worker("work.js", {name: "sums"});
 w.onmessage = e => { log(e.data); if (e.data === 6) w.terminate(); };
 w.postMessage([1,2,3]);
 log("first");`, map[string]string{
		"https://example.org/dir/work.js": `importScripts("lib/add.js", "lib/add.js");
 postMessage([name, self === globalThis, location.pathname, self instanceof DedicatedWorkerGlobalScope, loads].join());
 onmessage = e => setTimeout(() => { postMessage(add(e.data)); postMessage("never seen"); }, 5);`,
		"https://example.org/dir/lib/add.js": `var loads = (globalThis.loads || 0) + 1; var add = list => list.reduce((a, b) => a + b);`,
	})
	expectLog(t, logged, reported, "first", "sums,true,/dir/work.js,true,2", "6")
	if len(asked) != 3 {
		t.Fatal(asked)
	}
}

func TestWorkerValues(t *testing.T) {
	logged, reported, _ := workerPage(t, pageLog+`
 const cycle = {list: [1,,undefined,NaN,-0,10n], when: new Date(5), map: new Map([[{k:1}, new Set(["s"])]]), re: /a/gi,
   big: Object(3n), err: new RangeError("far", {cause: {x: 1}}), dom: new DOMException("no", "AbortError"), rect: new DOMRect(1,2,3,4), lone: "\ud800"};
 cycle.self = cycle;
 Object.defineProperty(cycle, "__proto__", {value: "own", enumerable: true});
 const buffer = new Uint8Array([1,2,3,4]).buffer;
 cycle.view = new Uint8Array(buffer, 1, 2); cycle.other = new DataView(buffer);
 cycle.file = new File(["text"], "a.txt", {type: "text/plain", lastModified: 7});
 const w = blobWorker("onmessage = e => { const b = new Uint8Array(e.data.view.buffer); b[1] = 9; postMessage(e.data, [e.data.view.buffer]); }");
 w.onmessage = async ({data: d}) => {
   log(d.self === d, d !== cycle, Object.getPrototypeOf(d) === Object.prototype, Object.hasOwn(d, "__proto__"));
   log(d.list.length, 1 in d.list, 2 in d.list, Object.is(d.list[3], NaN), Object.is(d.list[4], -0), d.list[5] === 10n);
   log(+d.when, [...d.map][0][0].k, [...[...d.map][0][1]][0], String(d.re), d.big.valueOf() === 3n, d.lone === "\ud800");
   log(d.err instanceof RangeError, d.err.message, d.err.cause.x, d.dom instanceof DOMException, d.dom.name, d.rect instanceof DOMRect, d.rect.width);
   log(d.view[0], d.view.buffer === d.other.buffer, d.file instanceof File, d.file.name, d.file.lastModified, await d.file.text());
   log(buffer.byteLength, buffer.detached);
 };
 w.postMessage(cycle, [buffer]);
 for (const bad of [() => {}, Symbol("s"), document, window, new SharedArrayBuffer(4), new Worker("data:,")])
   try { w.postMessage(bad); log("sent"); } catch (e) { if (e.name !== "DataCloneError") log(e); }`, nil)
	expectLog(t, logged, reported, "true true true true", "6 false true true true true", "5 1 s /a/gi true true",
		"true far 1 true AbortError true 3", "9 true true a.txt 7 text", "0 true")
}

func TestWorkerPorts(t *testing.T) {
	logged, reported, _ := workerPage(t, pageLog+`
 const c = new MessageChannel(), local = new MessageChannel();
 c.port1.postMessage("before");
 const one = blobWorker("onmessage = e => { const p = e.ports[0]; p.onmessage = m => p.postMessage('one:' + m.data); if (e.data.p !== p) throw Error('port'); }");
 const two = blobWorker("onmessage = e => { e.data.onmessage = m => postMessage(m.data); e.data.postMessage('hello'); }");
 two.onmessage = e => log(e.data);
 one.postMessage({p: c.port2}, [c.port2]);
 c.port1.postMessage("after");
 setTimeout(() => two.postMessage(c.port1, [c.port1]), 60);
 local.port1.postMessage("x"); local.port2.onmessage = e => log("local", e.data);
 try { c.port2.postMessage(1); one.postMessage(0, [c.port2]); log("moved twice"); } catch (e) { log(e.name); }
 try { one.postMessage(c.port1); log("not transferred"); } catch (e) { log(e.name); }`, nil)
	expectLog(t, logged, reported, "DataCloneError", "DataCloneError", "local x", "one:before", "one:after", "one:hello")
}

func TestSharedWorker(t *testing.T) {
	logged, reported, _ := workerPage(t, pageLog+`
 const url = URL.createObjectURL(new Blob(["let n = 0; onconnect = e => { const p = e.ports[0]; n++; p.postMessage(n + (self instanceof SharedWorkerGlobalScope ? 'shared' : '')); }"]));
 for (const name of ["a", "a", "b"]) new SharedWorker(url, name).port.onmessage = e => log(name, e.data);`, nil)
	expectLog(t, logged, reported, "a 1shared", "b 1shared", "a 2shared")
}

func TestWorkerErrors(t *testing.T) {
	logged, reported, _ := workerPage(t, pageLog+`
 const watch = (name, w) => w.onerror = e => { log(name, e instanceof ErrorEvent, e.message ?? ""); e.preventDefault(); };
 watch("throws", blobWorker("throw new TypeError('top')"));
 watch("later", blobWorker("setTimeout(() => { throw Error('timer') })"));
 watch("handled", blobWorker("onerror = m => { postMessage(m); return true; }; throw Error('seen')"));
 watch("listener", blobWorker("addEventListener('message', () => { throw Error('listener') })")); 
 watch("nested", blobWorker("new Worker('data:,throw Error(`+"`deep`"+`)')"));`, nil)
	joined := strings.Join(logged, "\n")
	for _, want := range []string{"throws true TypeError: top", "later true Error: timer"} {
		if !strings.Contains(joined, want) {
			t.Errorf("no %q in %q", want, logged)
		}
	}
	if strings.Contains(joined, "handled") || len(reported) > 0 {
		t.Error(logged, reported)
	}
}

func TestModuleWorker(t *testing.T) {
	logged, reported, _ := workerPage(t, pageLog+`
 const w = new Worker("m.js", {type: "module"});
 w.onmessage = e => log(e.data);`, map[string]string{
		"https://example.org/dir/m.js": `import {x} from "./x.js"; try { importScripts("x.js") } catch (e) { postMessage(x + e.name) }`,
		"https://example.org/dir/x.js": `export const x = "imported ";`,
	})
	expectLog(t, logged, reported, "imported TypeError")
}

// A worker has the language and what is listed for it, and no way to the page
// or the host.
func TestWorkerGlobals(t *testing.T) {
	logged, reported, _ := workerPage(t, pageLog+`
 const w = blobWorker("const seen = new Set(); for (let o = globalThis; o; o = Object.getPrototypeOf(o)) for (const k of Reflect.ownKeys(o)) seen.add(String(k));" +
   "postMessage(['window','document','parent','top','frames','localStorage','sessionStorage','history','Node','Element','getComputedStyle','matchMedia','SharedWorker'," +
   "'domCall','workerCall','workerInfo','workerHelpers','cloneHooks','dispatchTrusted','uncaught','installIDBHandler','objectURLs','bodyHelpers','queueFetch','cancelFetch','schedule','randomBytes'," +
   "'consoleWrite','detachBuffer','frameFetch','finishScript','elseDriver','domRanges','deliverFrame'].filter(k => seen.has(k) || k in globalThis).join())");
 w.onmessage = e => log("[" + e.data + "]", ["workerCall","workerHelpers","cloneHooks","dispatchTrusted","installIDBHandler","uncaught"].filter(k => k in window).join());`, nil)
	expectLog(t, logged, reported, "[] ")
}

func TestWorkerOrigins(t *testing.T) {
	files := map[string]string{
		"https://other.example/w.js":      `postMessage("ran")`,
		"https://example.org/dir/away.js": "redirect:https://other.example/w.js",
	}
	logged, reported, asked := workerPage(t, pageLog+`
 for (const url of ["https://other.example/w.js", "away.js", "missing.js", "blob:https://example.org/none", "file:///etc/hosts", "javascript:postMessage(1)"]) {
   const w = new Worker(url); w.onmessage = e => log(url, e.data); w.onerror = e => log("error", e.type, url.slice(0, 12));
 }
 try { new Worker("https://["); } catch (e) { log(e.name) }`, files)
	if len(logged) != 7 || strings.Contains(strings.Join(logged, " "), "ran") || len(reported) != 6 {
		t.Error(logged, reported)
	}
	if slices.Contains(asked, "https://other.example/w.js") || slices.ContainsFunc(asked, func(u string) bool { return !strings.HasPrefix(u, "https:") }) {
		t.Error("asked for", asked)
	}
}

func TestWorkerPolicies(t *testing.T) {
	const run = pageLog + `
 const w = new Worker(ADDRESS); w.onmessage = e => log(e.data); w.onerror = () => log("error");`
	const own = "https://example.org/dir/w.js"
	blob := `URL.createObjectURL(new Blob(["postMessage('ran')"]))`
	for _, test := range []struct{ name, address, body, policy, want string }{
		{"none", blob, "", "", "ran"},
		{"worker-src blocks", `"w.js"`, "postMessage('ran')", "script-src 'unsafe-inline'; worker-src 'none'", "error"},
		{"worker-src allows", `"w.js"`, "postMessage('ran')", "script-src 'unsafe-inline'; worker-src 'self'", "ran"},
		{"child-src blocks", `"w.js"`, "postMessage('ran')", "child-src https://other.example", "error"},
		{"self has no blob", blob, "", "script-src 'unsafe-inline' 'self'", "error"},
		{"self has no data", `"data:,postMessage('ran')"`, "", "script-src 'unsafe-inline' 'self'", "error"},
		{"star has no blob", blob, "", "worker-src *", "error"},
		{"blob allowed", blob, "", "worker-src blob:", "ran"},
		{"no eval", `"w.js"`, "try { eval('1'); postMessage('ran') } catch (e) { postMessage(e.name) }", "script-src 'unsafe-inline' 'self'", "EvalError"},
		{"its own policy", `"w.js"`, "script-src 'self'\npolicy\ntry { eval('1'); postMessage('ran') } catch (e) { postMessage(e.name) }", "", "EvalError"},
		{"its own connect-src", `"w.js"`, "connect-src 'none'\npolicy\nfetch('w.js').then(() => postMessage('ran'), e => postMessage(e.name))", "", "TypeError"},
		{"its own script-src", `"w.js"`, "script-src https://example.org/dir/w.js\npolicy\ntry { importScripts('other.js'); postMessage('ran') } catch (e) { postMessage(e.name) }", "", "NetworkError"},
		{"its own sandbox", `"w.js"`, "sandbox\npolicy\npostMessage('ran')", "", "error"},
		{"nested keeps it", `"w.js"`, "worker-src 'none'\npolicy\nconst n = new Worker('w.js'); n.onmessage = () => postMessage('ran'); n.onerror = () => postMessage('refused')", "", "refused"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var policies []string
			if test.policy != "" {
				policies = []string{test.policy}
			}
			logged, _, _ := workerPage(t, strings.Replace(run, "ADDRESS", test.address, 1), map[string]string{own: test.body, "https://example.org/dir/other.js": ""}, policies...)
			want := []string{test.want}
			if test.name == "its own connect-src" {
				want = append([]string{"[Else] Script request blocked by the worker or popup’s origin or content security policy."}, want...)
			}
			if !slices.Equal(logged, want) {
				t.Fatalf("got %q, want %q", logged, want)
			}
		})
	}
}

// Workers use up what the page is allowed, however many there are.
func TestWorkerLimits(t *testing.T) {
	logged, _, asked := workerPage(t, pageLog+`
 let refused = 0, ran = 0;
 for (let i = 0; i < 40; i++) {
   const w = blobWorker("fetch('https://example.org/a').then(() => postMessage(1), () => postMessage(1))");
   w.onmessage = () => { if (++ran === 32) log("ran", ran); }; w.onerror = () => { if (++refused === 8) log("refused", refused); };
 }`, nil)
	slices.Sort(logged)
	if !slices.Equal(logged, []string{
		"[Else] Script request blocked. The page has reached its request limit.",
		"[Else] Script request failed or was blocked. Check the Network panel for details.",
		"ran 32", "refused 8",
	}) || len(asked) != 16 {
		t.Fatal(logged, len(asked))
	}
}

// Two VMs that never stop answering each other leave turns for the page, and
// stop when its timers would.
func TestWorkerPingPong(t *testing.T) {
	start := time.Now()
	doc := protocol.Window{URL: "https://example.org/", Base: "https://example.org/", FetchLimit: 1, ImportLimit: 1}
	s, err := Start(t.Context(), protocol.Inline([]string{pageLog + `
 const w = blobWorker("onmessage = e => postMessage(0); new Worker('data:,for(;;)break'); postMessage(0)");
 w.onmessage = () => w.postMessage(0);`}), nil, doc, func(err error) { t.Error(err) }, nil, func(protocol.FetchRequest) *content.FetchResponse { return nil })
	if err != nil {
		t.Fatal(err)
	}
	if wait := time.Since(start); wait > 2*time.Second {
		t.Fatal("held up the page for", wait)
	}
	for range 5 {
		start = time.Now()
		if _, err := s.Turn(t.Context(), protocol.Event{Tick: true}, nil); err != nil {
			t.Fatal(err)
		}
		if turn := time.Since(start); turn > time.Second {
			t.Fatal("a turn took", turn)
		}
	}
	// A worker that ends takes its timers with it.
	if err := s.call(t.Context(), "end.js", "w.terminate()"); err != nil {
		t.Fatal(err)
	}
	for _, timer := range s.timers.pending {
		if timer.realm != &s.workers.page {
			t.Fatal("a worker's task was left")
		}
	}
}

// A worker from a data: address is of no origin, and so are those it starts.
// It can't ask for anything as the page.
func TestOpaqueWorker(t *testing.T) {
	const files = "https://example.org/dir/secret"
	const try = `(async () => { const got = [origin, typeof indexedDB];
 try { await fetch("https://example.org/dir/secret"); got.push("fetched") } catch (e) { got.push(e.name) }
 await new Promise(done => { const x = new XMLHttpRequest(); x.onload = () => { got.push("xhr"); done() }; x.onerror = () => { got.push("no xhr"); done() };
  x.open("GET", "https://example.org/dir/secret"); x.send(); });
 try { await import("https://example.org/dir/secret"); got.push("imported") } catch (e) { got.push("no import") }
 await new Promise(done => { const w = new Worker("https://example.org/dir/secret"); w.onmessage = () => { got.push("started"); done() }; w.onerror = () => { got.push("no worker"); done() } });
 postMessage(got.join()) })()`
	logged, _, asked := workerPage(t, pageLog+`
 const code = `+strconv.Quote(try)+`, data = "data:," + encodeURIComponent(code);
 new Worker(data).onmessage = e => log(e.data);
 new Worker("data:," + encodeURIComponent("const w = new Worker(URL.createObjectURL(new Blob([" + JSON.stringify(code) + "]))); w.onmessage = e => postMessage('nested ' + e.data)")).onmessage = e => log(e.data);`,
		map[string]string{files: "postMessage(1)"})
	slices.Sort(logged)
	const none = "null,undefined,TypeError,no xhr,no import,no worker"
	if !slices.Equal(logged, []string{"[Else] Script request blocked by the worker or popup’s origin or content security policy.", "nested " + none, none}) || len(asked) > 0 {
		t.Fatalf("logged %q, asked for %q", logged, asked)
	}
}

func TestWorkerTypedValues(t *testing.T) {
	logged, reported, _ := workerPage(t, pageLog+`
 const w = blobWorker("postMessage([CSS.in(1).to('px'),new CSSKeywordValue('a b'),typeof CSS.highlights,typeof CSS.registerProperty,typeof StylePropertyMap].join())");
 w.onmessage = e => log(e.data);`, nil)
	expectLog(t, logged, reported, "96px,a\\ b,undefined,undefined,undefined")
}

func TestWorkerNavigatorPrivacy(t *testing.T) {
	logged, reported, _ := workerPage(t, `new Worker("agent.js").onmessage=e=>console.log(e.data)`, map[string]string{
		"https://example.org/dir/agent.js": `
 const n=navigator;
 postMessage([n.language,n.languages.join(","),Object.isFrozen(n.languages),n.hardwareConcurrency,n.platform,"vendor" in n].join("/"));`,
	})
	if !slices.Equal(logged, []string{"en/en/true/1/MacIntel/false"}) || len(reported) != 0 {
		t.Fatal(logged, reported)
	}
}
