package engine

import (
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/script/protocol"

	"golang.org/x/net/html"
)

func TestStartupTimers(t *testing.T) {
	root, _ := html.Parse(strings.NewReader("<p></p>"))
	scripts := protocol.Inline([]string{`
 const p=document.querySelector("p"), add=s=>p.textContent+=s;
 const id=setTimeout(add,0,"bad");clearTimeout(id);
 try{setTimeout("bad")}catch(e){add("safe-")}
 setTimeout(add,5000,"late");
 window.addEventListener("load",()=>add("load"));
 setTimeout(function(x){if(this===window)add(x);setTimeout(add,0,"b");fetch("/").then(()=>setTimeout(add,0,"c"))},0,"a");
 setTimeout(add,0,"d");
 `})
	if err := RunDocument(t.Context(), scripts, root, protocol.Window{FetchLimit: 1}, func(err error) { t.Error(err) }, func(protocol.FetchRequest) *content.FetchResponse { return &content.FetchResponse{Status: 200} }); err != nil {
		t.Fatal(err)
	}
	if got := root.LastChild.LastChild.FirstChild.FirstChild.Data; got != "safe-loadadbc" {
		t.Fatal(got)
	}
}
func TestTimerBound(t *testing.T) {
	root, _ := html.Parse(strings.NewReader("<p></p>"))
	if err := runInline(t, []string{`function repeat(){document.body.append("x");setTimeout(repeat)}setTimeout(repeat)`}, root, protocol.Window{}); err != nil {
		t.Fatal(err)
	}
	count := 0
	for n := range root.LastChild.LastChild.ChildNodes() {
		if n.Type == html.TextNode {
			count++
		}
	}
	if count != maxTimers {
		t.Fatal(count)
	}
}

// The load event waits for the frames, so what it adds comes late.
func TestScriptAddedLate(t *testing.T) {
	root, _ := html.Parse(strings.NewReader(`<p></p><iframe src="/frame"></iframe>`))
	const at = "https://example.com/"
	scripts := protocol.Inline([]string{`
 const add=src=>{const s=document.createElement("script");s.src=src;document.body.append(s)};
 window.addEventListener("load",()=>add("/first.js"));
 `})
	bodies := map[string]string{
		at + "frame":     "<p>frame",
		at + "first.js":  `document.querySelector("p").append("first");setTimeout(()=>add("/second.js"),10)`,
		at + "second.js": `document.querySelector("p").append(" second")`,
	}
	fetch := func(r protocol.FetchRequest) *content.FetchResponse {
		return &content.FetchResponse{Status: 200, URL: r.URL, Body: []byte(bodies[r.URL])}
	}
	w := protocol.Window{URL: at, Base: at, FetchLimit: 4, ImportLimit: 4}
	if err := RunDocument(t.Context(), scripts, root, w, func(err error) { t.Error(err) }, fetch); err != nil {
		t.Fatal(err)
	}
	if p := root.LastChild.LastChild.FirstChild; p.FirstChild == nil || p.LastChild.Data != " second" {
		t.Fatal("a script added while the page loaded did not run")
	}
}
