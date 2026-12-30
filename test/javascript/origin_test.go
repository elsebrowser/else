package javascript

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/elsebrowser/else/internal/browser/session"
	"github.com/elsebrowser/else/internal/css/selector"
	"github.com/elsebrowser/else/internal/network/client"
)

// exampleTransport keeps the public HTTPS URL for every policy decision and
// routes only the final exchange to a loopback fixture. Anything that is not
// an HTTPS .example origin should have been refused before reaching it.
type exampleTransport struct {
	t      *testing.T
	local  *http.Transport
	server *url.URL
}

func (f exampleTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != "https" || !strings.HasSuffix(req.URL.Hostname(), ".example") {
		f.t.Errorf("request escaped origin policy: %s", req.URL)
		return nil, errors.New("not a fixture origin")
	}
	local := req.Clone(req.Context())
	local.Host = req.URL.Host
	local.URL.Scheme, local.URL.Host = f.server.Scheme, f.server.Host
	resp, err := f.local.RoundTrip(local)
	if resp != nil {
		resp.Request = req
	}
	return resp, err
}

// exampleClient serves every https://*.example origin from one handler,
// which tells them apart by the Host header. Cookies and the cache are on,
// as in the Mac app, so the tests can show that neither crosses an origin.
func exampleClient(t *testing.T, handler http.HandlerFunc) *client.Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	target, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	local := &http.Transport{}
	t.Cleanup(local.CloseIdleConnections)
	c := client.New()
	c.SetCookies(true, nil)
	c.SetCache(true, false)
	c.WrapTransport = func(string, http.RoundTripper) http.RoundTripper { return exampleTransport{t, local, target} }
	return c
}

// scripted collects worker diagnostics. Refused imports are reported by
// design, so the tests log them instead of failing.
func scripted(t *testing.T, c *client.Client) *session.Session {
	b := session.New(c)
	b.EnableJavaScript(func(err error) { t.Logf("worker: %.200s", err) })
	return b
}

func result(t *testing.T, b *session.Session) string {
	t.Helper()
	nodes := selector.QueryAll(b.Page().DOM, "p")
	if len(nodes) == 0 || nodes[0].FirstChild == nil {
		return ""
	}
	return nodes[0].FirstChild.Data
}

// TestJavaScriptOrigins runs the same page against a pair of loopback
// origins on real sockets and a pair of public HTTPS origins. Every blocked
// case must fail before the other origin receives a single request.
func TestJavaScriptOrigins(t *testing.T) {
	requireWorker(t)
	// own and other are origins such as https://one.example.
	site := func(t *testing.T, own, other string, cookies *sync.Map) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if !strings.HasSuffix(own, "://"+r.Host) {
				t.Errorf("other origin received %s %s", r.Method, r.URL.Path)
				return
			}
			wantCookie := ""
			if strings.HasPrefix(own, "https://") {
				wantCookie = "id=secret"
			}
			if (strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/js/")) && (r.Header.Get("Cookie") != wantCookie || r.Header.Get("Referer") != "" || r.Header.Get("Origin") != "") {
				t.Errorf("unexpected script credentials or referrer: %s %v", r.URL.Path, r.Header)
			}
			switch r.URL.Path {
			case "/page":
				cookies.Store(r.Header.Get("Cookie"), true)
				w.Header().Set("Set-Cookie", "id=secret; Secure; Path=/")
				w.Header().Set("Content-Type", "text/html")
				fmt.Fprintf(w, `<p>static</p>
 <script>window.ran=[]</script>
 <script src="/js/own.js"></script>
 <script src="/js/hop.js"></script>
 <script src="%[1]s/js/foreign.js"></script>
 <script src="/js/out.js"></script>
 <script>
 const inserted=document.createElement('script');
 inserted.src=%[1]q+'/js/foreign.js';
 document.body.appendChild(inserted);
 (async()=>{
  const own=location.origin, other=%[1]q;
  const get=async u=>{
   try{const r=await fetch(u);return r.status+':'+r.url.replace(own,'')+':'+await r.text()}
   catch(e){return e instanceof TypeError?'blocked':'error'}
  };
  const out=[ran.join(',')];
  for(const u of [own+'/api/data','/api/hop1','/api/hop2',other+'/api/data','/api/out','/api/out2',other+'/api/back'])out.push(await get(u));
  document.querySelector('p').textContent=out.join(' ');
 })();
 </script>`, other)
			case "/js/own.js", "/js/landed.js":
				w.Header().Set("Content-Type", "text/javascript")
				fmt.Fprintf(w, "ran.push(%q)", strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/js/"), ".js"))
			case "/js/hop.js":
				http.Redirect(w, r, "/js/landed.js", 302)
			case "/js/out.js":
				http.Redirect(w, r, other+"/js/foreign.js", 302)
			case "/api/data":
				fmt.Fprint(w, "ok")
			case "/api/hop1":
				http.Redirect(w, r, "/api/data", 302)
			case "/api/hop2":
				http.Redirect(w, r, own+"/api/hop1", 307)
			case "/api/out":
				http.Redirect(w, r, other+"/api/data", 302)
			case "/api/out2":
				http.Redirect(w, r, "/api/out", 302)
			default:
				t.Errorf("unexpected request %s", r.URL)
			}
		}
	}
	const want = "own,landed 200:/api/data:ok 200:/api/data:ok 200:/api/data:ok blocked blocked blocked blocked"
	t.Run("local", func(t *testing.T) {
		var handler http.HandlerFunc
		serve := func(w http.ResponseWriter, r *http.Request) { handler(w, r) }
		own, other := httptest.NewServer(http.HandlerFunc(serve)), httptest.NewServer(http.HandlerFunc(serve))
		defer own.Close()
		defer other.Close()
		handler = site(t, own.URL, other.URL, new(sync.Map))
		b := scripted(t, client.New())
		if err := b.Open(t.Context(), own.URL+"/page"); err != nil {
			t.Fatal(err)
		}
		if got := result(t, b); got != want {
			t.Errorf("got  %q\nwant %q", got, want)
		}
	})
	t.Run("https", func(t *testing.T) {
		var cookies sync.Map
		b := scripted(t, exampleClient(t, site(t, "https://one.example", "https://two.example", &cookies)))
		for range 2 {
			if err := b.Open(t.Context(), "https://one.example/page"); err != nil {
				t.Fatal(err)
			}
			if got := result(t, b); got != want {
				t.Errorf("got  %q\nwant %q", got, want)
			}
		}
		// The second visit proves the jar retained the same cookie as the script requests.
		if _, sent := cookies.Load("id=secret"); !sent {
			t.Error("document cookie was never stored, so the fetch check proves nothing")
		}
	})
}

// TestJavaScriptModuleCORS loads modules for https://one.example from two
// other HTTPS origins by static import, dynamic import and script src.
func TestJavaScriptModuleCORS(t *testing.T) {
	requireWorker(t)
	const one, two, three = "https://one.example", "https://two.example", "https://three.example"
	// Each name is a module on two.example unless a host is given. The
	// suffix selects how it is imported, so no case reuses a cached load.
	cases := []struct {
		url string
		ok  bool
	}{
		{one + "/m/own.js", true},
		{two + "/m/none.js", false},
		{two + "/m/star.js", true},
		{two + "/m/exact.js", true},
		{two + "/m/wrong.js", false},
		{two + "/m/duplicate.js", false},
		{one + "/m/to-star.js", true},    // same origin, then a foreign hop with approval
		{one + "/m/to-none.js", false},   // same origin, then a foreign hop without it
		{two + "/m/hop-null.js", true},   // a second foreign origin must approve "null"
		{two + "/m/hop-star.js", true},   // or everyone
		{two + "/m/hop-exact.js", false}, // naming the page origin is no longer enough
		{two + "/m/bare-hop.js", false},  // the redirect itself needs approval
		{"http://two.example/m/star.js", false},
		{"https://127.0.0.1/m/star.js", false},
		{"http://localhost:9/m/star.js", false},
	}
	var seen sync.Map
	c := exampleClient(t, func(w http.ResponseWriter, r *http.Request) {
		origin := "https://" + r.Host
		name := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/m/"), ".js")
		if strings.HasPrefix(r.URL.Path, "/m/") {
			seen.Store(origin+r.URL.Path, true)
			if origin != one {
				want := one
				if origin == three {
					want = "null"
				}
				if r.Header.Get("Origin") != want || r.Header.Get("Cookie") != "" || r.Header.Get("Referer") != "" {
					t.Errorf("%s%s: unexpected Origin, Cookie or Referer in %v", origin, r.URL.Path, r.Header)
				}
				w.Header().Set("Set-Cookie", "tracked=1; Secure; Path=/")
			}
			w.Header().Set("Content-Type", "text/javascript")
		} else {
			w.Header().Set("Content-Type", "text/html")
		}
		allow := func(values ...string) {
			for _, v := range values {
				w.Header().Add("Access-Control-Allow-Origin", v)
			}
		}
		switch origin + r.URL.Path {
		case two + "/visit":
			w.Header().Set("Set-Cookie", "id=two; Secure; Path=/")
			fmt.Fprintf(w, "<p>%s</p>", r.Header.Get("Cookie"))
			return
		case one + "/page":
			var page strings.Builder
			page.WriteString("<p>static</p><script>window.ran=[]</script>\n")
			var dynamic []string
			for _, tc := range cases {
				fmt.Fprintf(&page, "<script type=module>import %q</script>\n", tc.url+"?static")
				fmt.Fprintf(&page, "<script type=module src=%q></script>\n", tc.url+"?src")
				dynamic = append(dynamic, fmt.Sprintf("%q", tc.url+"?dynamic"))
			}
			fmt.Fprintf(&page, `<script type=module>
 (async()=>{
  for(const u of [%s]){try{await import(u)}catch(e){}}
  document.querySelector('p').textContent=ran.join(' ');
 })();
 </script>`, strings.Join(dynamic, ","))
			fmt.Fprint(w, page.String())
			return
		case one + "/m/own.js":
		case one + "/m/to-star.js":
			http.Redirect(w, r, two+"/m/star.js?"+r.URL.RawQuery, 302)
			return
		case one + "/m/to-none.js":
			http.Redirect(w, r, two+"/m/none.js?"+r.URL.RawQuery, 302)
			return
		case two + "/m/none.js":
		case two + "/m/star.js":
			allow("*")
		case two + "/m/exact.js":
			allow(one)
		case two + "/m/wrong.js":
			allow(three)
		case two + "/m/duplicate.js":
			allow("*", "*")
		case two + "/m/hop-null.js", two + "/m/hop-star.js", two + "/m/hop-exact.js":
			allow("*")
			http.Redirect(w, r, three+"/m/"+strings.TrimPrefix(name, "hop-")+".js?"+r.URL.RawQuery, 302)
			return
		case two + "/m/bare-hop.js":
			http.Redirect(w, r, three+"/m/star.js?"+r.URL.RawQuery, 302)
			return
		case three + "/m/null.js":
			allow("null")
		case three + "/m/star.js":
			allow("*")
		case three + "/m/exact.js":
			allow(one)
		default:
			t.Errorf("unexpected request %s%s", origin, r.URL.Path)
			return
		}
		// The query names how the page imported it: static, src or dynamic.
		fmt.Fprintf(w, "ran.push(%q)", origin+r.URL.Path+"?"+r.URL.RawQuery)
	})
	b := scripted(t, c)
	open := func(address string) string {
		t.Helper()
		if err := b.Open(t.Context(), address); err != nil {
			t.Fatal(err)
		}
		return result(t, b)
	}
	open(two + "/visit")
	ran := " " + open(one+"/page") + " "
	if ran == " static " {
		t.Fatal("module page did not run")
	}
	// A module that redirects reports the address it finally loaded from.
	landed := map[string]string{
		one + "/m/to-star.js":  two + "/m/star.js",
		two + "/m/hop-null.js": three + "/m/null.js",
		two + "/m/hop-star.js": three + "/m/star.js",
	}
	for _, tc := range cases {
		for _, form := range []string{"static", "src", "dynamic"} {
			final := tc.url
			if to := landed[tc.url]; to != "" {
				final = to
			}
			if got := strings.Contains(ran, " "+final+"?"+form+" "); got != tc.ok {
				t.Errorf("%s by %s: ran %v, want %v", tc.url, form, got, tc.ok)
			}
		}
	}
	// Refused modules were requested, so the header decided, not a URL rule.
	for _, address := range []string{two + "/m/none.js", two + "/m/wrong.js", three + "/m/exact.js"} {
		if _, ok := seen.Load(address); !ok {
			t.Errorf("%s was never requested", address)
		}
	}
	if got := open(two + "/visit"); got != "id=two" {
		t.Errorf("cookies for two.example after cross-origin imports: %q", got)
	}
}

// TestJavaScriptNavigation moves one session between origins and checks
// that nothing a document's scripts held or awaited reaches the next one.
func TestJavaScriptNavigation(t *testing.T) {
	requireWorker(t)
	const one, two, three = "https://one.example", "https://two.example", "https://three.example"
	const probe = `<p>static</p><script>
 document.querySelector('p').textContent=[typeof secret,localStorage.getItem('k')==null,sessionStorage.getItem('k')==null,
  JSON.stringify(history.state),history.length,String(window.name??''),typeof customElements.get('x-a'),
  document.cookie,String(document.referrer??'')].join('|');
 </script>`
	started, stopped, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var modules sync.Map
	c := exampleClient(t, func(w http.ResponseWriter, r *http.Request) {
		origin := "https://" + r.Host
		w.Header().Set("Content-Type", "text/html")
		switch origin + r.URL.Path {
		case one + "/state":
			fmt.Fprint(w, `<p>static</p><script>
 window.secret='A';window.name='A';document.cookie='c=A';
 localStorage.setItem('k','A');sessionStorage.setItem('k','A');
 history.pushState({s:'A'},'','/pushed');
 customElements.define('x-a',class extends HTMLElement{});
 document.querySelector('p').textContent=[secret,localStorage.getItem('k'),history.state.s].join('|');
 </script>`)
		case one + "/probe", two + "/probe":
			fmt.Fprint(w, probe)
		case one + "/pending", two + "/pending":
			fmt.Fprint(w, `<p>static</p><script>
 fetch('/api/hold').then(r=>r.text()).then(t=>{document.querySelector('p').textContent=t});
 </script>`)
		case one + "/api/hold":
			close(started)
			<-r.Context().Done()
			close(stopped)
			// Answer late, after the next document has loaded.
			<-release
			fmt.Fprint(w, "from one")
		case two + "/api/hold":
			fmt.Fprint(w, "from two")
		case one + "/module", three + "/module":
			fmt.Fprintf(w, `<p>static</p><script type=module>
 import {value} from %q;
 document.querySelector('p').textContent=value;
 </script>`, two+"/m/private.js")
		case two + "/m/private.js":
			modules.Store(r.Header.Get("Origin"), true)
			w.Header().Set("Content-Type", "text/javascript")
			w.Header().Set("Cache-Control", "max-age=3600")
			w.Header().Set("Access-Control-Allow-Origin", one)
			fmt.Fprint(w, "export const value='private'")
		default:
			t.Errorf("unexpected request %s%s", origin, r.URL.Path)
		}
	})
	b := scripted(t, c)
	open := func(address string) string {
		t.Helper()
		if err := b.Open(t.Context(), address); err != nil {
			t.Fatal(err)
		}
		return result(t, b)
	}

	// Script state: globals, storage, history state and custom elements.
	if got := open(one + "/state"); got != "A|A|A" || b.Page().URL.Path != "/state" {
		t.Fatalf("state page: %q at %s", got, b.Page().URL)
	}
	const clean = "undefined|true|true|null|1||undefined||"
	if got := open(two + "/probe"); got != clean {
		t.Errorf("other origin saw earlier state: %q", got)
	}
	if got := open(one + "/probe"); got != "undefined|true|true|null|1||undefined|c=A|" {
		t.Errorf("only the same-origin cookie should survive: %q", got)
	}

	// A response still pending when the next navigation starts.
	first := make(chan error, 1)
	go func() { first <- b.Open(t.Context(), one+"/pending") }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("no pending fetch")
	}
	if got := open(two + "/pending"); got != "from two" {
		t.Errorf("new page shows %q", got)
	}
	if err := <-first; !errors.Is(err, context.Canceled) {
		t.Errorf("superseded navigation returned %v", err)
	}
	select {
	case <-stopped:
	case <-time.After(2 * time.Second):
		t.Error("HTTP request survived the next navigation")
	}
	close(release)
	if got := result(t, b); got != "from two" || b.Page().URL.Host != "two.example" {
		t.Errorf("after the late response the page is %q at %s", got, b.Page().URL)
	}

	// A module approved and cached for one origin stays private to it.
	if got := open(one + "/module"); got != "private" {
		t.Fatalf("approved module did not run: %q", got)
	}
	if got := open(three + "/module"); got != "static" {
		t.Errorf("module approved for another origin ran: %q", got)
	}
	if _, asked := modules.Load(three); !asked {
		t.Error("module for three.example came from another origin's cache")
	}
}
