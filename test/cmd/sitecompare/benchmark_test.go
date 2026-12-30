package main

import (
	"image"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/elsebrowser/else/test/pixeldiff"
)

func BenchmarkDifference(b *testing.B) {
	a := image.NewRGBA(image.Rect(0, 0, 1280, 720))
	ref := image.NewRGBA(a.Bounds())
	for i := 0; i < len(ref.Pix); i += 4 {
		a.Pix[i+3], ref.Pix[i+3] = 255, 255
		ref.Pix[i] = byte(i / 4 % 30)
	}
	b.Run("Score", func(b *testing.B) {
		for b.Loop() {
			pixeldiff.Percent(a, ref, nil)
		}
	})
	b.Run("Report", func(b *testing.B) {
		for b.Loop() {
			pixeldiff.Percent(a, ref, image.NewRGBA(a.Bounds()))
		}
	})
}

// Record once so the timed loop only reads local files.
func scoreFixture(t testing.TB) (string, result) {
	t.Helper()
	t.Setenv("SAVE", "")
	page := "<!doctype html><style>p{padding:4px}strong{color:blue}</style>" + strings.Repeat("<p>A short paragraph containing <strong>styled text</strong> and a link to <a href='/'>home</a>.</p>", 100)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, page)
	}))
	defer server.Close()
	size := image.Pt(1280, 720)
	o := options{dir: t.TempDir(), record: true, scale: 1, timeout: 10 * time.Second, reference: image.NewRGBA(image.Rectangle{Max: size})}
	row, err := o.compare(server.URL, size, 1)
	if err != nil || row.Diff == "" {
		t.Fatal(err, row.Else.Error, row.Chrome.Error)
	}
	return filepath.Join(o.dir, "results.json"), row
}

func BenchmarkScorePage(b *testing.B) {
	results, row := scoreFixture(b)
	b.Setenv("BOXES", "")
	for b.Loop() {
		if _, _, err := scorePage(results, filepath.Dir(results), 0, row, 10*time.Second); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkReportPNG(b *testing.B) {
	img, err := loadReference("../../../testdata/renders/mdn-1280.png")
	if err != nil {
		b.Skip(err)
	}
	path := filepath.Join(b.TempDir(), "report.png")
	b.ReportAllocs()
	for b.Loop() {
		if err := save(path, img); err != nil {
			b.Fatal(err)
		}
	}
	info, err := os.Stat(path)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportMetric(float64(info.Size()), "encoded-B")
}
