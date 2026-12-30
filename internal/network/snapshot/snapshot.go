// Package snapshot records one public, cookie-free comparison viewport.
// It sits below redirects and resource policy and above the wire transport.
package snapshot

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/elsebrowser/else/internal/lib/resource"
)

const MaxBytes = 48 << 20
const maxEntries = 1024

type entry struct {
	Key    string
	Status int
	Header http.Header
	Length int64
	File   string
	body   []byte
}

type Session struct {
	// NoVideo answers a request for a movie that was not recorded with 404,
	// for comparison with a browser that replayed the same recording. Set it
	// before the first request.
	NoVideo bool

	har      bool
	mu       sync.Mutex
	entries  []entry
	captured int // across completed and in-flight bodies
	replay   map[string][]entry
	changed  bool
	err      error
}

func Record() *Session { return &Session{} }

// CloneReplay gives another consumer its own response positions and errors.
// Call on a replay before the first request. Only lookup's map changes;
// the underlying response entries, headers and bodies are read-only.
func (s *Session) CloneReplay() *Session {
	return &Session{NoVideo: s.NoVideo, har: s.har, changed: s.changed, replay: maps.Clone(s.replay)}
}

// Changed reports whether Replay gave a recorded page a doctype or an
// encoding, so that Chrome may have drawn it differently when it was recorded.
func (s *Session) Changed() bool { return s.changed }

// RecordHAR represents a partial browser export. Unlike an Else recording,
// the set of resources Chrome requested may differ even on the first render.
func RecordHAR() *Session { return &Session{har: true} }

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func (s *Session) Wrap(kind string, next http.RoundTripper) http.RoundTripper {
	// Both classic and module requests use the same archived script bytes.
	// Module CORS and MIME checks still run in the client.
	if kind == "Module" {
		kind = "Script"
	}
	return roundTrip(func(req *http.Request) (*http.Response, error) {
		if req.Method != "GET" || req.URL.User != nil || req.Header.Get("Cookie") != "" || req.Header.Get("Authorization") != "" {
			return nil, errors.New("snapshot requires anonymous GET")
		}
		u := *req.URL
		u.Fragment, u.RawFragment = "", ""
		// Keep query strings out of the index. Match the resource kind even
		// when a new build advertises a different set of image codecs.
		key := requestKey(kind, &u, req.Header.Get("Range"))
		if s.replay != nil {
			return s.lookup(req, key, kind)
		}
		s.mu.Lock()
		index := len(s.entries)
		if index >= maxEntries {
			err := errors.New("snapshot request limit")
			s.err = err
			s.mu.Unlock()
			return nil, err
		}
		s.entries = append(s.entries, entry{Key: key})
		s.mu.Unlock()
		resp, err := next.RoundTrip(req)
		if err != nil {
			return nil, err
		}
		e := entry{Key: key, Status: resp.StatusCode, Length: resp.ContentLength, Header: make(http.Header)}
		for _, h := range []string{"Content-Type", "Content-Encoding", "Content-Security-Policy", "Content-Disposition", "Cf-Mitigated", "Access-Control-Allow-Origin", "Cross-Origin-Resource-Policy", "X-Content-Type-Options", "X-Frame-Options", "Location", "Cache-Control", "Expires", "Vary", "Last-Modified", "ETag", "Date", "Age", "Link"} {
			for _, val := range resp.Header.Values(h) {
				e.Header.Add(h, val)
			}
		}
		if kind == "Document" || kind == "Frame" {
			// Doctype inspection precedes the loader. Do not read an entire
			// archive's worth of data just to inspect a single page.
			limit := int64(resource.MaxDocumentBytes)
			if kind == "Frame" {
				limit = resource.MaxFrameBytes
			}
			if s.har {
				limit = MaxBytes
			}
			body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
			page := AddDoctype(resp.Header.Get("Content-Type"), body)
			if e.Length >= 0 {
				e.Length += int64(len(page) - len(body))
				resp.ContentLength = e.Length
			}
			rest := io.Reader(resp.Body)
			if err != nil {
				rest = failedReader{err}
			}
			resp.Body = struct {
				io.Reader
				io.Closer
			}{io.MultiReader(bytes.NewReader(page), rest), resp.Body}
		}
		// Capture only bytes consumed under the browser's existing size limits.
		resp.Body = &recordBody{ReadCloser: resp.Body, session: s, save: func(data []byte, failed bool) {
			s.mu.Lock()
			defer s.mu.Unlock()
			if failed {
				s.captured -= len(data)
				return
			}
			e.body = data
			ext := map[string]string{"Document": "html", "Stylesheet": "css", "Frame": "html", "Image": "image", "SharedImage": "image", "Font": "font", "Video": "video", "VideoSize": "video", "Script": "js"}[kind]
			if ext == "" {
				ext = "bin"
			}
			e.File = fmt.Sprintf("%04d.%s", index, ext)
			s.entries[index] = e
		}}
		return resp, nil
	})
}

type failedReader struct{ err error }

func (r failedReader) Read([]byte) (int, error) { return 0, r.err }

type recordBody struct {
	io.ReadCloser
	session *Session
	data    []byte
	failed  bool
	save    func([]byte, bool)
}

func (b *recordBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if n > 0 && !b.failed {
		s := b.session
		s.mu.Lock()
		if n > MaxBytes-s.captured {
			s.err = errors.New("snapshot too large")
			b.failed = true
		} else {
			s.captured += n
		}
		s.mu.Unlock()
		if !b.failed {
			b.data = append(b.data, p[:n]...)
		}
	}
	if err != nil && err != io.EOF {
		b.failed = true
	}
	return n, err
}

func (b *recordBody) Close() error {
	err := b.ReadCloser.Close()
	if b.save != nil {
		b.save(b.data, b.failed || err != nil)
		b.data = nil
		b.save = nil
	}
	return err
}

func requestKey(kind string, u *url.URL, span string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(kind+"\n"+u.String()+"\n"+span)))
}

func (s *Session) lookup(req *http.Request, key, kind string) (*http.Response, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.replay[key]
	if len(list) == 0 && kind == "VideoSize" {
		// Older recordings have only the movies that were shown.
		u := *req.URL
		u.Fragment, u.RawFragment = "", ""
		if whole := s.replay[requestKey("Video", &u, "")]; len(whole) > 0 {
			list = whole[:1]
		}
	}
	if len(list) == 0 && kind == "SharedImage" {
		u := *req.URL
		u.Fragment, u.RawFragment = "", ""
		if plain := s.replay[requestKey("Image", &u, "")]; len(plain) > 0 {
			list = plain[:1]
			if !s.har && plain[0].Header.Get("Access-Control-Allow-Origin") == "" {
				// An older recording didn't ask whether the page may use a mask.
				asked := plain[0]
				if asked.Header = asked.Header.Clone(); asked.Header == nil {
					asked.Header = make(http.Header)
				}
				asked.Header.Set("Access-Control-Allow-Origin", "*")
				list = []entry{asked}
			}
		}
	}
	if len(list) == 0 {
		if s.har && kind != "Document" || kind == "VideoSize" || kind == "Video" && s.NoVideo {
			return &http.Response{Request: req, StatusCode: 404, Status: "404 Not Found", Header: make(http.Header), Body: http.NoBody}, nil
		}
		s.err = fmt.Errorf("offline snapshot missing %s at %s", kind, req.URL.Hostname())
		return nil, s.err
	}
	e := list[0]
	if len(list) > 1 {
		s.replay[key] = list[1:]
	}
	if e.Status == 0 {
		return nil, errors.New("recorded network failure")
	}
	return &http.Response{Request: req, StatusCode: e.Status, Status: fmt.Sprintf("%d %s", e.Status, http.StatusText(e.Status)), Header: e.Header.Clone(), ContentLength: e.Length, Body: io.NopCloser(bytes.NewReader(e.body))}, nil
}

// Finish also checks for replay misses that resource loading would otherwise
// treat as optional, so incomplete snapshots cannot silently earn a score.
func (s *Session) Finish() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil || s.replay != nil {
		return nil, s.err
	}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	if s.har {
		if _, err := z.Create("har-import"); err != nil {
			return nil, err
		}
	}
	total := 0
	for _, e := range s.entries {
		if e.File == "" {
			continue
		}
		total += len(e.body)
		if total > MaxBytes {
			return nil, errors.New("snapshot too large")
		}
		f, err := z.Create(e.File)
		if err != nil {
			return nil, err
		}
		if _, err = f.Write(e.body); err != nil {
			return nil, err
		}
	}
	f, err := z.Create("responses.json")
	if err != nil {
		return nil, err
	}
	index, err := json.Marshal(s.entries)
	if err != nil {
		return nil, err
	}
	if len(index)+total > MaxBytes {
		return nil, errors.New("snapshot too large")
	}
	if _, err = f.Write(index); err != nil {
		return nil, err
	}
	if err = z.Close(); err != nil {
		return nil, err
	}
	if buf.Len() > MaxBytes {
		return nil, errors.New("snapshot too large")
	}
	return buf.Bytes(), nil
}

func Replay(data []byte) (*Session, error) {
	invalid := errors.New("invalid comparison snapshot")
	if len(data) > MaxBytes {
		return nil, invalid
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(z.File) > maxEntries+2 {
		return nil, invalid
	}
	files := map[string][]byte{}
	remaining := int64(MaxBytes)
	for _, f := range z.File {
		if f.UncompressedSize64 > uint64(remaining) || strings.Contains(f.Name, "/") || files[f.Name] != nil {
			return nil, invalid
		}
		r, err := f.Open()
		if err != nil {
			return nil, err
		}
		b, err := io.ReadAll(io.LimitReader(r, remaining+1))
		r.Close()
		remaining -= int64(len(b))
		if err != nil || remaining < 0 {
			return nil, invalid
		}
		files[f.Name] = b
	}
	var entries []entry
	if json.Unmarshal(files["responses.json"], &entries) != nil || len(entries) == 0 || len(entries) > maxEntries {
		return nil, invalid
	}
	_, imported := files["har-import"]
	s := &Session{har: imported, replay: make(map[string][]entry)}
	for _, e := range entries {
		if e.Status != 0 {
			if e.Status < 100 || e.Status > 599 || files[e.File] == nil || e.Header == nil {
				return nil, invalid
			}
			e.body = files[e.File]
			if strings.HasSuffix(e.File, ".html") || strings.HasSuffix(e.File, ".css") {
				e.body = reveal(e.body)
			}
			if strings.HasSuffix(e.File, ".html") {
				if AddCharset(e.Header, e.body) {
					s.changed = true
				}
				// Recordings made before doctypes were added need one here.
				page := AddDoctype(e.Header.Get("Content-Type"), e.body)
				if n := len(page) - len(e.body); n > 0 {
					s.changed = true
					e.body = page
					if e.Length >= 0 {
						e.Length += int64(n)
					}
				}
			}
		}
		s.replay[e.Key] = append(s.replay[e.Key], e)
	}
	return s, nil
}
