package client

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"

	"github.com/elsebrowser/else/internal/lib/ipc"
	"github.com/elsebrowser/else/internal/lib/weburl"
)

type RequestInfo = ipc.RequestInfo

func isChallenge(resp *http.Response) bool {
	return resp.Header.Get("Cf-Mitigated") == "challenge"
}

// ResponseStatus describes the HTTP status and any explicit Cloudflare challenge.
func ResponseStatus(resp *http.Response) string {
	status := strings.TrimSpace(fmt.Sprintf("%d %s", resp.StatusCode, http.StatusText(resp.StatusCode)))
	if isChallenge(resp) {
		status += " (Cloudflare challenge)"
	}
	return status
}

type observer struct {
	http.RoundTripper
	origin       time.Time
	kind         string
	top          *url.URL
	logResponses bool
	done         func(RequestInfo)
}

func (c *Client) do(h *http.Client, req *http.Request, kind string, top *url.URL) (*http.Response, error) {
	return c.doTracked(h, req, kind, top, nil)
}

func (c *Client) doTracked(h *http.Client, req *http.Request, kind string, top *url.URL, record func(*cacheRef)) (*http.Response, error) {
	// Documents, subresources and script requests all pass through here.
	req.Header.Set("User-Agent", c.userAgent)
	setMetadata(req, kind, top)
	// Wrap the transport per navigation, keeping connection pools unchanged.
	traced := *h
	if c.WrapTransport != nil {
		traced.Transport = c.WrapTransport(kind, traced.Transport)
	}
	if kind != "Document" && (c.script == nil || c.cache == nil) {
		traced.Transport = decodedTransport{traced.Transport}
	}
	traced.Transport = wholeTransport{traced.Transport}
	if c.cache != nil {
		dir := ""
		if c.WrapTransport == nil {
			switch kind {
			case "Font":
				dir = c.fontDir
			case "Script", "Module":
				dir = c.scriptDir
			}
		}
		reload := c.reload || kind == "Document" && navigation(req.Context()).Reload
		var shared *httpCache
		if c.WrapTransport == nil && top != nil && top.Scheme == "https" && !LocalDestination(top) {
			switch kind {
			case "Stylesheet", "Image", "SharedImage", "Font", "Script", "Module":
				shared = c.SharedAssets.cache()
			}
		}
		if req.Method != http.MethodGet && c.WrapTransport == nil && c.SharedAssets != nil {
			c.SharedAssets.Clear()
		}
		traced.Transport = cacheTransport{traced.Transport, c.cache, shared, originKey(top), kind, record, reload, dir, c.script}
	}
	if c.cookies != nil {
		traced.Transport = &cookieTransport{RoundTripper: traced.Transport, jars: c.cookies, mu: c.cookieMu, load: c.loadCookies, top: originKey(top), document: kind == "Document"}
	}
	if c.OnRequest != nil {
		traced.Transport = observer{traced.Transport, c.TraceStart, kind, top, c.LogResponses, c.OnRequest}
	}
	return traced.Do(req)
}

type wholeTransport struct{ http.RoundTripper }

func (t wholeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.RoundTripper.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	if err := checkFields(resp.Header); err != nil {
		resp.Body.Close()
		return nil, err
	}
	// Trailers are populated only at EOF, including on HTTP/2 responses
	// with a known length. Check before the cache sees a successful EOF.
	remaining := resp.ContentLength
	// Synthetic transports can leave ContentLength unset. HEAD and 304
	// can describe a representation without transferring its body.
	if remaining == 0 && resp.Header.Get("Content-Length") == "" || req.Method == http.MethodHead || resp.StatusCode == http.StatusNotModified {
		remaining = -1
	}
	resp.Body = &wholeBody{ReadCloser: resp.Body, ctx: req.Context(), resp: resp, remaining: remaining}
	return resp, nil
}

type wholeBody struct {
	io.ReadCloser
	ctx       context.Context
	resp      *http.Response
	remaining int64
	err       error
}

func (b *wholeBody) Read(p []byte) (int, error) {
	if b.err != nil {
		return 0, b.err
	}
	n, err := b.ReadCloser.Read(p)
	// Replayed bodies may not have gone through net/http's length checks.
	if b.remaining >= 0 {
		b.remaining -= int64(n)
		if b.remaining < 0 {
			b.err = errors.New("response exceeds declared length")
			return 0, b.err
		}
		if err == io.EOF && b.remaining > 0 {
			err = io.ErrUnexpectedEOF
		}
	}
	if err == io.EOF {
		if b.ctx.Err() != nil {
			err = b.ctx.Err()
		} else if e := checkFields(b.resp.Trailer); e != nil {
			err = e
		}
	}
	// Header probes may consume the bytes accompanying a terminal error.
	b.err = err
	return n, err
}

func (o observer) RoundTrip(req *http.Request) (*http.Response, error) {
	start := time.Now()
	resp, err := o.RoundTripper.RoundTrip(req)
	info := RequestInfo{URL: DisplayURL(req.URL.String()), Kind: o.kind}
	if !o.origin.IsZero() {
		info.Start = start.Sub(o.origin)
	}
	if err != nil {
		info.Duration = time.Since(start)
		info.Error = requestFailure(err).Error()
		o.done(info)
		return nil, err
	}
	info.CookiesReceived = len(resp.Header.Values("Set-Cookie"))
	if cookies, ok := o.RoundTripper.(*cookieTransport); ok {
		info.CookiesSent, info.CookiesAccepted = cookies.sent, cookies.accepted
		info.CookieRejection = cookies.rejected
	} else if info.CookiesReceived > 0 {
		info.CookieRejection = "cookies disabled"
		// Foreign resources may omit the jar before reaching the transport.
		if o.kind != "Document" && o.top != nil && !weburl.SameOrigin(o.top, req.URL) {
			info.CookieRejection = "cross-origin resource"
		}
	}
	// Malformed fields never made it to cookie policy.
	if info.CookiesReceived > info.CookiesAccepted {
		info.CookiesBlocked = max(0, len(resp.Cookies())-info.CookiesAccepted)
	}
	info.Status = resp.StatusCode
	if info.Status >= 400 || isChallenge(resp) {
		info.Error = ResponseStatus(resp)
	}
	if o.kind != "Document" {
		if media, _, _ := strings.Cut(resp.Header.Get("Content-Type"), ";"); media != "" {
			info.Kind = media
		}
	}
	if cached, ok := resp.Body.(*cachedBody); ok {
		if cached.revalidated {
			info.Status = http.StatusNotModified
			info.Kind += " (validated)"
		} else {
			info.FromCache = true
			info.CookiesSent = 0 // A local cache lookup uses the jar but sends no request.
			info.Kind += " (cache)"
		}
	}
	b := &observedBody{ReadCloser: resp.Body, info: info, start: start, done: o.done}
	if o.logResponses {
		b.beginTrace(o.kind, req, resp)
	}
	resp.Body = b
	return resp, nil
}

type observedBody struct {
	io.ReadCloser
	capture  []byte
	complete bool
	info     RequestInfo
	start    time.Time
	done     func(RequestInfo)
}

func (b *observedBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.info.Bytes += int64(n)
	b.complete = err == io.EOF
	if b.capture != nil && len(b.capture) < maxTraceBody {
		b.capture = append(b.capture, p[:min(n, maxTraceBody-len(b.capture))]...)
	}
	if err != nil && err != io.EOF {
		b.info.Error = requestFailure(err).Error()
	}
	return n, err
}

func (b *observedBody) Close() error {
	err := b.ReadCloser.Close()
	if b.done != nil {
		b.info.Duration = time.Since(b.start)
		if b.capture != nil {
			b.finishTrace()
		}
		b.done(b.info)
		b.done = nil
	}
	return err
}

// DisplayURL is for diagnostics only. Never put credentials, form fields,
// query strings or fragments into network events.
func DisplayURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "(invalid URL)"
	}
	u.User = nil
	u.ForceQuery = false
	u.RawQuery, u.Fragment, u.RawFragment = "", "", ""
	return u.String()
}

type requestPolicy string

func (e requestPolicy) Error() string { return string(e) }

type certificateFailure struct {
	message string
	cause   error
}

func (e certificateFailure) Error() string { return e.message }
func (e certificateFailure) Unwrap() error { return e.cause }

// net/http errors can quote both the requested URL and a malformed Location.
// Report known causes without copying remote text into the UI or logs.
func requestFailure(err error) error {
	var rule requestPolicy
	var cert *tls.CertificateVerificationError
	var dns *net.DNSError
	var network net.Error
	switch {
	case errors.As(err, &rule):
		return rule
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		if strings.Contains(err.Error(), "timeout awaiting response headers") {
			return fmt.Errorf("timeout awaiting response headers: %w", context.DeadlineExceeded)
		}
		return context.DeadlineExceeded
	case errors.As(err, &cert):
		var mismatch x509.HostnameError
		var unknown x509.UnknownAuthorityError
		switch {
		case errors.As(cert, &mismatch):
			return certificateFailure{"TLS certificate hostname mismatch", cert}
		case errors.As(cert, &unknown):
			return certificateFailure{"TLS certificate authority not trusted", cert}
		default:
			return certificateFailure{"TLS certificate verification failed", cert}
		}
	case errors.As(err, &dns):
		return errors.New("DNS lookup failed")
	case errors.As(err, &network) && network.Timeout():
		return errors.New("network timeout")
	case strings.Contains(err.Error(), "server response headers exceeded"):
		return fmt.Errorf("server response headers exceeded %d bytes", MaxResponseHeaderBytes)
	case errors.Is(err, io.ErrUnexpectedEOF):
		return io.ErrUnexpectedEOF
	case strings.Contains(err.Error(), "tls: protocol version not supported"), strings.Contains(err.Error(), "tls: server selected unsupported protocol version"):
		return errors.New("server does not support TLS 1.3")
	case strings.Contains(err.Error(), "remote error: tls: "):
		return errors.New("server refused the TLS connection")
	case errors.Is(err, syscall.ECONNREFUSED):
		return errors.New("connection refused")
	case errors.Is(err, syscall.ECONNRESET), errors.Is(err, io.EOF):
		return errors.New("server closed the connection")
	default:
		return errors.New("network request failed")
	}
}
