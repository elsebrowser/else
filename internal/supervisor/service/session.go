package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"sync/atomic"
	"time"

	"github.com/elsebrowser/else/internal/browser/session"
	"github.com/elsebrowser/else/internal/dom/document"
	"github.com/elsebrowser/else/internal/dom/forms"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/ipc"
	"github.com/elsebrowser/else/internal/lib/policy"
	"github.com/elsebrowser/else/internal/network/client"
	"github.com/elsebrowser/else/internal/render/media"
	"github.com/elsebrowser/else/internal/supervisor/rendererpipe"
	"github.com/elsebrowser/else/internal/supervisor/tilequeue"
)

type rendererFailure struct {
	Text string `json:"text"`
	Date int64  `json:"date"`
}

// Drain stderr independently of the handshake and page traffic. Retain only
// the first 8 KiB of the most recent nonempty diagnostic in this tab.
func (t *tab) collectFailure(r io.ReadCloser) {
	defer r.Close()
	prefix, _ := io.ReadAll(io.LimitReader(r, 8192))
	io.Copy(io.Discard, r)
	if len(prefix) != 0 {
		t.failure.Store(&rendererFailure{Text: string(prefix), Date: time.Now().UnixMilli()})
	}
}

type tab struct {
	selectedFormat                string
	preferredFormat               string
	reloadMiss                    string
	fromCache                     bool
	scriptReload                  bool
	workers                       *dependencies
	control                       *Tab
	downloadOffer                 *client.DownloadOffer
	failure                       atomic.Pointer[rendererFailure]
	command                       func() (*exec.Cmd, error)
	client                        *client.Client
	assets                        *client.AssetCache
	session                       *session.Session
	current                       *child
	layouts                       layoutCache
	restored                      bool
	alternate                     bool
	generation, networkGeneration int
	layout                        int64
	stats                         ipc.TileStats
	controls                      *forms.Document
	network                       []client.RequestInfo
	completed                     int // HTTP completions across all stages of this navigation
	onConsole                     func(ipc.SourceView)
	// prepare runs synchronously inside a navigation. Publish a candidate only
	// after both its initial frame and the history transaction succeed.
	request   ipc.Request
	checked   *client.Resources
	launches  []*rendererLaunch
	startup   *ipc.RendererStartup
	candidate *child
	first     frame
}

func (t *tab) clearSnapshots() {
	t.layouts.clear()
	if t.current != nil {
		t.current.hints = nil
		t.current.invalidateView("cache cleared")
	}
	t.session.ClearSnapshots()
}

func (t *tab) retire() {
	t.layouts.charge(0)
	if t.current != nil {
		t.current.close()
		t.current = nil
	}
	t.controls = nil
}

// The supervisor computes the fingerprint itself. Only an explicit reload
// of the same document may inherit hints from the previous renderer in this
// tab. No navigation or resource decision depends on their contents.
func (c *child) inheritHints(old *child, r ipc.Request, doc content.Document) {
	if !r.Native {
		return
	}
	c.layoutKey = session.KeyFor(&doc)
	if doc.MediaType == "text/html" && r.Action == "reload" && old != nil && old.layoutKey == c.layoutKey {
		c.hints = old.hints
	}
}

type rendererLaunch struct {
	cancel context.CancelFunc
	ready  chan struct{}
	child  *child
	err    error
}

func (t *tab) launchRenderer(ctx context.Context) (*child, error) {
	var cmd *exec.Cmd
	if t.command != nil {
		var err error
		cmd, err = t.command()
		if err != nil {
			return nil, err
		}
		if cmd == nil {
			return nil, errors.New("missing command")
		}
	}
	return t.start(ctx, cmd, nil)
}

// The first two navigations can arrive back to back. After the first bind,
// keep just one spare alongside the displayed and possibly saved documents.
// Only the supervisor loop changes the queue. Launch in order so a second
// handshake never competes with the first or overtakes it.
const initialRenderers = 2

func (t *tab) warmRenderers(ctx context.Context, count int) {
	for len(t.launches) < count {
		var previous <-chan struct{}
		if n := len(t.launches); n != 0 {
			previous = t.launches[n-1].ready
		}
		launchCtx, cancel := context.WithCancel(ctx)
		l := &rendererLaunch{cancel: cancel, ready: make(chan struct{})}
		t.launches = append(t.launches, l)
		go func() {
			defer close(l.ready)
			defer cancel()
			if previous != nil {
				select {
				case <-previous:
				case <-launchCtx.Done():
					l.err = launchCtx.Err()
					return
				}
			}
			l.child, l.err = t.launchRenderer(launchCtx)
		}()
	}
}

func (t *tab) discardLaunches() {
	for _, l := range t.launches {
		l.cancel()
	}
	for _, l := range t.launches {
		<-l.ready
		if l.child != nil {
			l.child.close()
		}
	}
	t.launches = nil
}

// Removing a renderer from the queue is permanent, even if binding fails.
// No URL or document data reaches a spare.
func (t *tab) takeRenderer(ctx context.Context) (*child, error) {
	for len(t.launches) > 0 {
		l := t.launches[0]
		select {
		case <-l.ready:
			t.launches = t.launches[1:]
			if l.err == nil || ctx.Err() != nil {
				return l.child, l.err
			}
			// A failed speculative launch need not fail a navigation.
		case <-ctx.Done():
			t.discardLaunches()
			return nil, ctx.Err()
		}
	}
	return t.launchRenderer(ctx)
}

func (t *tab) prepare(ctx context.Context, doc content.Document) (document.Page, error) {
	if t.request.Type == "rss" && !content.FeedType(doc.MediaType) {
		return document.Page{}, errors.New("expected a feed")
	}
	// The longer deadline for streaming a file ends with the upload. Bound
	// all document work, including worker fetches, by the usual page timeout.
	ctx, cancel := context.WithTimeout(ctx, client.ResourceTimeout)
	defer cancel()
	// During a scripted navigation both workers can be live until commit.
	if t.current != nil && t.current.scripts != nil {
		t.layouts.trim(maxSavedLayouts - 1)
	}
	media.BindImages(t.workers.decoder(), doc.URL)
	c, err := t.takeRenderer(ctx)
	// Report only the launch chosen for this document. Failed speculative
	// attempts that recovered must not look like a failed navigation.
	t.startup = &ipc.RendererStartup{EngineProtocol: rendererpipe.Version}
	if err != nil {
		t.startup.Failure = "launchFailed"
		if failure, ok := err.(*handshakeError); ok {
			t.startup.Failure, t.startup.RendererProtocol = failure.reason, failure.version
		} else if errors.Is(err, context.Canceled) {
			t.startup.Failure = "cancelled"
		} else if errors.Is(err, context.DeadlineExceeded) {
			t.startup.Failure = "timeout"
		}
		return document.Page{}, err
	}
	t.startup.RendererProtocol = rendererpipe.Version
	c.origin = doc.URL
	t.candidate = c
	c.inheritHints(t.current, t.request, doc)
	// The supervisor binds every request and redirect to the top-level
	// document's resource policy. The renderer cannot choose its own origin.
	resources := t.checked
	if content.FeedType(doc.MediaType) {
		resources = nil
	} else {
		if resources == nil {
			resources = t.client.Resources(doc.URL)
		}
		defer resources.Close()
	}
	if t.scriptReload && t.current != nil && t.current.layoutKey == c.layoutKey && doc.MediaType == "text/html" {
		c.reuseFrom = t.current.resources
	}
	t.scriptReload = false
	c.onConsole = t.onConsole
	c.display = t.displayBind(c, doc)
	f, msg, err := c.call(ctx, t.request, &doc, resources)
	c.display = nil
	c.onConsole = nil
	if c.reuseFrom != nil && msg.ScriptClean && msg.Type == "reply" {
		t.reloadMiss = "resource validation failed"
	}
	c.reuseFrom = nil
	if err != nil {
		return document.Page{}, err
	}
	if f.h.Type == "error" {
		return document.Page{}, errors.New(f.h.Text)
	}
	c.hints = msg.Hints
	t.first = f
	page := document.Page{Title: f.h.Title, FormActions: msg.Rules, Alternates: msg.Alternates}
	if content.FeedType(doc.MediaType) {
		page.Feed = f.h.Feed
	}
	if doc.MediaType == "text/html" && content.SearchProvider(doc.URL) != "" {
		page.Search = msg.Search
	}
	return page, nil
}

func (t *tab) showFormat(ctx context.Context, format string) error {
	doc, err := t.session.Representation(ctx, format)
	if err != nil {
		return err
	}
	// The initial layout supplied the page metadata. Only publish the
	// selected representation, with its own resource context.
	if t.candidate != nil {
		t.candidate.close()
		t.candidate = nil
	}
	t.checked = nil
	t.request.Format = format
	_, err = t.prepare(ctx, doc)
	return err
}

func (t *tab) navigate(ctx context.Context, r ipc.Request, action string, w *ipc.Writer) (result error) {
	var previous *url.URL
	page := t.session.Page()
	if page != nil {
		previous = page.URL
	}
	if opener, ok := t.session.Opener(action); ok {
		previous = opener
	}
	t.client.TrustedFontsOnly = r.TrustedFontsOnly
	t.client.DisableDomainBlocking = r.DisableDomainBlocking
	t.client.DisableCrossSiteBlocking = r.DisableCrossSiteBlocking
	t.client.DenyRules = r.DenyRules
	t.client.ChallengeHosts = r.ChallengeHosts
	t.client.SetUserAgent(r.UserAgent)
	nav := client.Navigation{Activated: r.Native && r.Initial && r.UserActivated, Reload: action == "reload"}
	// An offer belongs to one tab and can be used only on the next navigation.
	approved := t.downloadOffer
	t.downloadOffer = nil
	if r.Download {
		if !r.Native || !r.Initial || approved == nil || t.networkGeneration != r.Generation {
			return errors.New("no matching download offer")
		}
	}
	if action == "follow" || r.Submission != nil {
		nav.Source = previous
		if page != nil {
			nav.Upgrade = page.Upgrade
		}
	}
	ctx = client.WithNavigation(ctx, nav)
	t.client.SetCookies(r.Cookies, previous)
	t.client.SetCache(r.Native, r.Type == "rss")
	t.client.SharedAssets = nil
	if r.Native && r.ShareSource {
		t.client.SharedAssets = t.assets
	}
	t.client.SetScriptCache("")
	if r.Native && r.PersistentScripts {
		t.client.SetScriptCache(os.Getenv("ELSE_SCRIPT_CACHE"))
	}
	t.client.SetFontCache("")
	if r.Native && r.PersistentFonts && !r.TrustedFontsOnly {
		t.client.SetFontCache(os.Getenv("ELSE_FONT_CACHE"))
	}
	t.network = []client.RequestInfo{}
	t.completed = 0
	t.networkGeneration = r.Generation
	t.client.TraceStart = time.Now()
	t.request = r
	t.request.Action = action
	if r.Format != "" {
		return t.showFormat(ctx, r.Format)
	}
	if r.Native && r.Initial {
		// The app sets Download once the user has agreed to an offer.
		t.client.OfferDownloads = true
		if r.Download {
			t.client.ApprovedDownload = approved
			t.client.OnDownload = w.Download(r.RequestID)
		}
		defer func() {
			t.client.ApprovedDownload = nil
			t.client.OnDownload, t.client.OfferDownloads = nil, false
			var offer client.DownloadOffer
			if errors.As(result, &offer) {
				t.downloadOffer = &offer
			}
		}()
	}
	switch action {
	case "back", "forward":
		return t.session.Traverse(ctx, action == "forward", t.lookupLayout, func(top int) {
			t.request.Top = top
			t.request.Initial = false
		})
	case "reload":
		if r.Native && !t.alternate && r.Type == "layout" && r.Initial && page != nil && page.MediaType == "text/html" {
			return t.session.ReloadMatching(ctx, t.lookupLayout)
		}
		return t.session.Reload(ctx)
	case "", "load":
		if r.Submission != nil {
			return t.session.Submit(ctx, page, t.controls, r.URL, r.Submission)
		}
		if r.RequiresFormContext {
			return errors.New("form context unavailable")
		}
		fallthrough
	case "follow":
		return t.session.Visit(ctx, r.URL, action == "follow", t.lookupLayout)
	}
	return errors.New("unsupported navigation")
}

// Include resources that arrive in a later layout pass as well as the initial document.
func (t *tab) observeLoad(r ipc.Request, w *ipc.Writer) {
	t.client.LogResponses = r.Native && r.Progress && r.TraceAPIs && r.LogResponses
	// Send only new entries. A normal inspection would queue behind this navigation.
	if r.Native && r.Progress {
		t.onConsole = func(line ipc.SourceView) {
			_ = w.Write(ipc.Event{Type: "progress", RequestID: r.RequestID, ConsoleLine: &line}, nil)
		}
	}
	t.client.OnRequest = func(info client.RequestInfo) {
		row := info
		row.LocalResponse = nil
		t.network = append(t.network, row)
		if !r.Progress || !r.Native && info.BlockedBy != "" {
			return
		}
		event := ipc.Event{Type: "progress", RequestID: r.RequestID}
		if r.Native {
			event.Exchange = &info
		}
		if info.BlockedBy == "" {
			t.completed++
			event.Completed = t.completed
		}
		_ = w.Write(event, nil)
	}
}

// The host remembers the preference across visits, even when this
// destination cannot display it. An explicit original format clears it.
func pageFormat(page *document.Page, r ipc.Request) (selected, preferred string) {
	preferred = r.PreferredFormat
	if r.Format != "" {
		preferred = r.Format
	}
	if preferred != "MD" && preferred != "TXT" {
		preferred = ""
	}
	if r.Format != "" {
		return r.Format, preferred
	}
	if preferred != "" && slices.Contains(page.Formats(), preferred) && page.URL.Scheme != "else" {
		return preferred, preferred
	}
	return "", preferred
}

func (t *tab) render(ctx context.Context, r ipc.Request, w *ipc.Writer) (frame, error) {
	var f frame
	var reusedReload bool
	var scriptTiming *ipc.Timing
	var reloadLayout string
	action := r.Action
	if r.Type != "layout" {
		action = r.Type
		r.Type = "load"
	}
	if r.Zoom == 0 {
		r.Zoom = 1
	}
	if r.Generation < t.generation {
		return f, errors.New("stale navigation")
	}
	if !r.ValidViewport() || r.Type == "layout" && (r.RequestID <= 0 || r.Geometry != "" && r.Geometry != ipc.BinaryGeometry) {
		return f, errors.New("invalid viewport")
	}
	t.observeLoad(r, w)
	defer func() { t.client.OnRequest, t.onConsole, t.client.LogResponses = nil, nil, false }()
	previous := t.session.Page()
	// After a supervisor restart the host can still request a reload.
	if previous == nil && action == "reload" && r.URL != "" {
		// A discarded tab still has a visit to reload, including its opener.
		if _, ok := t.session.Opener("reload"); !ok {
			action, r.Action = "load", "load"
		}
	}
	if previous == nil || r.Generation != t.generation || t.current == nil && action == "reload" {
		defer func() { t.request, t.checked = ipc.Request{}, nil }()
		var leaving *session.Snapshot
		if r.Native && !t.alternate && t.current != nil && r.Format == "" && r.Submission == nil && action != "reload" {
			leaving = t.session.Snapshot(r.PreviousTop, t.current.layoutKey)
		}
		t.restored = false
		t.reloadMiss, t.fromCache, t.scriptReload = "", false, false
		// Overlap cold launches with the fetch. A reusable active layout
		// can satisfy reload without starting another process.
		coldReload := action == "reload" && (t.current == nil || t.current.invalidated != "" || t.current.layout == 0 || t.current.view != r.View())
		if len(t.launches) == 0 && len(t.layouts.entries()) == 0 && r.Format == "" && r.Submission == nil && !r.Download &&
			(coldReload || t.current == nil && (action == "" || action == "load")) {
			t.warmRenderers(ctx, 1)
			defer t.discardLaunches()
		}
		err := t.navigate(ctx, r, action, w)
		var selected, preferred string
		// Navigate first so the destination supplies its own alternates, search
		// results and history entry. Format alone would reopen the old page.
		if err == nil {
			page := t.session.Page()
			selected, preferred = pageFormat(page, r)
			if r.Format == "" && selected != "" && selected != page.Formats()[0] {
				r.Format = selected
				err = t.showFormat(ctx, selected)
			}
		}
		// A fragment navigation normally reuses the renderer. When leaving
		// an alternate, rebind the retained HTML before targeting the fragment.
		if err == nil && t.candidate == nil && t.alternate {
			p := t.session.Page()
			_, err = t.prepare(ctx, content.Document{URL: p.URL, MediaType: p.MediaType, Body: p.Source, Policies: p.ResponsePolicies})
		}
		if err != nil {
			if len(t.network) == 0 && r.URL != "" {
				t.network = append(t.network, client.RequestInfo{URL: client.DisplayURL(r.URL), Kind: "Document", Error: err.Error()})
			}
			if t.candidate != nil {
				t.candidate.close()
				t.candidate = nil
			}
			t.first = frame{}
			return f, err
		}
		if t.first.h.Type == "reuse" {
			// Navigation committed. Keep the old geometry and node mapping, but
			// replace the worker, listeners and diagnostics as a single unit.
			old, fresh := t.current, t.candidate
			old.leave()
			old.scripts, fresh.scripts = fresh.scripts, nil
			old.scripts.SetReporter(old.note)
			old.console, old.declared, old.edited = fresh.console, fresh.declared, false
			old.restart = true
			scriptTiming = t.first.h.Timing
			fresh.close()
			t.candidate, t.first = nil, frame{}
		}
		reusedReload = action == "reload" && t.candidate == nil && r.Format == ""
		if action == "reload" && r.Native && r.Initial && r.Type == "layout" {
			var source []byte
			if previous != nil && previous.MediaType == "text/html" && !previous.FromForm {
				source = previous.Source
			}
			reloadLayout = t.reloadResult(reusedReload, source)
		}
		if t.candidate != nil {
			if leaving != nil {
				t.layouts.charge(0)
				t.layouts.save(ctx, t.current, leaving)
				t.current = nil
			}
			t.retire()
			t.current, t.candidate = t.candidate, nil
			f, t.first = t.first, frame{}
		}
		if t.control != nil && r.ShareSource && r.Native && r.Initial &&
			r.Format == "" && r.Submission == nil && t.current != nil && t.current.disableJavaScript &&
			(action == "load" || action == "follow" || action == "reload") {
			t.session.ShareSource(&t.layouts.pool.sources, t.current.layoutKey)
		}
		formats := t.session.Page().Formats()
		t.alternate = r.Format != "" && len(formats) > 0 && r.Format != formats[0]
		t.selectedFormat, t.preferredFormat = selected, preferred
		t.generation = r.Generation
	}
	page := t.session.Page()
	if t.current == nil {
		return f, errors.New("renderer unavailable, reload the page")
	}
	if f.h.Type == "" {
		// A matching reload, fragment navigation or relayout keeps the renderer.
		var err error
		target := page.URL
		if t.alternate {
			target = t.current.origin
		}
		t.current.onConsole = t.onConsole
		f, _, err = t.current.call(ctx, r, &content.Document{URL: target}, nil)
		t.current.onConsole = nil
		if err != nil {
			t.retire()
			return frame{}, err
		}
	}
	if f.h.Type == "error" {
		return f, nil
	}
	if f.h.Type == "rgba" {
		t.current.layout = 0
	}
	if f.h.Type == "layout" {
		if scriptTiming != nil && f.h.Timing != nil {
			f.h.Timing.Parse = scriptTiming.Parse
		}
		if reloadLayout == "hit" && f.h.Timing != nil && f.h.Timing.Layout != 0 {
			reloadLayout = "document reused, layout rebuilt"
		}
		if f.h.ReloadLayout == sharedHit && r.Initial {
			reloadLayout = f.h.ReloadLayout
		}
		f.h.ReloadLayout = reloadLayout
		// Only the supervisor negotiates scheduling with the UI.
		if r.Scheduling == ipc.ConcurrentTiles {
			f.h.Scheduling = ipc.ConcurrentTiles
			f.h.Prefetch = tilequeue.Prefetch(r.Viewport, *f.h.Grid)
		}
		f.h.TileControls = true
		// Translate the child-local reuse hint only for the live previous layout.
		if f.h.ReuseDocumentFrom != 0 && f.h.ReuseDocumentFrom == t.current.layout {
			f.h.ReuseDocumentFrom = t.layout
		} else {
			f.h.ReuseDocumentFrom = 0
		}
		// Give the new navigation its own ID even if the child kept its
		// display list. Only that exact list can supply the previous pixels.
		if reusedReload && f.h.LayoutID == t.current.layout {
			f.h.ReuseDocumentFrom = t.layout
		}
		if reusedReload || f.h.LayoutID != t.current.layout {
			t.layout++
			t.current.layout = f.h.LayoutID
		}
		f.h.LayoutID = t.layout
	}
	f.h.JavaScriptDisabled = t.current.disableJavaScript
	f.h.URL = page.URL.String()
	// Only the supervisor can vouch for the document's connection.
	f.h.Certificate = nil
	if page.URL.Scheme == "https" && !client.LocalDestination(page.URL) {
		f.h.Certificate = page.Certificate
	}
	f.h.Title = page.Title
	f.h.Formats = page.Formats()
	f.h.SelectedFormat, f.h.PreferredFormat = t.selectedFormat, t.preferredFormat
	f.h.Feed, f.h.FeedURL = nil, page.Alternates["RSS"]
	if r.Initial {
		f.h.Feed = page.Feed
	}
	f.h.FromForm = page.FromForm
	f.h.Back, f.h.Forward = t.session.CanGoBack(), t.session.CanGoForward()
	if f.h.Timing != nil && !t.restored {
		f.h.Timing.Fetch = page.FetchTime
	}
	if !r.PixelsOnly || r.Type == "layout" {
		for i, form := range f.h.Forms {
			u, err := url.Parse(form.Action)
			if err != nil || !page.FormActions.Allows(page.URL, u) {
				f.h.Forms[i].Blocked = true
			}
		}
		t.controls = &forms.Document{Forms: f.h.Forms, Controls: f.h.Controls}
	}
	return f, nil
}

func (t *tab) handle(ctx context.Context, r ipc.Request, w *ipc.Writer) (frame, error) {
	h := ipc.Event{RequestID: r.RequestID, Type: r.Type}
	var payload any
	if (r.Type == "clearData" || r.Type == "clearCache") && t.control != nil {
		t.layouts.pool.sources.Clear()
		t.layouts.pool.clearDisplays()
		if t.assets != nil {
			t.assets.Clear()
		}
	}
	switch r.Type {
	case "snapshotChunk", "snapshotStart", "snapshotFinish":
		data, err := t.client.Comparison(r.Type, r.Action, r.Snapshot, t.session.Page() == nil)
		h.Bytes = len(data)
		return frame{h, data}, err
	case "clearData":
		media.BindImages(t.workers.decoder(), nil)
		t.clearSnapshots()
		t.client.SetCache(false, false)
		client.ClearFontCache(os.Getenv("ELSE_FONT_CACHE"))
		client.ClearScriptCache(os.Getenv("ELSE_SCRIPT_CACHE"))
		t.client.SetCookies(false, nil)
		t.session.ClearHistory()
		t.network = nil
	case "clearCookies":
		t.clearSnapshots()
		t.client.SetCookies(false, nil)
	case "clearCache":
		t.clearSnapshots()
		t.client.SetCache(false, false)
		client.ClearFontCache(os.Getenv("ELSE_FONT_CACHE"))
		client.ClearScriptCache(os.Getenv("ELSE_SCRIPT_CACHE"))
	case "rendererFailure":
		payload = t.failure.Load()
	case "sessionCookies":
		if r.RemoveCookie != nil {
			t.clearSnapshots()
			t.client.RemoveSessionCookie(*r.RemoveCookie)
		}
		payload = t.client.SessionCookieInfo()
	case "media":
		report := media.DecoderReport(t.workers.decoder())
		if c := t.current; c != nil {
			report += fmt.Sprintf("\nVideo previews · this page\n%d loaded from %d eligible videos\n%d decoder calls, %d failed", c.videoLoaded, c.videoTargets, c.videoCalls, c.videoCalls-c.videoDecoded)
		}
		payload = ipc.SourceView{Text: report, MediaReady: media.DecoderReady(t.workers.decoder()), Spans: []ipc.SourceSpan{}}
	case "defaultDenyRules":
		payload = policy.AdditionalRules()
	case "network":
		if r.Generation != t.networkGeneration {
			return frame{}, errors.New("stale network inspection")
		}
		payload = t.network
		if t.network == nil {
			payload = []client.RequestInfo{}
		}
	case "console":
		if t.current == nil || r.Generation != t.generation {
			return frame{}, errors.New("stale console inspection")
		}
		payload = consoleView(t.current.console)
	case "tileStats":
		h.Stats = &t.stats
	case "rss":
		// Refresh through the usual link policy and HTTP cache. A background
		// reader needs neither a retained renderer nor browsing history.
		defer func() {
			if t.candidate != nil {
				t.candidate.close()
				t.candidate = nil
			}
			t.first, t.request = frame{}, ipc.Request{}
			t.session.ClearHistory()
			t.discardLaunches()
		}()
		if err := t.navigate(ctx, r, "follow", w); err != nil {
			return frame{}, err
		}
		h.Feed = t.session.Page().Feed
	case "layout", "load", "follow", "back", "forward", "reload":
		return t.render(ctx, r, w)
	case "imagePixels", "images", "typography", "digest", "dom", "boxes", "styles", "source", "tile", "frame":
		if (r.Type == "tile" || r.Type == "frame" || r.Type == "imagePixels") && (t.current == nil || t.current.layout == 0 || r.LayoutID != t.layout) {
			return frame{h: ipc.Event{Type: "error", Code: "staleLayout", RequestID: r.RequestID, Text: "layout is no longer available"}}, nil
		}
		if t.current == nil || r.Type != "tile" && r.Generation != t.generation {
			return frame{}, errors.New("stale inspection")
		}
		if r.Type == "tile" {
			if _, _, err := t.current.tileBounds(r); err != nil {
				return frame{}, err
			}
		}
		if r.Type == "frame" {
			t.client.OnRequest = func(info client.RequestInfo) { t.network = append(t.network, info) }
			defer func() { t.client.OnRequest = nil }()
		}
		f, _, err := t.current.call(ctx, r, nil, nil)
		if err != nil {
			t.retire()
			return frame{}, err
		}
		if f.h.Type == "frame" {
			if f.h.LayoutID != t.current.layout {
				t.layout++
				t.current.layout = f.h.LayoutID
			}
			f.h.LayoutID = t.layout
		}
		if f.h.Type == "tile" {
			f.h.LayoutID = t.layout
			t.stats.Painted++
			// The serial pipe reserves one validated tile payload at a time.
			t.stats.PeakReservedBytes = max(t.stats.PeakReservedBytes, len(f.data))
		}
		return f, nil
	default:
		return frame{}, errors.New("unsupported command")
	}
	if payload == nil {
		return frame{h: h}, nil
	}
	data, err := json.Marshal(payload)
	h.Bytes = len(data)
	return frame{h, data}, err
}

// Serve keeps navigation and document updates serial. Only negotiated tiles
// for the current layout may share the private renderer pipe.
func Serve(lifetime context.Context, in io.Reader, out io.Writer, command func() (*exec.Cmd, error)) error {
	return (&tab{command: command}).serve(lifetime, in, out)
}

func (t *tab) serve(lifetime context.Context, in io.Reader, out io.Writer) error {
	t.client = client.New()
	defer t.client.CloseIdleConnections()
	t.client.ImageAccept = media.ImageAccept()
	t.session = session.NewRemote(t.client, t.prepare)
	defer t.retire()
	defer t.layouts.clear()
	// Start the sandbox handshake and the shared network rule index before
	// the first navigation. The request still decides whether to apply it.
	if t.control == nil {
		t.warmRenderers(lifetime, initialRenderers)
	} else {
		// Warm only the first document. Do not keep a spare per open tab.
		t.warmRenderers(lifetime, 1)
	}
	go policy.WarmNetworkRules()
	defer t.discardLaunches()
	reader, writer := ipc.NewReader(in), ipc.NewWriter(out)
	var tiles chan ipc.Request
	var done chan error
	concurrent := false
	var width, scale int
	drain := func() error {
		if tiles == nil {
			return nil
		}
		close(tiles)
		tiles = nil
		err := <-done
		if t.current == nil {
			concurrent = false
		}
		return err
	}
	defer drain()
	for lifetime.Err() == nil && reader.Next() {
		var r ipc.Request
		err := reader.Decode(&r)
		if err == nil {
			err = reader.BeginUpload(r.Submission)
		}
		if err == nil && r.Submission == nil && (r.Type == "cancel" || r.Type == "prioritize" || concurrent && r.Type == "tile") {
			if tiles == nil {
				if r.Type != "tile" {
					continue
				}
				tiles = make(chan ipc.Request)
				done = make(chan error, 1)
				go func(input <-chan ipc.Request) {
					err := t.paintTiles(lifetime, input, writer)
					done <- err
					if err != nil {
						if closer, ok := in.(io.Closer); ok {
							closer.Close()
						}
					}
				}(tiles)
			}
			select {
			case tiles <- r:
				continue
			case err := <-done:
				tiles = nil
				return err
			}
		}
		// Apply the same default as render before deciding whether this
		// request supersedes outstanding tiles.
		if r.Type == "layout" && r.Zoom == 0 {
			r.Zoom = 1
		}
		if tiles != nil && err == nil && r.Type == "layout" && r.RequestID > 0 && r.ValidViewport() && (r.Width != width || r.Scale != scale) {
			select {
			case tiles <- ipc.Request{Type: "resize"}:
			case err := <-done:
				tiles = nil
				return err
			}
		}
		if e := drain(); e != nil {
			r.Submission.CloseUpload()
			return e
		}
		if err == nil && r.Type == "discard" {
			// This no-reply control follows the tile drain. A delayed command
			// must never retire the document that replaced its target.
			if t.control != nil && r.Generation == t.generation && t.current != nil {
				t.discardLaunches()
				t.retire()
				concurrent = false
				t.layouts.clear()
				t.session.DiscardDocument()
				t.alternate = false
				media.BindImages(t.workers.decoder(), nil)
				t.client.ClearDecodedImages()
				t.client.SetCache(false, false)
				t.client.CloseIdleConnections()
				t.network = nil
			}
			r.Submission.CloseUpload()
			continue
		}
		if err == nil && r.Type == "trim" {
			t.discardLaunches()
			if t.current != nil {
				if err := t.current.sendTile("trim", ipc.Request{}); err != nil {
					// An exited renderer must not take the tab's history with it.
					t.retire()
					concurrent = false
				}
			}
			t.client.ClearDecodedImages()
			t.clearSnapshots()
			r.Submission.CloseUpload()
			continue
		}
		var f frame
		var before client.CookieSnapshot
		if err == nil {
			if r.Native && r.Cookies && r.ScopedCookies {
				before = t.client.ScopeCookies(func(origin string) ([]client.StoredCookie, error) {
					// Only file uploads occupy the pipe and need cookies up front.
					// Other forms can look up each redirect's own origin.
					if r.Submission != nil && r.Submission.Stream != nil {
						return r.StoredCookies, nil
					}
					return lookupCookies(reader, writer, r.RequestID, origin)
				})
			} else if r.Native && r.Cookies {
				before = t.client.SyncCookies(r.StoredCookies)
			}
			var parent context.Context
			var stop context.CancelFunc
			if t.control == nil {
				parent, stop = signal.NotifyContext(lifetime, os.Interrupt)
			} else {
				parent, stop = t.control.begin(lifetime, r.OperationID)
			}
			ctx, cancel := context.WithTimeout(parent, client.NavigationTimeout(r.Submission))
			if err = ctx.Err(); err == nil {
				f, err = t.handle(ctx, r, writer)
			}
			r.Submission.CloseUpload()
			cancel()
			stop()
		}
		if lifetime.Err() != nil {
			return lifetime.Err()
		}
		var offer client.DownloadOffer
		if err == client.ErrDownloaded {
			f = frame{h: ipc.Event{Type: "downloaded", RequestID: r.RequestID}}
		} else if errors.As(err, &offer) {
			f = frame{h: offer.Event(r.RequestID)}
		} else if err != nil {
			f = frame{h: ipc.Event{Type: "error", RequestID: r.RequestID, Text: err.Error()}}
		}
		f.h.RendererStartup, t.startup = t.startup, nil
		f.h.LibraryStats = t.client.TakeLibraryStats()
		if before != nil {
			f.h.CookieChanges = t.client.CookieChanges(before)
			if r.ScopedCookies {
				var current *url.URL
				if page := t.session.Page(); page != nil {
					current = page.URL
				}
				t.client.FinishCookies(current)
			}
		}
		if f.h.Type == "layout" {
			if t.control != nil && t.current != nil {
				f.h.LayoutBytes = t.current.layoutBytes(len(t.session.Page().Source), t.current.memoryBytes)
				f.h.LayoutBudget = layoutBudget
				t.layouts.charge(f.h.LayoutBytes)
			}
			concurrent = f.h.Scheduling == ipc.ConcurrentTiles
			width, scale = r.Width, r.Scale
		} else if t.current == nil || t.current.layout == 0 {
			concurrent = false
		}
		if err := writer.Write(f.h, f.data); err != nil {
			return err
		}
		// Refill only after publishing a new document, never on a tile,
		// history restore or resize. Trim leaves the pool empty until then.
		if t.control == nil && (f.h.Type == "layout" || f.h.Type == "rgba") && t.current != nil && t.current.serial == 1 {
			t.warmRenderers(lifetime, 1)
		}
	}
	if err := drain(); err != nil {
		return err
	}
	return reader.Err()
}

func lookupCookies(reader *ipc.Reader, writer *ipc.Writer, id int64, origin string) ([]client.StoredCookie, error) {
	if err := writer.Write(ipc.Event{Type: "cookieQuery", RequestID: id, URL: origin}, nil); err != nil {
		return nil, err
	}
	var reply ipc.Request
	if !reader.Next() || reader.Decode(&reply) != nil || reply.Type != "cookieReply" ||
		reply.RequestID != id || reply.URL != origin || len(reply.StoredCookies) > client.MaxStoredCookies {
		return nil, errors.New("invalid cookie reply")
	}
	return reply.StoredCookies, nil
}
