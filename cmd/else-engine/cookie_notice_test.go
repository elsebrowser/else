package main

import (
	"archive/zip"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/elsebrowser/else/internal/dom/document"
	"github.com/elsebrowser/else/internal/lib/ipc"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/script/protocol"
	"golang.org/x/net/html"
)

const goBanner = `<section class="Cookie-notice js-cookieNotice"><div>go.dev uses cookies from Google to deliver and enhance the quality of its services and to analyze traffic. <a target=_blank href="https://policies.google.com/technologies/cookies">Learn more.</a></div><div><button class="go-Button">Okay</button></div></section>`

func TestCookieNotice(t *testing.T) {
	e, r, first := moving(t, "<p>Keep me</p>"+goBanner)
	e.prepared.Page.URL.Host = "pkg.go.dev"
	buttonVisible := func(h event) bool {
		for _, run := range h.Runs {
			if run.Text == "Okay" {
				return true
			}
		}
		return false
	}
	if !buttonVisible(first) || len(first.Links) == 0 {
		t.Fatal("notice missing before opt-out")
	}
	r.CookieOptOut = true
	hidden, err := e.layoutReply(r)
	if err != nil || hidden.CookieOutcome != "hidden" || buttonVisible(hidden) || len(hidden.Links) > 0 || goNotice(e.prepared) == nil {
		t.Fatalf("not hidden or DOM lost: %+v %v", hidden.Controls, err)
	}
	r.CookieOptOut = false
	restored, err := e.layoutReply(r)
	if err != nil || restored.CookieOutcome != "" || !buttonVisible(restored) || len(restored.Links) == 0 {
		t.Fatalf("not restored %+v %v", restored.Controls, err)
	}
	visible := strings.Replace(goBanner, "js-cookieNotice", "js-cookieNotice Cookie-notice--visible", 1)
	for _, tc := range []struct{ markup, want string }{{goBanner, ""}, {visible, "hidden"}} {
		e, r, _ := moving(t, "<style>.Cookie-notice{display:none}.Cookie-notice--visible{display:flex}</style>"+tc.markup)
		e.prepared.Page.URL.Host = "pkg.go.dev"
		r.CookieOptOut = true
		if h, err := e.layoutReply(r); err != nil || h.CookieOutcome != tc.want {
			t.Errorf("dynamic visibility: got %q, want %q, %v", h.CookieOutcome, tc.want, err)
		}
	}
	for _, prefix := range []string{"<body inert>", "<style>body{overflow:hidden}</style>", "<div aria-modal=true></div>", goBanner} {
		e, r, _ := moving(t, prefix+goBanner)
		e.prepared.Page.URL.Host = "pkg.go.dev"
		r.CookieOptOut = true
		if h, err := e.layoutReply(r); err != nil || h.CookieOutcome != "" {
			t.Errorf("%s: %q %v", prefix, h.CookieOutcome, err)
		}
	}
}

func TestRecordedCookieNotices(t *testing.T) {
	base := os.Getenv("ELSE_RECORDINGS")
	if base == "" {
		base = "../../testdata/recordings"
	}
	for _, site := range []string{"go-pkg", "typescript", "smashing", "nytimes", "reuters", "washpost", "good-food", "spiegel"} {
		t.Run(site, func(t *testing.T) {
			files, _ := filepath.Glob(filepath.Join(base, site+"-202612*", "02-1280x900-responses.zip"))
			if len(files) == 0 {
				t.Skip("local recording unavailable")
			}
			z, err := zip.OpenReader(files[0])
			if err != nil {
				t.Fatal(err)
			}
			defer z.Close()
			name := "0000.html"
			for _, file := range z.File {
				if filepath.Ext(file.Name) == ".html" {
					name = file.Name
					break
				}
			}
			f, err := z.Open(name)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			doc, err := html.Parse(f)
			if err != nil {
				t.Fatal(err)
			}
			p := &layout.Prepared{Page: &document.Page{DOM: doc, URL: &url.URL{Scheme: "https", Host: "pkg.go.dev"}}}
			if (goNotice(p) != nil) != (site == "go-pkg") || protocol.CookieRejectButton(doc) != nil {
				t.Error("unexpected choice")
			}
		})
	}
}

func TestSupervisedCookieOptOut(t *testing.T) {
	scriptWorkers(t)
	const banner = `<div id=onetrust-banner-sdk><button type=button id=onetrust-reject-all-handler>Reject all</button></div>`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<!doctype html><body><main>Page</main><script>
 let closed=false;
 window.OneTrust={IsAlertBoxClosed:()=>closed,GetDomainData:()=>({Groups:[{Status:"always active",CustomGroupId:"C0001"},{Status:"inactive",CustomGroupId:"C0002"}]})};
 function insert(){
 document.querySelector("main").innerHTML='`+banner+`';
 const b=document.querySelector("button");
 b.onclick=()=>{closed=true;window.OnetrustActiveGroups=",C0001,";b.textContent="Refused"};
 if(location.pathname==="/hidden") b.style.opacity="0";
 }
 if(location.pathname==="/expired"||location.pathname==="/late")addEventListener("scroll",insert,{once:true});
 else setTimeout(insert,10);
 </script>`)
	}))
	defer srv.Close()
	for _, path := range []string{"/", "/hidden", "/off", "/manual", "/cancel", "/pause", "/late", "/expired", "/noscript"} {
		t.Run(path, func(t *testing.T) {
			tab := newTab(t)
			r := request{Type: "layout", URL: srv.URL + path, RequestID: 1, Generation: 1, Scale: 1, Width: 400, Viewport: 300, Motion: true, Native: true, CookieOptOut: path != "/off"}
			r.DisableJavaScript = path == "/noscript"
			if path == "/pause" {
				r.CookiePause = "127.0.0.1"
			}
			h, err := tab.layoutReply(r)
			if err != nil {
				t.Fatal(err)
			}
			if path == "/" {
				_, _, err := tab.render(request{Type: "frame", Generation: 0, Scale: 1, RequestID: 2, LayoutID: h.LayoutID, Time: 1, CookieOptOut: true})
				if err == nil {
					t.Fatal("accepted stale navigation")
				}
			}
			for i := range 15 {
				frame := request{Type: "frame", Generation: 1, Scale: 1, RequestID: int64(i + 3), LayoutID: h.LayoutID, Time: float64(i + 1), CookieOptOut: r.CookieOptOut && path != "/cancel"}
				frame.CookiePause = r.CookiePause
				if path == "/expired" || path == "/late" {
					frame.Top = 1
				}
				if path == "/expired" && i > 0 {
					frame.Time += 10
				}
				if path == "/manual" && i == 0 {
					frame.Keys = []ipc.Key{{Key: "Tab"}}
				}
				h, _, err = tab.render(frame)
				if err != nil || h.Motion == nil || (!r.DisableJavaScript && !h.Motion.Scripted) {
					t.Fatalf("frame %d: %+v %v", i, h, err)
				}
				if h.Motion.CookieOutcome != "" || h.Motion.Wake == nil {
					break
				}
				time.Sleep(15 * time.Millisecond)
			}
			want := ""
			if path == "/" || path == "/late" {
				want = "rejected"
			}
			if h.Motion.CookieOutcome != want || h.Motion.Wake != nil {
				t.Fatalf("want %q got %+v", want, h.Motion)
			}
		})
	}
}
