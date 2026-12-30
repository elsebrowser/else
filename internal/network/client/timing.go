package client

import (
	"compress/gzip"
	"compress/zlib"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptrace"
	"strings"
	"sync"
	"time"

	"github.com/andybalholm/brotli"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/weburl"
)

// pageTimer measures the request for a document. Connections can be dialled in
// the background, so its steps come from more than one goroutine.
type pageTimer struct {
	start time.Time
	body  int64 // bytes of the response as they were sent
	reply int   // the status that came over the network, if any did

	mu     sync.Mutex
	n      content.NavigationTiming
	dialed bool // this request has started to look for its host
	joined bool // and to connect to it
	got    bool // and has one, so any other is for a later request
	away   bool // redirected from another origin
}

func newPageTimer() *pageTimer {
	start := time.Now()
	return &pageTimer{start: start, n: content.NavigationTiming{Start: start.UnixMilli()}}
}

func (t *pageTimer) now() int64 { return time.Since(t.start).Milliseconds() }

// watch has a request, and any that it is redirected to, report their steps.
func (t *pageTimer) watch(ctx context.Context) context.Context {
	step := func(f func(now int64)) {
		t.mu.Lock()
		defer t.mu.Unlock()
		if !t.got {
			f(t.now())
		}
	}
	dial := func(now int64) {
		if !t.dialed {
			t.dialed = true
			t.n.DomainLookupStart, t.n.DomainLookupEnd = now, now
		}
	}
	return httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		// A request that is sent again, or redirected, starts over.
		GetConn: func(string) {
			t.mu.Lock()
			defer t.mu.Unlock()
			t.dialed, t.joined, t.got = false, false, false
			t.connected(t.n.FetchStart)
		},
		DNSStart: func(httptrace.DNSStartInfo) { step(dial) },
		DNSDone:  func(httptrace.DNSDoneInfo) { step(func(now int64) { t.n.DomainLookupEnd = now }) },
		ConnectStart: func(string, string) {
			step(func(now int64) {
				dial(now)
				// Other addresses of the host can be tried too.
				if !t.joined {
					t.joined = true
					t.n.ConnectStart = now
				}
			})
		},
		TLSHandshakeStart: func() { step(func(now int64) { t.n.SecureConnectionStart = now }) },
		GotConn: func(info httptrace.GotConnInfo) {
			step(func(now int64) {
				t.got = true
				if info.Reused || !t.dialed {
					t.connected(t.n.FetchStart)
				} else {
					t.n.ConnectEnd = now
				}
				t.n.RequestStart = now
			})
		},
		GotFirstResponseByte: func() {
			t.mu.Lock()
			defer t.mu.Unlock()
			t.n.ResponseStart = t.now()
		},
	})
}

// connected has every step up to the request at one time, as for a connection
// that was open already.
func (t *pageTimer) connected(at int64) {
	t.n.DomainLookupStart, t.n.DomainLookupEnd, t.n.ConnectStart, t.n.ConnectEnd = at, at, at, at
	t.n.SecureConnectionStart, t.n.RequestStart, t.n.ResponseStart = at, at, at
}

// redirected starts the next request. Only redirects that stay on one origin
// are for its page to know of.
func (t *pageTimer) redirected(next *http.Request, via []*http.Request) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.away = t.away || !weburl.SameOrigin(via[len(via)-1].URL, next.URL)
	t.n.RedirectCount++
	t.n.FetchStart = t.now()
	t.connected(t.n.FetchStart)
	t.reply = 0
}

// finish is called once the body has been read.
func (t *pageTimer) finish(resp *http.Response, size int) content.NavigationTiming {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.got = true
	n := t.n
	n.ResponseEnd = t.now()
	n.ResponseStart = min(n.ResponseStart, n.ResponseEnd)
	n.Status, n.BodySize = resp.StatusCode, size
	if n.RedirectEnd = n.FetchStart; t.away {
		n.RedirectCount, n.RedirectEnd = 0, 0
	}
	n.Secure = resp.Request.URL.Scheme == "https"
	switch {
	case resp.ProtoMajor == 2:
		n.Protocol = "h2"
	case resp.ProtoMajor == 1:
		n.Protocol = strings.ToLower(resp.Proto)
	}
	// Headers count as 300 bytes, whatever they were, so as not to give them
	// away. https://w3c.github.io/resource-timing/#dfn-transfersize
	const headers = 300
	switch t.reply {
	case 0: // the cache had it
		n.EncodedSize = size
	case http.StatusNotModified:
		n.EncodedSize, n.TransferSize = size, headers
	default:
		n.EncodedSize = int(t.body)
		n.TransferSize = n.EncodedSize + headers
	}
	return n
}

// unzip does what a Transport does by itself for a request that doesn't say
// what encodings it takes, but counts the bytes as they were sent.
func (t *pageTimer) unzip(next http.RoundTripper, r *http.Request) (*http.Response, error) {
	resp, err := countTransfer(next, r, &t.body, max(MaxDownloadBytes, MaxResourceBytes))
	if err == nil {
		t.reply = resp.StatusCode
	}
	return resp, err
}

const acceptedEncodings = "gzip, deflate, br"

// Inspect the entire list. Header.Get alone can hide another coding.
func identityEncoding(h http.Header) bool {
	values := h.Values("Content-Encoding")
	return len(values) == 0 || len(values) == 1 && (values[0] == "" || strings.EqualFold(strings.Trim(values[0], " \t"), "identity"))
}

type decodedTransport struct{ http.RoundTripper }

func (t decodedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	var size int64
	return countTransfer(t.RoundTripper, req, &size, MaxResourceBytes)
}

func countTransfer(next http.RoundTripper, r *http.Request, size *int64, encodedLimit int64) (*http.Response, error) {
	asked := r.Header.Get("Accept-Encoding") == "" && r.Header.Get("Range") == "" && r.Method != http.MethodHead
	if asked {
		r = r.Clone(r.Context())
		r.Header.Set("Accept-Encoding", acceptedEncodings)
	}
	resp, err := next.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	*size = 0
	sent := &countedBody{resp.Body, size}
	resp.Body = sent
	values := resp.Header.Values("Content-Encoding")
	if !asked || len(values) != 1 {
		return resp, nil
	}
	encoding := strings.ToLower(strings.Trim(values[0], " \t"))
	if encoding == "gzip" || encoding == "deflate" || encoding == "br" {
		// Check the original fields before transparent decoding removes them.
		if err := checkFields(resp.Header); err != nil {
			resp.Body.Close()
			return nil, err
		}
		resp.Header.Del("Content-Encoding")
		resp.Header.Del("Content-Length")
		resp.ContentLength, resp.Uncompressed = -1, true
		resp.Body = newDecodedBody(sent, encoding, encodedLimit)
	}
	return resp, nil
}

type countedBody struct {
	io.ReadCloser
	n *int64
}

func (b *countedBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	*b.n += int64(n)
	return n, err
}

// Open lazily so redirects and discarded bodies never wait for decoder input.
// The existing consumer limits apply to the decoded stream.
type decodedBody struct {
	io.ReadCloser
	encoding string
	// Independently bound compressed input, including metadata and empty members.
	input  io.LimitedReader
	reader io.Reader
	err    error
}

func newDecodedBody(src io.ReadCloser, encoding string, limit int64) *decodedBody {
	return &decodedBody{ReadCloser: src, encoding: encoding, input: io.LimitedReader{R: src, N: limit + 1}}
}

func (b *decodedBody) Read(p []byte) (int, error) {
	if b.err != nil {
		return 0, b.err
	}
	if b.reader == nil {
		// Publish only a successfully opened decoder. A failed constructor
		// can return a typed nil that still satisfies io.Closer.
		var reader io.Reader
		switch b.encoding {
		case "gzip":
			reader, b.err = gzip.NewReader(&b.input)
		case "deflate":
			reader, b.err = zlib.NewReader(&b.input)
		case "br":
			reader = brotli.NewReader(&b.input)
		default:
			b.err = errors.New("unsupported Content-Encoding")
		}
		if b.err != nil {
			if b.err == io.EOF {
				b.err = io.ErrUnexpectedEOF
			}
			return 0, b.err
		}
		b.reader = reader
	}
	n, err := b.reader.Read(p)
	if b.input.N == 0 {
		b.err = errors.New("compressed response exceeds transfer limit")
		return 0, b.err
	}
	b.err = err
	return n, err
}

func (b *decodedBody) Close() error {
	if b.ReadCloser == nil {
		return nil
	}
	var err error
	if closer, ok := b.reader.(io.Closer); ok {
		err = closer.Close()
	}
	body := b.ReadCloser
	b.input.R = nil
	b.ReadCloser, b.reader, b.err = nil, nil, io.ErrClosedPipe
	if closeErr := body.Close(); err == nil {
		err = closeErr
	}
	return err
}
