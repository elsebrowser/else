package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/supervisor/rendererpipe"
	"github.com/elsebrowser/else/internal/supervisor/service"
)

// Test-only entry point. Fixture tests exercise the real private pipe and
// renderer, independently of the separate signed sandbox acceptance test.
func TestRendererPeer(t *testing.T) {
	if os.Args[len(os.Args)-1] != "fixture-peer" {
		return
	}
	// A test can ask that each layout after a script's change be compared
	// with a fresh one, by naming a file, which gets a line for each. The
	// supervisor gives this process no environment.
	if name := os.Args[len(os.Args)-2]; name != "--" {
		layout.RelayoutCheck = func(same bool, laid, fresh int) {
			if f, err := os.OpenFile(name, os.O_APPEND|os.O_WRONLY, 0); err == nil {
				fmt.Fprintln(f, same, laid, fresh)
				f.Close()
			}
		}
	}
	if err := renderDocument(rendererpipe.Pipe{In: os.Stdin, Out: os.Stdout}); err != nil {
		os.Exit(2)
	}
	os.Exit(0)
}

func fixturePeer() (*exec.Cmd, error) {
	if engine := os.Getenv("ELSE_SUPERVISED"); engine != "" {
		cmd, err := service.RestrictedRenderer(filepath.Join(engine, "Contents/XPCServices/com.elsebrowser.Else.WorkerService.xpc/Contents/Helpers/else-renderer"))
		if err == nil {
			cmd.Stderr = os.Stderr
		}
		return cmd, err
	}
	return localPeer()
}

func localPeer() (*exec.Cmd, error) {
	if name := os.Getenv("ELSE_TEST_RELAYOUT"); name != "" {
		return exec.Command(os.Args[0], "-test.run=^TestRendererPeer$", "--", name, "fixture-peer"), nil
	}
	return exec.Command(os.Args[0], "-test.run=^TestRendererPeer$", "--", "fixture-peer"), nil
}

func BenchmarkDocument(b *testing.B) {
	peer := "fixture"
	if os.Getenv("ELSE_SUPERVISED") != "" {
		peer = "restricted"
	}
	for _, workload := range []string{"cold", "reuse20", "first-tile"} {
		b.Run(peer+"/"+workload, func(b *testing.B) {
			var input bytes.Buffer
			enc := json.NewEncoder(&input)
			count := 1
			if workload == "reuse20" {
				count = 20
			}
			for i := range count {
				enc.Encode(request{Type: "layout", RequestID: int64(i + 1), Generation: 1, Width: 800, Scale: 1, URL: "about:welcome", Geometry: binaryGeometry})
			}
			if workload == "first-tile" {
				enc.Encode(request{Type: "tile", RequestID: 2, LayoutID: 1, Scale: 1, TileSize: 512})
			}
			data := input.Bytes()
			for b.Loop() {
				var err error
				var out bytes.Buffer
				err = service.Serve(b.Context(), bytes.NewReader(data), &out, fixturePeer)
				if err != nil || bytes.Count(out.Bytes(), []byte(`"type":"layout"`)) != count {
					b.Fatalf("layout failed: %v %.200s", err, out.Bytes())
				}
				if workload == "first-tile" && !bytes.Contains(out.Bytes(), []byte(`"type":"tile"`)) {
					b.Fatal("missing first tile")
				}
			}
			if workload == "reuse20" {
				b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*count), "ns/layout")
			}
		})
	}
}

func (f *fixtureImages) Decode(_ context.Context, doc *content.Document, limit, width int) image.Image {
	f.calls++
	f.width = width
	if string(doc.Body) == "large" || doc.MediaType == "image/jpeg" && doc.URL.Path == "/large.jpg" {
		return content.Shrunk{Rectangle: image.Rect(0, 0, 4000, 3000), Pixels: image.NewRGBA(image.Rect(0, 0, 4, 3))}
	}
	if limit < 16 || string(doc.Body) != "fixture" {
		return nil
	}
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+3] = 255, 255
	}
	return img
}
