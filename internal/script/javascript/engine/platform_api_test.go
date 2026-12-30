package engine

import (
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/script/protocol"
)

func checkPlatform(t *testing.T, src string) {
	t.Helper()
	if err := runInline(t, []string{harness, src}, nil, protocol.Window{URL: "https://example.invalid/"}); err != nil {
		t.Fatal(err)
	}
}

func TestUTF8(t *testing.T) {
	checkPlatform(t, `
 const enc = new TextEncoder(), dec = new TextDecoder(" UTF8 ");
 const dst = new Uint8Array(6).fill(33);
 assert_object_equals(enc.encodeInto("😀é",dst.subarray(1)),{read:2,written:4});
 assert_equals(dec.decode(new DataView(dst.buffer,1,4)), "😀");
 assert_equals(dst[5],33);
 assert_throws_js(TypeError,()=>enc.encodeInto("",new Uint16Array(1)));
 assert_throws_js(RangeError,()=>new TextDecoder("latin1"));
 assert_throws_js(TypeError,()=>dec.decode(null));
 const prefix = new Uint8Array([239,187]);
 assert_equals(dec.decode(prefix,{stream:true}),"");
 prefix.fill(0);
 assert_equals(dec.decode(new Uint8Array([191,65,226,130]),{stream:true}),"A");
 assert_equals(dec.decode(new Uint8Array([172,239,187,191])),"€\uFEFF");
 assert_equals(dec.decode(new Uint8Array([226,130,65,255,255,237,160,128])),"�A�����");
 assert_equals(dec.decode(new Uint8Array([240,159])),"�");
 assert_equals(new TextDecoder("utf8",{ignoreBOM:true}).decode(enc.encode("\uFEFF")),"\uFEFF");
 const fatal = new TextDecoder("utf-8",{fatal:true});
 fatal.decode(enc.encode("é").subarray(0,1),{stream:true});
 assert_throws_js(TypeError,()=>fatal.decode());
 assert_equals(fatal.decode(enc.encode("ok")), "ok");
 `)
}

func TestURL(t *testing.T) {
	checkPlatform(t, `
 const anchor = document.createElement("a");
 anchor.href = "https://example.org/start?q=1";
 anchor.pathname = "a b";
 assert_equals(anchor.href, "https://example.org/a%20b?q=1");
 const url = new URL("../a b?q=a+b&q=%FF#top", "https://EXAMPLE.org:443/book/part/");
 assert_equals(url.href, "https://example.org/book/a%20b?q=a+b&q=%FF#top");
 assert_equals(url.origin,"https://example.org");
 assert_array_equals(url.searchParams.getAll("q"),["a b","�"]);
 url.pathname="c#d?";
 url.searchParams.set("q","a+b");
 url.hostname="bücher.example";
 url.port="8080";
 assert_equals(url.href,"https://xn--bcher-kva.example:8080/c%23d%3F?q=a%2Bb#top");
 assert_equals(new URL("http://[::1]:80/").hostname,"[::1]");
 assert_false(URL.canParse("https://example.com:65536/"));
 assert_throws_js(TypeError,()=>new URL("relative"));
 const link=new URL("https://example.org:8443/a/%2e%2e/b");
 link.host="example.com";
 assert_equals(link.href,"https://example.com:8443/b");
 link.pathname="a ";
 link.search="q=x ";
 link.hash="y ";
 assert_equals(link.href,"https://example.com:8443/a%20?q=x%20#y%20");
 assert_equals(document.location.href,"https://example.invalid/");
 `)
}

func TestLinkAddress(t *testing.T) {
	checkPlatform(t, `
 const link=document.createElement("a");
 link.pathname="/lost";
 assert_equals(link.hasAttribute("href"),false);
 link.href="https://example.org/a/b?q=1#top";
 link.pathname="/c";
 link.search="?r=2";
 link.hash="";
 link.port="8080";
 link.origin="https://example.com";
 assert_equals(link.getAttribute("href"),"https://example.org:8080/c?r=2");
 const plain=document.createElement("div");
 assert_equals(plain.port,undefined);
 plain.port=5;
 assert_equals(plain.port,5);
 `)
}

func TestStructuredCloneResizableViews(t *testing.T) {
	checkPlatform(t, `
 const buffer = new ArrayBuffer(16,{maxByteLength:32});
 const views = [new DataView(buffer,8),new DataView(buffer,8,8),
                new Uint8Array(buffer,8),new Uint8Array(buffer,8,8)];
 buffer.resize(4);
 for (const view of views) {
   assert_throws_dom("DataCloneError",()=>structuredClone(view,{transfer:[buffer]}));
   assert_equals(buffer.byteLength,4);
 }
 buffer.resize(16);
 const copies = structuredClone(views,{transfer:[buffer]});
 copies[0].buffer.resize(32);
 assert_array_equals(copies.map(v=>v.byteLength),[24,8,24,8]);
 assert_equals(buffer.byteLength,0);
 `)
}

func TestStructuredClone(t *testing.T) {
	checkPlatform(t, `
 const key={hello:"world"};
 const buf=new TextEncoder().encode("abcd").buffer;
 const data={map:new Map([[key,new Set([key])]]), key, u8:new Uint8Array(buf,1), dv:new DataView(buf,2)};
 data.self=data;
 Object.defineProperty(data,"__proto__",{value:key,enumerable:true});
 const result=structuredClone(data);
 assert_true(result.self===result);
 assert_not_equals(result.key,key);
 assert_true(result.map.get(result.key).has(result.key));
 assert_equals(result.__proto__,result.key);
 assert_equals(Object.getPrototypeOf(result),Object.prototype);
 assert_true(result.dv.buffer===result.u8.buffer);
 result.u8[1]=1;
 assert_equals(result.dv.getUint8(0),1);
 assert_equals(new Uint8Array(buf)[2],99);
 for(const item of [document,()=>{},Symbol(),Promise.resolve(),new WeakMap(),new URL("https://example.org/")]){
   assert_throws_dom("DataCloneError",()=>structuredClone({item},{transfer:[buf]}));
 }
 assert_throws_dom("DataCloneError",()=>structuredClone(buf,{transfer:[buf,buf]}));
 assert_equals(buf.byteLength,4);
 const immutable=new ArrayBuffer(8).transferToImmutable();
 assert_throws_dom("DataCloneError",()=>structuredClone(immutable,{transfer:[immutable]}));
 assert_throws_js(TypeError,()=>new TextEncoder().encodeInto("x",new Uint8Array(immutable)));
 const transferred=structuredClone(data,{transfer:[buf]});
 assert_equals(buf.byteLength,0);
 assert_equals(transferred.dv.getUint8(0),99);
 assert_throws_dom("DataCloneError",()=>structuredClone(buf));
 `)
}

// What the limits stop is said in the console, so that a page that waits
// for it for ever can be understood.
func TestLimitNotes(t *testing.T) {
	const src = `
 const x = new XMLHttpRequest();
 x.open("POST", "/x"); x.onerror = () => console.log("failed"); x.send("a".repeat(60000));
 setTimeout(() => console.log("ran"), 70000);`
	for _, trace := range []bool{false, true} {
		var lines []string
		s, err := Start(t.Context(), protocol.Inline([]string{src}), nil,
			protocol.Window{URL: "https://example.org/", Base: "https://example.org/", FetchLimit: 2, TraceAPIs: trace},
			func(err error) { t.Error(err) }, func(n protocol.Note) { lines = append(lines, n.Text) },
			func(protocol.FetchRequest) *content.FetchResponse { t.Error("sent"); return nil })
		if err != nil {
			t.Fatal(err)
		}
		for range 2 {
			if turn, err := s.Turn(t.Context(), protocol.Event{Tick: true}, nil); err != nil || turn.Wake != 0 {
				t.Fatal(turn, err)
			}
		}
		log := strings.Join(lines, "\n")
		paused := 0
		if trace {
			paused = 1
		}
		if strings.Count(log, "over the limit of about 48 KiB") != 1 || !strings.Contains(log, "failed") ||
			strings.Count(log, "timers and frames are paused") != paused {
			t.Fatal(trace, log)
		}
	}
}

func TestLoadTimerLimit(t *testing.T) {
	s, err := Start(t.Context(), protocol.Inline([]string{`setTimeout(() => {}, 50000)`}), nil, protocol.Window{URL: "https://example.org/"},
		func(err error) { t.Error(err) }, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if turn, err := s.Turn(t.Context(), protocol.Event{Tick: true}, nil); err != nil || turn.Wake < 40 || turn.Wake > 50 {
		t.Fatal(turn.Wake, err)
	}
}
