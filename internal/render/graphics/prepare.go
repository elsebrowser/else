// Package graphics prepares page resources before network-free layout and paint.
package graphics

import (
	"context"
	"net/url"
	"sync"

	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/sheet"
	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/document"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/resource"
	"github.com/elsebrowser/else/internal/render/layout"

	"golang.org/x/net/html"
)

// Loader exposes only typed page subresources to the renderer.
type Loader interface {
	LoadImage(context.Context, *url.URL, int) *content.Document
	Load(context.Context, *url.URL, resource.ResourceKind) *content.Document
}

// Display separates CSS viewport width from backing pixels per CSS pixel.
type Display struct {
	StylePeers        func() *style.StylePeers // initial bind only, after external sheets are loaded
	ProgressiveImages bool                     // Native tiles can show a preview before the next layout.
	TrustedFontsOnly  bool
	Width             int
	Density           float64
	Height, Top       int
	Motion            *style.Motion // the clock of a page that is being watched, if it is
	OnDemand          bool          // Caller reports scroll positions and refreshes distant images.
}

// Finish runs once, between layouts, on the helper's serial command loop.
// It shares the original request, byte, decode and time budgets.
type Finish func(context.Context) bool

// PageResources keeps the page loader for deferred work and image reselection.
type PageResources struct {
	eagerSmallImages bool
	finishImages     Finish
	loader           Loader
	videos           *videoResources
	distant          distantImages
	closeIdle        func()
	display          Display
	refresh          func(context.Context, Display) bool
}

// CloseIdle releases connections when the second stage is abandoned.
func (u *PageResources) CloseIdle() {
	if u != nil && u.closeIdle != nil {
		u.closeIdle()
		u.closeIdle = nil
	}
}

func (u *PageResources) ImagesPending() bool { return u != nil && u.finishImages != nil }

// FinishImages runs on the serial renderer after the preview tiles are painted.
func (u *PageResources) FinishImages(ctx context.Context) bool {
	if !u.ImagesPending() {
		return false
	}
	finish := u.finishImages
	u.finishImages = nil
	return finish(ctx)
}

func (u *PageResources) Needed(d Display) bool {
	if u == nil || u.refresh == nil {
		return false
	}
	if u.display.Width != d.Width || u.display.Density != d.Density {
		return true
	}
	for _, bounds := range u.distant {
		if nearImage(bounds, d, 1) {
			return true
		}
	}
	return false
}

func (u *PageResources) Update(ctx context.Context, d Display) bool {
	if !u.Needed(d) {
		return false
	}
	u.display = d
	return u.refresh(ctx, d)
}

func (s *Session) prepare(ctx context.Context, resources Loader, p *document.Page, display Display, staged bool, updates *PageResources, filter MediaFilter) (*layout.Prepared, Finish, error) {
	// Internal documents always use Else's own font selection, including
	// when the preference being displayed is off.
	if p.URL != nil && (p.URL.Scheme == "about" || p.URL.Scheme == "else") {
		display.TrustedFontsOnly = true
	}
	budget := decodeBudget{display: display, css: parser.MaxBytes, pixels: MaxPagePixels, fonts: maxPageFontBytes}
	if s != nil && p.URL != nil && p.URL.Host != "" {
		budget.session = s
		budget.origin = p.URL.Scheme + "://" + p.URL.Host
	}
	budget.filter = filter
	return budget.prepare(ctx, resources, p, display.Width, staged, true, updates)
}

type decodeBudget struct {
	session            *Session
	origin             string
	filter             MediaFilter
	display            Display
	css, pixels, fonts int
}

func (b *decodeBudget) prepare(ctx context.Context, resources Loader, p *document.Page, width int, staged, top bool, updates *PageResources) (*layout.Prepared, Finish, error) {
	loading, cancel := context.WithTimeout(ctx, resource.ResourceTimeout)
	if r, ok := resources.(prefetchLoader); ok {
		defer r.Wait()
	}
	defer cancel()
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	d := b.display
	d.Width = width
	plan := resourcePlan{progressiveImages: top && d.ProgressiveImages && d.OnDemand && updates != nil, staged: staged, slots: func() int { return 0 }}
	var cache style.RenderCache
	var indexing sync.WaitGroup
	if p.DOM != nil && len(p.ResourceLinks) > 0 {
		indexing.Go(func() { cache.Index(p.DOM) })
	}
	plan.discover(loading, resources, p, d)
	sheets := sheet.ResolveWithPolicy(p.DOM, p.BaseURL, &b.css, resource.MaxResourceRequests, func(u *url.URL) *content.Document {
		if doc, ok := p.ScriptSheets[u.String()]; ok {
			return doc
		}
		return resources.Load(loading, u, resource.Sheet)
	}, nil, p.Upgrade)
	if top && p.DOM != nil && len(p.UserCSS) > 0 {
		sheets.SetUserCSS(p.DOM, p.URL, p.UserCSS)
	}
	page := &layout.Prepared{TrustedFontsOnly: d.TrustedFontsOnly, Width: width, ViewportHeight: d.Height, Page: p, Sheets: sheets}
	if top {
		page.Motion = d.Motion // A frame stays still.
	}
	indexing.Wait()
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if top && b.session != nil {
		cache.Hints = &b.session.Hints
	}
	if top && d.StylePeers != nil {
		cache.Peers = d.StylePeers()
	}
	rules := page.PrepareWithCache(&cache)
	if d.TrustedFontsOnly {
		// Ignore the whole rule, including local aliases, inline bytes, ranges
		// and metrics. Keep normal bundled and system family resolution.
		rules = nil
	}
	var later []Finish
	if b.filter != nil {
		page.HiddenAds = nil
		if p.DOM != nil {
			hideAds(page, p.DOM.Descendants(), d.Density, b.filter)
		}
	}
	b.loadFonts(loading, resources, page, rules, &plan, &later)
	// A tiled renderer can leave distant images for scrolling without
	// deferring fonts or requiring a second paint of the same viewport.
	needPreview := staged && (len(rules) > 0 || len(p.Images) > 0)
	if !staged && top && d.OnDemand && len(p.Images) > 0 {
		plan.smallImages = updates != nil && updates.eagerSmallImages && smallImageSet(page)
		needPreview = !plan.smallImages
	}
	if needPreview {
		plan.view = preview(*page, d)
	}
	for _, schedule := range plan.fonts {
		schedule()
	}
	loadImages(loading, resources, page, &plan, &b.pixels, d.Density, updates)
	if len(plan.deferred) > 0 {
		later = append([]Finish{func(ctx context.Context) bool {
			changed := plan.deferred.run(ctx, resources, plan.decoder, plan.slots())
			if changed && plan.progressiveImages && p.DOM != nil {
				// Generated pictures use the node of the current cascade.
				visitCSSImages(page, func(*html.Node) bool { return true }, func(n *html.Node, src style.ImageSource) {
					if n != nil && page.Backgrounds[src] != nil {
						page.Images[n] = page.Backgrounds[src]
					}
				})
			}
			return changed
		}}, later...)
	}
	if top && p.DOM != nil {
		b.frames(loading, resources, page)
	}
	if ctx.Err() != nil {
		return nil, nil, ctx.Err()
	}
	if len(later) == 0 {
		return page, nil, nil
	}
	deadline, _ := loading.Deadline()
	finish := func(parent context.Context) bool {
		ctx, cancel := context.WithDeadline(parent, deadline)
		defer cancel()
		changed := false
		for _, load := range later {
			if ctx.Err() != nil {
				break
			}
			if load(ctx) {
				changed = true
			}
		}
		// Late images change intrinsic sizes, not selector matches. Font
		// arrivals only change face selection on the existing computed styles.
		if plan.fontsChanged {
			page.BindFonts()
		}
		return changed
	}
	return page, finish, nil
}

// Both renderers queue transfers and cache LoadImage replies, including
// failures. Only the local loader owns the transfer pool.
type batchLoader interface {
	Prefetch(context.Context, []resource.Transfer)
}

type prefetchLoader interface {
	Loader
	batchLoader
	Start(context.Context, []resource.Transfer)
	PrefetchImages(context.Context, []resource.Transfer, []*url.URL, func(*content.Document) bool)
	Wait()
	Close()
}

// PrepareOffline prepares embedded resources without fetching anything.
func PrepareOffline(ctx context.Context, p *document.Page, display Display) (*layout.Prepared, error) {
	page, _, err := (*Session)(nil).prepare(ctx, sealed{}, p, display, false, nil, nil)
	return page, err
}

// PrepareRemote retains responsive image candidates and video preview state.
func PrepareRemote(ctx context.Context, loader Loader, p *document.Page, display Display, filter MediaFilter) (*layout.Prepared, *PageResources, error) {
	return (*Session)(nil).PrepareRemote(ctx, loader, p, display, filter)
}

func (s *Session) PrepareRemote(ctx context.Context, loader Loader, p *document.Page, display Display, filter MediaFilter) (*layout.Prepared, *PageResources, error) {
	updates := &PageResources{display: display, eagerSmallImages: true}
	page, finish, err := s.prepare(ctx, loader, p, display, false, updates, filter)
	updates.finishImages = finish
	return page, updates, err
}
