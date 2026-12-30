package client

import (
	"bytes"
	"compress/gzip"
	"crypto/sha512"
	"encoding/base64"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/lib/ipc"
	"github.com/elsebrowser/else/internal/lib/policy/csp"
)

func TestScriptCatalogue(t *testing.T) {
	if len(scriptCatalogue) > 100 {
		t.Fatalf("catalogue has %d entries, review before expanding past 100", len(scriptCatalogue))
	}
	for address, entry := range scriptCatalogue {
		u, err := url.Parse(address)
		d, e := base64.StdEncoding.DecodeString(entry.digest)
		if entry.name == "" || err != nil || u.Scheme != "https" || u.RawQuery != "" || !strings.HasSuffix(u.Path, ".js") || e != nil || len(d) != sha512.Size384 {
			t.Fatal(address)
		}
	}
}

func TestVerifiedScripts(t *testing.T) {
	const address = "https://cdn.example.org/lib-1.js"
	source := strings.Repeat("window.loaded=true;", 100)
	sum := sha512.Sum384([]byte(source))
	scriptCatalogue[address] = scriptEntry{"Sample 1", base64.StdEncoding.EncodeToString(sum[:])}
	defer delete(scriptCatalogue, address)
	dir := t.TempDir()
	u, _ := url.Parse(address)
	calls := 0
	body := source
	status := 200
	headers := http.Header{}
	headers.Set("Access-Control-Allow-Origin", "*")
	headers.Set("Content-Type", "text/javascript")
	headers.Set("Cache-Control", "public, max-age=3600")
	var encoded int64
	server := cannedTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		h := headers.Clone()
		data := []byte(body)
		if req.Header.Get("Accept-Encoding") == acceptedEncodings {
			var buf bytes.Buffer
			w := gzip.NewWriter(&buf)
			w.Write(data)
			w.Close()
			data = buf.Bytes()
			encoded = int64(len(data))
			h.Set("Content-Encoding", "gzip")
		}
		return &http.Response{StatusCode: status, Request: req, Header: h, ContentLength: int64(len(data)), Body: io.NopCloser(bytes.NewReader(data))}, nil
	})
	const a = "https://one.example"
	const b = "https://two.example"
	load := func(top, store string, reload, recording bool, kind ResourceKind, want bool, n int) {
		t.Helper()
		c := New()
		var observed RequestInfo
		c.OnRequest = func(info RequestInfo) { observed = info }
		before := calls
		c.SetCache(true, reload)
		c.SetScriptCache(store)
		if recording {
			c.WrapTransport = func(_ string, next http.RoundTripper) http.RoundTripper { return next }
		}
		origin, _ := url.Parse(top)
		r := c.Resources(origin)
		defer r.Close()
		r.http.Transport = server
		doc := r.Load(t.Context(), u, kind)
		if (doc != nil) != want || calls != n {
			t.Fatalf("load %v: success=%t calls=%d, want %t/%d", u, doc != nil, calls, want, n)
		}
		if doc != nil && u.RawQuery == "" && observed.Library != "Sample 1" {
			t.Fatalf("missing library: %+v", observed)
		}
		if u.RawQuery != "" && observed.Library != "" {
			t.Fatal("unregistered URL labelled as verified")
		}
		if saved := observed.LibrarySavedBytes; (saved != nil) != (doc != nil && calls == before) || saved != nil && *saved != encoded {
			t.Fatalf("incorrect network savings: %+v", observed)
		}
		if body != source && (!strings.Contains(observed.Error, "SHA-384") || observed.Library != "Sample 1") {
			t.Fatalf("missing mismatch: %+v", observed)
		}
		var expected ipc.LibraryStats
		if store != "" && !recording {
			if doc != nil {
				if u.RawQuery == "" {
					expected.Verified = 1
				}
				if calls == before {
					if encoded <= 0 || encoded >= int64(len(source)) {
						t.Fatal("missing compressed size")
					}
					expected.Reused = 1
					expected.SavedBytes = encoded
				} else {
					expected.Downloaded = 1
				}
			} else if body != source {
				expected.Blocked = 1
			}
		}
		var got ipc.LibraryStats
		if delta := c.TakeLibraryStats(); delta != nil {
			got = *delta
		}
		if got != expected || c.TakeLibraryStats() != nil {
			t.Fatalf("stats %+v, want %+v once", got, expected)
		}
		if doc != nil && strings.HasSuffix(observed.Kind, " (cache)") != (calls == before) {
			t.Fatalf("incorrect cache indication %q, network calls %d", observed.Kind, calls-before)
		}
		if doc != nil && (string(doc.Body) != source || doc.URL.String() != u.String() || csp.Intact("sha384-AAAA", doc.Body)) {
			t.Fatal("unexpected script or page integrity result")
		}
	}
	load(a, dir, false, false, Module, true, 1)
	load(a, dir, false, false, Module, true, 1)
	load(b, dir, false, false, Script, false, 1) // Normal cross-site script policy still applies.
	load(b, "", false, false, Module, true, 2)
	load(b, dir, false, true, Module, true, 3)
	load(a, dir, true, false, Module, true, 4)
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	path := dir + "/" + files[0].Name()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	data[len(data)-1] ^= 1
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	load(a, dir, false, false, Module, true, 5)
	body = "modified"
	load(a, dir, true, false, Module, false, 6)
	load(a, dir, false, false, Module, false, 7)
	body = source
	status = 302
	headers.Set("Location", "https://cdn.example.org/another.js")
	load(a, dir, false, false, Module, false, 8)
	status = 200
	headers.Del("Location")
	headers.Del("Access-Control-Allow-Origin")
	load(a, dir, false, false, Module, false, 9)
	headers.Set("Access-Control-Allow-Origin", "*")
	load(a, dir, false, false, Module, true, 10)
	ClearScriptCache(dir)
	load(b, dir, false, false, Module, true, 11)
	u.RawQuery = "v=2"
	load(b, dir, false, false, Module, true, 12)
	load(b, dir, false, false, Module, true, 12)
	load(a, dir, false, false, Module, true, 13)
	// Even pinned public scripts need their own copy for each top-level origin.
	u.RawQuery = ""
	load(a, dir, false, false, Module, true, 14)
	load(b, dir, false, false, Module, true, 14)
}
