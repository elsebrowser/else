package client

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/weburl"
)

// Fetch is Send for a request with nothing in it.
func (r *Resources) Fetch(ctx context.Context, method string, u *url.URL) *content.FetchResponse {
	return r.Send(ctx, method, u, nil, nil)
}

// Send is the anonymous request used by callers without a credentials mode.
func (r *Resources) Send(ctx context.Context, method string, u *url.URL, headers [][2]string, body []byte) *content.FetchResponse {
	return r.SendWithCredentials(ctx, method, u, headers, body, "omit")
}

// SendWithCredentials sends a script request to the document's origin or
// as a plain read to another permitted host that allows it. Each hop uses
// the shared resource accounting. HTTP errors are
// readable responses, while policy and transport failures return nil.
func (r *Resources) SendWithCredentials(ctx context.Context, method string, u *url.URL, headers [][2]string, body []byte, credentials string) *content.FetchResponse {
	r.Wait()
	upgrade := r.Policies.Upgrade()
	u = upgrade.Target(u)
	switch method {
	case "GET", "HEAD":
		if len(body) > 0 {
			return nil
		}
	case "POST", "PUT", "PATCH", "DELETE":
	default:
		return nil
	}
	c := r.requestClient()
	c.cache = nil
	if credentials != "same-origin" && credentials != "include" {
		c.cookies = nil
	}
	for hops := 0; hops <= c.redirects; hops++ {
		if ctx.Err() != nil || !r.allowed(u, Fetch) || r.remaining <= 0 || r.fetches >= MaxFetchRequests || r.bytes <= 0 {
			return nil
		}
		foreign := !weburl.SameOrigin(r.origin, u)
		write := method != "GET" && method != "HEAD"
		if foreign && (write || slices.ContainsFunc(headers, func(h [2]string) bool { return !reserved(h[0]) && !plain(h[0], h[1]) })) {
			return nil // It would have to ask that host first.
		}
		target := *u
		target.Fragment, target.RawFragment = "", ""
		req, err := http.NewRequestWithContext(ctx, method, target.String(), bytes.NewReader(body))
		if err != nil || !r.allowed(req.URL, Fetch) {
			return nil
		}
		req.Header.Set("Accept", "*/*")
		for _, h := range headers {
			if !reserved(h[0]) {
				req.Header.Set(h[0], h[1])
			}
		}
		if req.Header.Values("Range") != nil {
			req.Header.Set("Accept-Encoding", "identity")
		}
		if foreign || write {
			req.Header.Set("Origin", originKey(r.origin))
		}
		r.remaining--
		r.fetches++
		resp, err := c.do(&r.http, req, "Fetch", r.origin)
		if err != nil {
			return nil
		}
		if c.OnResponse != nil {
			c.OnResponse(resp)
		}
		// Foreign resources remain cookie-free under Else's origin isolation.
		// Include still requires explicit credentialed CORS approval.
		if foreign && (!r.accepts(req, resp.Header, Fetch) || credentials == "include" &&
			(resp.Header.Get("Access-Control-Allow-Origin") != originKey(r.origin) || resp.Header.Get("Access-Control-Allow-Credentials") != "true")) {
			resp.Body.Close()
			return nil
		}
		switch resp.StatusCode {
		case 301, 302, 303, 307, 308:
			if resp.Header.Get("Location") != "" {
				resp.Body.Close()
				if method == http.MethodPost && resp.StatusCode <= 302 || write && resp.StatusCode == 303 {
					method, body = http.MethodGet, nil
					headers = slices.DeleteFunc(slices.Clone(headers), func(h [2]string) bool {
						return strings.HasPrefix(strings.ToLower(h[0]), "content-")
					})
				}
				u, err = resp.Location()
				u = upgrade.Target(u)
				if err != nil || foreign && !weburl.SameOrigin(req.URL, u) {
					return nil
				}
				continue
			}
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 {
			return nil
		}
		result := &content.FetchResponse{URL: target.String(), Status: resp.StatusCode, StatusText: http.StatusText(resp.StatusCode)}
		for name, values := range resp.Header {
			if strings.EqualFold(name, "Set-Cookie") || strings.EqualFold(name, "Set-Cookie2") || foreign && !readable(name, resp.Header) {
				continue
			}
			for _, value := range values {
				// Preserve HTTP byte strings across the UTF-8 JSON worker protocol.
				var text strings.Builder
				for i := 0; i < len(value); i++ {
					text.WriteRune(rune(value[i]))
				}
				result.Headers = append(result.Headers, [2]string{name, text.String()})
			}
		}
		if method == http.MethodHead || resp.StatusCode == 204 || resp.StatusCode == 205 || resp.StatusCode == 304 {
			return result
		}
		if enc := resp.Header.Get("Content-Encoding"); enc != "" && !strings.EqualFold(enc, "identity") {
			return nil
		}
		limit := min(r.bytes, MaxFetchBytes)
		if limit < 0 || resp.ContentLength > limit {
			return nil
		}
		data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
		r.bytes -= int64(len(data))
		if err != nil || int64(len(data)) > limit {
			return nil
		}
		result.Body = data
		return result
	}
	return nil
}

// plain is whether a request to another origin can have a header without asking.
func plain(name, value string) bool {
	if strings.EqualFold(name, "Range") {
		// Only one explicit start, without whitespace or a suffix range,
		// is CORS safelisted. Positions can exceed machine integers.
		if len(value) > 128 || len(value) < 8 || !strings.EqualFold(value[:6], "bytes=") {
			return false
		}
		start, end, ok := strings.Cut(value[6:], "-")
		if !ok || start == "" || strings.Trim(start, "0123456789") != "" || strings.Trim(end, "0123456789") != "" {
			return false
		}
		if end == "" {
			return true
		}
		start, end = strings.TrimLeft(start, "0"), strings.TrimLeft(end, "0")
		return len(start) < len(end) || len(start) == len(end) && start <= end
	}
	return strings.EqualFold(name, "Accept") || strings.EqualFold(name, "Accept-Language") || strings.EqualFold(name, "Content-Language")
}

// readable is whether scripts of another origin can read a response header.
func readable(name string, h http.Header) bool {
	switch strings.ToLower(name) {
	case "cache-control", "content-language", "content-length", "content-type", "expires", "last-modified", "pragma":
		return true
	}
	for _, list := range h.Values("Access-Control-Expose-Headers") {
		for exposed := range strings.SplitSeq(list, ",") {
			if exposed = strings.TrimSpace(exposed); exposed == "*" || strings.EqualFold(exposed, name) {
				return true
			}
		}
	}
	return false
}

// reserved is whether only the browser sets a request header.
func reserved(name string) bool {
	name = strings.ToLower(name)
	switch name {
	case "accept-charset", "accept-encoding", "access-control-request-headers", "access-control-request-method", "access-control-request-private-network",
		"authorization", "connection", "content-length", "cookie", "cookie2", "date", "dnt", "expect", "host", "keep-alive", "origin", "referer", "set-cookie",
		"te", "trailer", "transfer-encoding", "upgrade", "upgrade-insecure-requests", "user-agent", "via":
		return true
	}
	return strings.HasPrefix(name, "proxy-") || strings.HasPrefix(name, "sec-")
}

// Read is one independent script GET or HEAD.
type Read struct {
	Method, Credentials string
	URL                 *url.URL
	Headers             [][2]string
	Timeout             time.Duration
}

// ReadTogether joins all transfers before the caller changes the document's
// callbacks or policies. Deliver runs on the owner in completion order.
func (r *Resources) ReadTogether(ctx context.Context, reads []Read, deliver func(int, *content.FetchResponse, time.Duration)) {
	r.Wait()
	run := func(loader *Resources, read Read) *content.FetchResponse {
		if read.Method != "GET" && read.Method != "HEAD" {
			return nil
		}
		loading := ctx
		if read.Timeout > 0 {
			var cancel context.CancelFunc
			loading, cancel = context.WithTimeout(ctx, read.Timeout)
			defer cancel()
		}
		return loader.SendWithCredentials(loading, read.Method, read.URL, read.Headers, nil, read.Credentials)
	}
	// Reserve room for every hop and body (including the overflow byte).
	// Near a limit let earlier requests consume the remaining budget first.
	hops := r.client.redirects + 1
	size := MaxFetchBytes + 1
	if len(reads) > MaxConcurrentResources || len(reads)*hops > min(r.remaining, MaxFetchRequests-r.fetches) || int64(len(reads))*size > r.bytes {
		for i, read := range reads {
			start := time.Now()
			response := run(r, read)
			deliver(i, response, time.Since(start))
		}
		return
	}
	type result struct {
		index, requests int
		bytes           int64
		response        *content.FetchResponse
		elapsed         time.Duration
	}
	done := make(chan result, len(reads))
	c := r.requestClient()
	if observe := c.OnRequest; observe != nil {
		c.OnRequest = func(info RequestInfo) { r.callbacks.Lock(); defer r.callbacks.Unlock(); observe(info) }
	}
	if observe := c.OnResponse; observe != nil {
		c.OnResponse = func(resp *http.Response) { r.callbacks.Lock(); defer r.callbacks.Unlock(); observe(resp) }
	}
	for i, read := range reads {
		go func() {
			// Each transfer owns its filter memo and counters. Share the document's
			// transport, credentials and policy, just as image transfers do.
			child := &Resources{client: &c, http: r.http, origin: r.origin, Policies: r.Policies, userAgent: r.userAgent, ChallengeHosts: r.ChallengeHosts, disableCrossSiteBlocking: r.disableCrossSiteBlocking, challengeChild: r.challengeChild, filter: ResourceFilter{denyRules: r.filter.denyRules}, remaining: hops, bytes: size}
			start := time.Now()
			response := run(child, read)
			done <- result{i, child.fetches, size - child.bytes, response, time.Since(start)}
		}()
	}
	for range reads {
		res := <-done
		r.fetches += res.requests
		r.remaining -= res.requests
		r.bytes -= res.bytes
		deliver(res.index, res.response, res.elapsed)
	}
}
