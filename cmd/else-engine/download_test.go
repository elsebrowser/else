package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestMacDownloads(t *testing.T) {
	if os.Getenv("ELSE_MAC_TEST") != "1" {
		t.Skip("requires the native app")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		size := 42
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, "<p>Downloads</p>")
			return
		case "/pdf":
			w.Header().Set("Content-Type", "application/pdf")
			w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''..%2Fr%C3%A9sum%C3%A9.pdf")
		case "/photo.png":
			w.Header().Set("Content-Type", "image/png")
		case "/doc.docx":
			w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
		case "/big.zip":
			w.Header().Set("Content-Type", "application/zip")
			size = 5 << 20
		case "/broken.zip":
			w.Header().Set("Content-Type", "application/zip")
			w.Header().Set("Content-Length", "100")
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		io.WriteString(w, strings.Repeat("\n", size))
	}))
	defer srv.Close()
	nativeFixture(t, "--download-fixture", srv.URL)
}
