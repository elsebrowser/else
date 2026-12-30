package client

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/lib/ipc"
)

func TestDownloadNavigation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/start":
			http.Redirect(w, r, "/photo.jpg?token=secret", http.StatusFound)
			return
		case "/photo.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
		case "/notes":
			w.Header().Set("Content-Type", "text/plain")
			w.Header().Set("Content-Disposition", "attachment; filename=notes.txt")
		case "/error":
			w.Header().Set("Content-Type", "application/pdf")
			w.WriteHeader(404)
		case "/partial":
			w.Header().Set("Content-Type", "application/zip")
			w.WriteHeader(206)
		default:
			w.Header().Set("Content-Type", "text/plain")
		}
		io.WriteString(w, "body")
	}))
	defer srv.Close()
	c := New()
	if _, err := c.Fetch(srv.URL + "/start"); err == nil {
		t.Fatal("unexpected implicit download")
	}
	// An offer names the file and its size, and reads none of it.
	c.OfferDownloads = true
	_, err := c.Fetch(srv.URL + "/notes")
	if offer, ok := err.(DownloadOffer); !ok || offer != (DownloadOffer{"notes.txt", srv.URL, 4}) {
		t.Fatalf("offer %v", err)
	}
	if _, err := c.Fetch(srv.URL + "/page"); err != nil {
		t.Fatal(err)
	}
	var got string
	c.OnDownload = func(name string, r io.Reader) error {
		got = name
		b, err := io.ReadAll(r)
		if string(b) != "body" {
			t.Errorf("body %q", b)
		}
		return err
	}
	for path, want := range map[string]string{"/start": "photo.jpg", "/notes": "notes.txt", "/error": "", "/partial": "", "/page": ""} {
		got = ""
		_, err := c.Fetch(srv.URL + path)
		if got != want || (err == ErrDownloaded) != (want != "") || (err == nil) != (path == "/page") {
			t.Errorf("%s: %q, %v", path, got, err)
		}
	}
}

func TestDownloadSizeLimit(t *testing.T) {
	old := MaxDownloadBytes
	MaxDownloadBytes = 1 << 10
	defer func() { MaxDownloadBytes = old }()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/zip")
		size := 1 << 10
		if r.URL.Path != "/fits" {
			size++
		}
		body := io.Writer(w)
		if r.URL.Path == "/compressed" {
			// Go's transport inflates this, so only the stream check sees its size.
			w.Header().Set("Content-Encoding", "gzip")
			z := gzip.NewWriter(w)
			defer z.Close()
			body = z
		} else if r.URL.Path == "/streamed" {
			w.(http.Flusher).Flush()
		}
		body.Write(make([]byte, size))
	}))
	defer srv.Close()
	c := New()
	var read int
	c.OnDownload = func(name string, r io.Reader) error {
		b, err := io.ReadAll(r)
		read = len(b)
		return err
	}
	for path, started := range map[string]bool{"/fits": true, "/declared": false, "/streamed": true, "/compressed": true} {
		read = -1
		_, err := c.Fetch(srv.URL + path)
		if (read >= 0) != started || read > 1<<10 || (err == ErrDownloaded) != (path == "/fits") ||
			path != "/fits" && err != errDownloadSize {
			t.Errorf("%s: read %d, %v", path, read, err)
		}
	}
}

func TestDownloadReadBudget(t *testing.T) {
	src := strings.NewReader("abcdefgh")
	body := downloadBody{src, 3}
	for range 2 {
		if n, err := body.Read(make([]byte, 128)); n != 0 || err != errDownloadSize || src.Len() != 4 {
			t.Fatalf("read %d, %v, remaining %d", n, err, src.Len())
		}
	}
}

func TestDownloadDecodeFailureThroughIPC(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Encoding", "gzip")
		z := gzip.NewWriter(w)
		io.WriteString(z, "partial")
		z.Flush() // Leave the member unfinished.
	}))
	defer srv.Close()
	c := New()
	var out strings.Builder
	c.OnDownload = ipc.NewWriter(&out).Download(1)
	_, err := c.Fetch(srv.URL)
	if err == nil || err == ErrDownloaded || !strings.Contains(out.String(), `"type":"chunk"`) {
		t.Fatalf("partial download: %v, %q", err, out.String())
	}
}
