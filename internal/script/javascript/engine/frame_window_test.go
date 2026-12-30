package engine

import (
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/script/protocol"

	"golang.org/x/net/html"
)

// The window of a blank frame can be used in place of the page's own.
func TestBlankFrameWindow(t *testing.T) {
	const source = `
 const frame = document.createElement("iframe");
 document.body.append(frame);
 const w = frame.contentWindow, bad = [];
 const check = (name, test) => { try { if (test() !== true) bad.push(name); } catch (e) { bad.push(name + ": " + e); } };
 for (const name of ["Math", "JSON", "Reflect", "Intl", "eval", "parseInt", "encodeURIComponent", "atob", "btoa", "console", "crypto", "fetch",
  "localStorage", "navigator", "performance", "queueMicrotask", "screen", "setTimeout", "clearTimeout", "structuredClone", "Element", "Event"])
  check(name, () => typeof w[name] === typeof window[name] && w[name] !== undefined);
 check("own realm", () => w.Array !== Array && w.Object !== Object && w.JSON !== JSON && !(new w.Array() instanceof Array));
 check("global", () => new w.Function("return this")() === w && w.eval("typeof navigator") === "object" && w.globalThis === w);
 check("apart", () => { w.eval("var kept = 1"); w.navigator = 1; return typeof kept === "undefined" && w.kept === 1 && typeof navigator === "object"; });
 check("same", () => w.crypto === crypto && w.navigator === 1 && w.frames === w && w.length === 0);
 check("document", () => w.document.defaultView === w && w.document.readyState === "complete" && w.document === frame.contentDocument && w.eval("document") === w.document);
 check("parent", () => w.parent.document === document && w.frameElement === frame);
 w.setTimeout(() => console.log("timer"), 0);
 check("native", () => w.Function.prototype.toString.call(w.Math.max).includes("native code"));
 check("identity", () => w instanceof w.Window && w instanceof Window && Object.prototype.toString.call(w) === "[object Window]");
 check("selection", () => w.getSelection() === w.document.getSelection() && w.getSelection() !== getSelection());
 check("viewport", () => w.visualViewport !== visualViewport && w.visualViewport.scale === 1 && w.visualViewport.height === w.innerHeight);
 for (const name of Object.getOwnPropertyNames(window)) if (name.startsWith("on")) check(name, () => name in w && w[name] === null);
 let heard = "";
 w.onclick = e => heard += e.type + (e.currentTarget === w);
 w.onerror = message => { heard += message; return true; };
 onclick = () => heard += "page";
 w.document.body.click();
 w.dispatchEvent(new ErrorEvent("error", {message: "failed"}));
 check("handlers", () => heard === "clicktruefailed");
 const add = (doc, code, src) => {
  const script = doc.createElement("script");
  if (src) script.src = src; else script.textContent = code;
  script.onload = () => console.log("loaded " + w.outside);
  doc.body.append(script);
 };
 add(w.document, "var inside = [window !== parent, frameElement !== null, document.currentScript?.ownerDocument === document, parent.document.currentScript === null, this === window].join(); console.log('ran ' + inside)");
 add(w.document, "", "/frame.js");
 const boxed = document.createElement("iframe");
 boxed.setAttribute("sandbox", "allow-same-origin");
 document.body.append(boxed);
 if (boxed.contentDocument) add(boxed.contentDocument, "console.log('sandboxed')");
 const gone = document.createElement("iframe");
 document.body.append(gone);
 add(gone.contentDocument, "console.log('removed')");
 gone.remove();
 const written = document.createElement("iframe");
 document.body.append(written);
 written.contentDocument.open();
 written.contentDocument.write("<p>text<script>console.log('written ' + (window !== parent) + document.querySelector('p').textContent)</scr" + "ipt>");
 written.contentDocument.close();
 setTimeout(() => console.log("apart " + (typeof inside) + w.inside), 0);
 const other = document.createElement("iframe");
 document.body.append(other);
 other.contentWindow;
 other.remove();
 check("removed", () => other.contentWindow === null && other.contentDocument === null);
 console.log("bad: " + bad.join(", "));`
	doc, err := html.Parse(strings.NewReader("<!doctype html><body>"))
	if err != nil {
		t.Fatal(err)
	}
	var said []string
	s, err := Start(t.Context(), protocol.Inline([]string{source}), doc,
		protocol.Window{URL: "https://example.org/", Base: "https://example.org/", FetchLimit: 8, ImportLimit: 8},
		func(err error) { t.Error(err) }, func(n protocol.Note) { said = append(said, n.Text) },
		func(q protocol.FetchRequest) *content.FetchResponse {
			if q.URL != "https://example.org/frame.js" {
				return nil
			}
			return &content.FetchResponse{Status: 200, URL: q.URL, Body: []byte("var outside = window !== parent")}
		})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Turn(t.Context(), protocol.Event{Tick: true}, nil); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(said, "|")
	for _, want := range []string{"bad: |", "timer", "ran true,true,true,true,true", "loaded true", "written truetext", "apart undefinedtrue,true,true,true,true"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in %s", want, got)
		}
	}
	for _, not := range []string{"sandboxed", "removed"} {
		if strings.Contains(got, not) {
			t.Errorf("%q in %s", not, got)
		}
	}
}

func TestFrameViewportPercentage(t *testing.T) {
	interopScript(t, `<!doctype html><iframe style="width:200px;height:100px"></iframe>`, `
 const frame=document.querySelector("iframe"), doc=frame.contentDocument;
 doc.body.innerHTML='<style>*{margin:0} html,body{height:100%} div{height:calc(1dvw + 10%)}</style><div></div>';
 const size=frame.contentWindow.getComputedStyle(doc.querySelector("div")).height;
 if(size!=="12px") throw Error(size);
 `)
}
