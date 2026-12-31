package client

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/policy/csp"
	"github.com/elsebrowser/else/internal/lib/resource"
	"github.com/elsebrowser/else/internal/lib/weburl"
)

const MaxConcurrentResources = resource.MaxConcurrentResources
const BuiltinImageAccept = "image/png, image/jpeg, image/webp, image/svg+xml"
const MaxVideoBytes = 8 << 20

// Movies made for the web have their header first, and it starts with the size.
const maxVideoHeader = 64 << 10

// An image can use this much without giving its length, and needs this much of
// the page's budget left to load beside others. With the whole limit for one,
// large pages would load their images one at a time.
const sharedImageBytes = 4 << 20

var (
	ResourceTimeout           = resource.ResourceTimeout
	MaxResourceRequests       = resource.MaxResourceRequests
	MaxFetchRequests          = resource.MaxFetchRequests
	MaxFetchBytes       int64 = 1 << 20
	MaxResourceBytes    int64 = resource.MaxResourceBytes
	MaxSheetBytes       int64 = 3 << 20
	MaxImageBytes       int64 = resource.MaxImageBytes
	MaxScriptBytes      int64 = 3 << 20
	MaxFrameBytes       int64 = resource.MaxFrameBytes
	MaxFontBytes        int64 = 2 << 20
)

type ResourceKind = resource.ResourceKind
type Transfer = resource.Transfer

const (
	Sheet    = resource.Sheet
	Image    = resource.Image
	Font     = resource.Font
	Frame    = resource.Frame
	Markdown = resource.Markdown
	JSON     = resource.JSON
	Script   = resource.Script
	Module   = resource.Module
	Fetch    = resource.Fetch
	Video    = resource.Video

	VideoSize = resource.VideoSize

	SharedImage = resource.SharedImage
)

var resourceNames = [...]string{"Stylesheet", "Image", "Font", "Frame", "Markdown", "JSON", "Script", "Fetch", "Video", "Module", "VideoSize", "SharedImage"}

// Keep script-initiated requests distinct from ordinary loads, including
// failures and redirect aliases in the document-local cache.
type resourceMode uint8

const (
	ordinary resourceMode = iota
	opaqueRedirect
	sameSiteRedirect
	scriptAsset
)

type resourceKey struct {
	kind    ResourceKind
	address string
	mode    resourceMode
}

// Resources is a single page's load budget and cache.
type Resources struct {
	userAgent                string
	challengeChild           bool
	disableCrossSiteBlocking bool
	challenges               map[string]*Resources
	filter                   ResourceFilter
	ChallengeHosts           weburl.ChallengeHosts
	client                   *Client
	http                     http.Client
	origin                   *url.URL
	Policies                 csp.List // what the page lets itself load. Set it before any request.
	remaining                int
	fetches                  int
	bytes                    int64
	cache                    map[resourceKey]resourceResult
	callbacks                sync.Mutex
	pool                     *transferPool
}

func (c *Client) Resources(origin *url.URL) *Resources {
	r := &Resources{client: c, ChallengeHosts: c.ChallengeHosts, userAgent: c.userAgent, http: *c.http, origin: origin, remaining: MaxResourceRequests, bytes: MaxResourceBytes, cache: make(map[resourceKey]resourceResult)}
	r.disableCrossSiteBlocking = c.DisableCrossSiteBlocking
	r.filter.denyRules = c.DenyRules
	// Public navigations already use a public-only dialer. Reuse their
	// connections for subresources, never the unrestricted local pool.
	if origin != nil && !LocalDestination(origin) {
		r.http.Transport = c.external()
	} else {
		r.http.Transport = c.http.Transport.(*http.Transport).Clone()
	}
	r.http.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return r
}

// UserAgent is the identity bound to this document, including its JavaScript.
func (r *Resources) UserAgent() string { return r.userAgent }

// A later navigation may change the tab's preference while this document
// is still live. Keep its requests consistent with navigator.userAgent.
func (r *Resources) requestClient() Client {
	c := *r.client
	c.DisableCrossSiteBlocking = r.disableCrossSiteBlocking
	c.DenyRules = r.filter.denyRules
	c.ChallengeHosts = r.ChallengeHosts
	if c.userAgent != r.userAgent {
		c.cache = nil
		c.userAgent = r.userAgent
	}
	return c
}

func (r *Resources) Close() {
	r.Wait()
	// The public transport belongs to the tab, including later stages.
	if r.origin == nil || LocalDestination(r.origin) {
		r.http.CloseIdleConnections()
	}
}

// Load returns nil on failure. Cache failures and redirect aliases too.
func (r *Resources) Load(ctx context.Context, u *url.URL, kind ResourceKind) *content.Document {
	u = r.Policies.Upgrade().Target(u)
	// Script fetches use a separate response path.
	if kind == Fetch {
		return nil
	}
	if kind == Frame && r.ChallengeHosts.Allows(u) && !weburl.SameOrigin(r.origin, u) {
		return r.ChallengeDocument(ctx, u)
	}
	return r.load(ctx, u, kind, 0, content.MaxImagePixels, ordinary)
}

// LoadImage reads only the size of a new raster, from its header, when it is
// larger than the remaining page budget or the per-image limit. Cached images cost no
// additional pixels when reused by layout.
func (r *Resources) LoadImage(ctx context.Context, u *url.URL, remaining int) *content.Document {
	return r.load(ctx, u, Image, 0, remaining, ordinary)
}

// LoadScriptAsset handles an indirect request introduced by a script.
// Resolve each hop against the document origin and the existing page budget.
func (r *Resources) LoadScriptAsset(ctx context.Context, u *url.URL, kind ResourceKind, pixels int) *content.Document {
	switch kind {
	case Image, Sheet, Font, Frame, Video, VideoSize:
		return r.load(ctx, u, kind, 0, pixels, scriptAsset)
	}
	return nil
}

type resourceResult struct {
	ref   *cacheRef
	doc   *content.Document
	next  *url.URL
	mode  resourceMode
	bytes int64
}

func (r *Resources) resourceType(kind ResourceKind) (int64, string) {
	limit, accept := MaxSheetBytes, "text/css"
	switch kind {
	case Image, SharedImage:
		limit, accept = MaxImageBytes, BuiltinImageAccept
	case Video, VideoSize:
		limit, accept = MaxVideoBytes, "video/mp4, video/quicktime"
	case Font:
		limit, accept = MaxFontBytes, "font/woff2, font/woff, font/ttf, font/otf"
	case Frame:
		limit, accept = MaxFrameBytes, "text/html"
	case Markdown:
		limit, accept = r.client.maxBodyBytes, "text/markdown"
	case JSON:
		limit, accept = r.client.maxBodyBytes, "application/json"
	case Script, Module:
		limit, accept = MaxScriptBytes, "text/javascript, application/javascript, text/ecmascript, application/ecmascript"
	}
	return limit, accept
}

type transferJob struct {
	hops   int
	ctx    context.Context
	key    resourceKey
	target url.URL
	pixels int
	limit  int64
	result resourceResult
}

type transferPool struct {
	work, done   chan transferJob
	workers      sync.WaitGroup
	pending      map[resourceKey]bool
	queued       []Transfer
	batchContext context.Context

	// The owner accounts for completed jobs. This ledger also includes
	// bodies being read by workers and synchronous redirect/import loads.
	room           *sync.Cond
	free, reserved int64
}

func (r *Resources) newPool() *transferPool {
	p := &transferPool{room: sync.NewCond(&sync.Mutex{}), free: r.bytes, work: make(chan transferJob, MaxConcurrentResources), done: make(chan transferJob, MaxConcurrentResources), pending: make(map[resourceKey]bool)}
	for range MaxConcurrentResources {
		p.workers.Go(func() {
			for j := range p.work {
				if j.ctx.Err() == nil {
					j.result = r.exchange(j.ctx, j.key, j.target, j.pixels, j.limit)
				}
				p.done <- j
			}
		})
	}
	return p
}

// Wait only for body reads, never for headers. Unknown lengths (including
// transparent gzip) can use the remaining budget up to the per-type limit.
func (p *transferPool) reserve(ctx context.Context, size int64, streamed bool) int64 {
	p.room.L.Lock()
	defer p.room.L.Unlock()
	if size > p.free && p.reserved > 0 {
		// Cancellation need not coincide with a release by another transfer.
		stop := context.AfterFunc(ctx, func() {
			p.room.L.Lock()
			p.room.Broadcast()
			p.room.L.Unlock()
		})
		defer stop()
		for size > p.free && p.reserved > 0 && ctx.Err() == nil {
			p.room.Wait()
		}
	}
	if streamed {
		if p.free <= 1 {
			return 0
		}
		size = min(size, p.free)
	}
	if size > p.free || ctx.Err() != nil {
		return 0
	}
	p.free -= size
	p.reserved += size
	return size
}

func (p *transferPool) release(size, used int64) {
	p.room.L.Lock()
	p.reserved -= size
	p.free += size - used
	p.room.Broadcast()
	p.room.L.Unlock()
}

func (r *Resources) collect() {
	j := <-r.pool.done
	delete(r.pool.pending, j.key)
	r.bytes -= j.result.bytes
	r.cache[j.key] = j.result
	// Reuse the slot for the next image hop. Keep the redirect in the
	// cache so Load still follows aliases in order and checks the chain.
	if next := j.result.next; next != nil && j.key.kind == Image && j.hops < r.client.redirects {
		r.schedule(j.ctx, Transfer{URL: next, Kind: Image, Pixels: j.pixels}, j.result.mode, j.hops+1, nil)
	}
	if q := r.pool.queued; len(q) > 0 {
		r.pool.queued = r.enqueue(r.pool.batchContext, q, nil)
	}
}

func (r *Resources) Wait() {
	if r.pool == nil {
		return
	}
	for len(r.pool.pending) > 0 {
		r.collect()
	}
	close(r.pool.work)
	r.pool.workers.Wait()
	r.pool = nil
}

// Start fills available slots without waiting. The renderer can process
// styles while these first hops run. Load joins the specific hop it needs.
func (r *Resources) Start(ctx context.Context, queue []Transfer) {
	r.enqueue(ctx, queue, nil)
}

// StartBatch lets the supervisor answer individual gets while other transfers
// run. All batches before Wait share the command context. Only the owner
// collects results and fills free slots, preserving priority and budgets.
func (r *Resources) StartBatch(ctx context.Context, queue []Transfer) {
	if r.pool != nil && len(r.pool.queued) > 0 {
		r.pool.queued = append(r.pool.queued, queue...)
		return
	}
	if tail := r.enqueue(ctx, queue, nil); len(tail) > 0 {
		r.pool.queued = tail
		r.pool.batchContext = ctx
	}
}

func (r *Resources) Prefetch(ctx context.Context, queue []Transfer) {
	r.PrefetchImages(ctx, queue, nil, nil)
}

// PrefetchImages starts transfers in priority order and visits completed
// images in document order on the caller's goroutine. A redirect, missing
// entry or false return leaves the rest to ordinary sequential loading.
func (r *Resources) PrefetchImages(ctx context.Context, queue []Transfer, images []*url.URL, visit func(*content.Document) bool) {
	advance := func() {
		for len(images) > 0 && ctx.Err() == nil {
			target := *images[0]
			target.Fragment, target.RawFragment = "", ""
			result, ok := r.cache[resourceKey{Image, target.String(), ordinary}]
			if !ok {
				return
			}
			if result.next != nil || result.doc != nil && !visit(result.doc) {
				images = nil
				return
			}
			images = images[1:]
		}
	}
	if len(queue) > 1 {
		r.enqueue(ctx, queue, advance)
	}
	advance()
	for r.pool != nil && len(r.pool.pending) > 0 {
		r.collect()
		advance()
	}
	r.Wait()
}

func (r *Resources) enqueue(ctx context.Context, queue []Transfer, advance func()) []Transfer {
	for i, t := range queue {
		if ctx.Err() != nil || r.remaining <= 0 {
			return nil
		}
		if !r.schedule(ctx, t, ordinary, 0, advance) {
			return queue[i:]
		}
	}
	return nil
}

// schedule returns false when the pool is full and the caller should
// keep the transfer queued. Only the owner of the pool schedules work.
func (r *Resources) schedule(ctx context.Context, t Transfer, mode resourceMode, hops int, advance func()) bool {
	u := r.Policies.Upgrade().Target(t.URL)
	if u == nil || (t.Kind != Image && t.Kind != Font && t.Kind != Sheet && t.Kind != Script && t.Kind != Module) ||
		(!r.client.DisableDomainBlocking && r.filter.Rule(u, r.origin, t.Kind) != "") || !r.allowed(u, t.Kind) {
		return true
	}
	target := *u
	target.Fragment, target.RawFragment = "", ""
	key := resourceKey{t.Kind, target.String(), mode}
	limit, _ := r.resourceType(t.Kind)
	need := min(limit, sharedImageBytes)
	for {
		// Collecting a redirect can start this same URL or use the last request.
		if ctx.Err() != nil || r.remaining <= 0 || limit <= 0 || need >= r.bytes {
			return true
		}
		if _, ok := r.cache[key]; ok || r.pool != nil && r.pool.pending[key] {
			return true
		}
		if r.pool == nil || len(r.pool.pending) < MaxConcurrentResources {
			break
		}
		if advance == nil {
			return false
		}
		r.collect()
		advance()
	}
	if r.pool == nil {
		r.pool = r.newPool()
	}
	r.remaining--
	r.pool.pending[key] = true
	r.pool.work <- transferJob{ctx: ctx, key: key, target: target, pixels: t.Pixels, limit: limit, hops: hops}
	return true
}

func (r *Resources) load(ctx context.Context, u *url.URL, kind ResourceKind, hops, pixels int, mode resourceMode) *content.Document {
	u = r.Policies.Upgrade().Target(u)
	if ctx.Err() != nil || !r.allowed(u, kind) || hops > r.client.redirects || mode == scriptAsset && kind != Frame && !weburl.SameOrigin(r.origin, u) {
		return nil
	}
	target := *u
	target.Fragment, target.RawFragment = "", ""
	key := resourceKey{kind, target.String(), mode}
	if r.pool != nil {
		for r.pool.pending[key] {
			r.collect()
		}
	}
	result, ok := r.cache[key]
	if !ok {
		// A redirect or import can need another slot and the unreserved bytes.
		limit, _ := r.resourceType(kind)
		if r.pool != nil {
			for len(r.pool.pending) > 0 && (len(r.pool.pending) >= MaxConcurrentResources || r.bytes <= limit) {
				r.collect()
				// Refilling a batch may just have scheduled this very URL.
				if r.pool.pending[key] {
					return r.load(ctx, u, kind, hops, pixels, mode)
				}
			}
		}
		if r.remaining <= 0 || r.bytes <= 0 {
			return nil
		}
		r.remaining--
		result = r.exchange(ctx, key, target, pixels, r.bytes)
		r.bytes -= result.bytes
		r.cache[key] = result
	}
	if result.next != nil {
		r.cache[key] = resourceResult{}
		result.doc = r.load(ctx, result.next, kind, hops+1, pixels, result.mode)
		r.cache[key] = resourceResult{doc: result.doc}
	}
	return result.doc
}

// isMovie reports whether data starts as an MP4 or QuickTime file does.
func isMovie(data []byte) bool { return len(data) >= 8 && string(data[4:8]) == "ftyp" }

// pictureType gives the type of a picture from how its data starts. An AVIF
// file names its brands there, of which the first may be a general one.
func pictureType(data []byte) string {
	if isMovie(data) {
		if brands := data[8:max(8, min(len(data), int(binary.BigEndian.Uint32(data))))]; bytes.Contains(brands, []byte("avif")) || bytes.Contains(brands, []byte("avis")) {
			return "image/avif"
		}
	}
	return http.DetectContentType(data)
}

func (r *Resources) exchange(ctx context.Context, key resourceKey, target url.URL, pixels int, budget int64) (result resourceResult) {
	kind := key.kind
	if kind == SharedImage {
		kind = Image
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, key.address, nil)
	if err != nil {
		return result
	}
	limit, accept := r.resourceType(kind)
	if kind == Image && r.client.ImageAccept != "" {
		accept = r.client.ImageAccept
	} else if kind == Image && content.NativeImages != nil {
		for _, format := range content.NativeImages.Formats() {
			accept += ", " + format
		}
	}
	limit = min(limit, budget)
	u := &target
	opaque := key.mode == opaqueRedirect || key.mode == sameSiteRedirect
	if opaque {
		site := "cross-site"
		if key.mode == sameSiteRedirect {
			site = "same-site"
		}
		req.Header.Set("Sec-Fetch-Site", site)
	}
	req.Header.Set("Accept", accept)
	if kind == VideoSize {
		req.Header.Set("Range", fmt.Sprintf("bytes=0-%d", maxVideoHeader-1))
	}
	// Once a foreign hop redirects to another origin the chain loses
	// its original identity, even if it returns to the document host.
	client := r.requestClient()
	foreign := !weburl.SameOrigin(r.origin, u)
	// Send only the document origin. Recheck each resource redirect so
	// paths and queries never leave the page and foreign hops get no referrer.
	scriptInitiated := key.mode == scriptAsset || kind == Script || kind == Module
	if kind == Script || kind == Module {
		client.script = &scriptTransfer{pin: scriptCatalogue[key.address]}
		// Never mix recordings with live entries.
		if client.WrapTransport != nil {
			client.cache = nil
		}
	}
	if observe := client.OnRequest; observe != nil {
		script := client.script
		client.OnRequest = func(info RequestInfo) {
			script.describe(&info)
			r.callbacks.Lock()
			defer r.callbacks.Unlock()
			observe(info)
		}
	}
	if key.mode == scriptAsset {
		client.cache = nil
		if kind != Image {
			client.cookies = nil
		}
	}
	if !r.challengeChild && !foreign && !opaque && !scriptInitiated {
		req.Header.Set("Referer", originKey(r.origin)+"/")
	}
	if foreign || opaque {
		client.cookies = nil
		if anonymous(key.kind) {
			req.Header.Set("Origin", originKey(r.origin))
		}
	}
	if opaque {
		client.cache = nil
		if anonymous(key.kind) {
			req.Header.Set("Origin", "null")
		}
	}
	resp, err := client.doTracked(&r.http, req, resourceNames[key.kind], r.origin, func(ref *cacheRef) { result.ref = ref })
	if err != nil {
		return result
	}
	if r.client.OnResponse != nil {
		r.callbacks.Lock()
		r.client.OnResponse(resp)
		r.callbacks.Unlock()
	}
	// A redirect would let a different URL escape the registry pin.
	if (client.script != nil && client.script.pin.digest != "" && resp.StatusCode != http.StatusOK) || !r.accepts(req, resp.Header, key.kind) {
		resp.Body.Close()
		return result
	}
	switch resp.StatusCode {
	case 301, 302, 303, 307, 308:
		resp.Body.Close()
		next, err := resp.Location()
		next = r.Policies.Upgrade().Target(next)
		if err != nil || (r.challengeChild || kind == Frame || kind == Script && r.ChallengeHosts.Allows(u)) && !weburl.SameOrigin(u, next) {
			return result
		}
		result.next = next
		result.mode = key.mode
		if foreign && !weburl.SameOrigin(u, next) {
			result.mode = opaqueRedirect
			if req.Header.Get("Sec-Fetch-Site") == "same-site" && fetchSite(r.origin, next, "") != "cross-site" {
				result.mode = sameSiteRedirect
			}
		}
		return result
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || kind == Video && resp.StatusCode != http.StatusOK {
		return result
	}
	if !identityEncoding(resp.Header) {
		return result
	}
	media, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	// Servers label fonts in many ways, so browsers go by the signature alone.
	// A movie or picture with another label is taken by its signature too.
	labelled := err == nil && slices.Contains(strings.Split(accept, ", "), media)
	movie := !labelled && (kind == Video || kind == VideoSize)
	if kind != Image && kind != Font && !labelled && !movie {
		return result
	}
	if movie {
		media = "video/mp4"
	}
	if kind == VideoSize {
		// The server may ignore the range and send the whole movie.
		limit = min(limit, maxVideoHeader)
		if pool := r.pool; pool != nil {
			limit = pool.reserve(ctx, limit, true)
			if limit == 0 {
				return result
			}
			defer func() { pool.release(limit, result.bytes) }()
		}
		head, err := io.ReadAll(io.LimitReader(resp.Body, limit))
		result.bytes = int64(len(head))
		if err != nil || movie && !isMovie(head) {
			return result
		}
		if size := content.MovieSize(head); size.X > 0 {
			result.doc = &content.Document{URL: resp.Request.URL, MediaType: media, Size: size}
		}
		return result
	}
	if media == "image/svg+xml" {
		limit = min(limit, content.MaxSVGBytes)
	}
	if kind == Image && resp.ContentLength < 0 {
		limit = min(limit, sharedImageBytes)
	}

	if resp.ContentLength > limit {
		return result
	}
	if pool := r.pool; pool != nil {
		if resp.ContentLength >= 0 {
			limit = resp.ContentLength
		}
		reserved := pool.reserve(ctx, limit+1, resp.ContentLength < 0)
		if reserved == 0 {
			return result
		}
		limit = reserved - 1
		defer func() { pool.release(reserved, result.bytes) }()
	}
	// HTTP removes the length for transparent gzip. Bound every read,
	// including header probes and the byte used to detect overflow.
	stream := &io.LimitedReader{R: resp.Body, N: limit + 1}
	defer func() { result.bytes = limit + 1 - stream.N }()
	var input io.Reader = stream
	if kind == Image && !labelled {
		// Sniff inside the reservation. Replay the prefix without charging twice.
		head, err := io.ReadAll(io.LimitReader(stream, 64))
		if err != nil || stream.N == 0 {
			return result
		}
		media = pictureType(head)
		if !slices.Contains(strings.Split(accept, ", "), media) {
			return result
		}
		input = io.MultiReader(bytes.NewReader(head), stream)
	}
	var body bytes.Buffer
	if kind == Font {
		var sig [4]byte
		if _, err := io.ReadFull(input, sig[:]); err != nil {
			return result
		}
		switch string(sig[:]) {
		case "wOF2":
			media = "font/woff2"
		case "wOFF":
			media = "font/woff"
		case "\x00\x01\x00\x00", "true":
			media = "font/ttf"
		case "OTTO":
			media = "font/otf"
		default:
			return result
		}
		body.Write(sig[:])
	}
	if movie {
		var sig [8]byte
		if _, err := io.ReadFull(input, sig[:]); err != nil || !isMovie(sig[:]) {
			return result
		}
		body.Write(sig[:])
	}
	if media == "image/png" || media == "image/jpeg" || media == "image/webp" {
		if size, ok := content.RasterSize(io.TeeReader(input, &body), media, pixels); !ok {
			if stream.N > 0 && size.X > 0 {
				result.doc = &content.Document{URL: resp.Request.URL, MediaType: media, Size: content.TurnedSize(size, content.Orientation(body.Bytes(), media))}
			}
			return result
		}
	}
	if _, err := body.ReadFrom(input); err != nil || stream.N == 0 {
		return result
	}
	if t := client.script; t != nil {
		matched := t.check(body.Bytes())
		t.complete = true
		if client.scriptDir != "" && client.WrapTransport == nil {
			client.libraryStats.record(t)
		}
		if !matched {
			return result
		}
	}
	doc := &content.Document{URL: resp.Request.URL, MediaType: media, Body: body.Bytes()}
	if kind == Image {
		allowed := resp.Header.Values("Access-Control-Allow-Origin")
		doc.Shared = key.kind == SharedImage || len(allowed) == 1 && (allowed[0] == "*" || allowed[0] == originKey(r.origin))
	}
	if kind == Frame {
		doc.Policies = resp.Header.Values("Content-Security-Policy")
	}
	if kind == Image && result.ref != nil {
		doc.Decoded = result.ref
	}
	if kind == Sheet || kind == Script || kind == Module || kind == Image || kind == SharedImage {
		// Remember request identity even if there is no HTTP cache entry.
		if key.mode == ordinary && resp.StatusCode == http.StatusOK {
			doc.HistoryCookies = historyCookies(resp)
		}
	}
	if kind == Sheet {
		doc.Body = content.StyleText(doc.Body, resp.Header.Get("Content-Type"))
	}
	result.doc = doc
	return result
}

// Usage includes redirects and incomplete reads before visual preparation.
func (r *Resources) Usage() (int, int64) {
	return MaxResourceRequests - r.remaining, MaxResourceBytes - r.bytes
}

func (r *Resources) Charge(requests int, bytes int64) {
	r.Wait()
	r.remaining -= max(0, requests)
	r.bytes -= max(int64(0), bytes)
}
