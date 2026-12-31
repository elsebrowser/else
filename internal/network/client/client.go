// Package client fetches pages over HTTPS and allows HTTP on loopback.
package client

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/ipc"
	"github.com/elsebrowser/else/internal/lib/policy"
	"github.com/elsebrowser/else/internal/lib/resource"
	"github.com/elsebrowser/else/internal/lib/version"
	"github.com/elsebrowser/else/internal/lib/weburl"
	"github.com/elsebrowser/else/internal/network/snapshot"
)

// Set these defaults at startup, before creating clients.
var (
	RequestTimeout               = 30 * time.Second
	ConnectTimeout               = 10 * time.Second
	TLSHandshakeTimeout          = 10 * time.Second
	ResponseHeaderTimeout        = 10 * time.Second
	MaxRedirects                 = 3
	MaxResponseBodyBytes   int64 = resource.MaxDocumentBytes
	MaxResponseHeaderBytes int64 = 64 << 10  // 64 KiB
	MaxDownloadBytes       int64 = 512 << 20 // 512 MiB
	UserAgent                    = "Else/" + version.Number
)

type Client struct {
	capture          *snapshot.Session
	captureInput     []byte
	WrapTransport    func(string, http.RoundTripper) http.RoundTripper
	OnDownload       DownloadHandler
	ApprovedDownload *DownloadOffer
	// OfferDownloads ends a navigation to a file with a DownloadOffer, before reading its body.
	OfferDownloads           bool
	TrustedFontsOnly         bool
	DenyRules                []string
	ChallengeHosts           weburl.ChallengeHosts
	DisableDomainBlocking    bool
	DisableCrossSiteBlocking bool
	// ImageAccept lets the supervisor negotiate images before starting a decoder.
	ImageAccept  string
	SharedAssets *AssetCache // regular native tabs only

	external     func() *http.Transport
	fontDir      string
	scriptDir    string
	script       *scriptTransfer // set on a single resource request copy
	libraryStats *libraryCounters
	cache        *httpCache
	reload       bool
	cookies      sessionCookies
	cookieMu     *sync.Mutex
	loadCookies  func(*url.URL) error
	previous     *url.URL
	// OnRequest observes completed transport exchanges and domain blocks.
	OnRequest    func(RequestInfo)
	LogResponses bool
	TraceStart   time.Time // Optional origin for request offsets.
	// OnResponse observes response headers on each hop, before reading the body.
	OnResponse func(*http.Response)

	http         *http.Client
	maxBodyBytes int64
	redirects    int
	userAgent    string
}

// SetUserAgent changes the identity for future navigations. Don't reuse a
// cached representation across changes, even when the server omitted Vary.
func (c *Client) SetUserAgent(value string) {
	value = strings.Trim(value, " ")
	if len(value) > 1024 || strings.IndexFunc(value, func(r rune) bool { return r < 32 || r > 126 }) >= 0 || value == "" {
		value = UserAgent
	}
	if c.userAgent != value {
		c.SetCache(false, false)
		c.userAgent = value
	}
}

// New captures the current defaults for subsequent requests.
func New() *Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil // Ignore proxy settings inherited from the environment.
	dialer := &net.Dialer{Timeout: ConnectTimeout}
	transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		// Keep localhost on loopback even with custom DNS or hosts entries.
		host, port, _ := net.SplitHostPort(address)
		if strings.EqualFold(host, "localhost") {
			conn, err := dialer.DialContext(ctx, network, net.JoinHostPort("127.0.0.1", port))
			if err == nil {
				return conn, nil
			}
			address = net.JoinHostPort("::1", port)
		}
		return dialer.DialContext(ctx, network, address)
	}
	transport.TLSHandshakeTimeout = TLSHandshakeTimeout
	transport.ResponseHeaderTimeout = ResponseHeaderTimeout
	transport.MaxResponseHeaderBytes = MaxResponseHeaderBytes
	transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS13}
	limit := MaxRedirects
	c := &Client{libraryStats: new(libraryCounters), redirects: limit, maxBodyBytes: MaxResponseBodyBytes, userAgent: UserAgent}
	c.external = sync.OnceValue(func() *http.Transport {
		tr := transport.Clone()
		// Allow more HTTP/2 streams without opening more HTTP/1 connections.
		tr.MaxConnsPerHost = 6
		tr.DialContext = publicDial(tr.DialContext, net.DefaultResolver.LookupNetIP)
		return tr
	})
	c.http = &http.Client{
		Timeout:   RequestTimeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			req.Header.Del("Referer")
			if c.OnResponse != nil {
				c.OnResponse(req.Response)
			}
			if req.URL.Scheme != "https" && !(weburl.LocalHTTP(via[len(via)-1].URL) && weburl.LocalHTTP(req.URL)) {
				return requestPolicy("refusing non-HTTPS redirect")
			}
			if req.URL.User != nil {
				return requestPolicy("refusing credentialed redirect")
			}
			if reason := destinationError(req.URL); reason != "" {
				return requestPolicy(reason)
			}
			if LocalDestination(req.URL) && !weburl.SameOrigin(via[len(via)-1].URL, req.URL) {
				return requestPolicy("redirect to local network blocked")
			}
			// via includes the original request.
			if len(via) > limit {
				return requestPolicy(fmt.Sprintf("stopped after %d redirects", limit))
			}
			return nil
		},
	}
	return c
}

// Fetch defaults to HTTPS. Only explicit loopback URLs may use HTTP.
func (c *Client) Fetch(address string) (content.Document, error) {
	return c.FetchContext(context.Background(), address)
}

// FetchContext applies ctx to the request, redirects and body read.
func (c *Client) FetchContext(ctx context.Context, address string) (content.Document, error) {
	if scheme, _, ok := strings.Cut(address, "://"); !ok || strings.ContainsAny(scheme, "/?#") {
		address = "https://" + address
	}
	return c.fetch(ctx, http.MethodGet, address, nil, nil, nil)
}

const uploadTimeout = 30 * time.Minute

func NavigationTimeout(s *ipc.Submission) time.Duration {
	if s != nil && s.Stream != nil {
		return uploadTimeout
	}
	return RequestTimeout
}

type FormBody struct {
	Data        io.Reader
	ContentType string
	Length      int64
	Streamed    bool
}

func (c *Client) FetchForm(ctx context.Context, origin *url.URL, address string, post *FormBody, rules policy.FormActions) (content.Document, error) {
	if origin == nil {
		return content.Document{}, errors.New("missing form origin")
	}
	if post == nil {
		return c.fetch(ctx, http.MethodGet, address, nil, origin, rules)
	}
	return c.fetch(ctx, http.MethodPost, address, post, origin, rules)
}

func newDocumentRequest(ctx context.Context, method, address string, bodyReader io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, address, bodyReader)
	if err != nil {
		return nil, errors.New("invalid request URL")
	}
	if req.URL.Scheme != "https" && !weburl.LocalHTTP(req.URL) {
		return nil, errors.New("HTTPS required except for localhost and loopback addresses")
	}
	if req.URL.User != nil {
		return nil, errors.New("URL credentials are unsupported")
	}
	if reason := destinationError(req.URL); reason != "" {
		return nil, requestPolicy(reason)
	}
	return req, nil
}

func (c *Client) fetch(ctx context.Context, method, address string, post *FormBody, formOrigin *url.URL, rules policy.FormActions) (content.Document, error) {
	var bodyReader io.Reader
	if post != nil {
		bodyReader = post.Data
	}
	req, err := newDocumentRequest(ctx, method, address, bodyReader)
	if err != nil {
		return content.Document{}, err
	}
	if post != nil {
		req.Header.Set("Content-Type", post.ContentType)
		req.ContentLength = post.Length
	}
	accept := "text/html, text/plain"
	if strings.HasSuffix(strings.ToLower(req.URL.Path), ".md") {
		accept = "text/markdown, text/html, text/plain"
	}
	accept += ", application/rss+xml;q=0.8, application/atom+xml;q=0.8"
	if c.OnDownload != nil || c.OfferDownloads {
		accept += ", */*;q=0.1"
	}
	req.Header.Set("Accept", accept)
	h := *c.http
	if post != nil && post.Streamed {
		h.Timeout = uploadTimeout
	}
	timer := newPageTimer()
	h.Transport = navigationTransport{h.Transport, c.external, timer}
	if formOrigin != nil {
		// This header also follows redirects, including POST converted to GET.
		req.Header.Set("Cache-Control", "no-store")
		if !weburl.SameOrigin(formOrigin, req.URL) {
			return content.Document{}, errors.New("cross-origin form blocked")
		}
		if !rules.Allows(formOrigin, req.URL) {
			return content.Document{}, errors.New("form blocked by Content Security Policy")
		}
		// A 303 after a POST can send the browser back to another host on
		// the site. Only the bodyless result may leave the original origin.
		check := h.CheckRedirect
		seeOther := false
		h.CheckRedirect = func(next *http.Request, via []*http.Request) error {
			if post != nil && !post.Streamed && next.Response.StatusCode == http.StatusSeeOther && via[len(via)-1].Method == http.MethodPost {
				seeOther = true
			}
			if !weburl.SameOrigin(formOrigin, next.URL) {
				if !seeOther || next.Method != http.MethodGet || next.Body != nil ||
					formOrigin.Scheme != "https" || next.URL.Scheme != "https" || !sameSite(formOrigin, next.URL) {
					return requestPolicy("cross-origin form redirect blocked")
				}
			}
			if !rules.AllowsRedirect(formOrigin, next.URL) {
				return requestPolicy("form redirect blocked by Content Security Policy")
			}
			return check(next, via)
		}
	}
	redirect := h.CheckRedirect
	h.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		nav := navigation(ctx)
		if upgraded := nav.Upgrade.Target(next.URL); upgraded != next.URL && (formOrigin != nil || weburl.SameOrigin(nav.Source, upgraded)) {
			next.URL = upgraded
		}
		next.Header.Set("Sec-Fetch-Site", fetchSite(nav.Source, next.URL, via[len(via)-1].Header.Get("Sec-Fetch-Site")))
		timer.redirected(next, via)
		return redirect(next, via)
	}
	resp, err := c.do(&h, req.WithContext(timer.watch(req.Context())), "Document", c.previous)
	if err != nil {
		return content.Document{}, requestFailure(err)
	}
	defer resp.Body.Close()
	if c.OnResponse != nil {
		c.OnResponse(resp)
	}
	kind, mediaErr := content.MediaType(resp.Header.Get("Content-Type"))
	code := resp.StatusCode
	errorPage := code >= 400 && code < 600
	if code < 200 || code >= 300 {
		// Only render explicitly labelled HTML. An error response must
		// never trigger a download or render an attachment inline.
		_, attachment := downloadName(resp)
		if !errorPage || kind != "text/html" || attachment {
			return content.Document{}, fmt.Errorf("HTTP %s", ResponseStatus(resp))
		}
	}
	noContent := code == http.StatusNoContent || code == http.StatusResetContent
	var offer *DownloadOffer
	if (c.OnDownload != nil || c.OfferDownloads) && !noContent && !errorPage && code != http.StatusPartialContent {
		if name, ok := downloadName(resp); ok {
			offer = &DownloadOffer{name, resp.Request.URL.Scheme + "://" + resp.Request.URL.Host, max(resp.ContentLength, 0)}
		}
	}
	if approved := c.ApprovedDownload; approved != nil && (offer == nil || *approved != *offer) {
		return content.Document{}, errors.New("download changed after confirmation")
	}
	if noContent {
		return content.Document{URL: resp.Request.URL}, nil
	}
	if !identityEncoding(resp.Header) {
		return content.Document{}, errors.New("unsupported Content-Encoding")
	}
	if offer != nil {
		if resp.ContentLength > MaxDownloadBytes {
			return content.Document{}, errDownloadSize
		}
		if c.OnDownload == nil {
			return content.Document{}, *offer
		}
		err := c.OnDownload(offer.Name, &downloadBody{resp.Body, MaxDownloadBytes})
		if errors.Is(err, errDownloadSize) {
			return content.Document{}, errDownloadSize
		}
		if err != nil {
			return content.Document{}, requestFailure(err)
		}
		return content.Document{}, ErrDownloaded
	}
	if mediaErr != nil {
		return content.Document{}, mediaErr
	}

	if kind == "text/plain" && strings.HasSuffix(strings.ToLower(resp.Request.URL.Path), ".md") {
		kind = "text/markdown"
	}
	if resp.ContentLength > c.maxBodyBytes {
		return content.Document{}, fmt.Errorf("response body exceeds %d bytes", c.maxBodyBytes)
	}
	// Read one extra byte to distinguish an exact fit from an oversized body.
	body, err := io.ReadAll(io.LimitReader(resp.Body, c.maxBodyBytes+1))
	if err != nil {
		return content.Document{}, requestFailure(err)
	}
	if int64(len(body)) > c.maxBodyBytes {
		return content.Document{}, fmt.Errorf("response body exceeds %d bytes", c.maxBodyBytes)
	}
	if errorPage && len(bytes.TrimSpace(body)) == 0 {
		return content.Document{}, fmt.Errorf("HTTP %s", ResponseStatus(resp))
	}
	doc := content.Document{URL: resp.Request.URL, MediaType: kind, Body: body, Language: strings.Join(resp.Header.Values("Content-Language"), ","), Links: resp.Header.Values("Link"), Policies: resp.Header.Values("Content-Security-Policy")}
	doc.Certificate = verifiedCertificate(resp)
	doc.Navigation = timer.finish(resp, len(body))
	if !errorPage && !isChallenge(resp) {
		doc.HistoryCookies = historyCookies(resp)
	}
	return doc, nil
}

func verifiedCertificate(resp *http.Response) *content.Certificate {
	if resp.TLS == nil || len(resp.TLS.VerifiedChains) == 0 || len(resp.TLS.VerifiedChains[0]) == 0 {
		return nil
	}
	leaf := resp.TLS.VerifiedChains[0][0]
	issuer := leaf.Issuer.CommonName
	if issuer == "" {
		issuer = leaf.Issuer.String()
	}
	const stamp = "2006-01-02 15:04:05 UTC"
	return &content.Certificate{
		Subject: leaf.Subject.CommonName, Issuer: issuer,
		ValidFrom: leaf.NotBefore.UTC().Format(stamp), ValidUntil: leaf.NotAfter.UTC().Format(stamp),
		Fingerprint: fmt.Sprintf("%X", sha256.Sum256(leaf.Raw)),
	}
}

// Comparison handles the native comparison tool's snapshot commands.
// Keep HTTP archives and transport selection in the process that fetches pages.
func (c *Client) Comparison(command, action string, chunk []byte, fresh bool) ([]byte, error) {
	if c == nil {
		return nil, errors.New("snapshot requires a tab")
	}
	if command == "snapshotFinish" {
		if c.capture == nil {
			return nil, errors.New("no active snapshot")
		}
		return c.capture.Finish()
	}
	if !fresh || c.capture != nil {
		return nil, errors.New("snapshot requires a fresh tab")
	}
	switch command {
	case "snapshotChunk":
		if len(c.captureInput)+len(chunk) > snapshot.MaxBytes {
			return nil, errors.New("invalid snapshot chunk")
		}
		c.captureInput = append(c.captureInput, chunk...)
		return nil, nil
	case "snapshotStart":
		input := c.captureInput
		c.captureInput = nil
		switch action {
		case "record":
			c.capture = snapshot.Record()
		case "replay":
			session, err := snapshot.Replay(input)
			if err != nil {
				return nil, err
			}
			c.capture = session
		default:
			return nil, errors.New("unknown snapshot mode")
		}
		c.WrapTransport = c.capture.Wrap
		return nil, nil
	default:
		return nil, errors.New("unknown snapshot command")
	}
}

// CloseIdleConnections releases both connection pools when a tab ends.
func (c *Client) CloseIdleConnections() {
	c.http.CloseIdleConnections()
	c.external().CloseIdleConnections()
}
