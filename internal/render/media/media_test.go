package media

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/network/client"
	"github.com/elsebrowser/else/internal/render/graphics"
)

func TestMediaWorker(t *testing.T) {
	path := filepath.Join(t.TempDir(), "helper")
	m := newMediaWorker(path)
	defer m.stop()
	for _, tc := range []struct{ name, script string }{
		{"impossible", `printf '\000\001\000\000\000\000\000\002\000\000\000\000\000\000\000\000'`},
		{"truncated", `printf '\000\000\000\001\000\000\000\001\000\000\000\001\000\000\000\001\377'`},
		{"small picture shrunk", `printf '\000\000\000\002\000\000\000\002\000\000\000\001\000\000\000\001\377\377\377\377'`},
		{"timeout", "exec /bin/sleep 10"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte("#!/bin/sh\n"+tc.script+"\n"), 0700); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
			defer cancel()
			if m.request(ctx, 0, []byte{1}, 1, 0) != nil || m.cmd != nil {
				t.Fatal("invalid reply or process retained")
			}
		})
	}
	// A picture over the limit has a size but no pixels.
	if err := os.WriteFile(path, []byte("#!/bin/sh\nprintf '\\000\\000\\000\\002\\000\\000\\000\\003\\000\\000\\000\\000\\000\\000\\000\\000'\nexec /bin/sleep 10\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if img := m.request(t.Context(), 0, []byte{1}, 1, 0); img != content.NewBlank(image.Pt(2, 3)) {
		t.Fatal("lost the size of an oversized picture", img)
	}
	m.stop()
	// Valid dimensions alone do not establish that the codec works.
	if err := os.WriteFile(path, []byte("#!/bin/sh\nprintf '\\000\\000\\000\\100\\000\\000\\000\\100\\000\\000\\000\\100\\000\\000\\000\\100'\nexec /bin/dd if=/dev/zero bs=16384 count=1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if len(m.Formats()) != 0 {
		t.Fatal("advertised transparent probe")
	}
}

func TestImageWorkerOrigins(t *testing.T) {
	path := filepath.Join(t.TempDir(), "image-worker")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexec /bin/sleep 30\n"), 0700); err != nil {
		t.Fatal(err)
	}
	m := newMediaWorker(path)
	defer m.stop()
	sibling := newMediaWorker(path)
	defer sibling.stop()
	one, _ := url.Parse("https://one.example/path?q=secret")
	again, _ := url.Parse("https://one.example:443/other")
	two, _ := url.Parse("https://two.example/")
	BindImages(sibling, one)
	if err := sibling.start(); err != nil {
		t.Fatal(err)
	}
	other := sibling.cmd
	for _, visit := range [][3]*url.URL{{one, again, two}, {two, two, one}, {one, again, nil}} {
		BindImages(m, visit[0])
		if err := m.start(); err != nil {
			t.Fatal(err)
		}
		active := m.cmd
		BindImages(m, visit[1])
		if m.cmd != active || m.origin.Path != "" || m.origin.RawQuery != "" {
			t.Fatal("unexpected same-origin rotation or URL retention")
		}
		BindImages(m, visit[2])
		if m.cmd != nil || active.ProcessState == nil {
			t.Fatal("decoder survived origin change or clear")
		}
		if sibling.cmd != other || sibling.origin.Host != one.Host {
			t.Fatal("sibling decoder changed")
		}
	}
}

func TestMoviePixels(t *testing.T) {
	for _, tc := range []struct {
		w, h  uint32
		n     int
		valid bool
	}{
		{1, 1, 4, true}, {640, 360, 640 * 360 * 4, true}, {0, 1, 0, false}, {641, 1, 4, false},
		{1, 361, 4, false}, {1, 1, 3, false}, {1, 1, 5, false}, {0xffffffff, 0xffffffff, 0, false},
	} {
		data := binary.BigEndian.AppendUint32(nil, tc.w)
		data = binary.BigEndian.AppendUint32(data, tc.h)
		data = append(data, bytes.Repeat([]byte{255}, tc.n)...)
		img, err := readPixels(bytes.NewReader(data))
		if (err == nil) != tc.valid || tc.valid && (img.Bounds().Dx() != int(tc.w) || img.Bounds().Dy() != int(tc.h)) {
			t.Fatal(tc, err)
		}
	}
}

func TestMacImages(t *testing.T) {
	if os.Getenv("ELSE_MAC_TEST") != "1" {
		t.Skip("requires make test-media")
	}
	m := newMediaWorker("../../../bin/test/sites/else-media")
	defer m.stop()
	formats := m.Formats()
	t.Log("native image types", formats)
	t.Log(m.report)
	for _, typ := range []string{"image/gif", "image/bmp", "image/vnd.microsoft.icon", "image/x-icon", "image/tiff"} {
		if !slices.Contains(formats, typ) {
			t.Errorf("missing decoder for %s", typ)
		}
	}
	data, err := probes.ReadFile("probes/red.gif")
	if err != nil {
		t.Fatal(err)
	}
	doc := &content.Document{MediaType: "image/gif", Body: data}
	worker := m.cmd
	if img := m.Decode(t.Context(), doc, 4095, 0); img != content.NewBlank(image.Pt(64, 64)) {
		t.Fatal("lost the size of an oversized picture", img)
	}
	if m.Decode(t.Context(), &content.Document{MediaType: "image/gif", Body: data[:5]}, 4096, 0) != nil || m.request(t.Context(), 0, data, 4096, 0) != nil {
		t.Fatal("accepted truncated or mislabeled image")
	}
	if m.Decode(t.Context(), doc, 4096, 0) == nil || worker != m.cmd {
		t.Fatal("worker did not recover in place")
	}
	m.stop()
	previous := content.NativeImages
	content.NativeImages = m
	defer func() { content.NativeImages = previous }()
	unsupported := ""
	for _, format := range imageFormats {
		for _, typ := range format.types {
			if !slices.Contains(formats, typ) {
				unsupported += `<source type="` + typ + `" srcset="unsupported">`
				continue
			}
			t.Run(typ, func(t *testing.T) {
				body, err := probes.ReadFile("probes/" + format.fixture)
				if err != nil {
					t.Fatal(err)
				}
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path != "/still" {
						t.Errorf("unexpected image %s", r.URL)
					}
					accept := strings.Split(r.Header.Get("Accept"), ", ")
					for _, f := range imageFormats {
						for _, media := range f.types {
							if slices.Contains(accept, media) != slices.Contains(formats, media) {
								t.Errorf("incorrect Accept %v", accept)
							}
						}
					}
					w.Header().Set("Content-Type", typ)
					w.Write(body)
				}))
				defer srv.Close()
				u, _ := url.Parse(srv.URL)
				page, err := html.ParseAt([]byte(`<picture>`+unsupported+`<source type="`+typ+`" srcset="still"><img src="fallback"></picture>`), u)
				if err != nil {
					t.Fatal(err)
				}
				prepared, err := graphics.PrepareWidth(t.Context(), client.New(), &page, 800)
				if err != nil {
					t.Fatal(err)
				}
				img := prepared.Images[page.Images[0].Node]
				if img == nil || img.Bounds().Size() != image.Pt(64, 64) {
					t.Fatal("missing image")
				}
				r, g, b, a := img.At(32, 32).RGBA()
				if r < 56000 || g > 8000 || b > 8000 || a != 65535 {
					t.Fatal("wrong pixel", r, g, b, a)
				}
			})
		}
	}
}

// The left half is red and the right half is blue.
func TestMacImageShrinks(t *testing.T) {
	if os.Getenv("ELSE_MAC_TEST") != "1" {
		t.Skip("requires make test-media")
	}
	m := newMediaWorker("../../../bin/test/sites/else-media")
	defer m.stop()
	src := image.NewPaletted(image.Rect(0, 0, 4001, 3000), color.Palette{color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}})
	for i := range src.Pix {
		src.Pix[i] = uint8(i % src.Stride / 2001)
	}
	var data bytes.Buffer
	if err := gif.Encode(&data, src, nil); err != nil {
		t.Fatal(err)
	}
	doc := &content.Document{MediaType: "image/gif", Body: data.Bytes()}
	for width, want := range map[int]image.Point{800: {800, 599}, 9000: {3266, 2449}} {
		img, ok := m.Decode(t.Context(), doc, content.MaxImagePixels, width).(content.Shrunk)
		if !ok || img.Size() != image.Pt(4001, 3000) || img.Pixels.Rect.Size() != want {
			t.Fatal(width, img.Rectangle, content.Kept(img))
		}
		left, right := img.Pixels.RGBAAt(want.X/4, want.Y/2), img.Pixels.RGBAAt(want.X*3/4, want.Y/2)
		if left.R < 224 || left.B > 32 || right.R > 32 || right.B < 224 {
			t.Fatal(width, left, right)
		}
	}
	for _, limits := range [][2]int{{content.MaxImagePixels, 0}, {1000, 800}} {
		if img := m.Decode(t.Context(), doc, limits[0], limits[1]); img != content.NewBlank(image.Pt(4001, 3000)) {
			t.Fatal("lost the size of a picture that does not fit", limits)
		}
	}
}

func TestMacImageScaledJPEG(t *testing.T) {
	if os.Getenv("ELSE_MAC_TEST") != "1" {
		t.Skip("requires make test-media")
	}
	m := newMediaWorker("../../../bin/test/sites/else-media")
	defer m.stop()
	// Odd dimensions exercise the last partial block at each JPEG scale.
	src := image.NewGray(image.Rect(0, 0, 4001, 2001))
	for i := len(src.Pix) / 2; i < len(src.Pix); i++ {
		src.Pix[i] = 255
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, src, nil); err != nil {
		t.Fatal(err)
	}
	doc := &content.Document{MediaType: "image/jpeg", Body: buf.Bytes()}
	for _, width := range []int{1600, 800, 400} {
		want := image.Pt(width, width/2)
		pixels := want.X * want.Y
		img, ok := m.Decode(t.Context(), doc, pixels, width).(content.Shrunk)
		if !ok || img.Size() != src.Rect.Size() || img.Pixels.Rect.Size() != want {
			t.Fatalf("width %d: expected original bounds and %v pixels", width, want)
		}
		top, bottom := img.Pixels.RGBAAt(10, 10), img.Pixels.RGBAAt(10, want.Y-10)
		if top.R > 32 || bottom.R < 224 || top.A != 255 || bottom.A != 255 {
			t.Fatal("unexpected JPEG pixels", top, bottom)
		}
		if m.Decode(t.Context(), doc, pixels-1, width) != nil {
			t.Fatal("exceeded pixel reservation")
		}
	}
	// A scale above half and an EXIF rotation stay with the Go decoder.
	if m.Decode(t.Context(), doc, content.MaxImagePixels, 2400) != nil {
		t.Fatal("unexpected full-size JPEG decode")
	}
	exif := "\xff\xd8\xff\xe1\x00\x1eExif\x00\x00MM\x00*\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00\x06\x00\x00"
	doc.Body = append([]byte(exif), buf.Bytes()[2:]...)
	if m.Decode(t.Context(), doc, content.MaxImagePixels, 800) != nil {
		t.Fatal("unexpected native rotation")
	}
}

// TestImageIOSandbox compares identical helper builds, one signed with the
// engine service's App Sandbox profile. A failed launch must not look like
// an unavailable codec. Each fixture is a solid red 64x64 image.
func TestImageIOSandbox(t *testing.T) {
	if os.Getenv("ELSE_IMAGEIO_COMPARE") != "1" {
		t.Skip("requires make test-media-sandbox")
	}
	for _, variant := range []string{"standard", "sandbox"} {
		t.Run(variant, func(t *testing.T) {
			m := newMediaWorker("../../../bin/test/mac/imageio-" + variant)
			defer m.stop()
			for id, format := range imageFormats {
				media := format.types[0]
				data, err := probes.ReadFile("probes/" + format.fixture)
				if err != nil {
					t.Fatal(err)
				}
				img, _ := m.request(t.Context(), id, data, 4096, 0).(*image.RGBA)
				if img == nil {
					if m.cmd == nil {
						t.Fatal("worker failed to launch or exchange data")
					}
					t.Errorf("%s rejected by ImageIO", media)
					continue
				}
				red, visible := 0, 0
				for i := 0; i < len(img.Pix); i += 4 {
					p := img.Pix[i : i+4]
					if p[3] > 0 {
						visible++
					}
					if p[0] > 224 && p[1] < 32 && p[2] < 32 && p[3] == 255 {
						red++
					}
				}
				t.Logf("%-10s visible=%d red=%d/4096", media, visible, red)
				if img.Rect != image.Rect(0, 0, 64, 64) || red != 4096 {
					t.Errorf("%s did not decode the red fixture", media)
				}
			}
		})
	}
}

func TestImageProbePixels(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 64, 64))
	if !strings.Contains(probeStatus(img, ""), "transparent") {
		t.Fatal("failed to identify an untouched canvas")
	}
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i] = 255
		img.Pix[i+3] = 255
	}
	if probeStatus(img, "") != probeReady {
		t.Fatal("rejected red fixture")
	}
	img.Pix[0] = 0
	if probeStatus(img, "") == probeReady {
		t.Fatal("accepted partial decode")
	}
}

func TestEmptyImageDrawKeepsWorker(t *testing.T) {
	path := filepath.Join(t.TempDir(), "worker")
	// Return an empty-draw response followed by an opaque red pixel.
	script := `#!/bin/sh
for i in 1 2; do
 /bin/dd bs=1 count=17 of=/dev/null 2>/dev/null
 if [ "$i" = 1 ];then printf '\000\000\000\000\000\000\000\001\000\000\000\000\000\000\000\000'
 else printf '\000\000\000\001\000\000\000\001\000\000\000\001\000\000\000\001\377\000\000\377';fi
done
`
	if err := os.WriteFile(path, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	m := newMediaWorker(path)
	defer m.stop()
	img, why := m.attempt(t.Context(), 0, []byte{1}, 1, 0)
	if img != nil || why != errEmptyDraw.Error() {
		t.Fatalf("empty draw: %v %s", img, why)
	}
	if img = m.request(t.Context(), 0, []byte{1}, 1, 0); img == nil || img.(*image.RGBA).RGBAAt(0, 0).R != 255 {
		t.Fatal("failed to read subsequent image")
	}
}

func TestProbeReport(t *testing.T) {
	previous := content.NativeImages
	defer func() { content.NativeImages = previous }()
	worker := newMediaWorker("unused")
	worker.once.Do(func() { worker.report = "GIF  ·  ready\n"; worker.readyCount = len(imageFormats) })
	content.NativeImages = worker
	if !Ready() || !strings.Contains(Report(), worker.report) {
		t.Fatal("lost probe results")
	}
	worker.readyCount--
	if Ready() {
		t.Fatal("reported partial probe success as ready")
	}
}

func TestMacImageCacheableRaster(t *testing.T) {
	if os.Getenv("ELSE_MAC_TEST") != "1" {
		t.Skip("requires make test-media")
	}
	m := newMediaWorker("../../../bin/test/sites/else-media")
	defer m.stop()
	src := image.NewGray(image.Rect(0, 0, 200, 100))
	for i := len(src.Pix) / 2; i < len(src.Pix); i++ {
		src.Pix[i] = 255
	}
	var jpg, pngData bytes.Buffer
	if err := jpeg.Encode(&jpg, src, nil); err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(&pngData, src); err != nil {
		t.Fatal(err)
	}
	// The 4 by 2 lossless fixture from graphics.TestPictureSourcesAndWebP.
	webp, err := base64.StdEncoding.DecodeString("UklGRjoAAABXRUJQVlA4TC4AAAAvA0AAAD9AIEBRPPV/hhEE2bahbSc9QbZtaNtRP/+5fzcPgQAZW9CiRYuI/gc2")
	if err != nil {
		t.Fatal(err)
	}
	for typ, data := range map[string][]byte{"image/jpeg": jpg.Bytes(), "image/png": pngData.Bytes(), "image/webp": webp} {
		t.Run(typ, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", typ)
				w.Header().Set("Cache-Control", "max-age=600")
				w.Write(data)
			}))
			defer srv.Close()
			c := client.New()
			c.SetCache(true, false)
			u, _ := url.Parse(srv.URL)
			r := c.Resources(u)
			defer r.Close()
			want := src.Rect
			if typ == "image/webp" {
				want = image.Rect(0, 0, 4, 2)
			}
			limit := want.Dx() * want.Dy()
			doc := r.LoadImage(t.Context(), u, limit)
			if doc == nil {
				t.Fatal("missing image")
			}
			img, ok := m.Decode(t.Context(), doc, limit, 800).(*image.RGBA)
			if !ok || img.Rect != want || typ != "image/webp" && (img.RGBAAt(12, 12).R > 30 || img.RGBAAt(12, 88).R < 225) {
				t.Fatal("incorrect full-size raster")
			}
			if m.Decode(t.Context(), doc, limit-1, 800) != nil {
				t.Fatal("exceeded limit")
			}
		})
	}
}
