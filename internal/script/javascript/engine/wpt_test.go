package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/css/selector"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/script/protocol"

	"golang.org/x/net/html"
)

// Startup-window subset used by these fixtures. Verify subtest counts to catch
// missed scripts and stop on any unrecognised external dependency.
const harness = `
 let completed=0, single=false;
 function setup(arg){
   if(typeof arg==="function") arg();
   else if(arg.single_test===true) single=true;
   else throw Error("unsupported setup");
 }
 function done(){assert_true(single);single=false;completed++}
 const pendingTests=[];
 let promiseQueue=Promise.resolve();
 function testContext(name, finish) {
   const cleanups=[];
   let finished=false;
   return {
     name,
     step_timeout(fn,delay,...args){return setTimeout(fn.bind(this),delay,...args)},
     add_cleanup(fn){cleanups.push(fn)},
     step(fn,...args){return fn.apply(this,args)},
     step_func(fn){return fn.bind(this)},
     step_func_done(fn){const t=this;return function(...args){fn?.apply(t,args);t.done()}},
     unreached_func(message){return ()=>assert_unreached(message)},
     done(){
       if(finished)throw Error(name+" finished twice");
       finished=true;
       for(const cleanup of cleanups.reverse())cleanup();
       completed++;
       finish?.();
     }
   };
 }
 function test(fn,name){
   const t=testContext(name);
   try{fn.call(t,t);t.done()}catch(e){throw Error(name+" "+e)}
 }
 function async_test(fn,name){
   let finish;
   pendingTests.push(new Promise(resolve=>{finish=resolve}));
   const t=testContext(name||fn,finish);
   if(typeof fn==="function")fn.call(t,t);
   return t;
 }
 function promise_test(fn,name){
   const t=testContext(name);
   promiseQueue=promiseQueue.then(async()=>{
     try{
       const promise=fn.call(t,t);
       if(typeof promise?.then!=="function")throw Error("expected promise");
       await promise;
       t.done();
     }catch(e){throw Error(name+" "+e)}
   });
   pendingTests.push(promiseQueue);
 }
 async function promise_rejects_js(t,type,promise){
   try{await promise}catch(e){if(e instanceof type)return;throw e}
   throw Error("expected rejection");
 }
 function format_value(value){return String(value)}
 function assert_throws_exactly(expected,fn){
   try{fn()}catch(e){assert_equals(e,expected);return}
   throw Error("expected exception")
 }
 function assert_unreached(msg){throw Error(msg||"unreachable")}
 function assert_less_than(a,b,msg){assert_true(a<b,msg)}
 function assert_less_than_equal(a,b,msg){assert_true(a<=b,msg)}
 function assert_greater_than_equal(a,b,msg){assert_true(a>=b,msg)}
 function assert_equals(actual,expected,msg=""){
   if(!Object.is(actual,expected)) throw Error(msg+" got "+actual+", expected "+expected)
 }
 function assert_not_equals(a,b,msg){if(Object.is(a,b))throw Error(msg||"unexpected equality")}
 function assert_true(v,msg){assert_equals(v,true,msg)}
 function assert_false(v,msg){assert_equals(v,false,msg)}
 function assert_array_equals(a,b,msg){
   assert_equals(a.length,b.length,msg);
   for(let i=0;i<b.length;i++)assert_equals(a[i],b[i],msg+" index "+i);
 }
 function assert_object_equals(a,b,msg){
   if(Object.is(a,b))return;
   if(!a||!b||typeof a!=="object"||typeof b!=="object")throw Error(msg||"different values");
   const keys=Object.getOwnPropertyNames(b);
   assert_array_equals(Object.getOwnPropertyNames(a),keys,msg);
   for(const key of keys)assert_object_equals(a[key],b[key],msg);
 }
 function assert_throws_dom(name,fn){
   try{fn()}catch(e){assert_true(e instanceof DOMException);assert_equals(e.name,name);return}
   throw Error("expected "+name)
 }
 function assert_throws_js(type,fn){
   try{fn()}catch(e){if(e instanceof type)return;throw e}
   throw Error("expected "+type.name);
 }
`

func TestWPTSelectors(t *testing.T) {
	for file, count := range map[string]int{
		"css-selectors/is-where-basic": 15, "css-selectors/is-where-not": 18, "css-selectors/not-complex": 20,
		"css/cssom/escape":                           10,
		"dom/nodes/ParentNode-querySelector-scope":   4,
		"dom/nodes/ParentNode-querySelector-escapes": 68,
	} {
		t.Run(file, func(t *testing.T) { runWPT(t, file, count) })
	}
}

func TestWPTDOM(t *testing.T) {
	for file, count := range map[string]int{
		"dom/nodes/DocumentFragment-querySelectorAll-after-modification": 1,
		"dom/nodes/NodeList-Iterable":                                    8,
		"dom/nodes/NodeList-live-mutations.window.js":                    4,
		"dom/nodes/live-collections-batched-mutations.window.js":         2,
		"dom/nodes/Element-childElementCount-dynamic-add":                1,
		"dom/nodes/Element-childElementCount-dynamic-remove":             1,
		"dom/traversal/TreeWalker-previousNodeLastChildReject":           1,
		"dom/traversal/TreeWalker-previousSiblingLastChildSkip":          1,
		"dom/traversal/TreeWalker-traversal-skip":                        6,
		"dom/traversal/NodeIterator-removal-during-filtering":            4,
	} {
		t.Run(file, func(t *testing.T) { runWPT(t, file, count) })
	}
}

func TestWPTEventsAndFetch(t *testing.T) {
	for file, count := range map[string]int{
		"dom/events/Event-dispatch-multiple-stopPropagation": 1,
		"dom/events/Event-dispatch-multiple-cancelBubble":    1,
		"dom/events/Event-dispatch-propagation-stopped":      1,
		"dom/events/Event-dispatch-omitted-capture":          1,
		"dom/events/EventTarget-constructible.any.js":        3,
		"dom/events/EventTarget-add-remove-listener.any.js":  1,
		"dom/events/EventTarget-addEventListener.any.js":     1,
		"dom/events/EventTarget-removeEventListener.any.js":  1,
		"dom/events/AddEventListenerOptions-once.any.js":     4,
		"dom/events/AddEventListenerOptions-signal.any.js":   11,
		"dom/events/Event-stopImmediatePropagation":          1,
		"fetch/api/headers/headers-basic.any.js":             23,
		"fetch/api/headers/headers-casing.any.js":            4,
		"fetch/api/headers/headers-combine.any.js":           6,
		"fetch/api/headers/headers-normalize.any.js":         3,
		"fetch/api/headers/header-setcookie.any.js":          24,
		"fetch/api/request/forbidden-method.any.js":          6,
	} {
		t.Run(file, func(t *testing.T) { runWPT(t, file, count) })
	}
}

func TestWPTBodiesAndDispatch(t *testing.T) {
	for file, count := range map[string]int{
		"FileAPI/blob/Blob-text.any.js":                     16,
		"FileAPI/blob/Blob-array-buffer.any.js":             5,
		"FileAPI/blob/Blob-bytes.any.js":                    5,
		"fetch/api/response/response-static-json.any.js":    16,
		"fetch/api/response/response-consume-empty.any.js":  13,
		"xhr/formdata/append.any.js":                        7,
		"xhr/formdata/constructor.any.js":                   1,
		"xhr/formdata/delete.any.js":                        3,
		"xhr/formdata/foreach.any.js":                       4,
		"xhr/formdata/get.any.js":                           6,
		"xhr/formdata/has.any.js":                           3,
		"xhr/formdata/iteration.any.js":                     3,
		"xhr/formdata/set-blob.any.js":                      6,
		"xhr/formdata/set.any.js":                           7,
		"dom/events/Event-dispatch-target-removed":          1,
		"dom/events/Event-dispatch-target-moved":            1,
		"dom/events/Event-dispatch-reenter":                 1,
		"dom/events/Event-dispatch-order":                   1,
		"dom/events/AddEventListenerOptions-passive.any.js": 5,
	} {
		t.Run(file, func(t *testing.T) { runWPT(t, file, count) })
	}
}

func TestWPTWindow(t *testing.T) {
	for file, count := range map[string]int{
		"dom/events/Event-dispatch-order-at-target":             5,
		"dom/events/Event-dispatch-handlers-changed":            1,
		"dom/events/Event-stopPropagation-cancel-bubbling":      6,
		"webstorage/missing_arguments.window.js":                10,
		"webstorage/storage_clear.window.js":                    2,
		"webstorage/storage_enumerate.window.js":                6,
		"webstorage/storage_getitem.window.js":                  8,
		"webstorage/storage_in.window.js":                       4,
		"webstorage/storage_indexing.window.js":                 8,
		"webstorage/storage_key.window.js":                      22,
		"webstorage/storage_key_empty_string.window.js":         2,
		"webstorage/storage_length.window.js":                   4,
		"webstorage/storage_removeitem.window.js":               8,
		"webstorage/storage_setitem.window.js":                  1106,
		"webstorage/storage_string_conversion.window.js":        2,
		"webstorage/storage_supported_property_names.window.js": 4,
	} {
		t.Run(file, func(t *testing.T) { runWPT(t, file, count) })
	}
}

func TestWPTTemplates(t *testing.T) {
	const base = "html/semantics/scripting-1/the-template-element/"
	for file, count := range map[string]int{
		"additions-to-the-steps-to-clone-a-node/template-clone-children": 3,
		"serializing-html-templates/outerhtml":                           3,
	} {
		t.Run(file, func(t *testing.T) { runWPT(t, base+file, count) })
	}
}

func runWPT(t *testing.T, file string, count int) {
	root := wptFixtures(t)
	path := filepath.Join(root, file)
	scripts := []string{harness}
	var source string
	if strings.HasSuffix(file, ".js") {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasPrefix(file, "FileAPI/blob/") {
			support, err := os.ReadFile(filepath.Join(root, "FileAPI/support/Blob.js"))
			if err != nil {
				t.Fatal(err)
			}
			scripts = append(scripts, string(support))
		}
		script := string(data)
		if file == "fetch/api/response/response-consume-empty.any.js" {
			// This wants no bytes for an empty form, but Chrome, Safari and Firefox
			// all write the closing boundary. TestLocalFormDataAndBlob checks that.
			const disputed = `checkResponseWithEmptyBody("FormData", new FormData(), true);`
			if !strings.Contains(script, disputed) {
				t.Fatal("the empty FormData subtest has changed")
			}
			script = strings.Replace(script, disputed, "", 1)
		}
		scripts = append(scripts, script)
		source = "<!doctype html><html><body></body></html>"
	} else {
		data, err := os.ReadFile(path + ".html")
		if err != nil {
			t.Fatal(err)
		}
		source = string(data)
	}
	doc, err := html.Parse(strings.NewReader(source))
	if err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(file, "css-selectors/") {
		scripts = append(scripts, `for(const n of document.querySelectorAll("[id]"))window[n.id]=n;`)
	}
	for _, s := range selector.QueryAll(doc, "script") {
		src, external := state.Attr(s, "src")
		if !external {
			if s.FirstChild != nil {
				scripts = append(scripts, s.FirstChild.Data)
			}
			continue
		}
		switch src {
		case "/resources/testharness.js", "/resources/testharnessreport.js":
		case "support/assert-node.js", "/html/resources/common.js":
			dir := filepath.Dir(path)
			if strings.HasPrefix(src, "/") {
				dir = root
			}
			data, err := os.ReadFile(filepath.Join(dir, src))
			if err != nil {
				t.Fatal(err)
			}
			scripts = append(scripts, string(data))
		default:
			t.Fatalf("unsupported script %q", src)
		}
	}
	scripts = append(scripts, fmt.Sprintf(`Promise.all(pendingTests).then(()=>{
        assert_false(single);
        assert_equals(completed,%d);
        document.documentElement.setAttribute("data-wpt-complete",String(completed));
    })`, count))
	if err := runInline(t, scripts, doc, protocol.Window{URL: "https://example.org/" + file}); err != nil {
		t.Fatal(err)
	}
	if got, _ := state.Attr(selector.QueryAll(doc, "html")[0], "data-wpt-complete"); got != fmt.Sprint(count) {
		t.Fatal("fixture did not finish all subtests")
	}
	t.Logf("%d subtests passed", count)
}

func TestWPTEncoding(t *testing.T) {
	runWPT(t, "encoding/api-surrogates-utf8.any.js", 6)
	runWPT(t, "encoding/textdecoder-arguments.any.js", 4)
	runWPT(t, "encoding/textencoder-utf16-surrogates.any.js", 7)
	runWPT(t, "encoding/encodeInto-tail-unmodified.any.js", 1)
}

func TestWPTBase64(t *testing.T) {
	root := wptFixtures(t)
	data, err := os.ReadFile(filepath.Join(root, "fetch/data-urls/resources/base64.json"))
	if err != nil {
		t.Fatal(err)
	}
	script, err := os.ReadFile(filepath.Join(root, "html/webappapis/atob/base64.any.js"))
	if err != nil {
		t.Fatal(err)
	}
	setup := `
 function generate_tests(fn, cases) {
   for (const [name, value] of cases) test(()=>fn(value),name);
 }
 function fetch_json(path) {
   assert_equals(path,"../../../fetch/data-urls/resources/base64.json");
   return Promise.resolve(` + string(data) + `);
 }
`
	err = runInline(t, []string{harness, setup, string(script), "assert_equals(completed,380)"}, nil, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
	t.Log("380 subtests passed")
}

func TestWPTURLSearchParams(t *testing.T) {
	for name, n := range map[string]int{"append": 4, "constructor": 32, "delete": 8, "foreach": 8, "get": 2, "getall": 2, "has": 4, "set": 2, "size": 4, "sort": 17, "stringifier": 15} {
		t.Run(name, func(t *testing.T) { runWPT(t, "url/urlsearchparams-"+name+".any.js", n) })
	}
}

func TestWPTURL(t *testing.T) {
	for name, n := range map[string]int{"setters-lone-surrogates": 5, "searchparams": 4, "statics-canparse": 8, "statics-parse": 8, "tojson": 1} {
		t.Run(name, func(t *testing.T) { runWPT(t, "url/url-"+name+".any.js", n) })
	}
}

func TestWPTStructuredClone(t *testing.T) {
	path := filepath.Join(wptFixtures(t), "html", "webappapis", "structured-clone", "structured-clone-battery-of-tests.js")
	battery, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	runner := `
 async function promise_rejects_exactly(t,expected,promise) {
   try { await promise; } catch(e) { assert_equals(e,expected); return; }
   throw Error("Expected rejection");
 }
 async function promise_rejects_dom(t,name,promise) {
   try { await promise; } catch(e) { assert_throws_dom(name,()=>{throw e}); return; }
   throw Error("Expected DOM rejection");
 }
 const runner = {async structuredClone(input,transfer){return structuredClone(input,{transfer})}};
 (async () => {
   for (const entry of structuredCloneBatteryOfTests) {
     try { await entry.f(runner); completed++; }
     catch(e) { throw Error(entry.description+" "+e); }
   }
 })();`
	if err := runInline(t, []string{harness, string(battery), runner, "assert_equals(completed,96)"}, nil, protocol.Window{}); err != nil {
		t.Fatal(err)
	}
	t.Log("96 subtests passed")
}

// wptFixtures returns the saved sample of web-platform-tests in the
// Git-ignored testdata folder, skipping the test on a checkout without it.
func wptFixtures(t *testing.T) string {
	t.Helper()
	root := filepath.Join("..", "..", "..", "..", "testdata", "fixtures", "wpt")
	if _, err := os.Stat(root); err != nil {
		t.Skip("no " + root)
	}
	return root
}
