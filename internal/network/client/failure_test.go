package client

import (
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A failure says what went wrong, in words of ours rather than the server's.
func TestRequestFailureNamesTheCause(t *testing.T) {
	get := func(address string) error {
		c := http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS13}}}
		_, err := c.Get(address + "/private?token=1")
		if err == nil {
			t.Fatal("the request succeeded")
		}
		return requestFailure(err)
	}
	old := httptest.NewUnstartedServer(http.NotFoundHandler())
	old.TLS = &tls.Config{MaxVersion: tls.VersionTLS12}
	old.StartTLS()
	defer old.Close()
	if got := get(old.URL).Error(); got != "server does not support TLS 1.3" {
		t.Errorf("TLS 1.2 server: %s", got)
	}

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	if got := get("https://" + l.Addr().String()).Error(); got != "server closed the connection" {
		t.Errorf("dropped connection: %s", got)
	}
	l.Close()
	if got := get("https://" + l.Addr().String()).Error(); got != "connection refused" {
		t.Errorf("closed port: %s", got)
	}
}
