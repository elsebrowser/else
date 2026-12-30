package client

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"

	"github.com/elsebrowser/else/internal/lib/content"
)

func TestDeclaredLimitsStopBeforeBody(t *testing.T) {
	for _, test := range []struct {
		media string
		limit int64
		kind  ResourceKind
	}{
		{"text/html", MaxResponseBodyBytes, Sheet},
		{"text/css", MaxSheetBytes, Sheet},
		{"image/png", MaxImageBytes, Image},
		{"video/mp4", MaxVideoBytes, Video},
		{"image/webp", MaxImageBytes, Image},
		{"image/svg+xml", content.MaxSVGBytes, Image},
		{"font/woff2", MaxFontBytes, Font},
	} {
		t.Run(test.media, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", test.media)
				w.Header().Set("Content-Length", strconv.FormatInt(test.limit+1, 10))
				w.Write([]byte("unneeded bytes"))
			}))
			defer s.Close()
			c := New()
			read := int64(-1)
			c.OnRequest = func(info RequestInfo) { read = info.Bytes }
			u, _ := url.Parse(s.URL)
			if test.media == "text/html" {
				if _, err := c.Fetch(s.URL); err == nil {
					t.Fatal("accepted oversized document")
				}
			} else {
				r := c.Resources(u)
				defer r.Close()
				if r.Load(t.Context(), u, test.kind) != nil {
					t.Fatal("accepted oversized asset")
				}
			}
			if read != 0 {
				t.Fatalf("read %d bytes before refusal", read)
			}
		})
	}
}

func TestStreamedResourceLimit(t *testing.T) {
	for _, zipped := range []bool{false, true} {
		for _, length := range []int{32, 33, 4096} {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/css")
				if zipped {
					w.Header().Set("Content-Encoding", "gzip")
				}
				w.(http.Flusher).Flush()
				data := bytes.Repeat([]byte{'x'}, length)
				if zipped {
					z := gzip.NewWriter(w)
					z.Write(data)
					z.Close()
				} else {
					w.Write(data)
				}
			}))
			u, _ := url.Parse(s.URL)
			r := New().Resources(u)
			r.bytes = 32
			doc := r.Load(t.Context(), u, Sheet)
			r.Close()
			s.Close()
			if (doc != nil) != (length == 32) || r.bytes != 32-int64(min(length, 33)) {
				t.Fatalf("length=%d gzip=%t remaining=%d accepted=%t", length, zipped, r.bytes, doc != nil)
			}
		}
	}
}

func TestImageHeaderBudget(t *testing.T) {
	var tiny, wide bytes.Buffer
	if err := png.Encode(&tiny, image.NewGray(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(&wide, image.NewGray(image.Rect(0, 0, content.MaxImageSide+1, 1)), nil); err != nil {
		t.Fatal(err)
	}
	// Edit the header only. No large bitmap is allocated by the fixture.
	large := bytes.Clone(tiny.Bytes())
	binary.BigEndian.PutUint32(large[16:], 8000)
	binary.BigEndian.PutUint32(large[20:], 4001)
	binary.BigEndian.PutUint32(large[29:], crc32.ChecksumIEEE(large[12:29]))
	for _, test := range []struct {
		name, media string
		data        []byte
		pixels      int
		size        image.Point
	}{
		{"area", "image/png", large, content.MaxImagePixels, image.Pt(8000, 4001)},
		{"side", "image/jpeg", wide.Bytes(), content.MaxImagePixels, image.Pt(content.MaxImageSide+1, 1)},
		{"remaining", "image/png", tiny.Bytes(), 3, image.Pt(2, 2)},
		{"none left", "image/png", tiny.Bytes(), 0, image.Pt(2, 2)},
		{"wrong type", "image/jpeg", tiny.Bytes(), 4, image.Point{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", test.media)
				w.Write(test.data)
				w.Write(make([]byte, 64<<10))
			}))
			defer s.Close()
			u, _ := url.Parse(s.URL)
			r := New().Resources(u)
			defer r.Close()
			// Only the size is kept of a picture that does not fit.
			doc := r.LoadImage(t.Context(), u, test.pixels)
			if test.size.X == 0 && doc != nil || test.size.X > 0 && (doc == nil || doc.Size != test.size || doc.Body != nil) {
				t.Fatalf("got %+v", doc)
			}
			if read := MaxResourceBytes - r.bytes; read <= 0 || read > 4096 {
				t.Fatalf("header consumed %d bytes", read)
			}
		})
	}
}

// A picture is known by its signature when its label is another's.
func TestUnlabelledPictures(t *testing.T) {
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewGray(image.Rect(0, 0, 90, 70))); err != nil {
		t.Fatal(err)
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		if req.URL.Path == "/png" {
			w.Write(picture.Bytes())
			return
		}
		w.Write([]byte("no picture"))
	}))
	defer s.Close()
	origin, _ := url.Parse(s.URL)
	r := New().Resources(origin)
	defer r.Close()
	if doc := r.Load(t.Context(), origin.JoinPath("png"), Image); doc == nil || doc.MediaType != "image/png" || !bytes.Equal(doc.Body, picture.Bytes()) {
		t.Errorf("refused a picture labelled as plain bytes: %+v", doc)
	}
	if r.Load(t.Context(), origin.JoinPath("text"), Image) != nil {
		t.Error("accepted text as a picture")
	}
	for data, want := range map[string]string{
		"\x00\x00\x00\x1cftypmif1\x00\x00\x00\x00mif1avifmiaf": "image/avif",
		"\x00\x00\x00\x10ftypmif1\x00\x00\x00\x00....avif":     "application/octet-stream",
		"\x00\x00\x00\x02ftyp":                                 "application/octet-stream",
	} {
		if got := pictureType([]byte(data)); got != want {
			t.Errorf("%q is %s, want %s", data, got, want)
		}
	}
}

func TestVideoResourceResponses(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "video/quicktime")
		switch req.URL.Path {
		case "/redirect":
			http.Redirect(w, req, "/valid", http.StatusFound)
			return
		case "/partial":
			w.WriteHeader(http.StatusPartialContent)
		case "/playlist":
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		case "/unlabelled":
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Write([]byte("\x00\x00\x00\x10ftypisom\x00\x00\x00\x00movie"))
			return
		case "/page":
			w.Header().Set("Content-Type", "text/html")
		case "/stream":
			w.(http.Flusher).Flush()
			w.Write(make([]byte, MaxVideoBytes+1))
			return
		}
		w.Write([]byte("movie"))
	}))
	defer s.Close()
	origin, _ := url.Parse(s.URL)
	r := New().Resources(origin)
	defer r.Close()
	for _, path := range []string{"partial", "playlist", "stream", "page"} {
		if r.Load(t.Context(), origin.JoinPath(path), Video) != nil {
			t.Errorf("accepted %s", path)
		}
	}
	// A movie is known by its signature when its label is another's.
	if doc := r.Load(t.Context(), origin.JoinPath("unlabelled"), Video); doc == nil || doc.MediaType != "video/mp4" || !bytes.HasSuffix(doc.Body, []byte("movie")) {
		t.Error("refused a movie labelled as plain bytes")
	}
	doc := r.Load(t.Context(), origin.JoinPath("redirect"), Video)
	if doc == nil || doc.MediaType != "video/quicktime" || doc != r.Load(t.Context(), origin.JoinPath("valid"), Video) {
		t.Fatal("missing redirected video or duplicate download")
	}
}

func TestDecodedDocumentLimit(t *testing.T) {
	for _, size := range []int{10 << 20, (10 << 20) + 1} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/html")
			w.Header().Set("Content-Encoding", "gzip")
			z := gzip.NewWriter(w)
			z.Write(bytes.Repeat([]byte(" "), size))
			z.Close()
		}))
		_, err := New().Fetch(s.URL)
		s.Close()
		if (err == nil) != (size == 10<<20) {
			t.Errorf("%d decoded bytes: %v", size, err)
		}
	}
}

// An image that gives no length has a lower limit, so that images can still
// load beside each other.
func TestImageFileLimit(t *testing.T) {
	var picture bytes.Buffer
	if err := png.Encode(&picture, image.NewGray(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	data := append(picture.Bytes(), make([]byte, sharedImageBytes)...)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		if r.URL.Path == "/length" {
			w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		} else {
			w.(http.Flusher).Flush()
		}
		w.Write(data)
	}))
	defer s.Close()
	u, _ := url.Parse(s.URL)
	r := New().Resources(u)
	defer r.Close()
	for path, want := range map[string]bool{"length": true, "stream": false} {
		if doc := r.LoadImage(t.Context(), u.JoinPath(path), content.MaxImagePixels); (doc != nil && doc.Body != nil) != want {
			t.Errorf("%s: loaded %v", path, !want)
		}
	}
}

// Large sites such as ubuntu.com send all their styles in one sheet of more
// than 1 MiB.
func TestLargeStylesheet(t *testing.T) {
	sheet := bytes.Repeat([]byte("p{color:red}"), 100_000)
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/css")
		w.Write(sheet)
	}))
	defer s.Close()
	u, _ := url.Parse(s.URL)
	r := New().Resources(u)
	defer r.Close()
	if doc := r.Load(t.Context(), u, Sheet); doc == nil || !bytes.Equal(doc.Body, sheet) {
		t.Fatal("refused a stylesheet of 1.2 MB")
	}
}

func TestUnlabelledImageBudget(t *testing.T) {
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, image.NewGray(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		if r.URL.Path != "/declared" {
			w.(http.Flusher).Flush()
		}
		w.Write(pngData.Bytes())
	}))
	defer s.Close()
	for _, tc := range []struct {
		path         string
		budget, used int
		ok           bool
	}{
		{"/declared", 8, 0, false}, {"/stream", 8, 9, false}, {"/stream", pngData.Len(), pngData.Len(), true},
	} {
		u, _ := url.Parse(s.URL + tc.path)
		r := New().Resources(u)
		r.bytes = int64(tc.budget)
		doc := r.Load(t.Context(), u, Image)
		r.Close()
		if (doc != nil) != tc.ok || doc != nil && !bytes.Equal(doc.Body, pngData.Bytes()) || r.bytes != int64(tc.budget-tc.used) {
			t.Errorf("%+v: accepted=%v remaining=%d", tc, doc != nil, r.bytes)
		}
	}
}

func TestFailedAssetProbes(t *testing.T) {
	for _, tc := range []struct {
		kind          ResourceKind
		media, prefix string
	}{
		{Font, "font/woff", "wOFF"},
		{VideoSize, "video/mp4", "\x1a\x45\xdf\xa3\x80\x18\x53\x80\x67\xff\x16\x54\xae\x6b\x40\xbe\xae\x89\xe0\x87\xb0\x82\x01\x40\xba\x81\xf0"},
	} {
		t.Run(tc.media, func(t *testing.T) {
			c := New()
			c.SetCache(true, false)
			u, _ := url.Parse("https://localhost/")
			r := c.Resources(u)
			defer r.Close()
			r.http.Transport = cannedTransport(func(req *http.Request) (*http.Response, error) {
				return &http.Response{Request: req, StatusCode: 200, ContentLength: -1, Header: http.Header{"Content-Type": {tc.media}, "Cache-Control": {"max-age=60"}}, Body: io.NopCloser(&probeFailure{prefix: tc.prefix})}, nil
			})
			if doc := r.Load(t.Context(), u, tc.kind); doc != nil || len(c.cache.entries) != 0 || r.bytes != MaxResourceBytes-int64(len(tc.prefix)) {
				t.Fatalf("accepted=%v, cache=%d remaining=%d", doc != nil, len(c.cache.entries), r.bytes)
			}
		})
	}
}

// Return a complete signature and a terminal error in the same read.
type probeFailure struct{ prefix string }

func (p *probeFailure) Read(b []byte) (int, error) {
	if p.prefix == "" {
		return 0, io.EOF
	}
	n := copy(b, p.prefix)
	p.prefix = p.prefix[n:]
	if p.prefix != "" {
		return n, nil
	}
	return n, io.ErrUnexpectedEOF
}
