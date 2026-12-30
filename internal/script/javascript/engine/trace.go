package engine

import (
	"fmt"
	"net/url"
	"time"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/weburl"
	"github.com/elsebrowser/else/internal/script/protocol"

	"golang.org/x/net/html"
)

// maxTraced is how many requests, frames and messages of a document a trace
// lists. Each could go on for as long as the page does.
const maxTraced = 100

// trace adds to the developer's trace of a page, if it has one. Like the rest
// of the trace it never has what is in a message, a body or a query.
func (d *dom) trace(format string, args ...any) {
	if !d.window.TraceAPIs || d.console == nil || d.traced > maxTraced {
		return
	}
	text := fmt.Sprintf(format, args...)
	if d.traced++; d.traced > maxTraced {
		text = "Trace limit reached for this document's requests, frames and messages."
	}
	d.console(protocol.Note{Level: "debug", Text: "[Else] " + text})
}

// traceAddress is an address without what could be private in it.
func (d *dom) traceAddress(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return "an invalid address"
	}
	if !u.IsAbs() {
		if u = weburl.Resolve(d.base, address); u == nil {
			return "an invalid address"
		}
	}
	if u.Host == "" {
		if u.Scheme == "about" {
			return address
		}
		return u.Scheme + ": address"
	}
	return u.Scheme + "://" + u.Host + u.EscapedPath()
}

// traceFetch lists the requests of a page and of its workers and frames.
func (d *dom) traceFetch(fetch protocol.Fetch) protocol.Fetch {
	if fetch == nil || !d.window.TraceAPIs {
		return fetch
	}
	return func(q protocol.FetchRequest) *content.FetchResponse {
		if q.Cookie != "" {
			return fetch(q)
		}
		if b := q.Batch; b != nil {
			fetch(q)
			for _, result := range b.Results {
				if result.Index >= 0 && result.Index < len(b.Reads) {
					d.traceResponse(b.Reads[result.Index], result.Response, result.ElapsedMS)
				}
			}
			return nil
		}
		start := time.Now()
		resp := fetch(q)
		d.traceResponse(q, resp, time.Since(start).Milliseconds())
		return resp
	}
}

func (d *dom) traceResponse(q protocol.FetchRequest, resp *content.FetchResponse, took int64) {
	what := "request"
	if q.Frame == "document" {
		what = "frame request"
	} else if q.Frame != "" {
		what = "request from a frame"
	}

	if resp == nil {
		d.trace("%s %s %s with %d bytes failed after %d ms", what, q.Method, d.traceAddress(q.URL), len(q.Body), took)
	} else {
		d.trace("%s %s %s with %d bytes returned %d and %d bytes after %d ms", what, q.Method, d.traceAddress(q.URL), len(q.Body), resp.Status, len(resp.Body), took)
	}
}

// traceFrame lists a frame when it is first asked for, and at each new address.
func (d *dom) traceFrame(n *html.Node, source any) {
	if !d.window.TraceAPIs {
		return
	}
	text := "frame not opened"
	if list, ok := source.([]any); ok {
		address, _ := list[0].(string)
		text = "frame opened at " + d.traceAddress(address)
	}
	if d.framesTraced == nil {
		d.framesTraced = map[*html.Node]string{}
	}
	if d.framesTraced[n] != text {
		d.framesTraced[n] = text
		d.trace("%s", text)
	}
}

// traceMessage lists a message that goes to another VM.
func (s *Session) traceMessage(to *end) {
	from := s.workers.ends[to.peer]
	if from == nil || from.at == to.at {
		return
	}
	name := func(r *realm) string {
		if r == &s.workers.page {
			return "the page"
		}
		return "a worker"
	}
	s.dom.trace("message from %s to %s", name(from.at), name(to.at))
}
