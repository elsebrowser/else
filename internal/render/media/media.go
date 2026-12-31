package media

import (
	"bytes"
	"context"
	"embed"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"io"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/weburl"
	"github.com/elsebrowser/else/internal/lib/worker"
	"github.com/elsebrowser/else/internal/network/client"
)

// Order matches imageTypes in mac/media/Images.swift.
type imageFormat struct {
	fixture string
	types   []string
}

var imageFormats = []imageFormat{
	{"red.avif", []string{"image/avif"}},
	{"red.jxl", []string{"image/jxl"}},
	{"red.heic", []string{"image/heic"}},
	{"red.gif", []string{"image/gif"}},
	{"red.bmp", []string{"image/bmp"}},
	{"red.ico", []string{"image/vnd.microsoft.icon", "image/x-icon"}},
	{"red.tiff", []string{"image/tiff"}},
}

// SupervisedFormats lists candidates for source selection. The renderer
// handles GIF itself. Only an actual decode tells us if ImageIO can read
// a particular image, so leave the test images to explicit diagnostics.
func SupervisedFormats(images content.ImageDecoder) []string {
	if images == nil {
		return []string{"image/gif"}
	}
	var types []string
	for _, format := range imageFormats {
		types = append(types, format.types...)
	}
	return types
}

// ImageAccept advertises the helper's input types without probing ImageIO.
func ImageAccept() string {
	accept := client.BuiltinImageAccept
	for _, format := range imageFormats {
		accept += ", " + strings.Join(format.types, ", ")
	}
	return accept
}

// Solid red 64x64 stills. ImageIO may report support and valid dimensions
// while returning entirely transparent pixels on a machine without a codec.
//
//go:embed probes/red.*
var probes embed.FS

type mediaWorker struct {
	open        worker.Launcher
	origin      *url.URL
	path        string
	once        sync.Once
	probing     sync.WaitGroup
	cancelProbe context.CancelFunc
	supported   []string
	report      string
	readyCount  int
	ready       chan struct{}
	remote      *worker.Pipes
	cmd         *exec.Cmd
	in          io.WriteCloser
	out         io.ReadCloser
}

func newMediaWorker(path string) *mediaWorker {
	return &mediaWorker{open: worker.Open, path: path, ready: make(chan struct{}, 1)}
}

// WarmImages overlaps the tab's first codec checks with HTML parsing. These
// cheap hints avoid starting a helper for ordinary text-only pages. Formats
// still handles images introduced by scripts, external CSS or other markup.
func WarmImages(body []byte) {
	m, ok := content.NativeImages.(*mediaWorker)
	if !ok {
		return
	}
	if bytes.Contains(body, []byte("<img")) || bytes.Contains(body, []byte("<IMG")) || bytes.Contains(body, []byte("url(")) {
		m.startProbe()
	}
}

func (m *mediaWorker) startProbe() {
	m.once.Do(func() {
		// Capabilities belong to the tab, even if this navigation is cancelled.
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		m.cancelProbe = cancel
		m.probing.Go(func() {
			defer cancel()
			m.probe(ctx)
		})
	})
}

func (m *mediaWorker) probe(ctx context.Context) {
	var report strings.Builder
	for id, format := range imageFormats {
		data, err := probes.ReadFile("probes/" + format.fixture)
		status := "missing test image"
		if err == nil {
			img, failure := m.attempt(ctx, id, data, 64*64, 0)
			status = probeStatus(img, failure)
			if status == probeReady {
				m.readyCount++
				m.supported = append(m.supported, format.types...)
			}
		}
		fmt.Fprintf(&report, "%s  ·  %s\n", strings.ToUpper(strings.TrimPrefix(format.fixture, "red.")), status)
	}
	m.report = report.String()
}

func (m *mediaWorker) Formats() []string {
	m.startProbe()
	m.probing.Wait()
	return m.supported
}

// A page may finish without ever needing the speculative checks.
func (m *mediaWorker) shutdown() {
	m.once.Do(func() {}) // Finish any concurrent start and prevent a late one.
	if m.cancelProbe != nil {
		m.cancelProbe()
	}
	m.probing.Wait()
	m.stop()
}

const probeReady = "ready"

// The fixtures are opaque red. A successful ImageIO draw must change
// the entire initially clear canvas, even if decoding was deferred.
func probeStatus(img image.Image, failure string) string {
	if failure != "" {
		return failure
	}
	if img == nil {
		return "ImageIO rejected the test image"
	}
	if img.Bounds() != image.Rect(0, 0, 64, 64) {
		return "unexpected dimensions"
	}
	red, visible := 0, 0
	for y := range 64 {
		for x := range 64 {
			c := color.RGBAModel.Convert(img.At(x, y)).(color.RGBA)
			if c.A != 0 {
				visible++
			}
			if c.R > 224 && c.G < 32 && c.B < 32 && c.A == 255 {
				red++
			}
		}
	}
	if visible == 0 {
		return "64 × 64 returned, all pixels transparent"
	}
	if red != 4096 {
		return fmt.Sprintf("%d of 4096 pixels red", red)
	}
	return probeReady
}

func Ready() bool { return DecoderReady(content.NativeImages) }

func DecoderReady(images content.ImageDecoder) bool {
	m, ok := images.(*mediaWorker)
	if !ok {
		return false
	}
	m.Formats()
	return m.readyCount == len(imageFormats)
}

func Report() string { return DecoderReport(content.NativeImages) }

func DecoderReport(images content.ImageDecoder) string {
	m, ok := images.(*mediaWorker)
	if !ok {
		return "Native media helper unavailable. Check that this build includes else-media beside the engine."
	}
	m.Formats()
	return "Native image checks · this tab\n" + m.report
}

func (m *mediaWorker) Decode(ctx context.Context, doc *content.Document, pixels, width int) image.Image {
	// The supervisor can keep full-size pictures decoded by its isolated
	// helper across renderer lifetimes. Leave EXIF rotation to the
	// renderer so image-orientation still works.
	if content.Raster(doc.MediaType) {
		if doc.Decoded == nil && doc.MediaType != "image/jpeg" {
			return nil
		}
		size, ok := content.RasterSize(bytes.NewReader(doc.Body), doc.MediaType, pixels)
		if !ok || width <= 0 || content.Orientation(doc.Body, doc.MediaType) != 1 {
			return nil
		}
		if !content.Shrinks(size) {
			if doc.Decoded == nil {
				return nil
			}
			// Extra IDs after the probed formats, in ImageIO helper order.
			id := len(imageFormats) + slices.Index([]string{"image/jpeg", "image/png", "image/webp"}, doc.MediaType)
			img, ok := m.request(ctx, id, doc.Body, size.X*size.Y, width).(*image.RGBA)
			if ok && img.Rect.Size() == size {
				return img
			}
			return nil
		}
		kept := content.ShrunkSize(size, width)
		if doc.MediaType != "image/jpeg" || !content.Fits(kept, pixels) || kept.X > size.X/2 || kept.Y > size.Y/2 {
			return nil
		}
		img, ok := m.request(ctx, len(imageFormats), doc.Body, kept.X*kept.Y, width).(content.Shrunk)
		if !ok || img.Size() != size || img.Pixels.Rect.Size() != kept {
			return nil
		}
		return img
	}
	id := slices.IndexFunc(imageFormats, func(format imageFormat) bool { return slices.Contains(format.types, doc.MediaType) })
	if id < 0 {
		return nil
	}
	return m.request(ctx, id, doc.Body, pixels, width)
}

func NewDecoder(open worker.Launcher) (content.ImageDecoder, func()) {
	m := &mediaWorker{open: open, ready: make(chan struct{}, 1)}
	return m, m.shutdown
}

func (m *mediaWorker) start() error {
	if m.open != nil {
		p, err := m.open(worker.Images)
		if err != nil {
			return err
		}
		m.remote, m.in, m.out = p, p.In, p.Out
		return nil
	}
	cmd := exec.Command(m.path, "--images")
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	m.cmd, m.in, m.out = cmd, in, out
	return nil
}

func (m *mediaWorker) stop() {
	if m.remote != nil {
		m.remote.Close()
		m.remote = nil
	}
	if m.cmd != nil {
		m.in.Close()
		m.cmd.Process.Kill()
		m.cmd.Wait()
		m.cmd = nil
	}
	m.in, m.out = nil, nil
}

// BindImages runs on the serial supervisor before a document can request
// decodes, including a restored document or a failed provisional load.
// Keep codec probe results, but release the old worker and its pipe handles.
func BindImages(images content.ImageDecoder, origin *url.URL) {
	m, ok := images.(*mediaWorker)
	if !ok {
		return
	}
	if origin == nil || m.origin != nil && !weburl.SameOrigin(m.origin, origin) {
		// Do not let another probe reopen the worker after a clear.
		m.probing.Wait()
		m.ready <- struct{}{}
		m.stop()
		<-m.ready
	}
	m.origin = nil
	if origin != nil {
		m.origin = &url.URL{Scheme: origin.Scheme, Host: origin.Host}
	}
}

// A cancelled or incomplete exchange discards the process and both pipes.
// Never let an old timeout kill the next request's worker.
func (m *mediaWorker) request(parent context.Context, id int, data []byte, pixels, width int) image.Image {
	img, _ := m.attempt(parent, id, data, pixels, width)
	return img
}

func (m *mediaWorker) attempt(parent context.Context, id int, data []byte, pixels, width int) (image.Image, string) {
	if len(data) == 0 || int64(len(data)) > client.MaxImageBytes || pixels < 0 || width < 0 {
		return nil, "invalid input"
	}
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	select {
	case m.ready <- struct{}{}:
	case <-ctx.Done():
		return nil, "cancelled or timed out"
	}
	defer func() { <-m.ready }()
	if ctx.Err() != nil {
		return nil, "cancelled or timed out"
	}
	if m.cmd == nil && m.remote == nil && m.start() != nil {
		return nil, "helper launch failed"
	}
	kill := func() { m.remote.Close() }
	if m.remote == nil {
		process := m.cmd.Process
		kill = func() { process.Kill() }
	}
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { kill(); close(done) })
	pixels = min(pixels, content.MaxImagePixels)
	img, err := m.exchange(id, data, pixels, width)
	if !stop() {
		<-done
		err = ctx.Err()
	}
	if err == errEmptyDraw {
		return nil, err.Error()
	}
	if err != nil {
		m.stop()
		if ctx.Err() != nil {
			return nil, "cancelled or timed out"
		}
		return nil, "helper stopped or returned invalid data"
	}
	return img, ""
}

var errEmptyDraw = errors.New("ImageIO returned transparent pixels for an opaque image")

func (m *mediaWorker) exchange(id int, data []byte, pixels, width int) (image.Image, error) {
	var header [16]byte
	binary.BigEndian.PutUint32(header[:], uint32(id))
	binary.BigEndian.PutUint32(header[4:], uint32(len(data)))
	binary.BigEndian.PutUint32(header[8:], uint32(pixels))
	binary.BigEndian.PutUint32(header[12:], uint32(width))
	if _, err := m.in.Write(header[:]); err != nil {
		return nil, err
	}
	if _, err := m.in.Write(data); err != nil {
		return nil, err
	}
	if _, err := io.ReadFull(m.out, header[:]); err != nil {
		return nil, err
	}
	field := func(i int) int { return int(binary.BigEndian.Uint32(header[4*i:])) }
	w, h := field(0), field(1)
	if w == 0 && h == 0 {
		return nil, nil
	}
	if w == 0 && h == 1 {
		return nil, errEmptyDraw
	}
	if w < 1 || h < 1 || w > content.MaxKnownSide || h > content.MaxKnownSide {
		return nil, errors.New("invalid image dimensions")
	}
	size, kept := image.Pt(w, h), image.Pt(field(2), field(3))
	if kept == (image.Point{}) {
		return content.NewBlank(size), nil
	}
	if !content.Fits(kept, pixels) || kept != size && (!content.Shrinks(size) || kept.X > w || kept.Y > h) {
		return nil, errors.New("invalid image dimensions")
	}
	img := image.NewRGBA(image.Rectangle{Max: kept})
	if _, err := io.ReadFull(m.out, img.Pix); err != nil {
		return nil, err
	}
	if kept != size {
		return content.Shrunk{Rectangle: image.Rectangle{Max: size}, Pixels: img}, nil
	}
	return img, nil
}

// Install gives the process that owns HTTP negotiation the matching decoder.
func Install() func() {
	path := Path()
	if worker.Open != nil {
		m := newMediaWorker("")
		content.NativeImages = m
		return m.shutdown
	}
	if runtime.GOOS == "darwin" && path != "" {
		if stat, err := os.Stat(path); err == nil && stat.Mode().IsRegular() && stat.Mode().Perm()&0111 != 0 {
			worker := newMediaWorker(path)
			content.NativeImages = worker
			return worker.shutdown
		}
	}
	return func() {}
}
