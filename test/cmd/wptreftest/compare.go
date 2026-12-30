package main

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	domframe "github.com/elsebrowser/else/internal/dom/frame"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/render/graphics"
	"github.com/elsebrowser/else/internal/render/raster"
	script "github.com/elsebrowser/else/internal/script/runner"
	"github.com/elsebrowser/else/test/pixeldiff"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// WPT screenshots use this viewport at one device pixel per CSS pixel.
var viewport = image.Rect(0, 0, 800, 600)

// layoutViewport honors numeric dimensions requested by a top-level page.
// Both sides of a reftest still paint into the same fixed screenshot area.
// Frames use the dimensions of their embedding element instead.
func layoutViewport(doc *html.Node) image.Rectangle {
	view := viewport
	for _, field := range strings.FieldsFunc(state.Meta(doc, "viewport"), func(r rune) bool { return r == ',' || r == ';' }) {
		key, raw, ok := strings.Cut(field, "=")
		if !ok {
			continue
		}
		value, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil || value <= 0 {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "width":
			view.Max.X = min(10000, value)
		case "height":
			view.Max.Y = min(10000, value)
		}
	}
	return view
}

// fuzz allows small differences declared by the test. An empty reference
// applies to every comparison.
type fuzz struct {
	reference          string
	difference, pixels int
}

// parseFuzz reads [reference:]maxDifference=0-1;totalPixels=0-100. Names are
// optional. A closer match than the declared minimum still counts as equal.
func parseFuzz(value string) (fuzz, error) {
	var z fuzz
	if i := strings.LastIndex(value, ":"); i >= 0 {
		z.reference, value = path.Base(strings.TrimSpace(value[:i])), value[i+1:]
	}
	parts := strings.Split(value, ";")
	if len(parts) != 2 {
		return z, errors.New("want two ranges")
	}
	for i, part := range parts {
		target := [...]*int{&z.difference, &z.pixels}[i]
		if name, rest, ok := strings.Cut(part, "="); ok {
			switch strings.TrimSpace(name) {
			case "maxDifference":
				target = &z.difference
			case "totalPixels":
				target = &z.pixels
			default:
				return z, errors.New("unknown range " + name)
			}
			part = rest
		}
		if _, high, ok := strings.Cut(part, "-"); ok {
			part = high
		}
		n, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil {
			return z, err
		}
		*target = n
	}
	return z, nil
}

func (p *page) tolerance(ref string) fuzz {
	var general fuzz
	for _, z := range p.fuzzy {
		if z.reference == path.Base(ref) {
			return z
		}
		if z.reference == "" {
			general = z
		}
	}
	return general
}

func (r *runner) render(ctx context.Context, f *files, p *page) (*image.RGBA, error) {
	view := layoutViewport(p.document.DOM)
	width, height := view.Dx(), view.Dy()
	display := graphics.Display{Width: width, Height: height, Density: 1}
	prepared, _, err := graphics.PrepareRemote(ctx, f, &p.document, display, nil)
	if err != nil {
		return nil, err
	}
	if f.legacySheet {
		return nil, unsupported(otherEncoding)
	}
	if f.scripted && f.worker == "" {
		return nil, unsupported("needs JavaScript in a frame")
	}
	// Run direct child documents before taking the snapshot. Use the actual
	// content box after parent scripts and style changes, including srcdoc.
	if f.worker != "" && len(prepared.Frames) > 0 {
		parentRan := f.ranScripts
		boxes, err := prepared.Measure(width, height)
		if err != nil {
			return nil, err
		}
		for n := range p.document.DOM.Descendants() {
			child := prepared.Frames[n]
			if child == nil || domframe.OpaqueOrigin(n) {
				continue
			}
			// A scripted parent already ran its srcdoc children in their
			// own realms. Do not replay their scripts as standalone pages.
			if _, inline := domframe.Srcdoc(n); inline && parentRan {
				continue
			}
			size := boxes[n].Client.Size()
			if size.X <= 0 || size.Y <= 0 {
				continue
			}
			for part := range child.Page.DOM.Descendants() {
				if part.DataAtom != atom.Script {
					continue
				}
				_, _, err = f.executeAt(ctx, child.Page.DOM, child.Page.BaseURL, image.Rectangle{Max: size})
				if err != nil {
					return nil, err
				}
				frame, _, err := graphics.PrepareRemote(ctx, f, child.Page, graphics.Display{Width: size.X, Height: size.Y, Density: 1}, nil)
				if err != nil {
					return nil, err
				}
				prepared.Frames[n] = frame
				break
			}
		}
	}
	if p.print {
		return graphics.PrintSnapshot(ctx, f, prepared, image.Pt(480, 288), 48, state.Meta(p.document.DOM, "reftest-pages"))
	}
	prepared.SkipDistant = true
	prepared.Snapshot = true
	list, err := prepared.LayoutViewport(width, height, 1)
	if err != nil {
		return nil, err
	}
	// A short document's background still covers the viewport.
	if list.Bounds.Dy() < height {
		list.Bounds = viewport
		list.Commands[0].Bounds = viewport
	}
	canvas, err := raster.Paint(list, viewport, 1)
	if err != nil {
		return nil, err
	}
	return canvas.Image, nil
}

type cachedReference struct {
	name  string
	image *image.RGBA
}

type runner struct {
	// Four 800x600 RGBA images use less than 8 MiB per worker.
	recent  [4]cachedReference
	root    fs.FS
	timeout time.Duration
	images  string        // Save failures here when set.
	worker  string        // The else-js binary that runs page scripts.
	errors  bool          // Print what page scripts throw.
	faint   fuzz          // A difference within this still matches a reference.
	edge    int           // So does one no larger than this at the edges of shapes.
	scripts time.Duration // Time the current test has spent in page scripts.
	workers [2]script.Worker
}

// Crash tests must complete script execution, layout and painting. They
// have neither a reference image nor a testharness result.
func crashTest(name string) bool {
	file, _, _ := strings.Cut(name, "?")
	stem := strings.TrimSuffix(path.Base(file), path.Ext(file))
	return strings.HasSuffix(stem, "-crash") || strings.Contains("/"+file, "/crashtests/")
}

// run returns nil for a page that is not a test.
func (r *runner) run(name string) (res *result) {
	ctx, cancel := context.WithTimeout(context.Background(), r.timeout)
	defer cancel()
	r.scripts = 0
	defer func() {
		if v := recover(); v != nil {
			res = &result{Path: name, Outcome: broken, Detail: fmt.Sprintf("panic: %v", v)}
		}
		if ctx.Err() != nil {
			res = timeoutResult(name)
		}
		if res != nil {
			res.Script = r.scripts
		}
	}()
	return r.test(ctx, name)
}

func (r *runner) test(ctx context.Context, name string) *result {
	res := &result{Path: name}
	f := &files{root: r.root, worker: r.worker, workers: &r.workers, errors: r.errors, spent: &r.scripts}
	p, err := f.page(ctx, name)
	if p != nil && len(p.refs) == 0 {
		if p.tested {
			if err == nil {
				return judge(res, p.harness)
			}
		} else if !crashTest(name) {
			return nil
		}
	}
	var img *image.RGBA
	if err == nil {
		p.print = strings.HasSuffix(strings.SplitN(name, "?", 2)[0], "-print.html")
		img, err = r.render(ctx, f, p)
	}
	if err == nil && len(p.refs) > 0 {
		res.Detail, err = r.compare(ctx, name, p, img, []string{name})
	}
	var skip unsupported
	switch {
	case errors.As(err, &skip):
		res.Outcome, res.Detail = skipped, string(skip)
	case err != nil:
		res.Outcome, res.Detail = broken, err.Error()
	case res.Detail != "":
		res.Outcome = fail
	default:
		res.Outcome = pass
	}
	return res
}

// subtests is set to print every failing subtest in full.
var subtests bool

// judge scores a testharness.js page: it passes when the harness finished
// without an error of its own and every subtest passed.
func judge(res *result, h *harness) *result {
	switch {
	case h == nil:
		res.Outcome, res.Detail = fail, "harness did not complete"
	case h.Status != 0 && h.Message != "":
		res.Outcome, res.Detail = fail, fmt.Sprintf("harness error: %.120s", strings.ReplaceAll(h.Message, "\n", " "))
	case h.Status != 0 && h.passed() == len(h.Tests):
		res.Outcome, res.Detail = fail, "harness timed out"
	case len(h.Tests) == 0:
		res.Outcome, res.Detail = fail, "no subtests"
	case h.passed() < len(h.Tests):
		res.Outcome = fail
		for _, t := range h.Tests {
			if t.Status != 0 && subtests {
				fmt.Fprintf(os.Stderr, "%s: %s: %s\n", res.Path, t.Name, t.Message)
			}
		}
		for _, t := range h.Tests {
			if t.Status != 0 {
				// A subtest with nothing to say was still waiting when the harness gave up.
				if t.Message == "" {
					t.Message = "did not finish"
				}
				res.Detail = fmt.Sprintf("%d of %d subtests pass; %s: %.120s", h.passed(), len(h.Tests), t.Name, strings.ReplaceAll(t.Message, "\n", " "))
				break
			}
		}
	default:
		res.Outcome, res.Detail = pass, fmt.Sprintf("%d subtests", len(h.Tests))
	}
	if h != nil && h.Skipped != "" {
		res.Detail += "; SKIP " + h.Skipped
	}
	return res
}

// Cache only static leaves. A chain must still check its references and
// fuzzy annotations, and scripts must run each time. Keep no document trees.
func (r *runner) reference(ctx context.Context, name string) (*page, *image.RGBA, error) {
	return r.referenceMode(ctx, name, false)
}

func (r *runner) referenceMode(ctx context.Context, name string, printMode bool) (*page, *image.RGBA, error) {
	key := name
	if printMode {
		key = "print:" + name
	}
	for i, entry := range r.recent {
		if entry.image != nil && entry.name == key {
			copy(r.recent[1:], r.recent[:i])
			r.recent[0] = entry
			return &page{}, entry.image, nil
		}
	}
	f := &files{root: r.root, worker: r.worker, workers: &r.workers, errors: r.errors, spent: &r.scripts}
	target, err := f.page(ctx, name)
	if err != nil {
		return nil, nil, err
	}
	target.print = printMode
	img, err := r.render(ctx, f, target)
	if err == nil && ctx.Err() == nil && !f.ranScripts && len(target.refs) == 0 {
		copy(r.recent[1:], r.recent[:])
		r.recent[0] = cachedReference{key, img}
	}
	return target, img, err
}

// compare returns why a page fails. Any one match reference may pass, but
// every mismatch must differ. References can have references of their own.
func (r *runner) compare(ctx context.Context, test string, p *page, img *image.RGBA, seen []string) (string, error) {
	matches, matched := 0, false
	var reason string
	var skip error
	for _, ref := range p.refs {
		if ref.match {
			matches++
			if matched {
				continue
			}
		}
		// Distinct tests can reference each other. Compare images on the
		// return edge too, but do not follow the same chain again.
		seenBefore := slices.Contains(seen, ref.name)
		if ref.match && ref.name == seen[len(seen)-1] {
			return "", unsupported("circular reference")
		}
		target, want, err := r.referenceMode(ctx, ref.name, p.print)
		var u unsupported
		if errors.As(err, &u) {
			// Another match reference may still settle the test.
			if u != otherEncoding {
				err = unsupported("reference: " + string(u))
			}
			if !ref.match {
				return "", err
			}
			skip = err
			continue
		}
		if err != nil {
			return "", fmt.Errorf("reference %s: %w", path.Base(ref.name), err)
		}
		largest, pixels := 255, max(img.Rect.Dx()*img.Rect.Dy(), want.Rect.Dx()*want.Rect.Dy())
		sameSize := img.Rect == want.Rect
		if sameSize {
			largest, pixels = pixeldiff.Difference(img, want)
		}
		z := p.tolerance(ref.name)
		equal := pixels == 0 || largest <= z.difference && pixels <= z.pixels
		// A letter a fraction of a pixel to one side is not a fault of layout.
		// A reference that must differ is still held to any difference.
		if ref.match && largest <= r.faint.difference && pixels <= r.faint.pixels {
			equal = true
		}
		// Nor is a letter drawn a little heavier or lighter, however long the text.
		if sameSize && ref.match && !equal && largest <= r.edge && pixeldiff.Edges(img, want) {
			equal = true
		}
		equal = equal && sameSize
		why := ""
		switch {
		case !sameSize && ref.match:
			why = fmt.Sprintf("size %v differs from %v in %s", img.Rect.Size(), want.Rect.Size(), path.Base(ref.name))
		case equal && !ref.match:
			why = "matches " + path.Base(ref.name)
		case !equal && ref.match:
			why = fmt.Sprintf("%d pixels differ by up to %d from %s", pixels, largest, path.Base(ref.name))
		case !seenBefore:
			why, err = r.compare(ctx, test, target, want, append(slices.Clone(seen), ref.name))
			if err != nil {
				return "", err
			}
		}
		if why == "" {
			matched = matched || ref.match
			continue
		}
		if err := r.save(test, img, want); err != nil {
			return "", err
		}
		if !ref.match {
			return why, nil
		}
		reason = why
	}
	if matches == 0 || matched {
		return "", nil
	}
	if skip != nil {
		return "", skip
	}
	return reason, nil
}

func (r *runner) save(test string, got, want image.Image) error {
	if r.images == "" {
		return nil
	}
	base := filepath.Join(r.images, filepath.FromSlash(test))
	if err := os.MkdirAll(filepath.Dir(base), 0o755); err != nil {
		return err
	}
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	for suffix, img := range map[string]image.Image{".test.png": got, ".ref.png": want} {
		f, err := os.Create(base + suffix)
		if err != nil {
			return err
		}
		if err := errors.Join(encoder.Encode(f, img), f.Close()); err != nil {
			return err
		}
	}
	return nil
}
