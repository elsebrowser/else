package main

import (
	"bufio"
	"bytes"
	"context"
	"html/template"
	"image"
	"image/color"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/elsebrowser/else/test/pixeldiff"

	"golang.org/x/image/font/gofont/gomono"
)

func TestSizes(t *testing.T) {
	for _, s := range []string{"0x8", "9x-1", "400x300px", "8000x8000", "1x16385", ""} {
		if _, err := parseSize(s); err == nil {
			t.Fatalf("accepted %q", s)
		}
	}
	if p, err := parseSize("390x844"); err != nil || p != image.Pt(390, 844) {
		t.Fatal(p, err)
	}
}

func TestChromeEvents(t *testing.T) {
	stream := strings.Join([]string{
		`{"sessionId":"page","method":"Page.lifecycleEvent","params":{"name":"load","loaderId":"initial"}}`,
		`{"sessionId":"page","method":"Network.responseReceived","params":{"type":"Document","loaderId":"main","requestId":"42","response":{"url":"https://example.com/","status":200}}}`,
		`{"id":2,"result":{"loaderId":"main"}}`,
		`{"sessionId":"other","method":"Page.lifecycleEvent","params":{"name":"load","loaderId":"main"}}`,
		`{"sessionId":"page","method":"Page.lifecycleEvent","params":{"name":"load","loaderId":"main"}}`,
		`{"id":3,"error":{"message":"failed"}}`, "",
	}, "\x00")
	p := pipe{in: bufio.NewReader(strings.NewReader(stream)), session: "page"}
	var nav struct{ LoaderID string }
	if err := p.read(2, "", &nav); err != nil || nav.LoaderID != "main" || !p.loaded["initial"] {
		t.Fatal(err, nav, p.loaded)
	}
	if doc := p.documents["main"]; doc.Response.Status != 200 || doc.RequestID != "42" || doc.Response.URL != "https://example.com/" {
		t.Fatal(doc)
	}
	if err := p.read(0, nav.LoaderID, nil); err != nil || !p.loaded["main"] {
		t.Fatal(err, p.loaded)
	}
	if err := p.read(3, "", nil); err == nil || err.Error() != "failed" {
		t.Fatal(err)
	}
}

func fixture(t *testing.T) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, `<!doctype html><style>body{margin:0}div{position:fixed;bottom:0;left:0;width:100px;height:40px;background:red}</style><div></div><script>document.body.innerHTML=""</script>`)
	}))
	t.Cleanup(server.Close)
	return server.URL
}

func TestSavedComparison(t *testing.T) {
	dir := t.TempDir()
	url := fixture(t)
	v := image.Pt(390, 844)
	var info capture
	img, err := render(t.Context(), url, v, 2, false, &info, nil)
	if err != nil {
		t.Fatal(err)
	}
	if pixel := img.At(24, 1660); pixel != (color.RGBA{255, 0, 0, 255}) {
		t.Fatal(pixel)
	}
	path := filepath.Join(dir, "saved.png")
	if err = save(path, img); err != nil {
		t.Fatal(err)
	}
	ref, err := loadReference(path)
	if err != nil {
		t.Fatal(err)
	}
	o := options{scale: 2, dir: dir, reference: ref, timeout: 5 * time.Second}
	r, err := o.compare(url+"#target", v, 1)
	if err != nil || r.Changed != 0 || r.Diff == "" || !r.Saved {
		t.Fatal(err, r)
	}
	if _, err = os.Stat(filepath.Join(dir, r.Diff)); err != nil {
		t.Fatal(err)
	}
	r.URL = "<script>alert(1)</script>"
	var html bytes.Buffer
	tmpl := template.Must(template.New("report").Funcs(templateFuncs).Parse(report))
	if err = tmpl.Execute(&html, []result{r}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(html.String(), r.URL) || strings.Contains(html.String(), "ZgotmplZ") || !strings.Contains(html.String(), r.Diff) {
		t.Fatal("invalid or unsafe report")
	}
}

func TestHeadlessChrome(t *testing.T) {
	exe := os.Getenv("SITECOMPARE_TEST_CHROME")
	if exe == "" {
		t.Skip("set SITECOMPARE_TEST_CHROME to run with a local Chrome executable")
	}
	o := options{scale: 1, dir: t.TempDir(), exe: exe, timeout: 20 * time.Second}
	r, err := o.compare(fixture(t), image.Pt(390, 844), 1)
	if err != nil || r.Diff == "" || r.Chrome.HTML == "" || r.Chrome.HTML != r.Else.HTML || r.Changed != 0 {
		t.Fatal(err, r)
	}
}

func TestArchiveReview(t *testing.T) {
	dir := t.TempDir()
	active, err := activeSites(dir)
	if err != nil || len(active) != len(suiteSites) {
		t.Fatal(active, err)
	}
	if err = os.WriteFile(filepath.Join(dir, "matched.txt"), []byte(suiteSites[0].URL+"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	active, err = activeSites(dir)
	if err != nil || len(active) != len(suiteSites)-1 || active[0] != suiteSites[1].URL {
		t.Fatal(active, err)
	}
	c := capture{HTML: "same", FinalURL: suiteSites[0].URL, Height: 1000}
	a := result{Width: 390, Height: 844, Else: c, Chrome: c, Diff: "diff.png", Changed: 1}
	b := a
	b.Width, b.Height = 1280, 900
	if !reviewCandidate([]result{a, b}) || reviewCandidate([]result{a}) {
		t.Fatal("expected a review only with both sizes")
	}
	for _, change := range []func(*result){
		func(r *result) { r.Diff = "" },
		func(r *result) { r.Changed = 1.01 },
		func(r *result) { r.Chrome.HTML = "different" },
		func(r *result) { r.Chrome.FinalURL = "different" },
		func(r *result) { r.Else.Failures = []string{"timeout"} },
		func(r *result) { r.Else.Height = 1050 },
	} {
		row := b
		change(&row)
		if reviewCandidate([]result{a, row}) {
			t.Fatalf("unreliable match: %+v", row)
		}
	}
}

func TestCompareAdSpace(t *testing.T) {
	// Loopback pages cannot fetch remote images. The blocker's decision
	// determines whether the empty image box still reserves space.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		io.WriteString(w, `<!doctype html><body style="margin:0"><img src="https://ads.doubleclick.net/banner" style="display:block;width:100px;height:80px;background:red"><div style="height:80px;background:blue"></div>`)
	}))
	defer server.Close()
	for _, tc := range []struct {
		block bool
		want  color.RGBA
	}{
		{false, color.RGBA{255, 0, 0, 255}},
		{true, color.RGBA{0, 0, 255, 255}},
	} {
		img, err := render(t.Context(), server.URL, image.Pt(390, 844), 1, tc.block, &capture{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got := img.At(20, 20); got != tc.want {
			t.Errorf("block ads %t: top pixel %v, want %v", tc.block, got, tc.want)
		}
	}
}

func TestSummary(t *testing.T) {
	dir := t.TempDir()
	rows := []result{
		{JSExtraTime: "10s", URL: suiteSites[1].URL, Width: 390, Height: 844, Diff: "diff.png", Changed: 9.75, Else: capture{HTML: "one"}, Chrome: capture{HTML: "two"}},
		{URL: suiteSites[1].URL, Width: 1280, Height: 900},
	}
	if err := writeSummary(dir, rows, 2); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "summary.html"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"10s of extra time", "The Guardian", "90.25% the same", "Different HTML", "index.html#case-1", "Incomplete"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(string(b), "100.00% the same") {
		t.Error("scored incomplete capture")
	}
}

func TestHeadlessChromeWaitsForFont(t *testing.T) {
	exe := os.Getenv("SITECOMPARE_TEST_CHROME")
	if exe == "" {
		t.Skip("set SITECOMPARE_TEST_CHROME to run with a local Chrome executable")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/mono.ttf" {
			time.Sleep(200 * time.Millisecond)
			w.Header().Set("Content-Type", "font/ttf")
			w.Write(gomono.TTF)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<!doctype html><style>@font-face{font-family:Test;src:url(/mono.ttf)}body{margin:0}div{font:20px Test,serif;width:10ch;height:30px;background:blue}</style><div>0</div>`)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	img, err := chrome(ctx, exe, server.URL, image.Pt(390, 844), 1, &capture{})
	if err != nil {
		t.Fatal(err)
	}
	// Go Mono's digit advance is 12px here, versus 10px in the fallback.
	if got := color.RGBAModel.Convert(img.At(110, 10)); got != (color.RGBA{B: 255, A: 255}) {
		t.Fatalf("font-dependent box was not laid out: %v", got)
	}
}

func TestNativeTileStream(t *testing.T) {
	header := `{"finalURL":"https://example.com/","html":"` + strings.Repeat("a", 64) + `","media":"checks","mediaReady":true,"tiles":[[0,0,2,1],[1,0,2,2]]}` + "\n"
	pixels := string([]byte{255, 0, 0, 255, 0, 0, 255, 255, 128, 0, 0, 128, 0, 0, 0, 0})
	var info capture
	img, err := readNative(strings.NewReader(header+pixels), image.Pt(2, 1), &info)
	if err != nil || !info.MediaReady || info.Media != "checks" {
		t.Fatal(info, err)
	}
	if got := img.At(1, 0); got != (color.RGBA{128, 0, 127, 255}) {
		t.Fatal(got)
	}
	for _, invalid := range []string{header + pixels[:15], header + pixels + "extra", strings.Replace(header, "1,0,2,2", "1,0,2000,2", 1) + pixels} {
		if _, err := readNative(strings.NewReader(invalid), image.Pt(2, 1), &info); err == nil {
			t.Fatal("accepted damaged tile stream")
		}
	}
}

func TestNativeAppComparison(t *testing.T) {
	app := os.Getenv("SITECOMPARE_TEST_APP")
	if app == "" {
		t.Skip("set SITECOMPARE_TEST_APP to an Else executable")
	}
	address := fixture(t)
	for _, scale := range []int{1, 2} {
		size := image.Pt(390, 844)
		var info, portable capture
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		got, err := nativeRender(ctx, app, address, size, scale, false, &info)
		if err != nil {
			t.Fatal(err)
		}
		want, err := render(ctx, address, size, scale, false, &portable, nil)
		if err != nil {
			t.Fatal(err)
		}
		if changed := pixeldiff.Percent(got, want, nil); changed != 0 || info.HTML != portable.HTML || info.Media == "" || info.FinalURL != portable.FinalURL {
			t.Fatal(changed, info, portable)
		}
	}
}

func TestNativeAppControls(t *testing.T) {
	app := os.Getenv("SITECOMPARE_TEST_APP")
	if app == "" {
		t.Skip("set SITECOMPARE_TEST_APP to an Else executable")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<style>body{margin:0;height:1000px}button,input{position:absolute;left:20px;top:25px;width:150px;height:32px}input{position:fixed;top:240px;left:186px}</style><form><button>Place order</button><input value="Search the catalog"></form>`)
	}))
	defer server.Close()
	for _, scale := range []int{1, 2} {
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		img, err := nativeRender(ctx, app, server.URL, image.Pt(390, 360), scale, false, &capture{})
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range []image.Rectangle{image.Rect(25, 30, 165, 52), image.Rect(192, 246, 330, 266)} {
			ink := 0
			for y := b.Min.Y * scale; y < b.Max.Y*scale; y++ {
				for x := b.Min.X * scale; x < b.Max.X*scale; x++ {
					r, g, b, _ := img.At(x, y).RGBA()
					if min(r, g, b) < 180*257 {
						ink++
					}
				}
			}
			if ink < 30*scale*scale {
				t.Errorf("missing control content at %v, scale %d: %d dark pixels", b, scale, ink)
			}
		}
	}
}

func TestScoreBlocksMatchReport(t *testing.T) {
	bounds := image.Rect(4, 1, 105, 5)
	a := image.NewRGBA(image.Rect(0, 0, 110, 5)).SubImage(bounds).(*image.RGBA)
	b := image.NewNRGBA(bounds)
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			c := color.RGBA{byte(x), 100, 150, 255}
			a.SetRGBA(x, y, c)
			b.Set(x, y, c)
		}
	}
	for _, offset := range []int{0, 31, 32, 96, 100} {
		b.SetNRGBA(bounds.Min.X+offset, 2, color.NRGBA{0, 100 + pixeldiff.Tolerance + 1, 150, 255})
	}
	b.SetNRGBA(4, 3, color.NRGBA{4, 100, 150 - pixeldiff.Tolerance, 255})
	want := pixeldiff.Percent(a, b, image.NewRGBA(bounds))
	if got := pixeldiff.Percent(a, b, nil); got != want || got != 500.0/404 {
		t.Fatalf("score %v report %v", got, want)
	}
}
