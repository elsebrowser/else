package main

import (
	"context"
	"errors"
	"image"
	"net/url"
	"runtime"
	"runtime/debug"
	"slices"
	"time"

	"github.com/elsebrowser/else/internal/browser/reader"
	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/document"
	"github.com/elsebrowser/else/internal/dom/forms"
	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/resource"
	"github.com/elsebrowser/else/internal/lib/weburl"
	"github.com/elsebrowser/else/internal/render/graphics"
	"github.com/elsebrowser/else/internal/render/graphics/bitmap"
	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/supervisor/rendererpipe"
)

// Keys never outlive the bound document.
type resourceKey struct {
	kind resource.ResourceKind
	url  string
}

type remoteLoader struct {
	peers          style.StylePeers
	frameCache     map[string]map[resourceKey]*content.Document
	challengeHosts weburl.ChallengeHosts
	formats        []string
	scriptBlocks   map[resourceKey]string
	failedImages   map[string]bool
	cache          map[resourceKey]*content.Document
	pipe           rendererpipe.Pipe
	serial         uint64
	err            error
	requests       int
	startup        bool
	preloaded      bool
	prefetched     bool
	refreshing     bool
	display        bool
	displayHit     bool
	clean          bool // script snapshot still matches the original document
	reuse          bool // supervisor validated the previous layout dependencies
	reusedPage     *document.Page
	live           *live  // from binding the page
	note           string // why its scripts have ended
}

// Send batches ahead of ordinary get messages. Responses still arrive
// one at a time, in the order the renderer uses them.
func (l *remoteLoader) Prefetch(ctx context.Context, queue []resource.Transfer) {
	if l.serial != 1 && !l.refreshing || len(queue) == 0 || l.err != nil || ctx.Err() != nil {
		return
	}
	kind, sent := "prefetch", &l.prefetched
	switch queue[0].Kind {
	case resource.Script, resource.Module, resource.Sheet:
		kind, sent = "startup", &l.startup
	}
	if !*sent {
		*sent = l.queue(kind, queue, 2)
	}
}

// Preload one lead image while CSS resolves. Keep the later
// batch available for assets discovered by the cascade.
func (l *remoteLoader) Preload(ctx context.Context, queue []resource.Transfer) {
	if l.serial == 1 && !l.preloaded && !l.prefetched && l.err == nil && ctx.Err() == nil {
		l.preloaded = l.queue("preload", queue, 1)
	}
}

func (l *remoteLoader) queue(kind string, queue []resource.Transfer, minimum int) bool {
	m := rendererpipe.Message{Type: kind, Serial: l.serial}
	seen := make(map[rendererpipe.Check]bool)
	size := 0
	for _, t := range queue {
		if t.URL == nil || t.Kind == resource.VideoSize {
			continue
		}
		key := rendererpipe.AssetKey(t.URL, t.Kind)
		if seen[key] || len(key.URL) > 64<<10 {
			continue
		}
		size += len(key.URL)
		if size > 128<<10 || len(m.Checks) == rendererpipe.MaxPrefetch {
			break
		}
		seen[key] = true
		key.Kind = int(t.Kind)
		m.Checks = append(m.Checks, key)
		m.Pixels = max(m.Pixels, t.Pixels)
	}
	if len(m.Checks) < minimum {
		return false
	}
	l.err = l.pipe.Send(m, nil)
	return true
}

func (l *remoteLoader) ScriptBlockReason(u *url.URL, kind resource.ResourceKind) string {
	return l.scriptBlocks[resourceKey{kind, u.String()}]
}

func (l *remoteLoader) ChallengeOrigin(u *url.URL) bool { return l.challengeHosts.Allows(u) }

func (l *remoteLoader) Load(ctx context.Context, u *url.URL, kind resource.ResourceKind) *content.Document {
	if kind == resource.SharedImage {
		return l.load(ctx, u, kind, content.MaxImagePixels)
	}
	return l.load(ctx, u, kind, 0)
}

func (l *remoteLoader) LoadImage(ctx context.Context, u *url.URL, remaining int) *content.Document {
	return l.load(ctx, u, resource.Image, min(remaining, content.MaxImagePixels))
}

func (l *remoteLoader) load(ctx context.Context, u *url.URL, kind resource.ResourceKind, pixels int) *content.Document {
	if l.cache == nil {
		l.cache = make(map[resourceKey]*content.Document)
	}
	return l.loadScoped(ctx, u, kind, pixels, "", l.cache)
}

func (l *remoteLoader) LoadFrameAsset(ctx context.Context, frame string, u *url.URL, kind resource.ResourceKind, pixels int) *content.Document {
	if frame == "" || len(frame) > 64<<10 || u == nil || len(u.String()) > 64<<10 {
		return nil
	}
	if l.frameCache == nil {
		l.frameCache = make(map[string]map[resourceKey]*content.Document)
	}
	if l.frameCache[frame] == nil {
		l.frameCache[frame] = make(map[resourceKey]*content.Document)
	}
	return l.loadScoped(ctx, u, kind, pixels, frame, l.frameCache[frame])
}

func (l *remoteLoader) loadScoped(ctx context.Context, u *url.URL, kind resource.ResourceKind, pixels int, frame string, cache map[resourceKey]*content.Document) *content.Document {
	if u == nil || ctx.Err() != nil || l.err != nil {
		return nil
	}
	key := resourceKey{kind, u.String()}
	if cached, ok := cache[key]; ok {
		return cached
	}
	if l.requests >= resource.MaxResourceRequests {
		return nil
	}
	cache[key] = nil
	l.requests++
	l.err = l.pipe.Send(rendererpipe.Message{Type: "get", Serial: l.serial, AssetFrame: frame, URL: u.String(), Kind: int(kind), Pixels: pixels}, nil)
	if l.err != nil {
		return nil
	}
	if kind == resource.SharedImage {
		kind = resource.Image
	}
	limit := 4 << 20
	if kind == resource.Image {
		limit = max(int(resource.MaxImageBytes), 4*pixels)
	} else if kind == resource.Video {
		limit = 640 * 360 * 4
	}
	m, data, err := l.pipe.Receive(128<<10, limit)
	if err != nil || m.Serial != l.serial || m.Type != "resource" {
		l.err = errors.New("invalid resource reply")
		return nil
	}
	if m.Note != "" && (kind == resource.Script || kind == resource.Module) {
		if l.scriptBlocks == nil {
			l.scriptBlocks = make(map[resourceKey]string)
		}
		l.scriptBlocks[key] = m.Note
	}
	if m.DecodeFailed && kind == resource.Image && frame == "" {
		if l.failedImages == nil {
			l.failedImages = make(map[string]bool)
		}
		l.failedImages[key.url] = true
	}
	if m.URL == "" {
		return nil
	}
	final, err := url.Parse(m.URL)
	if err != nil {
		return nil
	}
	doc := &content.Document{URL: final, Body: data, MediaType: m.Media, Shared: m.Shared, Policies: m.Policies}
	// The supervisor sends dimensions only when the image helper supplied
	// pixels or a size. Otherwise the renderer decodes the original bytes.
	decoded := (content.Raster(m.Media) || m.Media == "image/gif") && (m.Width != 0 || m.Height != 0 || m.Natural != (image.Point{}))
	if (kind == resource.Image || kind == resource.VideoSize) && len(data) == 0 && m.Width > 0 && m.Height > 0 && m.Width <= content.MaxKnownSide && m.Height <= content.MaxKnownSide {
		// Only its size is known.
		doc.Size, doc.Body = image.Pt(m.Width, m.Height), nil
	} else if kind == resource.Video || kind == resource.Image && (decoded || m.Media != "image/gif" && content.NativeImage(m.Media)) {
		w, h := m.Width, m.Height
		if kind == resource.Video {
			pixels = 640 * 360
		}
		if w < 1 || h < 1 || w > content.MaxImageSide || h > content.MaxImageSide || w > pixels/h || len(data) != 4*w*h || m.Natural != (image.Point{}) && (kind != resource.Image || !content.Shrinks(m.Natural) || w > m.Natural.X || h > m.Natural.Y) || kind == resource.Video && (w > 640 || h > 360) {
			l.err = errors.New("invalid native pixels")
			return nil
		}
		img := &image.RGBA{Pix: data, Stride: w * 4, Rect: image.Rect(0, 0, w, h)}
		if doc.Pixels = img; m.Natural.X > 0 {
			doc.Pixels = content.Shrunk{Rectangle: image.Rectangle{Max: m.Natural}, Pixels: img}
		}
		doc.Body = nil
	}
	cache[key] = doc
	return doc
}

func (e *engine) bind(m rendererpipe.Message, body []byte, l *remoteLoader) error {
	u, err := url.Parse(m.URL)
	if err != nil {
		return err
	}
	l.challengeHosts = m.Request.ChallengeHosts
	builtIn := bundled(m.URL)
	if weburl.IsHelpPage(m.URL) {
		builtIn, err = helpPage(m.URL)
	}
	switch m.URL {
	case "else:settings":
		builtIn, err = settingsPage(m.Request)
	case "else:favourites":
		builtIn, err = libraryPage(m.Request.Favourites, false)
	case "else:rss":
		builtIn, err = rssPage(m.Request.RSS)
	case "else:history":
		builtIn, err = libraryPage(m.Request.History, true)
	}
	if err != nil {
		return err
	}
	if builtIn != nil {
		body = builtIn
	}
	start := time.Now()
	page := document.Page{URL: u, BaseURL: u}
	synthesise := m.Media == "text/html" && m.Request.Format == "MD"
	if synthesise {
		body, err = reader.Markdown(body, u)
		if err != nil {
			return err
		}
		m.Media = "text/markdown"
	}
	switch m.Media {
	default:
		if !content.FeedType(m.Media) {
			return errors.New("invalid document type")
		}
		page, err = reader.FeedPage(content.Document{URL: u, Body: body}, m.Request.ReaderCSS)
		if err != nil {
			return err
		}
	case "text/html":
		if !m.Request.DisableDomainBlocking && builtIn == nil && len(body) > 0 {
			go graphics.WarmCosmeticRules(u)
		}
		if builtIn != nil {
			// Keep private DOMs out of script preparation even if the bind
			// accidentally includes a script agent.
			page, err = html.ParseAt(body, u)
		} else {
			page, err = l.parseHTML(m, body, u)
			page.UserCSS = m.Request.UserCSS
		}
		if err != nil {
			return err
		}
	case "application/json", "text/markdown":
		if m.Search != nil {
			page, err = reader.SearchPage(u, m.Search, m.Request.ReaderAI, m.Request.ReaderCSS)
		} else {
			css := m.Request.ReaderCSS
			if m.URL == "else:commands" {
				css = new(builtinCSS + `
body { max-width:720px; margin:0 auto; padding:44px 24px; box-sizing:border-box }
h2 { margin-top:32px }
code { background:#e6e8ed; padding:2px 5px }`)
			}
			page, err = reader.ParseWithCSS(content.Document{URL: u, MediaType: m.Media, Body: body}, css)
		}
		if err != nil {
			return err
		}
		if m.URL == "else:commands" {
			page.Title = "Else commands"
		}
	case "text/plain":
		page.Body = []document.Block{{Text: document.PlainText(body), Preformatted: true}}
	case "":
	}
	page.Source, page.MediaType, page.BodyBytes = body, m.Media, len(body)
	if m.Request.Format == "TXT" {
		page, err = reader.Plain(page)
		if err != nil {
			return err
		}
	}
	e.timing.Parse = time.Since(start)
	if l.reuse {
		// The supervisor still owns the original renderer. Return only the
		// fresh navigation metadata and leave its prepared document intact.
		l.reusedPage = &page
		return nil
	}
	start = time.Now()
	if builtIn != nil || m.Search != nil || synthesise || page.Feed != nil {
		e.prepared, err = graphics.PrepareOffline(context.Background(), &page, pageDisplay(*m.Request))
	} else {
		var filter graphics.MediaFilter
		if !m.Request.DisableDomainBlocking {
			filter = l.check
		}
		e.renderSession.Hints = m.Hints
		display := pageDisplay(*m.Request)
		if m.Display && (l.live == nil || l.clean) {
			display.StylePeers = l.stylePeers
		}
		display.ProgressiveImages = m.Request.Type == "layout" && m.Request.Native && m.Request.Initial
		e.prepared, e.pageResources, err = e.renderSession.PrepareRemote(context.Background(), l, &page, display, filter)
	}
	if err != nil {
		return err
	}
	if l.err != nil {
		return l.err
	}
	if m.Request.Native {
		e.prepared.Controls, err = forms.Parse(&page)
		if err != nil {
			return err
		}
	}
	e.scripts, e.live = l, l.live
	e.prepared.Scripted = l.live != nil
	e.timing.Prepare = time.Since(start)
	return nil
}

// A renderer never creates a browser session, cookie jar or HTTP resource.
func renderDocument(p rendererpipe.Pipe) error {
	if err := p.Send(rendererpipe.Message{Type: rendererpipe.Version}, nil); err != nil {
		return err
	}
	var e engine
	loader := &remoteLoader{pipe: p}
	content.NativeImages = loader
	defer func() { content.NativeImages = nil }()
	defer e.painter.Close()
	var workers painters
	defer workers.close()
	for serial := uint64(1); ; serial++ {
		m, body, err := p.Receive(4<<20, int(resource.MaxDocumentBytes))
		if err != nil {
			return err
		}
		if m.Request == nil || m.Serial != serial {
			return errors.New("out of sequence renderer command")
		}
		if serial > 1 && len(body) == 0 {
			switch m.Type {
			case "paint":
				workers.paint(p, serial, e.tiles(), *m.Request)
				continue
			case "cancel":
				workers.cancel(uint64(m.Request.RequestID))
				continue
			case "trim", "park":
				workers.close()
				e.painter.Close()
				e.renderSession.ClearFonts()
				if m.Type == "park" {
					var stats runtime.MemStats
					runtime.ReadMemStats(&stats)
					// Large pages can still hold hundreds of MiB of dead paint
					// buffers. Reclaim them before charging the idle pool.
					if stats.Sys-stats.HeapReleased > rendererpipe.LayoutBudget/2 {
						debug.FreeOSMemory()
						runtime.ReadMemStats(&stats)
					}
					if err := p.Send(rendererpipe.Message{Type: "parked", Serial: serial, MemoryBytes: stats.Sys - stats.HeapReleased}, nil); err != nil {
						return err
					}
				}
				continue
			}
		}
		workers.running.Wait()
		loader.serial = serial
		r := *m.Request
		reply := rendererpipe.Message{Type: "reply", Serial: serial}
		if serial == 1 {
			if m.Type != "bind" {
				return errors.New("missing document")
			}

			if r.Type == "rss" {
				u, err := url.Parse(m.URL)
				if err != nil {
					return err
				}
				h := event{Type: "rss", RequestID: r.RequestID}
				h.Feed, err = reader.ParseFeed(body, u)
				if err != nil {
					h = failure(r.RequestID, err)
				}
				reply.Event = &h
				return p.Send(reply, nil)
			}
			loader.formats = m.Formats
			if err := e.bind(m, body, loader); err != nil {
				h := failure(r.RequestID, err)
				return p.Send(rendererpipe.Message{Type: "reply", Serial: serial, Event: &h}, nil)
			}
			loader.display = m.Display && (e.live == nil || loader.clean)
			reply.Hints = e.renderSession.Hints
			page := loader.reusedPage
			if page == nil {
				page = e.prepared.Page
			}
			reply.Rules = page.FormActions
			reply.Alternates = page.Alternates
			if m.Media == "text/html" && r.Format != "MD" {
				reply.Search = reader.SearchResults(page.DOM, page.URL)
			}
			if loader.reusedPage != nil {
				reply.Type = "reuse"
				reply.Event = &event{Type: "reuse", RequestID: r.RequestID, Title: page.Title, Timing: &e.timing}
				return p.Send(reply, nil)
			}
		} else if m.Type != "render" || len(body) != 0 {
			return errors.New("unexpected document replacement")
		}
		var h event
		var data []byte
		switch r.Type {
		case "layout", "load":
			// Reused renderers report only the work done for this navigation.
			if serial > 1 && e.generation != r.Generation {
				e.timing = timing{}
				// History traversal supplies Initial=false and keeps its visit state.
				if m.Reuse {
					if !r.Initial || !loader.clean || e.live == nil {
						return errors.New("stale scripted layout")
					}
					// Node identities survive. The new worker still needs its
					// first pointer, image, font and timer notifications.
					*e.live = live{tree: e.live.tree, places: e.live.places, nodes: e.live.nodes, wake: firstScriptWake}
					e.consent = consentState{}
					e.clock = clock{}
				}
				if r.Initial && (e.live == nil || m.Reuse) {
					if err := e.resetPointer(); err != nil {
						return err
					}
				}
			}
			e.generation, e.shown = r.Generation, r
			if m.URL != "" {
				u, err := url.Parse(m.URL)
				if err != nil {
					return err
				}
				e.prepared.Page.URL = u
			}
			if serial > 1 {
				// Recompile against the live DOM and retained resources. A new
				// layout also replaces the native geometry and painted tiles.
				p := e.prepared
				if r.UpdateStyles && p.Page.DOM != nil && !slices.Equal(p.Page.UserCSS, r.UserCSS) {
					p.Page.UserCSS = r.UserCSS
					p.Sheets.SetUserCSS(p.Page.DOM, p.Page.URL, r.UserCSS)
					old := p.Styles
					p.PrepareRenderStyles()
					p.BindFonts()
					if p.Redraw != nil {
						p.Redraw(old)
					}
					e.list = nil
				}
				loader.prefetched, loader.refreshing = false, true
				if e.pageResources.FinishImages(context.Background()) {
					e.list = nil
				}
				if e.pageResources.Update(context.Background(), imageDisplay(r)) {
					e.list = nil
				}
				loader.refreshing = false
			}
			if r.Type == "layout" {
				h, data, err = e.layoutMessage(r)
			} else {
				h, data, err = e.render(r)
			}
		case "frame":
			h, err = e.moveOn(r)
		case "tile":
			h, data, err = e.tileReply(r)
		case "imagePixels":
			h, data, err = e.imagePixels(r)
		case "images", "typography", "digest", "source", "dom", "boxes", "styles":
			data, err = e.inspect(r)
			h = event{Type: r.Type, Bytes: len(data)}
		default:
			return errors.New("unsupported renderer command")
		}
		if err != nil {
			h = failure(r.RequestID, err)
			data = nil
		}
		if loader.err != nil {
			return loader.err
		}
		h.RequestID = r.RequestID
		if serial == 1 {
			h.Feed = e.prepared.Page.Feed
			loader.peers = style.StylePeers{}
		}
		reply.Display = loader.displayHit && serial == 1 && e.layoutID == 1
		reply.ScriptClean = loader.clean && e.live != nil
		reply.Event = &h
		reply.Note, loader.note = loader.note, ""
		if r.Type == "layout" {
			var stats runtime.MemStats
			runtime.ReadMemStats(&stats)
			reply.MemoryBytes = stats.Sys - stats.HeapReleased
			reply.VideoTargets, reply.VideoLoaded = e.video.targets, e.video.loaded
		}
		if err := p.Send(reply, data); err != nil {
			return err
		}
	}
}

func (l *remoteLoader) Formats() []string { return l.formats }

// Only a decode failure permits trying the next typed picture source.
// A failed request or a policy block remains a failed request.
func (l *remoteLoader) DecodeFailed(u *url.URL) bool {
	return u != nil && l.failedImages[u.String()]
}

func (l *remoteLoader) Decode(_ context.Context, doc *content.Document, pixels, width int) image.Image {
	if doc.MediaType == "image/gif" {
		return bitmap.DecodeGIF(doc.Body, pixels, width)
	}
	return doc.Pixels
}

// Ask for visual decisions in batches. No check authorizes a later fetch.
func (l *remoteLoader) check(_ *url.URL, items []graphics.MediaCandidate) {
	for len(items) > 0 && l.err == nil {
		m := rendererpipe.Message{Type: "check", Serial: l.serial}
		size := 0
		for _, item := range items {
			raw := item.URL.String()
			if len(raw) > 64<<10 {
				raw = ""
			}
			if size+len(raw) > 128<<10 || len(m.Checks) == rendererpipe.MaxChecks {
				break
			}
			size += len(raw)
			m.Checks = append(m.Checks, rendererpipe.Check{URL: raw, Kind: int(item.Kind)})
		}
		if l.err = l.pipe.Send(m, nil); l.err != nil {
			return
		}
		reply, _, err := l.pipe.Receive(1024, 0)
		if err != nil || reply.Serial != l.serial || reply.Type != "checked" {
			l.err = errors.New("invalid policy response")
			return
		}
		for i := range m.Checks {
			items[i].Blocked = reply.Blocked&(1<<i) != 0
		}
		items = items[len(m.Checks):]
	}
}

type videoStats struct{ targets, loaded, calls, failed int }

func (e *engine) remotePreviews(targets []graphics.VideoTarget) int {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	e.video.targets += len(targets)
	loaded := e.pageResources.LoadVideoPreviews(ctx, e.prepared, targets, nil)
	e.video.loaded += loaded
	return loaded
}

func (l *remoteLoader) stylePeers() *style.StylePeers {
	data, enabled, err := l.lookup("styleLookup")
	if err != nil {
		l.err = err
		return nil
	}
	if !enabled {
		return nil
	}
	l.peers.Data = data
	return &l.peers
}

func (l *remoteLoader) lookup(kind string) ([]byte, bool, error) {
	if err := l.pipe.Send(rendererpipe.Message{Type: kind, Serial: l.serial, ScriptClean: l.clean}, nil); err != nil {
		return nil, false, err
	}
	reply, data, err := l.pipe.Receive(1024, rendererpipe.MaxDisplay)
	if err != nil {
		return nil, false, err
	}
	if reply.Type != "display" || reply.Serial != l.serial {
		return nil, false, errors.New("invalid display response")
	}
	return data, reply.Display, nil
}

// Only the first layout of a freshly bound page is exchangeable. Subsequent
// pointer, form and script changes stay in this renderer.
func (e *engine) firstLayout(width, height int, zoom float64) (*paint.List, error) {
	p, l := e.prepared, e.scripts
	if l == nil || !l.display || l.serial != 1 || e.layoutID != 0 {
		return p.LayoutViewport(width, height, zoom)
	}
	l.display = false
	snapshot := p.DisplaySnapshot()
	if snapshot.Root == nil || e.pageResources.ImagesPending() {
		return p.LayoutViewport(width, height, zoom)
	}
	data, enabled, err := l.lookup("displayLookup")
	if err != nil {
		return nil, err
	}
	if len(data) != 0 {
		if list := snapshot.Decode(data); list != nil && list.Bounds.Dx() == width && list.Zoom == zoom {
			l.displayHit = true
			return list, nil
		}
		return p.LayoutViewport(width, height, zoom)
	}
	list, err := p.LayoutViewport(width, height, zoom)
	if err == nil && enabled {
		data := snapshot.Encode(list)
		if len(data) > 0 && len(data) <= rendererpipe.MaxDisplay {
			if l.peers.Reused == 0 || len(l.peers.Data) > rendererpipe.MaxDisplay-len(data) {
				l.peers.Data = nil
			}
			if len(l.peers.Data) > 0 {
				data = append(l.peers.Data, data...)
			}
			err = l.pipe.Send(rendererpipe.Message{Type: "displaySave", Serial: l.serial, StyleBytes: len(l.peers.Data)}, data)
		}
	}
	return list, err
}
