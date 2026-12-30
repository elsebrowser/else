package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io/fs"
	"net/url"
	"os/exec"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/elsebrowser/else/internal/css/fontface"
	cssparser "github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/selector"
	"github.com/elsebrowser/else/internal/css/sheet"
	"github.com/elsebrowser/else/internal/css/style"
	parser "github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/dom/srcset"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/resource"
	"github.com/elsebrowser/else/internal/render/graphics"
	"github.com/elsebrowser/else/internal/render/typography/webfont"
	"github.com/elsebrowser/else/internal/script/launch"
	"github.com/elsebrowser/else/internal/script/protocol"

	xhtml "golang.org/x/net/html"
)

// The structured clone battery uses WebAssembly.Memory to obtain the
// growable shared buffer constructor. Remove only that case before the
// battery registers its promise tests, and record the exclusion in the report.
const skipWasmMemory = `
{
  const cases = structuredCloneBatteryOfTests;
  const i = cases.findIndex(t => t.description === "Growable SharedArrayBuffer");
  if (i >= 0) {
    cases.splice(i, 1);
    cases.elseSkipped = "Growable SharedArrayBuffer (requires WebAssembly.Memory)";
  }
}
`

// Report testharness.js results through the document returned by the worker.
const harnessReport = `
setup({output: false});
add_completion_callback((tests, status) => {
  const out = document.createElement("script");
  out.type = "application/json";
  out.id = "wpt-results";
  out.textContent = JSON.stringify({status: status.status, message: status.message || "",
    skipped: globalThis.structuredCloneBatteryOfTests?.elseSkipped,
    tests: tests.map(t => ({name: t.name, status: t.status, message: t.message || ""}))});
  (document.documentElement || document).appendChild(out);
});
`

// Stands in for testdriver-vendor.js, where a browser gives testdriver.js its
// automation: clicks, keys and action sequences go to the worker's driver.
const harnessDriver = `
(() => {
  const driver = window.elseDriver, internal = window.test_driver_internal;
  delete window.elseDriver;
  if (!driver || !internal) return;
  internal.in_automation = true;
  // As in a browser, the input arrives after the script that asked for it.
  internal.click = async (element, at) => { await null; driver.click(element, at); };
  internal.send_keys = async (element, keys) => { await null; driver.sendKeys(element, keys); };
  // A window is minimized, or shown again, in a task ahead of the answer.
  const turn = () => new Promise(done => setTimeout(done, 0));
  internal.minimize_window = async () => {
    await null;
    driver.show(false);
    await turn();
    return {x: 0, y: 0, width: outerWidth, height: outerHeight};
  };
  internal.set_window_rect = async () => { await null; driver.show(true); await turn(); };
  internal.action_sequence = async actions => { await null; driver.actions(actions); };
})();
`

// A page that waits is told once it has been drawn, as WPT's own runner does.
const renderedEvent = `
addEventListener("load", () => requestAnimationFrame(() => requestAnimationFrame(() => {
  document.documentElement.dispatchEvent(new Event("TestRendered", {bubbles: true}));
})));
`

const (
	harnessScript = "/resources/testharness.js"
	reportScript  = "/resources/testharnessreport.js"
	vendorScript  = "/resources/testdriver-vendor.js"
	// Each page's scripts get this long, within the limit for the test.
	scriptTimeout = 5 * time.Second
	scriptFetches = 256 // Includes polling by the dispatcher in auxiliary documents.
	scriptImports = 256
	scriptFrames  = 5000 // animation frames a test may wait through
	stillFrames   = 60   // those of a page whose picture is taken once it has loaded
)

// imageDelay accounts for pauses in a trickled response before enough
// bytes for the image header have arrived.
func imageDelay(pipe string) int {
	steps, ok := strings.CutPrefix(pipe, "trickle(")
	if !ok || !strings.HasSuffix(steps, ")") {
		return 0
	}
	bytes, delay := 0, 0
	for part := range strings.SplitSeq(strings.TrimSuffix(steps, ")"), ":") {
		if pause, ok := strings.CutPrefix(part, "d"); ok {
			seconds, err := strconv.ParseFloat(pause, 64)
			if err != nil || !(seconds >= 0 && seconds <= 60) {
				return 0
			}
			delay += int(seconds * 1000)
		} else {
			count, err := strconv.Atoi(part)
			if err != nil || count < 0 {
				return 0
			}
			if count >= 24-bytes {
				break
			}
			bytes += count
		}
	}
	return delay
}

// A script can install new font faces after initial style resolution.
var namedFont = regexp.MustCompile(`(?i)url\(\s*["']?([^"'()\s]+\.(?:woff2?|ttf|otf)(?:\?[^"'()\s]*)?)["']?\s*\)`)

// Scripts sometimes prepend a directory to a list of image filenames.
var imagePrefix = regexp.MustCompile(`["']([a-zA-Z0-9_./-]+/)["']\s*\+\s*\w`)

// namedImages finds the addresses of pictures that a script names in quotes
// of each kind: files by their ending, and pictures held in the address.
var namedImages = func() (found []*regexp.Regexp) {
	for _, quote := range []string{`"`, `'`, "`"} {
		found = append(found, regexp.MustCompile(quote+`(data:image/[^`+quote+`]+|[^`+quote+`\s]+\.(?:png|jpe?g|gif|svg|webp)(?:\?[^`+quote+`\s]*)?)`+quote))
	}
	return found
}()

// harness is what testharness.js reported for a page.
type harness struct {
	Skipped string
	Status  int
	Message string
	Tests   []struct {
		Name, Message string
		Status        int
	}
}

// passed counts the subtests that passed.
func (h *harness) passed() int {
	n := 0
	for _, t := range h.Tests {
		if t.Status == 0 {
			n++
		}
	}
	return n
}

// local reads a script from the checkout.
func (f *files) local(u *url.URL) []byte {
	if !served(u) {
		return nil
	}
	body, err := fs.ReadFile(f.root, strings.TrimPrefix(u.Path, "/"))
	if err != nil {
		return nil
	}
	return body
}

// fonts loads the fonts that a page's style sheets name.
func (f *files) fonts(ctx context.Context, rules []style.FontRule, base *url.URL, sheets sheet.Sheets) map[string]*content.Document {
	loaded := map[string]*content.Document{}
	for _, declared := range rules {
		rule := fontface.Read(declared)
		for _, u := range rule.Sources(base, sheets) {
			font := webfont.Inline(u)
			if u.Scheme != "data" {
				font = f.Load(ctx, u, resource.Font)
			}
			if font != nil && len(loaded) < resource.MaxResourceRequests {
				loaded[u.String()] = font
				break
			}
		}
	}
	return loaded
}

// execute runs the page's scripts in the worker, as the browser does after
// parsing, and reports whether the page is a testharness.js test.
func (f *files) execute(ctx context.Context, doc *xhtml.Node, base *url.URL) (*harness, bool, error) {
	return f.executeAt(ctx, doc, base, layoutViewport(doc))
}

// waits is whether a page says that it is not ready to have its picture taken,
// or that a script will say when it is done.
func waits(doc *xhtml.Node) bool {
	for n := range doc.ChildNodes() {
		if class, _ := state.Attr(n, "class"); strings.Contains(class, "test-wait") {
			return true
		}
	}
	return false
}

// Each frame runs as a separate document, with its own layout viewport.
func (f *files) executeAt(ctx context.Context, doc *xhtml.Node, base *url.URL, viewport image.Rectangle) (*harness, bool, error) {
	var scripts []protocol.Script
	modules, tested, handlers := false, false, false
	frames := scriptFrames
	elements := 0
	images := map[string]image.Point{}
	var canvasSources protocol.CanvasSources
	canvasBytes := protocol.MaxCanvasBytes
	delays := map[string]int{}
	aspect := map[string]float64{}
	measure := func(src string) {
		size, ratio, fluid := graphics.ScriptImageDimensions(ctx, f, base, src, &canvasSources, &canvasBytes)
		images[src] = size
		if path, _, query := strings.Cut(src, "?"); query && !strings.HasPrefix(src, "data:") {
			images[path] = size
			if u, err := url.Parse(src); err == nil {
				if ms := imageDelay(u.Query().Get("pipe")); ms > 0 {
					delays[src] = ms
				}
			}
		}
		if fluid {
			aspect[src] = ratio
		}
	}
	remotes := false // A script puts together addresses on the other host.
	scriptImages := func(code string) {
		remotes = remotes || strings.Contains(code, "HTTP_REMOTE_ORIGIN")
		// A script can give an image an address that no element has yet.
		prefixes := imagePrefix.FindAllStringSubmatch(code, 8)
		for _, named := range namedImages {
			for _, found := range named.FindAllStringSubmatch(code, -1) {
				if u, err := base.Parse(found[1]); err == nil && u.Scheme == "https" && remotes && len(images) < resource.MaxResourceRequests {
					if remote := remoteOrigin + u.RequestURI(); images[remote] == (image.Point{}) {
						measure(remote)
					}
				}
				if _, known := images[found[1]]; !known && len(images) < resource.MaxResourceRequests {
					measure(found[1])
					if !strings.Contains(found[1], "/") {
						for _, prefix := range prefixes {
							if len(images) >= resource.MaxResourceRequests {
								break
							}
							measure(prefix[1] + found[1])
						}
					}
				}
			}
		}
	}
	for n := range doc.Descendants() {
		if n.Type != xhtml.ElementNode {
			continue
		}
		// An inline event handler can also supply the URL to an Image.
		for _, attr := range n.Attr {
			if strings.HasPrefix(attr.Key, "on") {
				scriptImages(attr.Val)
			}
		}
		// Long testharness pages can wait for hundreds of animation
		// frames across subtests. Allow extra script time within the
		// caller's overall test deadline as well.
		if n.Data == "meta" {
			name, _ := state.Attr(n, "name")
			value, _ := state.Attr(n, "content")
			if strings.EqualFold(name, "timeout") && strings.EqualFold(value, "long") {
				frames = 6 * scriptFrames
			}
		}
		// Generated content can use images named only by a stylesheet.
		if n.Data == "style" && n.FirstChild != nil {
			cssparser.ResourceURLs(n.FirstChild.Data, func(src string, font bool) {
				if _, known := images[src]; !font && !known && len(images) < resource.MaxResourceRequests {
					measure(src)
				}
			})
		}
		src, ok := state.Attr(n, "src")
		if n.Data == "img" {
			if selected := srcset.Source(n, src, viewport.Dx(), viewport.Dy(), 1).URL; selected != "" {
				src, ok = selected, true
			}
		}
		if embedded := parser.Embedded(n); embedded != "" {
			src, ok = embedded, true
		}
		if n.Data == "video" {
			src, ok = state.Attr(n, "poster")
		}
		if ok && (n.Data == "img" || n.Data == "video" || parser.Embedded(n) != "") && len(images) < resource.MaxResourceRequests {
			if _, known := images[src]; !known {
				measure(src)
			}
		}
		if n.Data != "script" {
			// An event handler attribute is a script too.
			for _, a := range n.Attr {
				handlers = handlers || a.Key == "autofocus" || len(a.Key) > 2 && strings.HasPrefix(a.Key, "on")
			}
			continue
		}
		elements++
		kind, _ := state.Attr(n, "type")
		switch strings.ToLower(strings.TrimSpace(kind)) {
		case "", "module", "text/javascript", "application/javascript", "text/ecmascript", "application/ecmascript":
		default:
			continue
		}
		source := protocol.Script{Element: elements, Name: fmt.Sprintf("inline-%d.js", len(scripts)+1), Module: strings.EqualFold(strings.TrimSpace(kind), "module")}
		src, external := state.Attr(n, "src")
		for _, a := range n.Attr {
			// SVG and XHTML scripts name their source with xlink:href.
			if a.Key == "href" && !external {
				src, external = a.Val, true
			}
		}
		if external {
			u, err := base.Parse(strings.TrimSpace(src))
			if err != nil {
				continue
			}
			source.Name, source.URL = u.Path, u.String()
			switch u.Path {
			case harnessScript:
				tested = true
			case vendorScript:
				scripts = append(scripts, protocol.Script{Name: "testdriver-vendor.js", Code: harnessDriver})
				continue
			case reportScript:
				source.Code = harnessReport
			}
			if source.Code == "" && !source.Module {
				body := f.local(u)
				if body == nil {
					// A script that the suite itself does not have is one no
					// browser gets either, and the page goes on without it.
					// One from a folder that is not here cannot be judged.
					top, _, _ := strings.Cut(strings.TrimPrefix(u.Path, "/"), "/")
					if info, err := fs.Stat(f.root, top); served(u) && err == nil && info.IsDir() {
						continue
					}
					return nil, tested, unsupported("missing script " + u.Path)
				}
				source.Code = string(body)
				if base.Path == "/html/webappapis/structured-clone/structured-clone.any.html" &&
					u.Path == "/html/webappapis/structured-clone/structured-clone-battery-of-tests.js" {
					source.Code += skipWasmMemory
				}
			}
		} else if n.FirstChild != nil {
			source.Code = n.FirstChild.Data
		}
		if source.Code == "" && !(source.Module && external) {
			continue
		}
		scriptImages(source.Code)
		modules = modules || source.Module
		scripts = append(scripts, source)
	}
	if len(scripts) == 0 && !handlers {
		return nil, false, nil
	}
	// Where scripts run, what a page keeps for when they don't is not shown.
	var fallbacks []*xhtml.Node
	for n := range doc.Descendants() {
		if n.Type == xhtml.ElementNode && n.Data == "noscript" {
			fallbacks = append(fallbacks, n)
		}
	}
	for _, n := range fallbacks {
		for n.FirstChild != nil {
			n.RemoveChild(n.FirstChild)
		}
	}
	for _, s := range scripts {
		if strings.Contains(s.Code, "TestRendered") {
			scripts = append(scripts, protocol.Script{Name: "reftest-wait.js", Code: renderedEvent})
			break
		}
	}
	if !tested && !waits(doc) {
		frames = stillFrames
	}
	if f.worker == "" {
		return nil, tested, unsupported("needs JavaScript")
	}
	f.ranScripts = true
	window := protocol.Window{
		URL: base.String(), Width: viewport.Dx(), Height: viewport.Dy(),
		FetchLimit: scriptFetches, ImportLimit: scriptImports, Frames: frames, Driver: true, SkipDistant: true, Images: images, CanvasSources: canvasSources, ImageDelays: delays, StaticImages: true, SVGAspect: aspect, Sheets: map[string]*content.Document{},
	}
	budget := cssparser.MaxBytes
	sheets := sheet.Resolve(doc, base, &budget, window.ImportLimit, func(u *url.URL) *content.Document {
		sheet := f.Load(ctx, u, resource.Sheet)
		window.Sheets[u.String()] = sheet
		return sheet
	})
	styles, rules := style.ComputeViewport(doc, sheets, viewport.Dx(), viewport.Dy(), nil, nil)
	window.Fonts = f.fonts(ctx, rules, base, sheets)
	for _, script := range scripts {
		if !strings.Contains(strings.ToLower(script.Code), "@font-face") {
			continue
		}
		for _, name := range namedFont.FindAllStringSubmatch(script.Code, resource.MaxResourceRequests) {
			u, err := base.Parse(name[1])
			if err != nil || window.Fonts[u.String()] != nil || len(window.Fonts) >= resource.MaxResourceRequests {
				continue
			}
			if font := f.Load(ctx, u, resource.Font); font != nil {
				window.Fonts[u.String()] = font
			}
		}
	}
	window.Shapes = graphics.ScriptShapes(ctx, f, styles, sheets, base)
	limit := scriptTimeout * time.Duration(max(patience, 1))
	if frames > scriptFrames {
		limit *= 6
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	// The offline fetch channel represents one logical connection per origin.
	requests := map[string]int{}
	// The dispatcher endpoint is a FIFO per UUID, shared by documents of
	// one test. Never carry messages into the next test in the worker.
	messages := map[string][][]byte{}
	stash := map[string][]byte{}
	var ranges *rangeServer
	defer func() {
		if ranges != nil {
			ranges.resources.Close()
		}
	}()
	fetch := func(request protocol.FetchRequest) *content.FetchResponse {
		u, err := base.Parse(request.URL)
		if err != nil {
			return nil
		}
		if strings.HasPrefix(u.Path, "/fetch/range/resources/") && strings.HasSuffix(u.Path, ".py") {
			if ranges == nil {
				ranges = newRangeServer(f, base)
			}
			return ranges.resources.Send(ctx, request.Method, u, request.Headers, request.Body)
		}
		if u.Scheme+"://"+u.Host != origin {
			return nil
		}
		q := u.Query()
		switch u.Path {
		case reportScript:
			return &content.FetchResponse{URL: u.String(), Status: 200, Body: []byte("setup({output:false,message_events:[]})")}
		case vendorScript:
			return &content.FetchResponse{URL: u.String(), Status: 200, Body: []byte(harnessDriver)}
		case "/css/css-view-transitions/navigation/resources/render-blocking-stylesheet.py":
			reply := &content.FetchResponse{URL: u.String(), Status: 200, Headers: [][2]string{{"Content-Type", "text/css"}}}
			if request.Method == "GET" {
				reply.WaitFor = "POST " + u.String()
			} else {
				reply.Body = []byte("done")
			}
			return reply
		case "/css/css-scroll-snap/snap-after-relayout/multiple-aligned-targets/stash.py":
			key := q.Get("key")
			body := stash[key]
			if request.Method == "POST" {
				stash[key] = request.Body
				body = []byte("ok")
			} else {
				delete(stash, key)
			}
			return &content.FetchResponse{URL: u.String(), Status: 200, Body: body}
		case "/scroll-to-text-fragment/stash.py":
			reply := &content.FetchResponse{URL: u.String(), Status: 200}
			if key := q.Get("key"); request.Method == "POST" {
				stash[key] = request.Body
				reply.Body = []byte("ok")
			} else if body, ok := stash[key]; ok {
				delete(stash, key)
				reply.Body = body
			} else {
				reply.WaitFor = "POST " + u.String()
			}
			return reply
		case "/css/selectors/media/support/stall-resume.py":
			// The worker fetches bounded byte ranges. Return the initial
			// 4 KiB and hold the continuation until the matching resume POST.
			reply := &content.FetchResponse{URL: u.String(), Status: 200}
			if request.Method == "POST" {
				return reply
			}
			movie, err := fs.ReadFile(f.root, "media/movie_300.webm")
			if err != nil || len(movie) <= 4096 {
				return nil
			}
			start, end := 0, 4096
			for _, h := range request.Headers {
				if strings.EqualFold(h[0], "range") && strings.HasPrefix(h[1], "bytes=4096-") {
					start, end = 4096, min(len(movie), 524288)
					reply.WaitFor = "POST " + origin + u.Path + "?resume&key=" + url.QueryEscape(q.Get("key"))
				}
			}
			reply.Status = 206
			reply.Body = movie[start:end]
			reply.Headers = [][2]string{{"Content-Type", "video/webm"}, {"Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end-1, len(movie))}}
			return reply
		case "/common/dispatcher/dispatcher.py":
			key := q.Get("uuid")
			body := []byte("not ready")
			if request.Method == "POST" {
				messages[key] = append(messages[key], request.Body)
				body = []byte("done")
			} else if queue := messages[key]; len(queue) > 0 {
				body, messages[key] = queue[0], queue[1:]
			}
			return &content.FetchResponse{URL: u.String(), Status: 200, Body: body}
		case "/fetch/api/resources/authentication.py":
			return &content.FetchResponse{URL: u.String(), Status: 401, StatusText: "Unauthorized", Headers: [][2]string{{"WWW-Authenticate", "Basic"}}}
		case "/fetch/connection-pool/resources/network-partition-key.py":
			if q.Get("dispatch") == "check_partition" {
				status, err := strconv.Atoi(q.Get("status"))
				if err != nil {
					status = 200
				}
				key := q.Get("uuid")
				requests[key]++
				body := "ok"
				if q.Has("addcounter") {
					body += fmt.Sprintf(". Request was sent %d times. 1 connections were created.", requests[key])
				}
				return &content.FetchResponse{URL: u.String(), Status: status, StatusText: "OK", Body: []byte(body)}
			}
		}
		// Echo endpoints in WPT are server handlers, not static Python text.
		if u.Path == "/fetch/api/resources/echo-content.py" || u.Path == "/fetch/api/resources/echo-content.h2.py" {
			return &content.FetchResponse{URL: u.String(), Status: 200, StatusText: "OK", Headers: [][2]string{{"Content-Type", "text/plain"}, {"X-Request-Method", request.Method}}, Body: request.Body}
		}
		body := f.local(u)
		if body == nil {
			return nil
		}
		reply := &content.FetchResponse{URL: u.String(), Status: 200, StatusText: "OK", Body: body}
		if media := mediaTypes[resource.Image][strings.ToLower(path.Ext(u.Path))]; media != "" {
			reply.Headers = [][2]string{{"Content-Type", media}}
		}
		if delay, ok := strings.CutPrefix(q.Get("pipe"), "trickle(d"); ok && strings.HasSuffix(delay, ")") {
			if seconds, err := strconv.ParseFloat(strings.TrimSuffix(delay, ")"), 64); err == nil && seconds > 0 {
				reply.DelayMS = int(seconds * 1000)
			}
		}
		return reply
	}
	if f.spent != nil {
		// Starting the worker is part of what scripts cost.
		defer func(start time.Time) { *f.spent += time.Since(start) }(time.Now())
	}
	// A script that throws is reported and the rest still run, as in a browser.
	// Pages with modules have a worker of their own, which may use more memory.
	worker := &f.workers[0]
	if modules {
		worker = &f.workers[1]
	}
	start := func() (*exec.Cmd, error) { return launch.Documents(f.worker, modules) }
	if err := worker.Execute(ctx, start, doc, scripts, window, f.report, fetch); err != nil {
		if ctx.Err() != nil {
			return nil, tested, errors.New(scriptsTimedOut)
		}
		return nil, tested, fmt.Errorf("scripts: %w", err)
	}
	var result *harness
	for _, n := range selector.QueryAll(doc, "#wpt-results") {
		if n.FirstChild != nil && result == nil {
			result = &harness{}
			if err := json.Unmarshal([]byte(n.FirstChild.Data), result); err != nil {
				return nil, tested, err
			}
		}
		n.Parent.RemoveChild(n)
	}
	return result, tested, nil
}
