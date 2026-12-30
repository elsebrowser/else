package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestOfflineRecording(t *testing.T) {
	t.Run("portable", func(t *testing.T) { checkRecording(t, "") })
	if app := os.Getenv("SITECOMPARE_TEST_APP"); app != "" {
		t.Run("native", func(t *testing.T) { checkRecording(t, app) })
	}
}

func checkRecording(t *testing.T, app string) {
	// A high-entropy PNG forces several chunks through the native tab pipe.
	var data bytes.Buffer
	img := image.NewNRGBA(image.Rect(0, 0, 800, 800))
	rng := rand.New(rand.NewSource(45))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i] = byte(rng.Int())
		img.Pix[i+1] = byte(rng.Int())
		img.Pix[i+2] = byte(rng.Int())
		img.Pix[i+3] = 255
	}
	if err := png.Encode(&data, img); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			http.Redirect(w, r, "/page", 302)
		case "/page":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			io.WriteString(w, `<!doctype html><link rel="stylesheet" href="style.css"><p>Offline test</p><img src="/image.png?v=1">`)
		case "/style.css":
			w.Header().Set("Content-Type", "text/css")
			io.WriteString(w, `body{margin:0;background:#ff0000}img{width:180px;height:180px}`)
		case "/image.png":
			w.Header().Set("Content-Type", "image/png")
			w.Write(data.Bytes())
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	size := image.Pt(390, 844)
	live := options{app: app, scale: 1, timeout: 20 * time.Second, dir: t.TempDir(), record: true, exe: os.Getenv("SITECOMPARE_TEST_CHROME")}
	if live.exe == "" {
		live.reference = image.NewRGBA(image.Rectangle{Max: size})
	}
	row, err := live.compare(server.URL, size, 1)
	if err != nil || row.Diff == "" || row.Snapshot == "" {
		t.Fatal(err, row.Else.Error, row.Chrome.Error)
	}
	server.Close()
	stat, err := os.Stat(filepath.Join(live.dir, row.Snapshot))
	if err != nil || stat.Size() <= 1<<20 {
		t.Fatal("expected a multi-chunk image archive", stat, err)
	}
	// A different compression level distinguishes copying from re-encoding.
	if live.exe == "" {
		var encoded bytes.Buffer
		encoder := png.Encoder{CompressionLevel: png.NoCompression}
		if err := encoder.Encode(&encoded, live.reference); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(live.dir, row.Chrome.File), encoded.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
	row.Saved = false
	manifest, _ := json.Marshal([]result{row})
	if err := os.WriteFile(filepath.Join(live.dir, "results.json"), manifest, 0600); err != nil {
		t.Fatal(err)
	}
	rec, err := readRecording(live.dir)
	if err != nil {
		t.Fatal(err)
	}
	offline := options{app: app, scale: 1, timeout: 20 * time.Second, dir: t.TempDir(), replay: rec, exe: "no-chrome"}
	again, err := offline.compare(server.URL, size, 1)
	if err != nil || again.Diff == "" || again.Replay == "" || again.Changed != row.Changed || again.Else.HTML != row.Else.HTML {
		t.Fatal(err, again.Else.Error, again.Chrome.Error, again.Changed, row.Changed)
	}
	for _, file := range []string{row.Else.File, row.Chrome.File, row.Diff} {
		a, err := os.ReadFile(filepath.Join(live.dir, file))
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join(offline.dir, file))
		if err != nil || !bytes.Equal(a, b) {
			t.Fatal(file, err)
		}
	}
	if live.exe != "" {
		offline.exe, offline.typography = live.exe, true
		measured, err := offline.compare(server.URL, size, 2)
		if err != nil || measured.stats == nil || measured.stats.Matched != 2 || measured.stats.Drift != 0 {
			t.Fatal(err, measured.Else.Error, measured.Chrome.Error, measured.stats)
		}
	}

}

func TestScriptedReference(t *testing.T) {
	r := recording{dir: t.TempDir()}
	row := result{Width: 1, Height: 1, Scale: 2, Unscored: "Blank Chrome viewport", Chrome: capture{File: "blank.png"}, Else: capture{HTML: "same", FinalURL: "https://example.invalid/"}}
	blank := image.NewGray(image.Rect(0, 0, 2, 2))
	for i := range blank.Pix {
		blank.Pix[i] = 255
	}
	visible := image.NewGray(blank.Bounds())
	if _, img, err := r.scriptedReference(row, blank); err != nil || img != nil {
		t.Fatal("missing supplement", err)
	}
	ref := row.Else
	ref.File = "visible.png"
	write := func(ref capture, img image.Image) {
		t.Helper()
		if err := save(filepath.Join(r.dir, "visible.png"), img); err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(map[string]capture{"blank.png": ref})
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(r.dir, "scripted-references.json"), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(ref, visible)
	if got, img, err := r.scriptedReference(row, blank); err != nil || !got.Scripted || img == nil || whiteViewport(img) {
		t.Fatal(got, err)
	}
	if _, img, err := r.scriptedReference(row, visible); err != nil || img != nil {
		t.Fatal("replaced nonblank reference", err)
	}
	for _, change := range []func(*capture){
		func(c *capture) { c.File = "../visible.png" },
		func(c *capture) { c.HTML = "other" },
		func(c *capture) { c.FinalURL += "different" },
	} {
		bad := ref
		change(&bad)
		write(bad, visible)
		if _, _, err := r.scriptedReference(row, blank); err == nil {
			t.Fatal("accepted invalid metadata", bad)
		}
	}
	for _, bad := range []image.Image{blank, image.NewGray(image.Rect(0, 0, 1, 1))} {
		write(ref, bad)
		if _, _, err := r.scriptedReference(row, blank); err == nil {
			t.Fatal("accepted invalid PNG")
		}
	}
}

func TestReplayPNGBytes(t *testing.T) {
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	f, err := os.CreateTemp(t.TempDir(), "reference")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err = f.Write(append(data.Bytes(), 1, 2, 3)); err != nil {
		t.Fatal(err)
	}
	if _, err = f.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	ref, err := decodeReplayImage(f)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(ref.encoded, data.Bytes()) {
		t.Fatal("copied bytes outside the PNG")
	}
}
