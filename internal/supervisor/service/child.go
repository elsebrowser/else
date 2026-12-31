// Package service owns trusted navigation, storage and one restricted
// renderer per live top-level document. Swift retains the outer pipe protocol.
package service

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"io"
	"math"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/elsebrowser/else/internal/browser/session"
	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/ipc"
	"github.com/elsebrowser/else/internal/lib/memo"
	"github.com/elsebrowser/else/internal/lib/policy/csp"
	"github.com/elsebrowser/else/internal/lib/weburl"
	"github.com/elsebrowser/else/internal/lib/worker"
	"github.com/elsebrowser/else/internal/network/client"
	"github.com/elsebrowser/else/internal/render/media"
	"github.com/elsebrowser/else/internal/script/protocol"
	"github.com/elsebrowser/else/internal/script/runner"
	"github.com/elsebrowser/else/internal/supervisor/rendererpipe"
	"golang.org/x/net/idna"
)

//go:embed renderer.sb
var profile string

// RestrictedRenderer also lets integration tests launch the signed bundle's
// renderer from the Go test process under the production policy.
func RestrictedRenderer(path string) (*exec.Cmd, error) {
	return sandboxCommand(context.Background(), path, "-renderer")
}

func sandboxCommand(ctx context.Context, path string, args ...string) (*exec.Cmd, error) {
	path, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	opts := []string{"-D", "RENDERER=" + path, "-p", profile, path}
	return exec.CommandContext(ctx, "/usr/bin/sandbox-exec", append(opts, args...)...), nil
}

type child struct {
	display            *displayBind
	workers            *dependencies
	reuseFrom          *client.Resources // only during a fresh reload bind
	restart            bool              // attach a fresh script session to a clean renderer
	hints              memo.Hints
	layoutKey          session.LayoutKey
	view               ipc.View
	invalidated        string
	userCSS            []string
	disableJavaScript  bool
	scriptRestrictions content.ScriptRestrictions
	trustedFontsOnly   bool // fixed for the lifetime of this document
	// nil before scripting or after a failed launch. An empty map means
	// scripts ran on a document with no declared subresources.
	declared                  map[rendererpipe.Check]bool
	resources                 *client.Resources
	scripts                   *runner.Session // the page's, while it is shown
	pendingResources          bool
	edited                    bool // an event has changed the page
	console                   []consoleLine
	onConsole                 func(ipc.SourceView)
	memoryBytes               uint64
	remaining                 int64
	requests                  int
	pixels                    int
	videoTargets, videoLoaded int
	videoCalls, videoDecoded  int

	remote                  *worker.Pipes
	cmd                     *exec.Cmd
	pipe                    rendererpipe.Pipe
	origin                  *url.URL
	serial                  uint64
	layout                  int64
	canvas, fixed, backdrop image.Rectangle
	scale                   int
	factor                  float64
	width                   int // viewport width in display pixels for native decodes
	cssWidth, top, viewport int
	density                 float64
}

// Keep the user-facing error unchanged. Bug reports use only fixed reasons
// and protocol numbers, never arbitrary strings sent by a failed worker.
type handshakeError struct {
	reason, version string
}

func (e *handshakeError) Error() string { return "restricted renderer failed startup checks" }

func failedHandshake(ctxErr, readErr error, m rendererpipe.Message) *handshakeError {
	switch {
	case ctxErr == context.DeadlineExceeded:
		return &handshakeError{reason: "timeout"}
	case ctxErr == context.Canceled:
		return &handshakeError{reason: "cancelled"}
	case readErr == io.EOF || readErr == io.ErrUnexpectedEOF:
		return &handshakeError{reason: "unexpectedExit"}
	case readErr == nil && m.Serial == 0:
		if v, ok := strings.CutPrefix(m.Type, "renderer-v"); ok {
			if n, err := strconv.ParseUint(v, 10, 32); err == nil && strconv.FormatUint(n, 10) == v {
				return &handshakeError{reason: "versionMismatch", version: m.Type}
			}
		}
	}
	return &handshakeError{reason: "invalidHandshake"}
}

func (t *tab) start(ctx context.Context, cmd *exec.Cmd, origin *url.URL) (*child, error) {
	diagnose := os.Getenv("ELSE_TEST_STARTUP") == "1"
	if diagnose && cmd != nil {
		cmd.Stderr = os.Stderr
	}
	c := &child{workers: t.workers, cmd: cmd, origin: origin}
	if cmd == nil {
		open := t.workers.launch()
		if open == nil {
			return nil, errors.New("missing renderer launcher")
		}
		pipes, err := open(worker.Renderer)
		if err != nil {
			return nil, err
		}
		if pipes.Diagnostics != nil {
			go t.collectFailure(pipes.Diagnostics)
		}
		c.remote = pipes
		c.pipe = rendererpipe.Pipe{In: pipes.Out, Out: pipes.In}
	} else {
		cmd.Env = []string{}
		cmd.Dir = "/"
		in, err := cmd.StdinPipe()
		if err != nil {
			return nil, err
		}
		out, err := cmd.StdoutPipe()
		if err != nil {
			in.Close()
			return nil, err
		}
		if err = cmd.Start(); err != nil {
			if diagnose {
				fmt.Fprintln(os.Stderr, "launch renderer:", err)
			}
			return nil, err
		}
		c.pipe = rendererpipe.Pipe{In: out, Out: in}
	}
	startup, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	stop := context.AfterFunc(startup, c.kill)
	m, _, err := c.pipe.Receive(256, 0)
	if !stop() || err != nil || m.Type != rendererpipe.Version || m.Serial != 0 {
		failure := failedHandshake(startup.Err(), err, m)
		c.close()
		if diagnose && cmd != nil {
			fmt.Fprintf(os.Stderr, "renderer handshake: pid=%d read=%v deadline=%v exit=%v\n", cmd.Process.Pid, err, startup.Err(), cmd.ProcessState)
		}
		return nil, failure
	}
	return c, nil
}

func (c *child) kill() {
	if c.remote != nil {
		c.remote.Close()
		return
	}
	_ = c.cmd.Process.Kill()
}

// consoleLine is a message for the page's developer.
type consoleLine struct {
	at time.Time
	protocol.Note
}

func (c *child) note(n protocol.Note) {
	if len(c.console) < 2*protocol.MaxNotes {
		line := consoleLine{time.Now(), n}
		c.console = append(c.console, line)
		if c.onConsole != nil {
			c.onConsole(consoleView([]consoleLine{line}))
		}
	}
}

// consoleView is what the page's scripts have said, a message to a line.
func consoleView(lines []consoleLine) ipc.SourceView {
	view := ipc.SourceView{Spans: []ipc.SourceSpan{}}
	var b strings.Builder
	at := 0
	for _, line := range lines {
		text := line.at.Format("15:04:05.000") + "  " + line.Level + "  " + line.Text + "\n"
		n := len(utf16.Encode([]rune(text)))
		if kind := map[string]string{"error": "value", "warn": "attribute", "debug": "comment"}[line.Level]; kind != "" {
			view.Spans = append(view.Spans, ipc.SourceSpan{Start: at, Length: n, Kind: kind})
		}
		at += n
		b.WriteString(text)
	}
	view.Text = b.String()
	return view
}

// leave ends the scripts of a page that is no longer shown.
func (c *child) leave() {
	if c.scripts != nil {
		c.scripts.Close()
		c.scripts = nil
	}
}

func (c *child) close() {
	c.leave()
	if c.resources != nil {
		c.resources.Close()
	}
	c.kill()
	if c.remote != nil {
		return
	}
	_ = c.pipe.Out.(io.Closer).Close()
	_ = c.cmd.Wait()
}

type frame struct {
	h    ipc.Event
	data []byte
}

var errProtocol = errors.New("invalid renderer response")

// Decide after redirects, using the supervisor's document URL. Only the
// effective boolean crosses the boundary into a website renderer.
func scriptsDisabled(r ipc.Request, u *url.URL) bool {
	if r.Native && len(r.JavaScriptSites) > 0 && u != nil && (u.Scheme == "https" || weburl.LocalHTTP(u)) {
		host := strings.ToLower(u.Hostname())
		// Foundation stores international hostnames as ASCII in site settings.
		if ascii, err := idna.Lookup.ToASCII(host); err == nil {
			host = ascii
		}
		host = strings.TrimSuffix(host, ".")
		if allowed, ok := r.JavaScriptSites[host]; ok {
			return !allowed
		}
	}
	return r.DisableJavaScript
}

func userStyles(r ipc.Request, u *url.URL) []string {
	if len(r.WebStyles) == 0 || u == nil || (u.Scheme != "https" && !weburl.LocalHTTP(u)) || (r.Format != "" && r.Format != "HTML") {
		return nil
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	var styles []string
	for _, key := range []string{"", host, host + path} {
		if css := r.WebStyles[key]; css != "" {
			styles = append(styles, css)
		}
	}
	return styles
}

// Keep the first reason the original layout ceased to be reusable.
func (c *child) invalidateView(reason string) {
	if c.view.Width != 0 {
		c.invalidated = reason
		c.view = ipc.View{}
	}
}

func (c *child) call(ctx context.Context, r ipc.Request, doc *content.Document, resources *client.Resources) (frame, rendererpipe.Message, error) {
	c.serial++
	serial := c.serial
	if serial == 1 {
		c.view = r.View()
		c.trustedFontsOnly = r.TrustedFontsOnly
		c.scriptRestrictions = r.ScriptRestrictions
		c.disableJavaScript = r.DisableJavaScript
		if doc != nil {
			c.disableJavaScript = scriptsDisabled(r, doc.URL)
		}
	} else if r.Type == "layout" || r.Type == "load" {
		view := r.View()
		// In-page viewport updates omit the navigation cookie policy.
		// A new visit still has to match the original policy at lookup.
		if !r.Initial {
			view.Cookies = c.view.Cookies
		}
		if view != c.view {
			c.invalidateView("view changed")
		}
	}
	// The authority to run scripts exists for one initial HTML bind only.
	scripts := serial == 1 && doc != nil && doc.MediaType == "text/html" && r.Format != "MD" &&
		doc.URL != nil && (doc.URL.Scheme == "https" || weburl.LocalHTTP(doc.URL)) && c.workers.launch() != nil && !c.disableJavaScript
	// Never forward navigation state, cookie choices or submitted fields.
	action := r.Action
	var readerCSS *string
	var userCSS []string
	var rss *ipc.RSSPage
	var settings *ipc.Settings
	var history, favourites *ipc.LibraryPage
	if serial == 1 && doc != nil && doc.URL != nil {
		if doc.MediaType == "text/html" {
			userCSS = userStyles(r, doc.URL)
			c.userCSS = userCSS
		}
		if (content.FeedType(doc.MediaType) || doc.MediaType == "text/markdown" || r.Format == "MD") && doc.URL.Scheme != "else" && r.Format != "TXT" {
			readerCSS = r.ReaderCSS
		}
		switch doc.URL.String() {
		case "else:rss":
			rss = r.RSS
		case "else:settings":
			settings = r.Settings
		case "else:history":
			history = r.History
		case "else:favourites":
			favourites = r.Favourites
		}
	}
	updateStyles := serial > 1 && r.UpdateStyles && doc != nil && (r.Type == "layout" || r.Type == "load")
	if updateStyles {
		userCSS = userStyles(r, doc.URL)
		c.userCSS = userCSS
	}
	// Only send the effective preference, never a previous site's name.
	if c.origin != nil && r.CookiePause != "" && strings.EqualFold(r.CookiePause, c.origin.Hostname()) {
		r.CookieOptOut = false
	}
	r = ipc.Request{
		ReaderAI: r.ReaderAI && doc != nil && doc.Search != nil, ReaderCSS: readerCSS, UserCSS: userCSS, UpdateStyles: updateStyles,
		CookieOptOut:       r.CookieOptOut,
		DisableJavaScript:  c.disableJavaScript,
		ScriptRestrictions: c.scriptRestrictions,
		TrustedFontsOnly:   c.trustedFontsOnly, RSS: rss, Settings: settings, Favourites: favourites, History: history, TraceAPIs: r.TraceAPIs, LogResponses: r.LogResponses,
		Staged: r.Staged, PreviewVideos: r.PreviewVideos, DisableDomainBlocking: r.DisableDomainBlocking,
		DisableCrossSiteBlocking: r.DisableCrossSiteBlocking,
		Format:                   r.Format, Scrolled: r.Scrolled,
		Type: r.Type, RequestID: r.RequestID, Generation: r.Generation, Native: r.Native,
		Formatted: r.Formatted, Node: r.Node, Initial: r.Initial, PixelsOnly: r.PixelsOnly,
		Top: r.Top, Viewport: r.Viewport, Width: r.Width, Scale: r.Scale, Zoom: r.Zoom,
		Geometry: r.Geometry, BackdropLayers: r.BackdropLayers, FixedLayers: r.FixedLayers, StickyLayers: r.StickyLayers, StickyBands: r.StickyBands, Layer: r.Layer,
		TileSize: r.TileSize, Column: r.Column, Row: r.Row,
		Motion: r.Motion, ReducedMotion: r.ReducedMotion, Time: r.Time, Pointer: r.Pointer, Keys: r.Keys, Uses: r.Uses,
	}

	if r.Type == "frame" || r.Type == "imagePixels" {
		r.LayoutID = c.layout
	}
	var css, pixels image.Rectangle
	if r.Type == "tile" {
		r.LayoutID = c.layout
		var err error
		css, pixels, err = c.tileBounds(r)
		if err != nil {
			return frame{}, rendererpipe.Message{}, err
		}
	}
	m := rendererpipe.Message{Type: "render", Request: &r, Serial: serial}
	m.Reuse, c.restart = c.restart, false
	var body []byte
	if doc != nil {
		if !sameDocument(c.origin, doc.URL) {
			return frame{}, m, errProtocol
		}
		m.URL = doc.URL.String()
		if serial != 1 {
			// A restored renderer may follow a different origin. New
			// documents already bound the image worker before launch.
			media.BindImages(c.workers.decoder(), c.origin)
		} else {
			m.Type = "bind"
			m.Formats = media.SupervisedFormats(c.workers.decoder())
			m.Hints = c.hints
			c.resources = resources
			c.remaining = client.MaxResourceBytes
			c.pixels = rendererPixels
			m.Media = doc.MediaType
			m.Search = doc.Search
			if resources != nil {
				r.ChallengeHosts = resources.ChallengeHosts
				resources.Policies = csp.Parse(doc.Policies)
				m.Policies = doc.Policies
			}
			if scripts {
				if why := resources.Policies.Blocked(); why != "" {
					scripts = false
					c.note(protocol.Note{Level: "error", Text: "No scripts are run: " + why})
				} else {
					m.Navigation = doc.Navigation
					switch action {
					case "reload":
						m.Navigation.Type = "reload"
					case "back", "forward":
						m.Navigation.Type = "back_forward"
					}
					m.Cookies = resources.CookiesEnabled()
					m.ScriptAgent = resources.UserAgent()
				}
			}
			body = doc.Body
		}
	}
	d := c.display
	if d != nil {
		bind := r
		bind.Generation, bind.RequestID, bind.Top = 0, 0, 0
		d.add(bind, m.Formats, m.ScriptAgent, m.Cookies)
		m.Display = true
	}
	var saved []byte
	stop := context.AfterFunc(ctx, c.kill)
	defer stop()
	if err := c.pipe.Send(m, body); err != nil {
		return frame{}, m, err
	}
	// Only the UI can change the viewport. Reuse this document's original
	// request, byte and pixel budgets for any new image candidates.
	refreshImages := c.pendingResources && r.Type == "layout" && r.Native && r.Staged && r.FixedLayers
	if doc != nil && (r.Type == "layout" || r.Type == "load") {
		density := float64(r.Scale) * r.Zoom
		refreshImages = refreshImages || c.cssWidth != 0 && (c.cssWidth != r.Width || c.density != density ||
			r.Type == "layout" && r.Staged && r.FixedLayers && (c.top != r.Top || c.viewport != r.Viewport))
		c.top, c.viewport = r.Top, r.Viewport
		c.cssWidth, c.density = r.Width, density
		c.width = int(math.Ceil(float64(r.Width) * density))
	}
	// Only an explicit preview pass may request movies after binding.
	allowVideo := r.Type == "layout" && r.Native && r.Staged && r.FixedLayers && r.PreviewVideos && !r.Initial
	var videoCtx context.Context
	var warm worker.Launcher
	var warmModules bool
	var told, prefetched, startup, preloaded, offered bool
	first := true
	checks := 0
	for {
		maxBody := 0
		switch r.Type {
		case "load":
			maxBody = 128 << 20
		case "layout":
			maxBody = 64 << 20
		case "imagePixels":
			maxBody = 4 * content.MaxImagePixels
		case "tile":
			maxBody = pixels.Dx() * pixels.Dy() * 4
		default:
			maxBody = 16 << 20
		}
		reply, data, err := c.pipe.Receive(rendererpipe.MaxHeader, maxBody)
		if err != nil {
			return frame{}, m, fmt.Errorf("renderer stopped: %w", err)
		}
		if err := ctx.Err(); err != nil {
			return frame{}, m, err
		}
		if reply.Serial != serial || reply.Request != nil {
			return frame{}, m, errProtocol
		}
		initial := first
		first = false
		// Built-in documents are self-contained. Never broker a worker or
		// resource request for them, including on later frames and relayouts.
		if c.origin != nil && c.origin.Scheme == "else" && reply.Type != "reply" {
			return frame{}, m, errProtocol
		}
		if reply.Type == "meta" {
			if !initial || serial != 1 || m.Media != "text/html" || resources == nil || len(data) != 0 {
				return frame{}, m, errProtocol
			}
			resources.Policies = append(resources.Policies, csp.Parse(reply.Policies)...)
			continue
		}
		if len(reply.Note) > protocol.MaxNote {
			return frame{}, m, errProtocol
		}
		if reply.Type == "reuse" {
			if !offered || c.scripts == nil || len(data) != 0 || reply.Event == nil ||
				reply.Event.Type != "reuse" || reply.Event.RequestID != r.RequestID || reply.Event.Timing == nil {
				return frame{}, m, errProtocol
			}
			return frame{h: *reply.Event}, reply, nil
		}
		// Only the immediate response to the fresh script snapshot may
		// accept the offer. Further resource requests require a new layout.
		offered = false
		if reply.Type == "styleLookup" || reply.Type == "displayLookup" {
			styles := reply.Type == "styleLookup"
			if d == nil || d.looked || styles && d.styling || len(data) != 0 {
				return frame{}, m, errProtocol
			}
			if c.invalidated != "" || c.declared != nil && !reply.ScriptClean {
				d.pool = nil
			}
			d.add(reply.ScriptClean)
			if err := c.pipe.Send(rendererpipe.Message{Type: "display", Serial: serial, Display: d.pool != nil}, d.lookup(styles)); err != nil {
				return frame{}, m, err
			}
			continue
		}
		if reply.Type == "displaySave" {
			if d == nil || !d.looked || d.offered || saved != nil || len(data) == 0 || len(data) > rendererpipe.MaxDisplay {
				return frame{}, m, errProtocol
			}
			if reply.StyleBytes < 0 || reply.StyleBytes >= len(data) || reply.StyleBytes > 0 && !d.styling {
				return frame{}, m, errProtocol
			}
			d.styleBytes = reply.StyleBytes
			saved = data
			continue
		}
		if reply.Type == "reply" {
			if reply.URL != "" || reply.Media != "" || reply.Event == nil || !valid(r, *reply.Event, len(data)) {
				return frame{}, m, errProtocol
			}
			if reply.Note != "" {
				c.note(protocol.Note{Level: "error", Text: protocol.Printable(reply.Note)})
			}
			h := reply.Event
			if h.Type == "layout" {
				c.memoryBytes = reply.MemoryBytes
			}
			h.ReloadLayout = ""
			if d != nil && d.offered && reply.Display && h.Type == "layout" {
				h.ReloadLayout = sharedHit
			}
			switch {
			case c.declared != nil && !reply.ScriptClean:
				c.invalidateView("JavaScript changed document")
			case h.ResourcesPending:
				c.invalidateView("pending resources")
			case reply.VideoTargets != 0:
				c.invalidateView("video previews")
			case reply.Note != "":
				c.invalidateView("renderer warning")
			}
			switch h.Type {
			case "layout":
				if reply.VideoLoaded < 0 || reply.VideoTargets < reply.VideoLoaded {
					return frame{}, m, errProtocol
				}
				if d != nil && len(saved) > 0 && c.invalidated == "" && ctx.Err() == nil {
					d.store(saved)
				}
				c.pendingResources = h.ResourcesPending
				c.videoTargets, c.videoLoaded = reply.VideoTargets, reply.VideoLoaded
				// Keep only the dimensions, never the document or form data.
				c.canvas = image.Rect(0, 0, r.Width, h.DocumentHeight)
				c.scale, c.factor = r.Scale, r.Zoom*float64(r.Scale)
				c.backdrop = image.Rectangle{}
				if h.Backdrop {
					c.backdrop = image.Rect(0, 0, r.Width, r.Viewport)
				}
				c.fixed = image.Rectangle{}
				if h.FixedLayer != nil {
					c.fixed = image.Rect(0, 0, r.Width, r.Viewport)
				}
			case "frame":
				// Pointer styling is reversible. A paint or geometry revision
				// does not by itself change the underlying document.
				if h.Motion.Wake != nil && !h.Motion.TransitionsOnly {
					c.invalidateView("animation")
				} else if len(r.Uses) > 0 || r.Pointer != nil && r.Pointer.Clicked {
					c.invalidateView("control interaction or click")
				}
				// A renderer cannot request arbitrary navigation or manufacture a click.
				if dest := h.Motion.OpenTab; dest != "" && (r.Pointer == nil || !r.Pointer.Clicked || !weburl.AllowedTab(dest)) {
					return frame{}, m, errProtocol
				}
				if !within(h.Motion.Changed, c.canvas) || !within(h.Motion.Fixed, c.fixed) {
					return frame{}, m, errProtocol
				}
				h = &ipc.Event{Type: h.Type, RequestID: h.RequestID, LayoutID: h.LayoutID, Motion: h.Motion}
			case "tile":
				if h.Tile.CSS != css || h.Tile.Pixels != pixels {
					return frame{}, m, errProtocol
				}
			}
			return frame{*h, data}, reply, nil
		}
		if len(reply.Rules) != 0 || reply.Event != nil || c.resources == nil || len(reply.URL) > 64<<10 {
			return frame{}, m, errProtocol
		}
		if reply.Type == "warmScript" {
			if !scripts || warm != nil || len(data) != 0 {
				return frame{}, m, errProtocol
			}
			warmModules = reply.Modules
			var discard func()
			warm, discard = runner.Prewarm(c.workers.launch(), warmModules)
			defer discard()
			continue
		}
		if reply.Type == "script" {
			base := weburl.Resolve(c.origin, reply.URL)
			if !scripts || warm == nil || reply.Modules != warmModules || base == nil || reply.SourceBytes < 0 || reply.SourceBytes > min(int64(len(data)), client.MaxResourceBytes) {
				return frame{}, m, errProtocol
			}
			scripts = false
			declared, err := scriptAssets(reply.Assets)
			if err != nil {
				return frame{}, m, err
			}
			if reply.Note != "" {
				c.note(protocol.Note{Level: "error", Text: protocol.Printable(reply.Note)})
			}
			// An unavailable or failed worker leaves the renderer with the
			// original static page. Never retry with an unrestricted process.
			var delta []byte
			c.scripts, delta, _ = runner.Supervised(ctx, warm, c.resources, base, reply.SourceBytes, reply.Modules, data, c.note)
			if err := ctx.Err(); err != nil {
				return frame{}, m, err
			}
			if len(delta) != 0 {
				c.declared = declared
			}
			if c.scripts == nil || len(delta) == 0 || reply.Note != "" {
				c.invalidateView("JavaScript unavailable")
			} else if c.reuseFrom != nil {
				offered = c.reuseFrom.MatchesStartup(c.resources, doc.HistoryCookies)
			}
			if err := c.pipe.Send(rendererpipe.Message{Type: "snapshot", Serial: serial, Reuse: offered}, delta); err != nil {
				return frame{}, m, err
			}
			continue
		}
		if reply.Type == "event" {
			// What the reader does is told to the page once.
			if r.Type != "frame" || told {
				return frame{}, m, errProtocol
			}
			told = true
			var turn []byte
			if c.scripts != nil {
				var err error
				if turn, err = c.scripts.Turn(ctx, data); err != nil {
					c.scripts = nil
				}
			}
			if err := ctx.Err(); err != nil {
				return frame{}, m, err
			}
			c.edited = c.edited || len(turn) != 0
			if err := c.pipe.Send(rendererpipe.Message{Type: "snapshot", Serial: serial}, turn); err != nil {
				return frame{}, m, err
			}
			continue
		}
		if len(data) != 0 {
			return frame{}, m, errProtocol
		}
		// Scripts can add to a page after it was bound, within its budgets.
		added := c.edited && (r.Type == "frame" || r.Type == "layout" || r.Type == "load")
		if reply.Type == "prefetch" || reply.Type == "startup" || reply.Type == "preload" {
			sent := &prefetched
			if reply.Type == "startup" {
				sent = &startup
			} else if reply.Type == "preload" {
				if serial != 1 || prefetched || len(reply.Checks) == 2 && reply.Checks[0].Kind == reply.Checks[1].Kind {
					return frame{}, m, errProtocol
				}
				sent = &preloaded
			}
			if *sent || serial != 1 && (reply.Type == "startup" || !refreshImages && !added) {
				return frame{}, m, errProtocol
			}
			*sent = true
			defer c.resources.Wait() // Drain before changing callbacks or command context.
			if err := c.prefetch(ctx, reply, scripts); err != nil {
				return frame{}, m, err
			}
			continue
		}
		if reply.Type == "check" {
			// The top-level DOM and its direct frames each have a budget of nodes.
			checks += len(reply.Checks)
			if serial != 1 && !added || checks > 2*html.MaxNodes {
				return frame{}, m, errProtocol
			}
			res := rendererpipe.Message{Type: "checked", Serial: serial}
			for i, check := range reply.Checks {
				kind := client.ResourceKind(check.Kind)
				if len(check.URL) > 64<<10 || (kind != client.Image && kind != client.Frame) {
					return frame{}, m, errProtocol
				}
				if u, err := url.Parse(check.URL); err == nil && u.Host != "" && c.resources.Filter().Rule(u, c.origin, kind) != "" {
					res.Blocked |= 1 << i
				}
			}
			if d != nil {
				d.add(reply.Checks, res.Blocked)
			}
			if err := c.pipe.Send(res, nil); err != nil {
				return frame{}, m, err
			}
			continue
		}
		if reply.Type != "get" || c.requests >= client.MaxResourceRequests {
			return frame{}, m, errProtocol
		}
		c.requests++
		kind := client.ResourceKind(reply.Kind)
		loadCtx := ctx
		if kind == client.Video && allowVideo {
			if videoCtx == nil {
				var cancel context.CancelFunc
				videoCtx, cancel = context.WithTimeout(ctx, 5*time.Second)
				defer cancel()
			}
			loadCtx = videoCtx
		} else if serial == 1 || added {
			switch kind {
			case client.Script, client.Module:
				// Cross-origin classic scripts with integrity use Module for CORS.
				if !scripts {
					return frame{}, m, errProtocol
				}
			case client.Sheet, client.Image, client.Font, client.Frame, client.VideoSize, client.SharedImage:
			default:
				return frame{}, m, errProtocol
			}
		} else if !refreshImages || kind != client.Image && kind != client.SharedImage {
			return frame{}, m, errProtocol
		}
		res, payload := c.resource(loadCtx, reply, kind)
		if d != nil {
			if d.looked || res.URL == "" || kind == client.Frame {
				d.pool = nil
			}
			d.add(kind, reply.URL, res, sha256.Sum256(payload))
		}
		if err := c.pipe.Send(res, payload); err != nil {
			return frame{}, m, err
		}
	}
}

func within(areas []image.Rectangle, bounds image.Rectangle) bool {
	return !slices.ContainsFunc(areas, func(r image.Rectangle) bool { return r.Empty() || !r.In(bounds) })
}

// A process lock is stricter than same-origin. Only a fragment can change.
func sameDocument(a, b *url.URL) bool {
	if a == nil || b == nil {
		return false
	}
	x, y := *a, *b
	x.Fragment, x.RawFragment, y.Fragment, y.RawFragment = "", "", "", ""
	return x.String() == y.String()
}

func valid(r ipc.Request, h ipc.Event, n int) bool {
	if h.LayoutBytes != 0 || h.LayoutBudget != 0 || h.Exchange != nil || h.ConsoleLine != nil || h.RendererStartup != nil || h.ReloadLayout != "" || h.RequestID != r.RequestID || h.Bytes != n || h.CookieChanges != nil || h.TileControls || h.ResourcesPending && !(r.Type == "layout" && r.Native && r.FixedLayers && r.Staged && (r.Initial || !r.PreviewVideos)) || h.Scheduling != "" || h.Prefetch != nil {
		return false
	}
	if h.Backdrop && (!r.BackdropLayers || !r.FixedLayers || r.Viewport <= 0 || r.Viewport > 16384 || h.Type != "layout") {
		return false
	}
	if fg := h.FixedLayer; fg != nil {
		if !r.FixedLayers || r.Viewport <= 0 || r.Viewport > 16384 || h.Type != "layout" || fg.FixedLayer != nil || fg.CookieChanges != nil || fg.Grid == nil || fg.Layer != "fixed" || fg.DocumentHeight != r.Viewport || fg.DocumentWidth != r.Width || (n != 0 && (fg.Bytes < 8 || fg.Bytes > n-8)) {
			return false
		}
	}
	if len(h.Controls) > 512 || len(h.Forms) > 256 {
		return false
	}
	if h.Type == "error" {
		return n == 0
	}
	if h.Type == "rgba" || h.Type == "tile" {
		if h.Scale != r.Scale || h.Width <= 0 || h.Height <= 0 || h.Width > n/4 || n/4/h.Width != h.Height || n%(4*h.Width) != 0 {
			return false
		}
		if h.Type == "rgba" {
			return r.Type == "load" && h.Width == int(math.Round(float64(r.Width)*r.Zoom*float64(r.Scale)))
		}
		t := h.Tile
		return r.Type == "tile" && h.LayoutID == r.LayoutID && t != nil && h.Layer == r.Layer && t.Column == r.Column && t.Row == r.Row && t.TileSize == r.TileSize && h.Width <= 1024 && h.Height <= 1024 && t.Pixels.Min.X >= 0 && t.Pixels.Min.Y >= 0 && !t.Pixels.Empty() && t.Pixels.Dx() == h.Width && t.Pixels.Dy() == h.Height
	}
	if h.Type != r.Type {
		return false
	}
	if h.Type == "imagePixels" {
		return content.Fits(image.Pt(h.Width, h.Height), content.MaxImagePixels) && n == 4*h.Width*h.Height
	}
	if h.Type == "rss" {
		return n == 0 && h.Feed != nil
	}
	if h.Type == "frame" {
		return n == 0 && h.LayoutID > 0 && h.Motion != nil && len(h.Motion.Told) <= ipc.MaxTold && len(h.Motion.Changed) <= ipc.MaxChanged && len(h.Motion.Fixed) <= ipc.MaxChanged
	}
	if h.Type == "layout" {
		factor := r.Zoom * float64(r.Scale)
		if h.LayoutID <= 0 || h.Grid == nil || h.Background == nil || h.Zoom != r.Zoom || h.Scale != r.Scale || h.DocumentWidth != r.Width || h.DocumentHeight < 1 || h.DocumentHeight > math.MaxInt32 || h.Width != int(math.Round(float64(r.Width)*factor)) || h.Height != int(math.Round(float64(h.DocumentHeight)*factor)) {
			return false
		}
		if h.Geometry != r.Geometry || h.FixedLayers != r.FixedLayers ||
			*h.Grid != ipc.GridFor(image.Rect(0, 0, r.Width, h.DocumentHeight), factor) {
			return false
		}
		if fg := h.FixedLayer; fg != nil {
			if fg.Width != h.Width || fg.Height != int(math.Round(float64(r.Viewport)*factor)) ||
				*fg.Grid != ipc.GridFor(image.Rect(0, 0, r.Width, r.Viewport), factor) {
				return false
			}
			if len(fg.Bands) > 0 {
				if !r.StickyLayers || !r.StickyBands || fg.Sticky != nil {
					return false
				}
				var start, top int
				for _, b := range fg.Bands {
					if b.Height <= 0 || b.Top < top || b.Start < start || b.Top > r.Viewport-b.Height || b.Start > h.DocumentHeight-b.Height {
						return false
					}
					start, top = b.Start+b.Height, b.Top+b.Height
				}
			}
			if s := fg.Sticky; s != nil && (!r.StickyLayers || s.Start < 0 || s.End < s.Start ||
				s.End > h.DocumentHeight || s.Top < math.MinInt32 || s.Top > math.MaxInt32) {
				return false
			}
		}
		return h.Geometry == "" && n == 0 || h.Geometry == ipc.BinaryGeometry && n >= 12 && h.Runs == nil && h.Links == nil && h.Cursors == nil
	}
	return h.Type == "images" || h.Type == "typography" || h.Type == "digest" || h.Type == "dom" || h.Type == "boxes" || h.Type == "styles" || h.Type == "source"
}

// Warm the document cache through the same transfer pool as the direct
// engine. Undeclared assets need the separate LoadScriptAsset path.
func (c *child) prefetch(ctx context.Context, req rendererpipe.Message, scripts bool) error {
	var queue []client.Transfer
	for _, item := range req.Checks {
		kind := client.ResourceKind(item.Kind)
		allowed := kind == client.Image || kind == client.SharedImage || kind == client.Font && req.Serial <= 1
		if req.Type == "startup" {
			allowed = kind == client.Sheet || scripts && (kind == client.Script || kind == client.Module)
		}
		if len(item.URL) > 64<<10 || !allowed {
			return errProtocol
		}
		u, err := url.Parse(item.URL)
		if err != nil || c.declared != nil && !c.declared[rendererpipe.AssetKey(u, kind)] {
			continue
		}
		queue = append(queue, client.Transfer{URL: u, Kind: kind, Pixels: max(0, min(req.Pixels, c.pixels, content.MaxImagePixels))})
	}
	c.resources.StartBatch(ctx, queue)
	return nil
}

// Only bytes fetched through this document's resource loader can reach native
// decoders. The renderer supplies neither filesystem paths nor decoder input.
func (c *child) resource(ctx context.Context, req rendererpipe.Message, kind client.ResourceKind) (rendererpipe.Message, []byte) {
	empty := rendererpipe.Message{Type: "resource", Serial: req.Serial}
	u, err := url.Parse(req.URL)
	if err != nil || c.remaining <= 0 || ctx.Err() != nil {
		return empty, nil
	}
	var doc *content.Document
	limit := max(0, min(req.Pixels, content.MaxImagePixels, c.pixels))
	if req.AssetFrame != "" {
		doc = c.resources.LoadFrameAsset(ctx, req.AssetFrame, u, kind, limit)
	} else if c.declared != nil && !c.declared[rendererpipe.AssetKey(u, kind)] {
		doc = c.resources.LoadScriptAsset(ctx, u, kind, min(req.Pixels, content.MaxImagePixels))
	} else if kind == client.Image {
		doc = c.resources.LoadImage(ctx, u, min(req.Pixels, content.MaxImagePixels))
	} else {
		doc = c.resources.Load(ctx, u, kind)
	}
	if kind == client.SharedImage {
		kind = client.Image // now that it may be used
	}
	if doc == nil && (kind == client.Script || kind == client.Module) {
		empty.Note = c.resources.ScriptBlockReason(u, kind)
	}
	if doc == nil || int64(len(doc.Body)) > c.remaining {
		return empty, nil
	}
	if c.display != nil && doc.HistoryCookies != sha256.Sum256(nil) {
		c.display.pool = nil
	}
	c.remaining -= int64(len(doc.Body))
	res := empty
	res.URL, res.Media, res.Shared = doc.URL.String(), doc.MediaType, doc.Shared
	if kind == client.Frame {
		res.Policies = doc.Policies
	}
	if doc.Size.X > 0 {
		res.Width, res.Height = doc.Size.X, doc.Size.Y
		return res, nil
	}
	images := c.workers.decoder()
	var img image.Image
	switch {
	case kind == client.Video:
		c.videoCalls++
		img, err = media.Preview(ctx, c.workers.launch(), doc.Body)
		if err != nil {
			return empty, nil
		}
		limit = min(c.pixels, 640*360)
	case kind == client.Image && doc.MediaType == "image/gif":
		return res, doc.Body // Decode the first frame in the restricted renderer.
	case kind == client.Image && content.Raster(doc.MediaType) && images != nil:
		img = doc.DecodeWith(ctx, images, limit, c.width)
		if img == nil {
			return res, doc.Body // The renderer can still decode the original bytes.
		}
	case kind == client.Image && !content.Raster(doc.MediaType) && doc.MediaType != "image/svg+xml":
		// The fixed Accept header does not guarantee a working decoder.
		if images == nil {
			return empty, nil
		}
		img = doc.DecodeWith(ctx, images, limit, c.width)
		if img == nil {
			empty.DecodeFailed = true
			return empty, nil
		}
	default:
		return res, doc.Body
	}
	if img == nil {
		return empty, nil
	}
	size := content.Kept(img)
	if _, blank := img.(content.Blank); blank {
		res.Width, res.Height = size.X, size.Y
		return res, nil
	}
	if !content.Fits(size, limit) {
		return empty, nil
	}
	c.pixels -= size.X * size.Y
	res.Width, res.Height = size.X, size.Y
	if kind == client.Video {
		c.videoDecoded++
	}
	if s, ok := img.(content.Shrunk); ok {
		res.Natural, img = s.Size(), s.Pixels
	}
	if rgba, ok := img.(*image.RGBA); ok && rgba.Stride == 4*size.X && len(rgba.Pix) == 4*size.X*size.Y {
		return res, rgba.Pix
	}
	rgba := image.NewRGBA(image.Rectangle{Max: size})
	draw.Draw(rgba, rgba.Rect, img, img.Bounds().Min, draw.Src)
	return res, rgba.Pix
}

// No declaration overrides normal origin, CORS, filtering or budget checks.
// Only the renderer's initial pre-execution frame can supply this list.
func scriptAssets(items []rendererpipe.Check) (map[rendererpipe.Check]bool, error) {
	declared := make(map[rendererpipe.Check]bool, len(items))
	remaining := rendererpipe.MaxAssetBytes
	for _, item := range items {
		remaining -= len(item.URL)
		if remaining < 0 || len(item.URL) > 64<<10 || declared[item] {
			return nil, errProtocol
		}
		switch client.ResourceKind(item.Kind) {
		case client.Image, client.Frame, client.Sheet, client.Font, client.Video:
		default:
			return nil, errProtocol
		}
		u, err := url.Parse(item.URL)
		if err != nil || u.User != nil || u.Hostname() == "" || u.Fragment != "" || u.Scheme != "https" && !weburl.LocalHTTP(u) {
			return nil, errProtocol
		}
		declared[item] = true
	}
	return declared, nil
}

func (c *child) tileBounds(r ipc.Request) (css, pixels image.Rectangle, err error) {
	bounds := c.canvas
	switch r.Layer {
	case "":
	case "fixed":
		bounds = c.fixed
	case "backdrop":
		bounds = c.backdrop
	default:
		return css, pixels, errProtocol
	}
	if bounds.Empty() || r.Scale != c.scale {
		return css, pixels, errProtocol
	}
	var ok bool
	css, pixels, ok = ipc.TileBounds(bounds, c.factor, r)
	if !ok {
		return css, pixels, errProtocol
	}
	return css, pixels, nil
}
