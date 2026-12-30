package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/elsebrowser/else/internal/network/snapshot"
)

func defaultApp() string {
	if runtime.GOOS != "darwin" {
		return "off"
	}
	exe, _ := os.Executable()
	dir := filepath.Dir(exe)
	// The replay runner keeps its own app beside the tool. The usual
	// build in bin/test/sites uses the browser in bin.
	if filepath.Base(dir) == "sites" && filepath.Base(filepath.Dir(dir)) == "test" {
		dir = filepath.Dir(filepath.Dir(dir))
	}
	return filepath.Join(dir, "Else.app")
}

func checkApp(path string, timeout time.Duration, requireMedia bool) (string, error) {
	if path == "off" {
		if requireMedia {
			return "", fmt.Errorf("-require-media needs a native app")
		}
		return "", nil
	}
	if filepath.Ext(filepath.Clean(path)) == ".app" {
		path = filepath.Join(path, "Contents/MacOS/Else")
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	var info capture
	if _, err := nativeRender(ctx, path, "about:welcome", image.Pt(390, 844), 1, false, &info); err != nil {
		return "", fmt.Errorf("Else app preflight failed (build with make mac and run from Terminal): %w", err)
	}
	if info.snapshotVersion != 1 {
		return "", fmt.Errorf("app lacks snapshot support, rebuild with make mac")
	}
	fmt.Println(info.Media)
	if requireMedia && !info.MediaReady {
		return "", fmt.Errorf("native image checks failed, archive unchanged")
	}
	return path, nil
}

func nativeRender(ctx context.Context, app, address string, size image.Point, scale int, blockAds bool, info *capture) (image.Image, error) {
	params := map[string]any{"url": address, "width": size.X, "height": size.Y, "scale": scale, "blockAds": blockAds}
	if info.metrics != nil {
		params["typography"] = true
	}
	if info.mode != "" {
		params["snapshotMode"] = info.mode
		params["snapshotBytes"] = len(info.archive)
	}
	input, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, app, "--sitecompare")
	cmd.Stdin = io.MultiReader(bytes.NewReader(append(input, 10)), bytes.NewReader(info.archive))
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	cmd.WaitDelay = 2 * time.Second
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	img, err := readNative(pipe, size.Mul(scale), info)
	if err != nil {
		_ = cmd.Process.Kill()
	}
	wait := cmd.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if wait != nil {
		return nil, fmt.Errorf("native capture: %w (%v) %s", wait, err, strings.TrimSpace(stderr.String()))
	}
	return img, err
}

// SiteComparison.swift streams a JSON line followed by premultiplied RGBA
// tiles in paint order. Document tiles can extend below the viewport.
func readNative(src io.Reader, size image.Point, info *capture) (image.Image, error) {
	r := bufio.NewReaderSize(src, 1<<20)
	line, err := r.ReadSlice('\n')
	if err != nil {
		return nil, err
	}
	var h struct {
		SnapshotBytes, SnapshotVersion, TextBytes int
		MediaReady                                bool
		HTML, Media, FinalURL                     string
		Height, Blocked                           int
		Failures                                  []string
		Tiles                                     [][]int
	}
	if err = json.Unmarshal(line, &h); err != nil {
		return nil, err
	}
	if len(h.Tiles) == 0 || len(h.Tiles) > 16384 || h.Media == "" || len(h.HTML) != 64 || h.FinalURL == "" {
		return nil, fmt.Errorf("invalid native capture header")
	}
	if h.SnapshotBytes < 0 || h.SnapshotBytes > snapshot.MaxBytes || (h.SnapshotBytes > 0) != (info.mode == "record") {
		return nil, fmt.Errorf("invalid native snapshot length")
	}
	archive := make([]byte, h.SnapshotBytes)
	if _, err = io.ReadFull(r, archive); err != nil {
		return nil, err
	}
	if h.TextBytes < 0 || h.TextBytes > 4<<20 || (info.metrics != nil) != (h.TextBytes > 0) {
		return nil, fmt.Errorf("invalid typography payload, rebuild the app")
	}
	if h.TextBytes > 0 {
		data := make([]byte, h.TextBytes)
		if _, err = io.ReadFull(r, data); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(data, info.metrics); err != nil {
			return nil, err
		}
	}
	bounds := image.Rectangle{Max: size}
	img := image.NewRGBA(bounds)
	draw.Draw(img, bounds, image.White, image.Point{}, draw.Src)
	for _, p := range h.Tiles {
		if len(p) != 4 || p[0] < 0 || p[1] < 0 || p[0] >= size.X || p[1] >= size.Y || p[2] <= p[0] || p[3] <= p[1] || p[2] > p[0]+1024 || p[3] > p[1]+1024 {
			return nil, fmt.Errorf("invalid native tile %v", p)
		}
		rect := image.Rect(p[0], p[1], p[2], p[3])
		tile := image.NewRGBA(rect)
		if _, err = io.ReadFull(r, tile.Pix); err != nil {
			return nil, err
		}
		draw.Draw(img, rect, tile, rect.Min, draw.Over)
	}
	if _, err = r.ReadByte(); err != io.EOF {
		return nil, fmt.Errorf("unexpected native tile stream ending: %v", err)
	}
	*info = capture{metrics: info.metrics, snapshotVersion: h.SnapshotVersion, archive: archive, MediaReady: h.MediaReady, HTML: h.HTML, Media: h.Media, FinalURL: h.FinalURL, Height: h.Height, Blocked: h.Blocked, Failures: h.Failures, Version: "Else macOS"}
	return img, nil
}
