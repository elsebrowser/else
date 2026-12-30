package main

import (
	"fmt"
	"github.com/elsebrowser/else/internal/network/client"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPrompt(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/" {
			fmt.Fprint(w, `<ul><li><a href="/next">First</a></li></ul>`)
		} else {
			fmt.Fprint(w, "Second")
		}
	}))
	defer srv.Close()
	var out, status strings.Builder
	err := prompt(strings.NewReader("open "+srv.URL+"\n9\n1\nb\nf\nr\nq\n"), &out, &status, newSession(client.New(), options{width: 800}), options{})
	if err != nil || strings.Count(out.String(), "First") != 2 || strings.Count(out.String(), "Second") != 3 || !strings.Contains(status.String(), "no such link") {
		t.Fatal(err, out.String(), status.String())
	}
}
