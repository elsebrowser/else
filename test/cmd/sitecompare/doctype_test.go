package main

import (
	"bufio"
	"context"
	"encoding/base64"
	"image"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Pages without a doctype are laid out in standards mode, live and replayed.
func TestChromeAddsDoctype(t *testing.T) {
	exe := os.Getenv("SITECOMPARE_TEST_CHROME")
	if exe == "" {
		t.Skip("set SITECOMPARE_TEST_CHROME")
	}
	// Only quirks mode shrinks the line to its small text.
	const page = `<style>body{margin:0;font-size:100px}span{font-size:10px}</style><div><span>One</span></div>`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		switch r.URL.Path {
		case "/":
			http.Redirect(w, r, "/plain", http.StatusFound)
		case "/plain":
			io.WriteString(w, page)
		case "/standard":
			io.WriteString(w, "<!DOCTYPE html>"+page)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	size := image.Pt(390, 50)
	measure := func(path string) capture {
		t.Helper()
		var info capture
		if _, err := chrome(ctx, exe, server.URL+path, size, 1, &info); err != nil {
			t.Fatal(err)
		}
		return info
	}
	plain, standard := measure("/"), measure("/standard")
	if plain.Height != standard.Height || plain.Height < 90 || plain.HTML != standard.HTML {
		t.Fatalf("height %d without a doctype, %d with one", plain.Height, standard.Height)
	}
	live := options{scale: 1, timeout: 20 * time.Second, dir: t.TempDir(), exe: exe}
	row, err := live.compare(server.URL, size, 1)
	if err != nil || row.Diff == "" || row.Else.HTML != row.Chrome.HTML {
		t.Fatal("browsers got different pages", err, row.Else.Error, row.Chrome.Error)
	}
}

// Redirects go on untouched, and a page's body comes back with a doctype.
func TestPausedPages(t *testing.T) {
	stream := strings.Join([]string{
		`{"sessionId":"page","method":"Fetch.requestPaused","params":{"requestId":"a","resourceType":"Document","request":{"url":"https://example.com/","method":"GET"},"responseStatusCode":302}}`,
		`{"sessionId":"page","method":"Fetch.requestPaused","params":{"requestId":"b","resourceType":"Document","request":{"url":"https://example.com/","method":"GET"},"responseStatusCode":200,"responseHeaders":[{"name":"content-type","value":"text/html"},{"name":"content-encoding","value":"gzip"}]}}`,
		`{"id":2,"sessionId":"page","result":{"body":"PHA+T25l","base64Encoded":true}}`,
		`{"id":9,"result":{}}`, "",
	}, "\x00")
	out, err := os.Create(filepath.Join(t.TempDir(), "sent"))
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	p := pipe{in: bufio.NewReader(strings.NewReader(stream)), out: out, session: "page"}
	if err := p.read(9, "", nil); err != nil {
		t.Fatal(err)
	}
	sent, err := os.ReadFile(out.Name())
	if err != nil {
		t.Fatal(err)
	}
	body := base64.StdEncoding.EncodeToString([]byte("<!DOCTYPE html><p>One"))
	want := strings.Join([]string{
		`{"id":1,"method":"Fetch.continueRequest","params":{"requestId":"a"},"sessionId":"page"}`,
		`{"id":2,"method":"Fetch.getResponseBody","params":{"requestId":"b"},"sessionId":"page"}`,
		`{"id":3,"method":"Fetch.fulfillRequest","params":{"body":"` + body + `","requestId":"b","responseCode":200,"responseHeaders":[{"name":"content-type","value":"text/html"}]},"sessionId":"page"}`, "",
	}, "\x00")
	if string(sent) != want {
		t.Fatalf("got %q", sent)
	}
}
