package main

import (
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPNG(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/x" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path != "/" {
			t.Error("unexpected subresource request")
		}
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<h1>Document</h1><p>Measured text wraps when there is not enough space.</p><img src="/x" alt="local">`)
	}))
	defer server.Close()
	path := filepath.Join(t.TempDir(), "test.png")
	for _, bad := range []string{"--width=0", "--scale=5", "--zoom=NaN"} {
		if code, _, _ := runCLI(t, "--png", path, bad, server.URL); code != 2 {
			t.Errorf("accepted %s", bad)
		}
	}
	code, out, errout := runCLI(t, "--png", path, "--width", "240", "--scale", "2", "-v", server.URL)
	if code != 0 || out != "" || !strings.Contains(errout, "200 OK") {
		t.Fatalf("exit %d stdout %q stderr %q", code, out, errout)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := runCLI(t, "--png", path, "--width", "240", "--zoom", "1.25", server.URL); code != 0 {
		t.Fatal(stderr)
	}
	zoomed, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer zoomed.Close()
	cfg, err := png.DecodeConfig(zoomed)
	if err != nil || cfg.Width != 300 {
		t.Fatal(cfg, err)
	}
	if img.Bounds().Dx() != 480 || img.Bounds().Dy() < 200 {
		t.Fatal(img.Bounds())
	}
}

func TestTextSkipsResources(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			t.Error(r.URL.Path)
		}
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<link rel="stylesheet" href="/a.css"><p>Article</p><img src="/i.png">`)
	}))
	defer server.Close()
	if code, out, stderr := runCLI(t, server.URL); code != 0 || !strings.Contains(out, "Article") {
		t.Fatal(code, out, stderr)
	}
}
