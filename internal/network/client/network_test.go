package client

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
)

func TestPublicDial(t *testing.T) {
	var ips []netip.Addr
	for _, addr := range []string{"127.0.0.1", "::1", "::ffff:10.0.0.1", "169.254.169.254", "192.168.0.1", "100.64.0.1", "fe80::1", "fc00::1", "64:ff9b::7f00:1"} {
		ips = append(ips, netip.MustParseAddr(addr))
	}
	var calls int
	dial := publicDial(func(_ context.Context, _, address string) (net.Conn, error) {
		calls++
		if address != "1.1.1.1:443" {
			t.Fatalf("unexpected dial %s", address)
		}
		return nil, nil
	}, func(context.Context, string, string) ([]netip.Addr, error) { return ips, nil })
	if _, err := dial(t.Context(), "tcp", "page.invalid:443"); err == nil || calls != 0 {
		t.Fatal("accepted local DNS answer")
	}
	ips = append(ips, netip.MustParseAddr("1.1.1.1"))
	if _, err := dial(t.Context(), "tcp", "page.invalid:443"); err != nil || calls != 1 {
		t.Fatal("rejected public DNS answer")
	}
}

func TestLocalRedirectBoundary(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("request reached other origin") }))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			http.Redirect(w, r, "/next", 302)
		case "/other":
			http.Redirect(w, r, other.URL, 302)
		default:
			w.WriteHeader(204)
		}
	}))
	defer srv.Close()
	c := New()
	if _, err := c.Fetch(srv.URL); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Fetch(srv.URL + "/other"); err == nil || !strings.Contains(err.Error(), "local network blocked") {
		t.Fatal(err)
	}
}

func TestPublicAddresses(t *testing.T) {
	for address, want := range map[string]bool{
		"192.0.2.1": true, "2001:db8::1": true, "198.51.100.7": true,
		"192.0.0.8": false, "198.18.0.1": false, "198.19.255.254": false, "fec0::1": false, "::192.0.2.1": false,
		"10.0.0.1": false, "127.0.0.1": false, "169.254.1.1": false, "100.64.0.1": false, "::1": false, "fe80::1": false, "fc00::1": false,
	} {
		if public(netip.MustParseAddr(address)) != want {
			t.Errorf("%s: public is %v", address, !want)
		}
	}
}

func TestOtherPorts(t *testing.T) {
	c := New()
	for address, want := range map[string]bool{"https://example.invalid:25/": true, "https://example.invalid:6667/x": true, "http://127.0.0.1:22/": true, "http://127.0.0.1:1/": true} {
		_, err := c.FetchContext(context.Background(), address)
		if got := err != nil && strings.Contains(err.Error(), "another service"); got != want {
			t.Errorf("%s: %v", address, err)
		}
	}
}

// Use the test server in place of the public dialer. The public transport
// should serve both requests and the local transport should never see them.
func TestReusePublicDocumentConnection(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/style.css" {
			w.Header().Set("Content-Type", "text/css")
			w.Write([]byte("body{}"))
			return
		}
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<p>Page"))
	}))
	defer srv.Close()
	c := testClient(srv)
	var dials atomic.Int32
	c.external().DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		dials.Add(1)
		return new(net.Dialer).DialContext(ctx, network, srv.Listener.Addr().String())
	}
	doc, err := c.Fetch("https://example.com/")
	if err != nil {
		t.Fatal(err)
	}
	res := c.Resources(doc.URL)
	defer res.Close()
	if res.http.Transport != c.external() || res.http.Transport == c.http.Transport {
		t.Fatal("public page did not keep the public transport")
	}
	if res.Load(t.Context(), doc.URL.JoinPath("style.css"), Sheet) == nil || dials.Load() != 1 {
		t.Fatal("expected one connection for document and sheet", dials.Load())
	}
	local, _ := url.Parse(srv.URL)
	private := c.Resources(local)
	defer private.Close()
	if private.http.Transport == res.http.Transport || res.Load(t.Context(), local, Sheet) != nil {
		t.Fatal("public and local resources must stay isolated")
	}
}
