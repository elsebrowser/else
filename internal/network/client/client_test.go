package client

import (
	"compress/gzip"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/elsebrowser/else/internal/lib/version"
)

func testClient(server *httptest.Server) *Client {
	client := New()
	client.http.Transport.(*http.Transport).TLSClientConfig.RootCAs = server.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	return client
}

func TestRejectTLS12(t *testing.T) {
	server := httptest.NewUnstartedServer(http.NotFoundHandler())
	server.TLS = &tls.Config{MaxVersion: tls.VersionTLS12}
	server.StartTLS()
	defer server.Close()

	if resp, err := testClient(server).http.Get(server.URL); err == nil {
		resp.Body.Close()
		t.Fatal("accepted TLS 1.2")
	}
}

func TestRedirects(t *testing.T) {
	plain := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("followed HTTP redirect")
	}))
	defer plain.Close()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			http.Redirect(w, r, "/next", http.StatusFound)
		case "/next":
			http.Redirect(w, r, plain.URL, http.StatusFound)
		}
	}))
	defer server.Close()

	resp, err := testClient(server).http.Get(server.URL)
	if err == nil {
		resp.Body.Close()
		t.Fatal("expected redirect rejection")
	}
	if !strings.Contains(err.Error(), "refusing non-HTTPS redirect") {
		t.Fatal(err)
	}
}

func TestRedirectLimit(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.Redirect(w, r, r.URL.Path[:len(r.URL.Path)-1], http.StatusFound)
		}
	}))
	defer server.Close()
	client := testClient(server)
	resp, err := client.http.Get(server.URL + "/xxx")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.Request.URL.Path != "/" {
		t.Fatal("did not follow three redirects")
	}
	resp, err = client.http.Get(server.URL + "/xxxx")
	if err == nil {
		resp.Body.Close()
		t.Fatal("followed fourth redirect")
	}
	if !strings.Contains(err.Error(), "stopped after 3 redirects") {
		t.Fatal(err)
	}
}

// slowClose leaves the server time to end its response once it hears that the
// client is going.
type slowClose struct{ net.Conn }

func (c slowClose) Close() error {
	time.Sleep(50 * time.Millisecond)
	return c.Conn.Close()
}

func TestTimeouts(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/body" {
			io.WriteString(w, "half")
			w.(http.Flusher).Flush()
		}
		<-r.Context().Done()
	}))
	defer server.Close()

	t.Run("headers", func(t *testing.T) {
		old := ResponseHeaderTimeout
		defer func() { ResponseHeaderTimeout = old }()
		ResponseHeaderTimeout = 100 * time.Millisecond
		client := testClient(server)
		client.http.Timeout = time.Second
		_, err := client.http.Get(server.URL)
		if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "timeout awaiting response headers") {
			t.Fatalf("expected response header timeout, got %v", err)
		}
	})
	t.Run("body", func(t *testing.T) {
		old := RequestTimeout
		defer func() { RequestTimeout = old }()
		RequestTimeout = 250 * time.Millisecond
		client := testClient(server)
		transport := client.http.Transport.(*http.Transport)
		dial := transport.DialContext
		transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
			conn, err := dial(ctx, network, address)
			return slowClose{conn}, err
		}
		if doc, err := client.Fetch(server.URL + "/body"); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected body timeout, got %q, %v", doc.Body, err)
		}
	})
}

func TestResponseBodyLimit(t *testing.T) {
	old := MaxResponseBodyBytes
	defer func() { MaxResponseBodyBytes = old }()
	MaxResponseBodyBytes = 4
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.(http.Flusher).Flush() // No Content-Length.
		io.WriteString(w, r.URL.Path[1:])
	}))
	defer server.Close()
	host := strings.TrimPrefix(server.URL, "https://")
	client := testClient(server)
	MaxResponseBodyBytes = old // Existing clients retain their own limits.
	doc, err := client.Fetch(host + "/abcd")
	if err != nil || string(doc.Body) != "abcd" {
		t.Fatalf("exact limit: body %q, error %v", doc.Body, err)
	}
	doc, err = client.Fetch(host + "/abcde")
	if doc.Body != nil || err == nil || !strings.Contains(err.Error(), "response body exceeds 4 bytes") {
		t.Fatalf("over limit: body %q, error %v", doc.Body, err)
	}
}

func TestResponseHeaderLimit(t *testing.T) {
	old := MaxResponseHeaderBytes
	defer func() { MaxResponseHeaderBytes = old }()
	MaxResponseHeaderBytes = 1024
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Large", strings.Repeat("a", 2048))
	}))
	defer server.Close()
	resp, err := testClient(server).http.Get(server.URL)
	if err == nil {
		resp.Body.Close()
		t.Fatal("accepted oversized headers")
	}
	if !strings.Contains(err.Error(), "exceeded 1024 bytes") {
		t.Fatal(err)
	}
}
func TestUserAgent(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, r.UserAgent())
	}))
	defer server.Close()
	old := UserAgent
	defer func() { UserAgent = old }()
	for _, want := range []string{"Else/" + version.Number, "Custom/1"} {
		got, err := testClient(server).Fetch(strings.TrimPrefix(server.URL, "https://"))
		if err != nil || string(got.Body) != want {
			t.Fatalf("User-Agent = %q, %v; want %q", got.Body, err, want)
		}
		UserAgent = "Custom/1"
	}
}

func TestNoImplicitProxy(t *testing.T) {
	if New().http.Transport.(*http.Transport).Proxy != nil {
		t.Fatal("client should connect directly without a proxy resolver")
	}
}

func TestHTTPStatus(t *testing.T) {
	for _, tc := range []struct {
		code int
		want string
	}{
		{204, ""},
		{302, "HTTP 302 Found"},
		{404, "HTTP 404 Not Found"},
		{500, "HTTP 500 Internal Server Error"},
		{599, "HTTP 599"},
	} {
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.code)
			if tc.code != 204 {
				io.WriteString(w, "error page")
			}
		}))
		doc, err := testClient(server).Fetch(strings.TrimPrefix(server.URL, "https://"))
		server.Close()
		var got string
		if err != nil {
			got = err.Error()
		}
		if got != tc.want || len(doc.Body) != 0 {
			t.Errorf("HTTP %d: body %q, error %q, want empty body and %q", tc.code, doc.Body, got, tc.want)
		}
	}
}

func TestLocalHTTP(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			http.Redirect(w, r, "/local", http.StatusFound)
		case "/remote":
			http.Redirect(w, r, "http://example.invalid", http.StatusFound)
		default:
			w.Header().Set("Content-Type", "Text/HTML; charset=iso-8859-1")
			io.WriteString(w, "<p>Local</p>")
		}
	}))
	defer server.Close()
	c := New()
	// Reject unexpected dials before DNS, even if URL checks regress.
	tr := c.http.Transport.(*http.Transport)
	dial := tr.DialContext
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, _, _ := net.SplitHostPort(addr)
		if host != "localhost" && !net.ParseIP(host).IsLoopback() {
			t.Errorf("unexpected external dial to %s", addr)
			return nil, errors.New("external dial blocked")
		}
		return dial(ctx, network, addr)
	}
	for _, address := range []string{server.URL, strings.Replace(server.URL, "127.0.0.1", "localhost", 1)} {
		doc, err := c.Fetch(address)
		if err != nil || doc.MediaType != "text/html" || string(doc.Body) != "<p>Local</p>" {
			t.Fatalf("%s: %v, %v", address, doc, err)
		}
	}
	if _, err := c.Fetch(server.URL + "/remote"); err == nil || !strings.Contains(err.Error(), "refusing non-HTTPS redirect") {
		t.Fatalf("unexpected redirect result: %v", err)
	}
	for _, address := range []string{"http://localhost.example.invalid", "http://localhost@example.invalid", "http://192.0.2.1", "ftp://localhost"} {
		if _, err := c.Fetch(address); err == nil || !strings.Contains(err.Error(), "HTTPS required") {
			t.Errorf("%s: %v", address, err)
		}
	}
}

func TestResponseType(t *testing.T) {
	for _, tc := range []struct{ header, want string }{
		{"text/plain; charset=UTF-8", ""},
		{"image/png", "unsupported Content-Type"},
		{"", "missing Content-Type"},
		{"text/html; charset", "invalid Content-Type"},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header()["Content-Type"] = []string{tc.header}
			io.WriteString(w, "<p>test</p>")
		}))
		doc, err := New().Fetch(server.URL)
		server.Close()
		if tc.want == "" {
			if err != nil || doc.MediaType != "text/plain" {
				t.Errorf("plain text: %v, %v", doc, err)
			}
		} else if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%q: %v", tc.header, err)
		}
	}
}

func TestNegotiatedProtocol(t *testing.T) {
	for _, proto := range []string{"HTTP/1.1", "HTTP/2.0"} {
		t.Run(proto, func(t *testing.T) {
			server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.WriteString(w, "local")
			}))
			server.EnableHTTP2 = proto == "HTTP/2.0"
			server.StartTLS()
			defer server.Close()
			c := testClient(server)
			seen := false
			c.OnResponse = func(resp *http.Response) {
				seen = true
				if resp.Proto != proto || resp.StatusCode != 200 {
					t.Errorf("got %s %d", resp.Proto, resp.StatusCode)
				}
				if resp.TLS == nil || resp.TLS.Version != tls.VersionTLS13 || resp.TLS.CipherSuite == 0 {
					t.Error("missing TLS 1.3 connection details")
				}
			}
			if _, err := c.Fetch(server.URL); err != nil || !seen {
				t.Fatalf("response seen=%t, error=%v", seen, err)
			}
		})
	}
}

func TestCertificateVerification(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("request reached server") }))
	defer server.Close()
	c := New()
	c.http.Transport.(*http.Transport).TLSClientConfig.RootCAs = x509.NewCertPool()
	_, err := c.Fetch(server.URL)
	var unknown x509.UnknownAuthorityError
	if !errors.As(err, &unknown) {
		t.Errorf("expected untrusted certificate, got %v", err)
	}
	c = testClient(server)
	c.http.Transport.(*http.Transport).TLSClientConfig.ServerName = "wrong.invalid"
	_, err = c.Fetch(server.URL)
	var mismatch x509.HostnameError
	if !errors.As(err, &mismatch) {
		t.Errorf("expected hostname mismatch, got %v", err)
	}
}

func TestDecodedBodyLimit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.Header().Set("Content-Encoding", "gzip")
		z := gzip.NewWriter(w)
		io.WriteString(z, strings.Repeat("a", 2048))
		z.Close()
	}))
	defer server.Close()
	c := New()
	c.maxBodyBytes = 1024
	doc, err := c.Fetch(server.URL)
	if err == nil || !strings.Contains(err.Error(), "exceeds 1024 bytes") || doc.Body != nil {
		t.Fatalf("decoded %d bytes, error %v", len(doc.Body), err)
	}
}

func TestCancelledFetch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("cancelled request reached server")
	}))
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := New().FetchContext(ctx, server.URL); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
}

func TestHTMLErrorPages(t *testing.T) {
	const body = "<h1>Try again</h1>"
	for _, tc := range []struct {
		code                  int
		mitigated, diagnostic string
	}{
		{401, "", "401 Unauthorized"},
		{403, "challenge", "403 Forbidden (Cloudflare challenge)"},
		{403, "", "403 Forbidden"},
		{404, "", "404 Not Found"},
		{503, "other", "503 Service Unavailable"},
		{200, "challenge", "200 OK (Cloudflare challenge)"},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Server", "cloudflare")
			w.Header().Set("Cf-Mitigated", tc.mitigated)
			w.Header().Set("Content-Security-Policy", "default-src 'none'")
			w.WriteHeader(tc.code)
			io.WriteString(w, body)
		}))
		c := New()
		var info RequestInfo
		c.OnRequest = func(i RequestInfo) { info = i }
		doc, err := c.Fetch(server.URL)
		server.Close()
		if err != nil || string(doc.Body) != body || doc.MediaType != "text/html" || len(doc.Policies) != 1 || doc.HistoryCookies != [32]byte{} {
			t.Errorf("HTTP %d: document %+v, error %v", tc.code, doc, err)
		}
		if info.Status != tc.code || info.Error != tc.diagnostic {
			t.Errorf("HTTP %d: %+v", tc.code, info)
		}
	}
}

func TestErrorPageFallback(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/attachment" {
			w.Header().Set("Content-Disposition", "attachment")
		}
		w.WriteHeader(403)
		if r.URL.Path == "/attachment" {
			io.WriteString(w, "<p>attachment</p>")
		}
	}))
	defer server.Close()
	c := New()
	c.OfferDownloads = true
	for _, path := range []string{"/empty", "/attachment"} {
		if _, err := c.Fetch(server.URL + path); err == nil || err.Error() != "HTTP 403 Forbidden" {
			t.Errorf("%s: %v", path, err)
		}
	}
}

func TestPageUserAgentOverride(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		io.WriteString(w, r.UserAgent())
	}))
	defer server.Close()
	c := testClient(server)
	c.SetUserAgent(" Example/9 ")
	doc, err := c.Fetch(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	r := c.Resources(doc.URL)
	defer r.Close()
	if string(doc.Body) != "Example/9" || r.UserAgent() != "Example/9" {
		t.Fatal(string(doc.Body), r.UserAgent())
	}
	for _, bad := range []string{"", "Non\r\nX-Header: bad", strings.Repeat("x", 1025)} {
		c.SetUserAgent(bad)
		if c.userAgent != UserAgent {
			t.Fatal("default not restored")
		}
	}
	if r.requestClient().userAgent != r.UserAgent() {
		t.Fatal("page identity changed")
	}
}

// Check the request received by the server, including headers added by
// the transport after the document and cookie policies have run.
func TestHTTP2DocumentReload(t *testing.T) {
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.RequestURI() != "/" || r.ProtoMajor != 2 || r.TLS.NegotiatedProtocol != "h2" || r.TLS.Version != tls.VersionTLS13 {
			t.Errorf("unexpected request %s %s %s ALPN=%q", r.Method, r.URL, r.Proto, r.TLS.NegotiatedProtocol)
		}
		headers := r.Header.Clone()
		headers.Del("Cookie")
		t.Logf("ALPN=%s headers=%v cookies=%d", r.TLS.NegotiatedProtocol, headers, len(r.Cookies()))
		if r.Header.Get("User-Agent") != UserAgent || !strings.Contains(r.Header.Get("Accept"), "text/html") || r.Header.Get("Accept-Encoding") != acceptedEncodings {
			t.Error("unexpected document negotiation")
		}
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Cache-Control", "private, no-store")
		if r.Header.Get("Cache-Control") == "" {
			if len(r.Cookies()) != 0 {
				t.Error("unexpected first visit cookie")
			}
			w.Header().Set("Set-Cookie", "visit=fixture; Path=/; Secure; HttpOnly; SameSite=Lax")
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, "<p>First visit</p>")
			return
		}
		if cookie, err := r.Cookie("visit"); err != nil || cookie.Value != "fixture" || len(r.Cookies()) != 1 || r.Header.Get("Cache-Control") != "no-cache" {
			t.Error("expected reload with the 401 cookie")
		}
		io.WriteString(w, "<p>Reload</p>")
	}))
	server.EnableHTTP2 = true
	server.StartTLS()
	defer server.Close()
	c := testClient(server)
	c.OfferDownloads = true
	c.SetCookies(true, nil)
	c.SetCache(true, false)
	var info RequestInfo
	c.OnRequest = func(i RequestInfo) { info = i }
	first, err := c.Fetch(server.URL + "/")
	if err != nil || info.Status != 401 || info.CookiesAccepted != 1 || info.CookiesSent != 0 {
		t.Fatalf("first visit: %+v %v", info, err)
	}
	c.FinishCookies(first.URL)
	c.SetCookies(true, first.URL)
	c.SetCache(true, true)
	if _, err = c.Fetch(server.URL + "/"); err != nil || info.Status != 200 || info.CookiesSent != 1 {
		t.Fatalf("reload: %+v %v", info, err)
	}
}

func TestDocumentCertificate(t *testing.T) {
	hits := 0
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Header().Set("Cache-Control", "max-age=600")
		w.Header().Set("Content-Type", "text/plain")
		io.WriteString(w, "hello")
	}))
	defer server.Close()
	c := testClient(server)
	c.SetCache(true, false)
	for range 2 {
		doc, err := c.Fetch(server.URL)
		if err != nil {
			t.Fatal(err)
		}
		cert := doc.Certificate
		if cert == nil || cert.ValidUntil != server.Certificate().NotAfter.UTC().Format("2006-01-02 15:04:05 UTC") || len(cert.Fingerprint) != 64 || cert.Issuer == "" {
			t.Fatalf("unexpected certificate: %+v", cert)
		}
	}
	if hits != 1 {
		t.Fatalf("requests = %d, want one", hits)
	}
	if verifiedCertificate(&http.Response{TLS: &tls.ConnectionState{PeerCertificates: []*x509.Certificate{server.Certificate()}}}) != nil {
		t.Fatal("unverified peer certificate accepted")
	}
}
