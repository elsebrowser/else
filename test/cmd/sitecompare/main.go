// Command sitecompare captures Else and Chrome viewports.
package main

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"html/template"
	"image"
	"image/draw"
	"maps"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/elsebrowser/else/internal/browser/session"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/weburl"
	"github.com/elsebrowser/else/internal/network/client"
	"github.com/elsebrowser/else/internal/network/snapshot"
	"github.com/elsebrowser/else/internal/render/graphics"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/render/media"
	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/render/raster"
	"github.com/elsebrowser/else/internal/script/runner"
	"github.com/elsebrowser/else/test/pixeldiff"
)

var suiteSites = []struct{ Name, URL string }{
	{"BBC News", "https://www.bbc.com/news"},
	{"The Guardian", "https://www.theguardian.com/uk"},
	{"Wikipedia", "https://en.wikipedia.org/wiki/Web_browser"},
	{"GitHub", "https://github.com/golang/go"},
	{"GOV.UK", "https://www.gov.uk/"},
	{"Apple Mac", "https://www.apple.com/mac/"},
	{"NASA", "https://www.nasa.gov/"},
	{"W3C", "https://www.w3.org/"},
	{"Books to Scrape", "https://books.toscrape.com/"},
	{"Hacker News", "https://news.ycombinator.com/"},
	{"Hacker News article", "https://news.ycombinator.com/item?id=51016958"},
}

func siteURLs() []string {
	urls := make([]string, len(suiteSites))
	for i, site := range suiteSites {
		urls[i] = site.URL
	}
	return urls
}

type capture struct {
	ScriptMisses                         int  `json:",omitempty"`
	ScriptWarnings                       int  `json:",omitempty"`
	ScriptFallback                       bool `json:",omitempty"`
	Scripted                             bool `json:",omitempty"`
	metrics                              *[]layout.TextSample
	boxes                                *json.RawMessage
	screens                              string // where to write a picture of each screen of the page
	tops                                 []int  // where the screens to draw start, and what to do with them
	drawn                                func(top int, img image.Image) error
	measured                             *measured
	emptyPlayers                         bool              // leave videos with no poster empty, as Chrome does
	players                              []image.Rectangle // with emptyPlayers, where Chrome draws the controls of videos
	changed                              bool              // the recording lacked a doctype or encoding
	har                                  *harPage
	snapshotVersion                      int
	mode                                 string
	archive                              []byte
	MediaReady                           bool   `json:",omitempty"`
	Media                                string `json:",omitempty"`
	Failures                             []string
	Blocked                              int
	File, Error, HTML, FinalURL, Version string
	Height                               int
}

func digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

func render(ctx context.Context, address string, size image.Point, scale int, blockAds bool, info *capture, sessionData *snapshot.Session) (image.Image, error) {
	c := client.New()
	switch info.mode {
	case "record":
		sessionData = snapshot.Record()
	case "replay":
		if sessionData != nil {
			break
		}
		var err error
		sessionData, err = snapshot.Replay(info.archive)
		if err != nil {
			return nil, err
		}
	}
	if sessionData != nil {
		// Chrome had no movie either where its screens are from the recording.
		sessionData.NoVideo = info.emptyPlayers
		c.WrapTransport = sessionData.Wrap
		info.changed = sessionData.Changed()
	}
	// Match a clean Chrome profile, including empty ad slots, for layout scoring.
	c.DisableDomainBlocking = !blockAds
	c.OnRequest = func(req client.RequestInfo) {
		if req.BlockedBy != "" {
			info.Blocked++
			return
		}
		if req.Error != "" {
			if req.Kind == "Script" || req.Kind == "Module" {
				info.ScriptMisses++
			}
			info.Failures = append(info.Failures, fmt.Sprintf("%s · %s · %s", req.Kind, req.Error, req.URL))
		}
	}
	session := session.New(c)
	if info.Scripted {
		info.MediaReady, info.Media = media.Ready(), media.Report()
		session.EnableJavaScript(func(err error) {
			info.ScriptWarnings++
			if os.Getenv("SITECOMPARE_DEBUG") != "" {
				fmt.Fprintf(os.Stderr, "JavaScript diagnostic: %q\n", err.Error())
			}
			if strings.HasPrefix(err.Error(), "JavaScript skipped:") {
				info.ScriptFallback = true
			}
		})
	}
	session.SetViewport(size.X, size.Y)
	if err := session.Open(ctx, address); err != nil {
		return nil, err
	}
	page := session.Page()
	if info.emptyPlayers {
		emptyPlayers(page)
		autofocus(page)
	}
	info.HTML = digest(page.Source)
	info.FinalURL = page.URL.String()
	display := graphics.Display{Width: size.X, Height: size.Y, Density: float64(scale)}
	prepared, finish, resources, err := graphics.PrepareStaged(ctx, c, page, display, false)
	if err != nil {
		return nil, err
	}
	// Chrome's picture has the fonts that a page can be shown without.
	if finish != nil {
		finish(ctx)
	}
	prepared.StickyLayers = true // as in the app
	prepared.NoScrollbars = true // Chrome runs with --hide-scrollbars
	list, err := prepared.LayoutViewport(size.X, size.Y, 1)
	if err != nil {
		return nil, err
	}
	// As in the app, a video in view shows its first frame. Every screen of
	// the page comes into view when they are all drawn.
	seen := display
	if len(info.tops) > 0 || info.screens != "" {
		seen.Height = max(seen.Height, list.Bounds.Dy())
	}
	if _, videos := resources.VisibleVideos(prepared, list, seen); len(videos) > 0 && content.NativeImages != nil {
		if resources.LoadVideoPreviews(ctx, prepared, videos, func(ctx context.Context, movie []byte) image.Image {
			frame, _, err := media.ExtractFrame(ctx, media.Path(), movie)
			if err != nil {
				info.Failures = append(info.Failures, "Video · "+err.Error())
			}
			return frame
		}) > 0 {
			if list, err = prepared.LayoutViewport(size.X, size.Y, 1); err != nil {
				return nil, err
			}
		}
	}
	info.Height = list.Bounds.Dy()
	bounds := image.Rectangle{Max: size}
	if info.metrics != nil {
		*info.metrics = prepared.TextSamples(list, bounds)
	}
	if info.measured != nil {
		*info.measured = measured{root: page.DOM, computed: prepared.Styles}
		if info.measured.boxes, err = prepared.Measure(size.X, size.Y); err != nil {
			return nil, err
		}
	}
	if info.emptyPlayers && hasVideo(page.DOM) {
		boxes, err := prepared.Measure(size.X, size.Y)
		if err != nil {
			return nil, err
		}
		info.players = playerControls(boxes)
	}
	img, err := paintScreens(list, size, scale, info)
	if err != nil {
		return nil, err
	}
	if sessionData != nil {
		info.archive, err = sessionData.Finish()
		if err != nil {
			return nil, err
		}
	}
	return img, nil
}

// paintScreens owns the first screenshot. The callback consumes later
// screens synchronously, before the painter can reuse their pixels.
func paintScreens(list *paint.List, size image.Point, scale int, info *capture) (*image.RGBA, error) {
	var painter raster.Painter
	defer painter.Close()
	var fixed *paint.List
	var foreground *raster.Canvas
	pixels := image.Rectangle{Max: size.Mul(scale)}
	paintAt := func(top int) (*image.RGBA, error) {
		view := layout.AtScroll(list, top)
		page := &image.RGBA{}
		if region := (image.Rectangle{Max: size}).Add(image.Pt(0, top)).Intersect(view.Bounds); !region.Empty() {
			paintRegion := raster.Paint
			if len(info.tops) > 0 {
				paintRegion = painter.Paint
				// Never composite a fixed layer onto a reusable scrolling frame.
				if top != 0 && view.Fixed == nil {
					paintRegion = painter.Frame
				}
			}
			canvas, err := paintRegion(view, region, scale)
			if err != nil {
				return nil, err
			}
			page = canvas.Image
		}
		img := pixeldiff.Viewport(page, pixels)
		if view.Fixed != nil {
			if view.Fixed != fixed {
				var err error
				foreground, err = raster.Paint(view.Fixed, image.Rectangle{Max: size}, scale)
				if err != nil {
					return nil, err
				}
				fixed = view.Fixed
			}
			at := pixels
			if pin := view.Fixed.Sticky; pin != nil {
				// The app moves a lone sticky bar without painting it again.
				at = at.Add(image.Pt(0, (min(pin.End, max(pin.Start, top+pin.Top))-top)*scale))
			}
			draw.Draw(img, at, foreground.Image, image.Point{}, draw.Over)
		}
		return img, nil
	}
	first, err := paintAt(0)
	if err != nil {
		return nil, err
	}
	for _, top := range info.tops {
		screen := first
		if top != 0 {
			screen, err = paintAt(top)
			if err != nil {
				return nil, err
			}
		}
		if err := info.drawn(top, screen); err != nil {
			return nil, err
		}
	}
	return first, nil
}

type options struct {
	scripted      bool
	typography    bool
	har           *harPage
	record        bool
	replay        *recording
	blockAds      bool
	dir, exe, app string
	scale         int
	reference     image.Image
	timeout       time.Duration
	jsExtraTime   time.Duration
}

func (o options) compare(address string, size image.Point, index int) (result, error) {
	r := result{AdBlocking: o.blockAds, Scale: o.scale, Captured: time.Now().UTC(), URL: address, Width: size.X, Height: size.Y, Saved: o.reference != nil}
	r.Else.Scripted = o.scripted
	r.Chrome.Scripted = o.scripted
	if o.record || o.reference == nil && o.replay == nil && o.har == nil {
		// Recording also adds a missing doctype, as Chrome's live pages have.
		r.Else.mode = "record"
	}
	if o.har != nil {
		r.Replay = "Chrome HAR"
		r.Chrome.har = o.har
		r.Else.mode = "replay"
		r.Else.archive = o.har.archive
	}
	var original result
	rerun, changed := o.typography || o.scripted, false
	var s *snapshot.Session
	var referencePNG []byte
	if o.replay != nil {
		r.Replay = filepath.Base(o.replay.dir)
		original = o.replay.rows[viewKey{address, size}]
		if (original.Diff == "" && original.Unscored == "") || o.replay.skip[address] != "" {
			r.Else.Error = cmp.Or(o.replay.skip[address], original.Else.Error, "No scored recording available")
			r.Chrome.Error = original.Chrome.Error
			return r, nil
		}
		var err error
		r.Else.archive, err = o.replay.archive(original)
		var ref *replayImage
		if err == nil {
			s, err = snapshot.Replay(r.Else.archive)
			if err != nil {
				return r, err
			}
			// Quirks mode and encoding corrections need a fresh Chrome view.
			changed = s.Changed()
			rerun = rerun || changed
			if !rerun {
				ref, err = o.replay.reference(original)
			}
		}
		if err != nil {
			r.Else.archive = nil
			r.Else.Error = fmt.Sprintf("Replay input unavailable: %v", err)
			fmt.Println(r.Else.Error)
			return r, nil
		}
		r.Else.mode = "replay"
		r.Chrome = original.Chrome
		if ref != nil {
			alt, img, err := o.replay.scriptedReference(original, ref.Image)
			if err != nil {
				return r, err
			}
			if img != nil {
				r.Chrome, ref = alt, img
			}
			o.reference, referencePNG = ref.Image, ref.encoded
		}
		r.Chrome.File = ""
	}
	// Compare the top of the document. Chrome otherwise scrolls to a
	// fragment while Else paints from y=0.
	address, _, _ = strings.Cut(address, "#")
	prefix := r.prefix(index)
	var a, b image.Image
	var left, right []layout.TextSample
	if s != nil && rerun {
		r.Saved = false
		chromeReplay := s
		if o.app == "" {
			// The native app reads its own copy from the archive.
			chromeReplay = s.CloneReplay()
		}
		r.Chrome = capture{Scripted: o.scripted, har: &harPage{replay: chromeReplay}}
		if o.typography {
			r.Else.metrics = &left
			r.Chrome.metrics = &right
		}
	}
	for _, name := range []string{"else", "chrome"} {
		ctx, cancel := context.WithTimeout(context.Background(), o.timeout)
		var img image.Image
		var err error
		info := &r.Else
		if name == "else" && o.app != "" {
			img, err = nativeRender(ctx, o.app, address, size, o.scale, o.blockAds, info)
		} else if name == "else" {
			if o.jsExtraTime > 0 && o.scripted && o.replay != nil {
				ctx = runner.WithReplayExtraTime(ctx, o.jsExtraTime)
				r.JSExtraTime = o.jsExtraTime.String()
			}
			img, err = render(ctx, address, size, o.scale, o.blockAds, info, s)
		} else {
			info = &r.Chrome
			if o.scripted && info.har == nil {
				cancel()
				info.Error = "No recorded responses"
				continue
			}
			if o.reference != nil && !rerun {
				img = o.reference
			} else {
				var shot *replayImage
				shot, err = chrome(ctx, o.exe, address, size, o.scale, info)
				if err == nil {
					img, referencePNG = shot.Image, shot.encoded
				}
				info.har = nil
				info.metrics = nil
				r.Else.metrics = nil
			}
		}
		if name == "else" && err == nil && o.replay != nil && (!changed && info.HTML != original.Else.HTML || info.FinalURL != original.Else.FinalURL) {
			err = fmt.Errorf("snapshot document differs from recording")
		}
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		cancel()
		if err == nil && img.Bounds() != (image.Rectangle{Max: size.Mul(o.scale)}) {
			err = fmt.Errorf("unexpected screenshot dimensions %v", img.Bounds())
		}
		if err != nil {
			info.archive = nil
			info.Error = err.Error()
			fmt.Printf("  %s: %q\n", name, info.Error)
			continue
		}
		if name == "else" && o.record {
			if len(info.archive) == 0 {
				return r, fmt.Errorf("app did not return a recording, rebuild with make mac")
			}
			if o.scripted {
				// Feed Chrome the same anonymous responses Else actually fetched.
				s, err := snapshot.Replay(info.archive)
				if err != nil {
					return r, err
				}
				r.Chrome.har = &harPage{replay: s}
			}
			r.Snapshot = prefix + "responses.zip"
			if err = os.WriteFile(filepath.Join(o.dir, r.Snapshot), info.archive, 0600); err != nil {
				return r, err
			}
		}
		info.archive = nil
		info.File = prefix + name + ".png"
		file := filepath.Join(o.dir, info.File)
		if name == "chrome" && referencePNG != nil {
			err = os.WriteFile(file, referencePNG, 0600)
		} else {
			err = save(file, img)
		}
		if err != nil {
			return r, err
		}
		if name == "else" {
			a = img
		} else {
			b = img
		}
	}
	if o.har != nil {
		r.Chrome.har = nil
		r.Snapshot = prefix + "responses.zip"
		if err := os.WriteFile(filepath.Join(o.dir, r.Snapshot), o.har.archive, 0600); err != nil {
			return r, err
		}
		if a != nil && b != nil && (r.Chrome.HTML == "" || r.Chrome.HTML != r.Else.HTML) {
			return r, fmt.Errorf("HAR document mismatch")
		}
	}
	if a != nil && b != nil {
		if o.scripted {
			switch {
			case r.Else.ScriptFallback:
				r.Unscored = "Else JavaScript worker fallback"
			case r.Chrome.HTML == "" || r.Chrome.HTML != r.Else.HTML || r.Chrome.FinalURL != r.Else.FinalURL:
				r.Unscored = "Document mismatch"
			case whiteViewport(a):
				r.Unscored = "Blank Else viewport"
			}
			if r.Unscored != "" {
				return r, nil
			}
		}
		if (o.scripted || o.har != nil || original.Unscored != "") && whiteViewport(b) {
			r.Unscored = "Blank Chrome viewport"
			return r, nil
		}
		if o.typography {
			if r.Chrome.HTML == "" || r.Chrome.HTML != r.Else.HTML {
				return r, fmt.Errorf("typography requires identical documents")
			}
			var err error
			r.Typography, err = writeTypography(o.dir, prefix, &r, a, b, o.reference, left, right)
			if err != nil {
				return r, err
			}

		}
		diff := image.NewRGBA(a.Bounds())
		r.Changed = pixeldiff.Percent(a, b, diff)
		r.Diff = prefix + "diff.png"
		return r, save(filepath.Join(o.dir, r.Diff), diff)
	}
	return r, nil
}

func parseSize(s string) (image.Point, error) {
	w, h, _ := strings.Cut(s, "x")
	x, e1 := strconv.Atoi(w)
	y, e2 := strconv.Atoi(h)
	if e1 != nil || e2 != nil || x < 1 || y < 1 || x > 16384 || y > 16384 || x > (32<<20)/y {
		return image.Point{}, fmt.Errorf("invalid viewport %q (use WIDTHxHEIGHT, up to 32 megapixels)", s)
	}
	return image.Pt(x, y), nil
}

// Only skip sites explicitly approved after visual review. A low diff can
// also mean that both engines displayed the same error or empty page.
func activeSites(dir string) ([]string, error) {
	data, err := os.ReadFile(filepath.Join(dir, "matched.txt"))
	if os.IsNotExist(err) {
		return siteURLs(), nil
	}
	if err != nil {
		return nil, err
	}
	matched := make(map[string]bool)
	for line := range strings.Lines(string(data)) {
		matched[strings.TrimSpace(line)] = true
	}
	var active []string
	for _, site := range siteURLs() {
		if !matched[site] {
			active = append(active, site)
		}
	}
	return active, nil
}

const liveArchive = "testdata/reports/live"
const recordings = "testdata/recordings"

func run() error {
	js := flag.Bool("js", false, "enable JavaScript for recorded Else and offline Chrome using the portable engine and adjacent media helper")
	typo := flag.Bool("typography", false, "measure visible words and fonts in both engines during offline -replay")
	har := flag.String("har", "", "offline Chrome HAR file or directory of HOST.har files")
	importTo := flag.String("import", "", "with -har, only save one page as a recording in this directory, without starting Chrome")
	record := flag.Bool("record", false, "save Else HTML and fetched resources for offline comparisons")
	replay := flag.String("replay", "", "offline run directory or latest for the last recorded tracked suite")
	app := flag.String("app", defaultApp(), "Else .app or executable (off for portable Go rendering)")
	requireMedia := flag.Bool("require-media", false, "stop before publishing scores if any native image check fails")
	tracked := flag.Bool("tracked", false, "compare all tracked sites including reviewed matches")
	blockAds := flag.Bool("block-ads", false, "use Else’s normal domain and cosmetic blocking during capture")
	var scale int
	flag.IntVar(&scale, "scale", 1, "pixels per CSS pixel (1 to 4)")
	reference := flag.String("reference", "", "use a saved Chrome viewport PNG for a single URL, inferring the viewport size")
	rebuild := flag.Bool("rebuild-index", false, "refresh COMPARISONS.md from archived live runs without capturing pages")
	out := flag.String("out", liveArchive, "archive directory for reports and matched.txt")
	exe := flag.String("chrome", os.Getenv("CHROME"), "Chrome executable (or set CHROME)")
	sizes := flag.String("sizes", "390x844,1280x900", "comma-separated CSS viewports")
	suite := flag.Bool("suite", false, "compare active pages from the starter suite")
	all := flag.Bool("all", false, "compare all starter suite pages including reviewed matches")
	jsExtraTime := flag.Duration("js-extra-time", 0, "additional script time for offline -js -replay diagnostics, subject to the page deadline")
	timeout := flag.Duration("timeout", 45*time.Second, "timeout per browser and viewport")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: sitecompare [flags] URL ... | -suite | -all | -tracked | -replay DIR [URL ...]")
		flag.PrintDefaults()
	}
	boxes := flag.Bool("boxes", false, "write Chrome's element boxes for RESULTS.json RECORDINGS-DIR OUT-DIR [PAGE-NUMBER ...]")
	full := flag.Bool("full", false, "write a Chrome picture of every screen of a page, with JavaScript off, for RESULTS.json RECORDINGS-DIR OUT-DIR [PAGE-NUMBER ...]")
	scores := flag.Bool("score", false, "quickly score layout against saved Chrome output for RESULTS.json RECORDINGS-DIR [PAGE-NUMBER ...]")
	flag.Parse()
	if *jsExtraTime < 0 || *jsExtraTime > client.ResourceTimeout || *jsExtraTime != 0 && (!*js || *replay == "" || *boxes) {
		return fmt.Errorf("-js-extra-time requires -js -replay and a duration between 0 and %s", client.ResourceTimeout)
	}
	if *importTo != "" {
		if *har == "" || flag.NArg() != 1 {
			return fmt.Errorf("use -import with -har and one URL")
		}
		return importHAR(*har, *importTo, flag.Arg(0))
	}
	if *boxes && *full {
		return fmt.Errorf("use -boxes and -full separately")
	}
	if *boxes || *full {
		return saveChrome(*exe, flag.Args(), *full, *timeout)
	}
	if *scores {
		// The helper, beside this program as in the app, decodes AVIF and video.
		defer media.Install()()
		if !media.Ready() {
			fmt.Fprintln(os.Stderr, "AVIF pictures or video frames will be missing. "+media.Report())
		}
		return score(flag.Args(), *timeout)
	}
	if *js {
		if (*replay == "" && *har == "" && !*record) || *typo || *rebuild {
			return fmt.Errorf("-js requires -record, -replay or -har without -typography or -rebuild-index")
		}
		if filepath.Clean(*out) == liveArchive {
			*out = "testdata/reports/javascript"
			if *record {
				*out = filepath.Join(recordings, "javascript")
			}
		}
		if *app != "off" && *app != defaultApp() {
			return fmt.Errorf("-js uses the standalone engine, omit -app")
		}
		*app = "off"
		self, err := os.Executable()
		if err != nil {
			return err
		}
		if _, err = exec.LookPath(filepath.Join(filepath.Dir(self), "else-js")); err != nil {
			return fmt.Errorf("build the JavaScript worker with make sitecompare-js: %w", err)
		}
		defer media.Install()()
		fmt.Println(media.Report())
		if *requireMedia && !media.Ready() {
			return fmt.Errorf("native image checks failed, archive unchanged")
		}
	}
	if *typo && (*replay == "" || *rebuild) {
		return fmt.Errorf("-typography requires -replay")
	}
	if *typo && filepath.Clean(*out) == liveArchive {
		*out = "testdata/reports/typography"
	}
	if *rebuild {
		return writeArchive(*out)
	}
	urls := flag.Args()
	if *har != "" {
		if *record || *replay != "" || *reference != "" || *suite || *tracked || *all {
			return fmt.Errorf("use -har with explicit URLs only")
		}
		if filepath.Clean(*out) == liveArchive {
			*out = filepath.Join(recordings, "har")
		}
	}
	var source *recording
	if *replay != "" {
		if *record || *tracked || *suite || *all || *reference != "" {
			return fmt.Errorf("use -replay with optional URLs only")
		}
		var err error
		source, err = readRecording(*replay)
		if err != nil {
			return err
		}
		if len(urls) == 0 {
			urls = source.urls
		}
		for _, address := range urls {
			if !slices.Contains(source.urls, address) {
				return fmt.Errorf("URL absent from recording: %s", address)
			}
		}
		*sizes, scale, *blockAds = source.sizes, source.scale, source.blockAds
		if filepath.Clean(*out) == liveArchive {
			*out = "testdata/reports/replay"
		}
	}
	if *record && filepath.Clean(*out) == liveArchive {
		*out = recordings
	}
	if *record && *reference != "" {
		return fmt.Errorf("-record requires a live Chrome comparison")
	}
	if *tracked {
		urls = append(append(siteURLs(), slices.Sorted(maps.Keys(additionalSites))...), urls...)
	} else if *all {
		urls = append(siteURLs(), urls...)
	} else if *suite {
		active, err := activeSites(*out)
		if err != nil {
			return err
		}
		urls = append(active, urls...)
		if len(urls) == 0 {
			fmt.Println("All sites marked matched. Use -all to recheck.")
			return nil
		}
	}
	if len(urls) == 0 || *timeout <= 0 {
		flag.Usage()
		return fmt.Errorf("provide a URL or -suite and a positive timeout")
	}
	for i, s := range urls {
		u, err := url.Parse(s)
		if err != nil || u.Hostname() == "" || u.User != nil || u.Scheme != "https" && !weburl.LocalHTTP(u) {
			return fmt.Errorf("use HTTPS or loopback HTTP without credentials: URL %d", i+1)
		}
	}
	if scale < 1 || scale > 4 {
		return fmt.Errorf("scale must be 1 to 4")
	}
	var views []image.Point
	var ref image.Image
	if *reference != "" {
		if len(urls) != 1 {
			return fmt.Errorf("-reference requires exactly one URL")
		}
		var err error
		ref, err = loadReference(*reference)
		if err != nil {
			return err
		}
		sz := ref.Bounds().Size()
		if sz.X%scale != 0 || sz.Y%scale != 0 {
			return fmt.Errorf("reference dimensions must be divisible by scale")
		}
		views = []image.Point{sz.Div(scale)}
	} else {
		for _, s := range strings.Split(*sizes, ",") {
			v, err := parseSize(s)
			if err != nil {
				return err
			}
			if v.X*v.Y > (32<<20)/(scale*scale) {
				return fmt.Errorf("scaled viewport exceeds 32 megapixels")
			}
			views = append(views, v)
		}
		// A replay runs Chrome only for pages recorded without a doctype or encoding.
		if *exe == "" {
			for _, name := range []string{"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome", "google-chrome", "chromium", "chromium-browser"} {
				if path, err := exec.LookPath(name); err == nil {
					*exe = path
					break
				}
			}
		}
		if source == nil || *typo || *js {
			if _, err := exec.LookPath(*exe); err != nil {
				return fmt.Errorf("Chrome not found, specify -chrome")
			}
		}
	}
	native, err := checkApp(*app, *timeout, *requireMedia && !*js)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(*out, 0755); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(*out, time.Now().Format("20060102-150405-"))
	if err != nil {
		return err
	}
	fmt.Println(filepath.Join(dir, "index.html"))
	tmpl, err := template.New("report").Funcs(templateFuncs).Parse(report)
	if err != nil {
		return err
	}
	o := options{jsExtraTime: *jsExtraTime, scripted: *js, typography: *typo, record: *record, replay: source, app: native, blockAds: *blockAds, scale: scale, dir: dir, exe: *exe, reference: ref, timeout: *timeout}
	var rows []result
	failed := 0
	for _, address := range urls {
		if *har != "" {
			o.har, err = readHAR(*har, address, *js)
			if err != nil {
				return err
			}
			fmt.Printf("Loaded %d HAR resources for %s\n", len(o.har.assets), address)
		}
		start := len(rows)
		for _, size := range views {
			fmt.Printf("%dx%d %q\n", size.X, size.Y, address)
			row, err := o.compare(address, size, len(rows)+1)
			if err != nil {
				return err
			}
			if *requireMedia && row.Else.File != "" && !row.Else.MediaReady {
				return fmt.Errorf("native image check failed for %s\n%s", address, row.Else.Media)
			}
			if row.Diff == "" && row.Unscored == "" && (source == nil || source.rows[viewKey{address, size}].Diff != "" && source.skip[address] == "") {
				failed++
			}
			rows = append(rows, row)
			if err = writeReport(dir, tmpl, rows); err != nil {
				return err
			}
		}
		if !*js && *har == "" && source == nil && reviewCandidate(rows[start:]) {
			fmt.Printf("  Near match at both sizes. Review %q before adding to matched.txt.\n", address)
		}
	}
	if err := writeSummary(dir, rows, len(views)); err != nil {
		return err
	}
	fmt.Println(filepath.Join(dir, "summary.html"))
	if *typo {
		fmt.Println(filepath.Join(dir, "TYPOGRAPHY.md"))
		if err := writeTypeIndex(dir, rows); err != nil {
			return err
		}
		if failed > 0 {
			return fmt.Errorf("%d typography captures failed", failed)
		}
		return nil
	}
	if *har != "" {
		if err := writeReplayIndex(*out, dir, nil); err != nil {
			return err
		}
	} else if source != nil {
		if err := writeReplayIndex(*out, dir, source.skip); err != nil {
			return err
		}
	} else if *reference == "" {
		if *record && *tracked && failed < len(rows) {
			if err := os.WriteFile(filepath.Join(*out, "latest-recording.txt"), []byte(filepath.Base(dir)+"\n"), 0600); err != nil {
				return err
			}
		}
		if err := writeArchive(*out); err != nil {
			return err
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d comparisons incomplete", failed, len(rows))
	}
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
