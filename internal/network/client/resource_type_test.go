package client

import (
	"bytes"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"testing"

	"golang.org/x/image/font/gofont/gomono"
)

// Use the same URL for every destination so a previous load and its cached
// result cannot determine the type of the next request.
func TestResourceTypeByDestination(t *testing.T) {
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewGray(image.Rect(0, 0, 3, 2))); err != nil {
		t.Fatal(err)
	}
	type fixture struct {
		name, header, media string
		body                []byte
		accepted            []ResourceKind
	}
	fixtures := []fixture{
		{"style", "Text/CSS; charset=UTF-8", "text/css", []byte("p { color: green }"), []ResourceKind{Sheet}},
		{"script", "application/javascript", "application/javascript", []byte("let value = 1;"), []ResourceKind{Script, Module}},
		{"html", "text/html; charset=utf-8", "text/html", []byte("<p>Hello</p>"), []ResourceKind{Frame}},
		{"json", "application/json", "application/json", []byte(`{"value":1}`), []ResourceKind{JSON}},
		{"markdown", "text/markdown", "text/markdown", []byte("# Heading"), []ResourceKind{Markdown}},
		{"picture", "image/png", "image/png", picture.Bytes(), []ResourceKind{Image}},
		{"unlabelled-picture", "application/octet-stream", "image/png", picture.Bytes(), []ResourceKind{Image}},
		{"font", "font/ttf", "font/ttf", gomono.TTF, []ResourceKind{Font}},
		{"unlabelled-font", "application/octet-stream", "font/ttf", gomono.TTF, []ResourceKind{Font}},
		{"plain-text", "text/plain", "", []byte("Hello"), nil},
	}
	check := func(t *testing.T, c *Client, origin *url.URL, tc fixture) {
		t.Helper()
		r := c.Resources(origin)
		defer r.Close()
		target := origin.JoinPath(tc.name)
		for _, kind := range []ResourceKind{Sheet, Script, Module, Image, Font, Frame, JSON, Markdown} {
			doc := r.Load(t.Context(), target, kind)
			if !slices.Contains(tc.accepted, kind) {
				if doc != nil {
					t.Errorf("%s accepted %s", resourceNames[kind], doc.MediaType)
				}
				continue
			}
			if doc == nil {
				t.Errorf("%s refused %s", resourceNames[kind], tc.header)
				continue
			}
			if doc.MediaType != tc.media || !bytes.Equal(doc.Body, tc.body) {
				t.Errorf("%s: got %s (%d bytes), want %s (%d bytes)", resourceNames[kind], doc.MediaType, len(doc.Body), tc.media, len(tc.body))
			}
		}
	}
	for _, proto := range []string{"HTTP/1.1", "HTTP/2.0"} {
		t.Run(proto, func(t *testing.T) {
			mux := http.NewServeMux()
			for _, tc := range fixtures {
				mux.HandleFunc("/"+tc.name, func(w http.ResponseWriter, req *http.Request) {
					if req.Proto != proto {
						t.Errorf("got %s, want %s", req.Proto, proto)
					}
					w.Header().Set("Content-Type", tc.header)
					w.Header().Set("Cache-Control", "max-age=60")
					w.Write(tc.body)
				})
			}
			srv := httptest.NewUnstartedServer(mux)
			srv.EnableHTTP2 = proto == "HTTP/2.0"
			srv.StartTLS()
			defer srv.Close()
			origin, _ := url.Parse(srv.URL)
			c := testClient(srv)
			c.SetCache(true, false)
			for _, tc := range fixtures {
				t.Run(tc.name, func(t *testing.T) { check(t, c, origin, tc) })
			}
		})
	}
}
