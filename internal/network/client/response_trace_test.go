package client

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLocalResponseTrace(t *testing.T) {
	const source = `<p>Access is <b>temporarily restricted</b></p>secret<script src="/secret"></script><script>const token="secret"</script><input value="secret">`
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Set-Cookie", "id=secret; Secure; Path=/")
		w.WriteHeader(401)
		io.WriteString(w, source)
	}))
	defer srv.Close()
	c := testClient(srv)
	c.ScopeCookies(func(string) ([]StoredCookie, error) { return nil, nil })
	var info RequestInfo
	c.OnRequest = func(i RequestInfo) { info = i }
	for _, on := range []bool{false, true} {
		c.LogResponses = on
		doc, err := c.Fetch(srv.URL + "/?secret")
		if err != nil || string(doc.Body) != source || info.Status != 401 || info.CookiesAccepted != 1 {
			t.Fatalf("load: %+v %v", info, err)
		}
		trace := info.LocalResponse
		if !on {
			if trace != nil {
				t.Fatal("unexpected response trace")
			}
			continue
		}
		data, err := json.Marshal(info)
		if err != nil || strings.Contains(string(data), "secret") {
			t.Fatal("unredacted trace or encoding failure")
		}
		if trace == nil || trace.Summary != "script tags inline=1 external=1 restriction in HTML text=true literal in source=false" || !strings.Contains(trace.Body, "<input>") || trace.Media != "text/html" {
			t.Fatalf("trace: %+v", trace)
		}
	}
}

func TestResponseTraceScriptOnly(t *testing.T) {
	var out strings.Builder
	summary := traceHTML(&out, []byte(`<script>alert("Access is temporarily restricted")</script>`))
	if !strings.Contains(summary, "HTML text=false literal in source=true") {
		t.Fatal(summary)
	}
}

func TestResponseTraceLimit(t *testing.T) {
	for _, tc := range []struct {
		method, media string
		capture       bool
	}{
		{"GET", "text/javascript", true}, {"POST", "text/javascript", false}, {"GET", "application/octet-stream", false},
	} {
		body := strings.Repeat("secret;", maxTraceBody/2)
		b := observedBody{ReadCloser: io.NopCloser(strings.NewReader(body)), done: func(RequestInfo) {}}
		b.beginTrace("Script", &http.Request{Method: tc.method}, &http.Response{Header: http.Header{"Content-Type": {tc.media}}})
		data, err := io.ReadAll(&b)
		if err != nil || string(data) != body || b.Close() != nil {
			t.Fatal("body changed")
		}
		tr := b.info.LocalResponse
		if (tr.Body != "") != tc.capture || len(tr.Body) > maxTraceBody || strings.Contains(tr.Body, "secret") || strings.Contains(tr.Summary, "[partial]") != tc.capture {
			t.Fatal("unexpected trace", tr.Summary, len(tr.Body))
		}
	}
}
