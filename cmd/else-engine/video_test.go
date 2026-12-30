package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/elsebrowser/else/internal/network/client"
	"github.com/elsebrowser/else/internal/render/media"
)

func TestVideoFrameInput(t *testing.T) {
	for _, b := range [][]byte{nil, []byte("https://example.com/movie.mp4"), []byte("#EXTM3U\nhttps://example.com"), []byte("\xff\xff\xff\xffftypqt  0000"), make([]byte, client.MaxVideoBytes+1)} {
		if _, data, err := media.ExtractFrame(t.Context(), media.Path(), b); !errors.Is(err, media.ErrVideoFrame) || len(data) != 0 {
			t.Fatal("invalid movie accepted")
		}
	}
}

func TestVideoFrameWorker(t *testing.T) {
	dir := t.TempDir()
	scratch := t.TempDir()
	t.Setenv("TMPDIR", scratch)
	// The real Swift worker is exercised separately by make test-video.
	decoder := filepath.Join(dir, "decoder")
	movie := []byte("\x00\x00\x00\x10ftypqt  0000")
	writeFrame := func(suffix string, width int) []byte {
		t.Helper()
		var b bytes.Buffer
		if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, width, 360))); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(decoder+suffix, b.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	frame := writeFrame(".png", 640)
	writeFrame(".oversized.png", 641)
	for _, tc := range []struct {
		name    string
		command string
		want    error
	}{
		{"success", `/bin/cat "$0.png"`, nil},
		{"oversized", `/bin/cat "$0.oversized.png"`, media.ErrVideoFrame},
		{"truncated", `/usr/bin/head -c 48 "$0.png"`, media.ErrVideoFrame},
		{"failed", `exit 1`, media.ErrVideoFrame},
		{"timeout", `exec /bin/sleep 20`, context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(decoder, []byte("#!/bin/sh\ntest -s \"$1\" || exit 1\n"+tc.command+"\n"), 0700); err != nil {
				t.Fatal(err)
			}
			timeout := time.Second
			if tc.want == context.DeadlineExceeded {
				timeout = 100 * time.Millisecond
			}
			ctx, cancel := context.WithTimeout(t.Context(), timeout)
			defer cancel()
			h, data, err := media.ExtractFrame(ctx, decoder, movie)
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			if err == nil && (h.Bounds().Size() != image.Pt(640, 360) || !bytes.Equal(data, frame)) {
				t.Fatal("invalid frame reply")
			}
			if files, err := os.ReadDir(scratch); err != nil || len(files) != 0 {
				t.Fatal("temporary movie not removed", files, err)
			}
		})
	}
}

func TestMacVideoPage(t *testing.T) {
	if os.Getenv("ELSE_MAC_TEST") != "1" {
		t.Skip("requires make test-video")
	}
	clip := filepath.Join(t.TempDir(), "fixture.mov")
	signed := os.Getenv("ELSE_SUPERVISED")
	if signed == "" {
		t.Fatal("requires make test-supervised")
	}
	fixture := exec.CommandContext(t.Context(), "../../bin/test/mac/video-fixture", clip)
	if out, err := fixture.CombinedOutput(); err != nil {
		t.Fatalf("movie fixture: %v %s", err, out)
	}
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Hide ReadFrom, as some sandboxes block the sendfile call it makes.
		w = struct{ http.ResponseWriter }{w}
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			io.WriteString(w, `<style>body{margin:0}video{display:block;width:200px;height:100px;object-fit:cover}</style>
            <video src="clip.mov"></video><video style="position:absolute;left:220px;top:0" src="clip.mov"></video>
            <div style="height:1200px"></div><video src="below.mov"></video>`)
		case "/below.mov":
			hits.Add(1)
			w.Header().Set("Content-Type", "video/quicktime")
			http.ServeFile(w, r, clip)
		case "/clip.mov":
			hits.Add(1)
			w.Header().Set("Content-Type", "video/quicktime")
			// A free atom expands the valid QuickTime fixture beyond both
			// the former download limit and the helper's old file limit.
			movie, err := os.ReadFile(clip)
			if err != nil {
				t.Error(err)
				http.Error(w, "missing fixture", http.StatusNotFound)
				return
			}
			padding := make([]byte, 5<<20)
			binary.BigEndian.PutUint32(padding, uint32(len(padding)))
			copy(padding[4:], "free")
			w.Write(movie)
			w.Write(padding)
		default:
			t.Errorf("unexpected request %s", r.URL)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	app := filepath.Join(signed, "Contents/MacOS/Else")
	smoke := filepath.Join(filepath.Dir(signed), "Smoke.app/Contents/MacOS/Else")
	outside, err := filepath.Abs("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = os.ReadFile(outside); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), smoke, "--outer-check", server.URL, outside)
	t.Log("Video preview", cmd.Path, "capture app", app)
	cmd.Dir = "../.."
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	} else {
		t.Logf("%s", out)
	}
	if hits.Load() != 2 {
		t.Fatalf("movie requests: %d", hits.Load())
	}

	// A comparison must wait for the visible previews, without fetching the
	// third movie below the fold. The two visible players share one resource.
	cmd = exec.CommandContext(t.Context(), app, "--sitecompare")
	cmd.Dir = "../.."
	cmd.Stdin = bytes.NewBufferString(`{"url":"` + server.URL + `","width":480,"height":320,"scale":1,"blockAds":false}`)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	header, _, _ := bytes.Cut(out, []byte("\n"))
	t.Logf("Capture %.900s", header)
	if err != nil || hits.Load() != 3 || !bytes.Contains(header, []byte("1 decoder calls, 0 failed")) {
		t.Fatalf("native preview: %v, movie requests %d, header %.800s", err, hits.Load(), header)
	}
}
