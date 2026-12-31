package main

import (
	"image"
	"image/color"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/elsebrowser/else/internal/network/snapshot"
	"github.com/elsebrowser/else/test/pixeldiff"
)

func TestHAR(t *testing.T) {
	const address = "https://example.invalid/"
	const data = `{"log":{"entries":[
 {"pageref":"old","_resourceType":"document","request":{"url":"https://example.invalid/"},"response":{"status":200,"content":{"mimeType":"text/html","text":"old"}}},
 {"pageref":"old","request":{"method":"GET","url":"https://example.invalid/old.png"},"response":{"status":200,"content":{"mimeType":"image/png","text":"old"}}},
 {"pageref":"new","_resourceType":"document","request":{"method":"POST","url":"https://example.invalid/"},"response":{"status":200,"headers":[{"name":"Set-Cookie","value":"sid=private"},{"name":"cache-control","value":"private, max-age=0"}],"content":{"mimeType":"text/html","text":"<html><link rel=stylesheet href=/a.css><body><img src=/missing.png></body></html>"}}},
 {"pageref":"new","request":{"method":"GET","url":"https://example.invalid/a.css"},"response":{"status":200,"content":{"mimeType":"text/css","encoding":"base64","text":"Ym9keXtiYWNrZ3JvdW5kOnJlZH0="}}},
 {"pageref":"new","_resourceType":"fetch","request":{"method":"GET","url":"https://example.invalid/api"},"response":{"status":200,"content":{"mimeType":"image/png","text":"private"}}}
 ]}}`
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "example.invalid.har"), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadHAR(dir, address+"absent"); err == nil {
		t.Fatal("accepted unrelated document")
	}
	page, err := loadHAR(dir, address)
	if err != nil {
		t.Fatal(err)
	}
	if page.assets[address].header.Get("Cache-Control") != "private, max-age=0" {
		t.Fatal("lost document cache policy")
	}
	if len(page.assets) != 2 || page.assets[address].header.Get("Set-Cookie") != "" || string(page.assets[address+"a.css"].body) != "body{background:red}" {
		t.Fatal("wrong assets or headers")
	}
	size := image.Pt(390, 844)
	info := capture{mode: "replay", archive: page.archive}
	img, err := render(t.Context(), address, size, 1, false, &info, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(info.Failures) == 0 || whiteViewport(img) {
		t.Fatal("expected partial offline render")
	}
	if exe := os.Getenv("SITECOMPARE_TEST_CHROME"); exe != "" {
		o := options{dir: dir, exe: exe, har: page, scale: 1, timeout: 20 * time.Second}
		r, err := o.compare(address, size, 1)
		if err != nil || r.Diff == "" || r.Chrome.HTML != info.HTML || len(r.Chrome.Failures) == 0 {
			t.Fatalf("HAR comparison failed: %v, %s, %s", err, r.Else.Error, r.Chrome.Error)
		}
	}
}

func TestImportHAR(t *testing.T) {
	const address = "https://example.invalid/"
	const data = `{"log":{"entries":[
 {"pageref":"one","_resourceType":"document","request":{"method":"GET","url":"https://example.invalid/"},"response":{"status":200,"content":{"mimeType":"text/html","text":"<!doctype html><link rel=stylesheet href=/a.css><img src=/missing.png>"}}},
 {"pageref":"one","_resourceType":"stylesheet","request":{"method":"GET","url":"https://example.invalid/a.css"},"response":{"status":200,"content":{"mimeType":"text/css","text":"html{background:red}"}}}
 ]}}`
	har, dir := filepath.Join(t.TempDir(), "page.har"), filepath.Join(t.TempDir(), "recording")
	if err := os.WriteFile(har, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	if err := importHAR(har, dir, address+"absent"); err == nil {
		t.Fatal("imported a page that is not in the file")
	}
	if err := importHAR(har, dir, address); err != nil {
		t.Fatal(err)
	}
	rows, err := readResults(filepath.Join(dir, "results.json"))
	if err != nil || len(rows) != 2 {
		t.Fatal(rows, err)
	}
	for i, r := range rows {
		archive, err := os.ReadFile(r.archivePath(dir, i))
		if err != nil {
			t.Fatal(err)
		}
		info := capture{mode: "replay", archive: archive}
		img, err := render(t.Context(), r.URL, image.Pt(r.Width, r.Height), 1, false, &info, nil)
		if err != nil {
			t.Fatal(err)
		}
		if red, green, _ := pixeldiff.RGB(img, 5, 5); red>>8 != 255 || green != 0 {
			t.Error("the style sheet was not used at", r.Width)
		}
	}
}

func TestHARVideoAndFonts(t *testing.T) {
	const address = "https://example.invalid/"
	const data = `{"log":{"entries":[
 {"pageref":"one","_resourceType":"document","request":{"method":"GET","url":"https://example.invalid/"},"response":{"status":200,"content":{"mimeType":"text/html","text":"<html>"}}},
 {"pageref":"one","_resourceType":"media","request":{"method":"GET","url":"https://example.invalid/loop.mp4"},"response":{"status":200,"content":{"mimeType":"video/mp4","text":"clip"}}},
 {"pageref":"one","_resourceType":"media","request":{"method":"GET","url":"https://example.invalid/movie.mp4"},"response":{"status":200,"content":{"mimeType":"application/octet-stream","text":"movie"}}},
 {"pageref":"one","_resourceType":"media","request":{"method":"GET","url":"https://example.invalid/part.mp4"},"response":{"status":206,"content":{"mimeType":"video/mp4","text":"partial"}}},
 {"pageref":"one","_resourceType":"fetch","request":{"method":"GET","url":"https://example.invalid/api.mp4"},"response":{"status":200,"content":{"mimeType":"application/octet-stream","text":"private"}}},
 {"pageref":"one","_resourceType":"font","request":{"method":"GET","url":"https://example.invalid/style.woff2"},"response":{"status":200,"content":{"mimeType":"application/font-woff2","text":"font"}}},
 {"pageref":"one","_resourceType":"font","request":{"method":"GET","url":"https://example.invalid/plain.woff2"},"response":{"status":200,"content":{"mimeType":"application/octet-stream","text":"font"}}}
 ]}}`
	path := filepath.Join(t.TempDir(), "test.har")
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	page, err := loadHAR(path, address)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.assets) != 5 || page.assets[address+"loop.mp4"].kind != "Media" || page.assets[address+"movie.mp4"].kind != "Media" || page.assets[address+"style.woff2"].kind != "Font" || page.assets[address+"plain.woff2"].kind != "Font" {
		t.Fatal("wrong HAR asset selection")
	}
	session, err := snapshot.Replay(page.archive)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest("GET", address+"loop.mp4", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := session.Wrap("Video", nil).RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != 200 || string(body) != "clip" {
		t.Fatalf("video replay: %d %q %v", resp.StatusCode, body, err)
	}
}

func TestWhiteViewport(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.Set(0, 0, color.White)
	if !whiteViewport(img) {
		t.Fatal("blank viewport scored")
	}
	img.Set(0, 0, color.Black)
	if whiteViewport(img) {
		t.Fatal("visible content skipped")
	}
}

func TestArchivedScripts(t *testing.T) {
	const address = "https://example.invalid/"
	const data = `{"log":{"entries":[
 {"pageref":"current","_resourceType":"document","request":{"method":"GET","url":"https://example.invalid/"},"response":{"status":200,"content":{"mimeType":"text/html","text":"<script type=module src=/start.js></script>"}}},
 {"pageref":"current","_resourceType":"script","request":{"method":"GET","url":"https://example.invalid/start.js"},"response":{"status":200,"headers":[{"name":"Set-Cookie","value":"private=yes"},{"name":"Access-Control-Allow-Origin","value":"*"}],"content":{"mimeType":"text/javascript","text":"export default 42"}}},
 {"pageref":"current","_resourceType":"fetch","request":{"method":"GET","url":"https://example.invalid/api"},"response":{"status":200,"content":{"mimeType":"text/javascript","text":"private"}}},
 {"pageref":"current","_resourceType":"script","request":{"method":"POST","url":"https://example.invalid/submit"},"response":{"status":200,"content":{"mimeType":"application/javascript","text":"private"}}},
 {"pageref":"old","_resourceType":"script","request":{"method":"GET","url":"https://example.invalid/old"},"response":{"status":200,"content":{"mimeType":"text/javascript","text":"private"}}}
 ]}}`
	path := filepath.Join(t.TempDir(), "page.har")
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	plain, err := loadHAR(path, address)
	if err != nil || len(plain.assets) != 1 {
		t.Fatal("unexpected default import", err)
	}
	page, err := readHAR(path, address, true)
	if err != nil || len(page.assets) != 2 {
		t.Fatal("wrong script selection", err)
	}
	replay, err := snapshot.Replay(page.archive)
	if err != nil {
		t.Fatal(err)
	}
	asset, status, ok, err := replayAsset(replay, address+"start.js", "Script")
	if err != nil || !ok || status != 200 || string(asset.body) != "export default 42" || asset.header.Get("Set-Cookie") != "" || asset.header.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatal("incorrect Chrome script replay", err)
	}
	req, _ := http.NewRequest("GET", address+"start.js", nil)
	resp, err := replay.Wrap("Module", nil).RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil || string(b) != string(asset.body) {
		t.Fatal("module did not reuse archived script", err)
	}
	if _, _, ok, _ := replayAsset(replay, address+"start.js", "Image"); ok {
		t.Fatal("script served as an image")
	}
}

// TestScrollArchive feeds the offline scroll benchmark without opening a browser.
func TestScrollArchive(t *testing.T) {
	path := os.Getenv("ELSE_SCROLL_ARCHIVE")
	if path == "" {
		t.Skip("run test/benchmarks/scroll.sh")
	}
	page, err := readHAR(os.Getenv("ELSE_SCROLL_HAR"), os.Getenv("ELSE_SCROLL_URL"), true)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, page.archive, 0600); err != nil {
		t.Fatal(err)
	}
}
