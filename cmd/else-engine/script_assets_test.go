package main

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/elsebrowser/else/internal/lib/ipc"
	"github.com/elsebrowser/else/internal/network/snapshot"
	"github.com/elsebrowser/else/internal/supervisor/service"
)

const scriptSite = "https://page.example"
const scriptCDN = "https://cdn.example"

type scriptResponse struct{ media, body string }

func (s scriptResponse) RoundTrip(req *http.Request) (*http.Response, error) {
	return &http.Response{Request: req, StatusCode: 200, Header: http.Header{"Content-Type": {s.media}}, Body: io.NopCloser(strings.NewReader(s.body)), ContentLength: int64(len(s.body))}, nil
}

// Snapshot replay rejects any request carrying a Cookie header. A path-scoped
// cookie lets the initial page load. Both declared and script-added private
// images must carry it and therefore fail replay.
func scriptArchive(t *testing.T) []byte {
	t.Helper()
	session := snapshot.Record()
	record := func(kind, address, media, body string) {
		req, err := http.NewRequest("GET", address, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := session.Wrap(kind, scriptResponse{media, body}).RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = io.Copy(io.Discard, resp.Body); err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	record("Document", scriptSite+"/page", "text/html", `<!doctype html><title>original</title>
 <meta http-equiv="Content-Security-Policy" content="frame-src https://challenges.cloudflare.com">
 <link rel=stylesheet href="https://cdn.example/site.css">
 <img src="/private/original.svg"><img src="https://cdn.example/declared.svg">
 <img id="added"><img id="other">
 <script src="/private/main.js"></script><script type=module src="/private/module.js"></script>
 <script src="https://challenges.cloudflare.com/widget.js"></script>
 <script>
 if (!navigator.cookieEnabled || document.cookie !== "") throw Error("cookie settings");
 document.cookie = "visible=1; Path=/; Secure";
 if (document.cookie !== "visible=1") throw Error("cookie round trip");
 document.cookie = "visible=; Path=/; Max-Age=0";
 if (document.cookie !== "") throw Error("cookie deletion");
 document.querySelector("#added").setAttribute("src","/private/new.svg");
 document.querySelector("#other").setAttribute("src","https://cdn.example/declared.svg?changed");
 const frame=document.createElement("iframe");
 frame.src="https://challenges.cloudflare.com/verify";
 document.body.appendChild(frame);
 const result = new Promise(resolve => {
   window.onmessage = event => {
     if(event.origin !== "https://challenges.cloudflare.com" || event.source !== frame.contentWindow ||
        frame.contentDocument || event.source.document || !window.widget) throw Error("foreign window");
     if(event.data==="ready") event.source.postMessage({step:"ok"},event.origin);
     if(event.data==="done") resolve();
   };
 });
 document.body.style.backgroundImage="url(https://other.example/new.svg)";
 fetch("/private/default").catch(()=>{});
 Promise.all([result,fetch("/private/data", {credentials:"omit"}).then(r=>r.text())]).then(([,v])=>document.querySelector("title").textContent=v);
 </script>`)
	record("Script", scriptSite+"/private/main.js", "text/javascript", `throw Error("private script")`)
	record("Script", scriptSite+"/private/module.js", "text/javascript", `document.querySelector("body").setAttribute("style","background-image:url(https://other.example/new.svg)")`)
	record("Script", "https://challenges.cloudflare.com/widget.js", "text/javascript", "window.widget=true")
	record("Frame", "https://challenges.cloudflare.com/verify", "text/html", `<p>Verify</p><script src="/inside.js"></script>`)
	record("Script", "https://challenges.cloudflare.com/inside.js", "text/javascript", `
 if (window.widget || parent.document || document.cookie) throw Error("parent leaked");
 window.onmessage=e=>{
    if(e.source===parent && e.origin==="https://page.example" && e.data.step==="ok") {
      document.querySelector("p").textContent="complete";
      parent.postMessage("done",e.origin);
    }
 };
 parent.postMessage("ready","*");`)
	record("Fetch", scriptSite+"/private/data", "text/plain", "anonymous")
	record("Stylesheet", scriptCDN+"/site.css", "text/css", `body{color:black}`)
	for _, address := range []string{scriptCDN + "/declared.svg", scriptSite + "/private/original.svg", scriptSite + "/private/new.svg"} {
		record("Image", address, "image/svg+xml", `<svg width="10" height="10" xmlns="http://www.w3.org/2000/svg"><rect width="10" height="10"/></svg>`)
	}
	data, err := session.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func checkScriptAssets(t *testing.T) {
	t.Helper()
	var in, out bytes.Buffer
	cookie := ipc.StoredCookie{Origin: scriptSite, Name: "session", Value: "synthetic", Path: "/private", Secure: true, HTTPOnly: true, Expires: time.Now().Add(time.Hour).UnixMilli()}
	for _, r := range []request{
		{Type: "snapshotChunk", Snapshot: scriptArchive(t)},
		{Type: "snapshotStart", Action: "replay"},
		{Type: "layout", Native: true, Cookies: true, StoredCookies: []ipc.StoredCookie{cookie}, Generation: 1, RequestID: 1, URL: scriptSite + "/page", Width: 480, Viewport: 300, Scale: 1},
		{Type: "network", Generation: 1},
		{Type: "snapshotFinish"},
	} {
		if err := json.NewEncoder(&in).Encode(r); err != nil {
			t.Fatal(err)
		}
	}
	if err := service.Serve(t.Context(), &in, &out, fixturePeer); err != nil {
		t.Fatal(err)
	}
	rd := bufio.NewReader(&out)
	for _, want := range []string{"snapshotChunk", "snapshotStart", "layout", "network", "snapshotFinish"} {
		h, data := readFrame(t, rd)
		if h.Type != want {
			t.Fatalf("%s returned %s: %s", want, h.Type, h.Text)
		}
		if want == "layout" && h.Title != "anonymous" {
			t.Fatalf("script result %q", h.Title)
		}
		if want == "network" {
			var rows []ipc.RequestInfo
			if err := json.Unmarshal(data, &rows); err != nil {
				t.Fatal(err)
			}
			expected := map[string]int{
				"https://challenges.cloudflare.com/verify":    200,
				"https://challenges.cloudflare.com/widget.js": 200,
				"https://challenges.cloudflare.com/inside.js": 200,
				scriptSite + "/page":                          200, scriptSite + "/private/original.svg": 0, scriptSite + "/private/new.svg": 0, scriptSite + "/private/main.js": 0, scriptSite + "/private/module.js": 0, scriptSite + "/private/default": 0, scriptSite + "/private/data": 200, scriptCDN + "/declared.svg": 200, scriptCDN + "/site.css": 200}
			for _, row := range rows {
				if status, ok := expected[row.URL]; !ok || status != row.Status {
					t.Errorf("unexpected exchange %+v", row)
				}
				delete(expected, row.URL)
			}
			if len(expected) > 0 {
				t.Errorf("missing exchanges %v", expected)
			}
		}
	}
}

func signedScriptAssets(t *testing.T) {
	nativeFixture(t, "--script-assets-fixture", base64.StdEncoding.EncodeToString(scriptArchive(t)))
}
