package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/elsebrowser/else/internal/network/snapshot"
	"github.com/elsebrowser/else/test/pixeldiff"
)

// Select response data only. Never restore request headers, cookies, POST
// data, other navigations or API traffic from a browser export.
type harEntry struct {
	PageRef  string
	Resource string `json:"_resourceType"`
	Request  struct{ Method, URL string }
	Response struct {
		Status  int
		Headers []struct{ Name, Value string }
		Content struct {
			MimeType, Encoding string
			Text               *string
		}
	}
}
type harAsset struct {
	kind   string
	header http.Header
	body   []byte
}
type harPage struct {
	replay  *snapshot.Session
	assets  map[string]harAsset
	archive []byte
}

func (a harAsset) RoundTrip(req *http.Request) (*http.Response, error) {
	return &http.Response{Request: req, StatusCode: 200, Header: a.header, ContentLength: int64(len(a.body)), Body: io.NopCloser(bytes.NewReader(a.body))}, nil
}

func loadHAR(path, address string) (*harPage, error) { return readHAR(path, address, false) }

func readHAR(path, address string, scripts bool) (*harPage, error) {
	u, err := url.Parse(address)
	if err != nil {
		return nil, err
	}
	if stat, e := os.Stat(path); e == nil && stat.IsDir() {
		path = filepath.Join(path, u.Hostname()+".har")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var h struct{ Log struct{ Entries []harEntry } }
	if err = json.NewDecoder(io.LimitReader(f, 256<<20)).Decode(&h); err != nil {
		return nil, fmt.Errorf("reading HAR: %w", err)
	}
	var doc *harEntry
	for i := range h.Log.Entries {
		e := &h.Log.Entries[i]
		if e.Request.URL == address && e.Resource == "document" && e.Response.Status == 200 && e.Response.Content.Text != nil && e.Response.Content.MimeType == "text/html" {
			doc = e
		}
	}
	if doc == nil {
		return nil, fmt.Errorf("no saved HTML for %s", address)
	}
	page := &harPage{assets: make(map[string]harAsset)}
	remaining := snapshot.MaxBytes
	for i := range h.Log.Entries {
		e := &h.Log.Entries[i]
		c := e.Response.Content
		if e.PageRef != doc.PageRef || (e != doc && e.Request.Method != "GET") || e.Response.Status != 200 || c.Text == nil {
			continue
		}
		resource, err := url.Parse(e.Request.URL)
		if err != nil || resource.User != nil || resource.Scheme != "https" || resource.Hostname() == "" {
			continue
		}
		kind := ""
		switch {
		case e == doc:
			kind = "Document"
		case e.Request.URL == address:
			continue
		case scripts && doc.PageRef != "" && e.Resource == "script" && (c.MimeType == "text/javascript" || c.MimeType == "application/javascript" || c.MimeType == "application/x-javascript" || c.MimeType == "application/ecmascript" || c.MimeType == "text/ecmascript"):
			kind = "Script"
		case c.MimeType == "text/css":
			kind = "Stylesheet"
		case strings.HasPrefix(c.MimeType, "image/"):
			kind = "Image"
		case strings.HasPrefix(c.MimeType, "font/"), c.MimeType == "application/font-woff",
			c.MimeType == "application/font-woff2", c.MimeType == "application/font-ttf",
			c.MimeType == "application/octet-stream" && strings.EqualFold(e.Resource, "font"):
			kind = "Font"
		case c.MimeType == "video/mp4", c.MimeType == "video/quicktime", c.MimeType == "video/webm":
			kind = "Media"
		case c.MimeType == "application/octet-stream" && strings.EqualFold(e.Resource, "media") && strings.HasSuffix(strings.ToLower(resource.Path), ".mp4"):
			kind = "Media"
		default:
			continue
		}
		if e != doc && e.Resource != "" && !strings.EqualFold(kind, e.Resource) {
			continue
		}
		var body []byte
		switch c.Encoding {
		case "base64":
			body, err = base64.StdEncoding.DecodeString(*c.Text)
		case "":
			body = []byte(*c.Text)
		default:
			return nil, fmt.Errorf("unsupported HAR encoding")
		}
		if err != nil {
			return nil, err
		}
		remaining -= len(body)
		if remaining < 0 {
			return nil, fmt.Errorf("HAR assets exceed snapshot limits")
		}
		header := make(http.Header)
		for _, field := range e.Response.Headers {
			switch http.CanonicalHeaderKey(field.Name) {
			case "Cache-Control", "Vary", "Expires", "Date", "Age",
				"Content-Type", "Access-Control-Allow-Origin", "Content-Security-Policy", "Cross-Origin-Resource-Policy", "X-Content-Type-Options":
				header.Add(field.Name, field.Value)
			}
		}
		if header.Get("Content-Type") == "" {
			header.Set("Content-Type", c.MimeType)
		}
		if e == doc {
			snapshot.AddCharset(header, body)
			body = snapshot.AddDoctype(header.Get("Content-Type"), body)
		}
		page.assets[e.Request.URL] = harAsset{kind, header, body}
	}
	if page.assets[address].kind != "Document" {
		return nil, fmt.Errorf("missing HTTPS document")
	}
	s := snapshot.RecordHAR()
	for raw, a := range page.assets {
		req, err := http.NewRequest("GET", raw, nil)
		if err != nil {
			return nil, err
		}
		// Chrome labels video requests Media. Else keys them as Video and
		// applies its normal size and format checks when reading the response.
		kind := a.kind
		if kind == "Media" {
			kind = "Video"
		}
		resp, err := s.Wrap(kind, a).RoundTrip(req)
		if err != nil {
			return nil, err
		}
		_, err = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if err != nil {
			return nil, err
		}
	}
	page.archive, err = s.Finish()
	return page, err
}

// importHAR saves a page that Chrome exported as a recording like those of
// elserecord, for pages that refuse Else. Both sizes share its resources, and
// those that Chrome did not ask for are missing from both browsers.
func importHAR(path, dir, address string) error {
	page, err := loadHAR(path, address)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	var rows []result
	for i, size := range []image.Point{{X: 390, Y: 844}, {X: 1280, Y: 900}} {
		r := result{Replay: "Chrome HAR", Captured: time.Now().UTC(), URL: address, Width: size.X, Height: size.Y, Scale: 1, Unscored: "no Chrome picture yet"}
		r.Snapshot = r.prefix(i+1) + "responses.zip"
		if err := os.WriteFile(filepath.Join(dir, r.Snapshot), page.archive, 0600); err != nil {
			return err
		}
		rows = append(rows, r)
	}
	data, err := json.MarshalIndent(rows, "", " ")
	if err != nil {
		return err
	}
	fmt.Printf("%d resources from %s\n", len(page.assets), path)
	// Written last, so that an import that stopped early does not count.
	return os.WriteFile(filepath.Join(dir, "results.json"), data, 0600)
}

func replayAsset(s *snapshot.Session, address, kind string) (harAsset, int, bool, error) {
	key := kind
	switch kind {
	case "Media":
		key = "Video"
	case "Document", "Stylesheet", "Image", "Font", "Script":
	default:
		return harAsset{}, 0, false, nil
	}
	req, err := http.NewRequest("GET", address, nil)
	if err != nil {
		return harAsset{}, 0, false, nil
	}
	transport := s.Wrap(key, nil)
	resp, err := transport.RoundTrip(req)
	// Chrome canonicalises an empty origin path to a slash. Older archives
	// may use the original URL string as the snapshot key.
	if err != nil && req.URL.Path == "/" {
		req.URL.Path = ""
		resp, err = transport.RoundTrip(req)
	}
	if err != nil {
		return harAsset{}, 0, false, nil
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return harAsset{}, 0, false, nil
	}
	body, err := io.ReadAll(resp.Body)
	return harAsset{kind: kind, header: resp.Header, body: body}, resp.StatusCode, true, err
}

// Fulfil every intercepted Chrome request locally, including misses. A
// paused request must never be continued to the network.
func (p *pipe) fulfil(id, address, kind string) error {
	a, ok := p.har.assets[address]
	status := 200
	if s := p.har.replay; s != nil {
		var err error
		a, status, ok, err = replayAsset(s, address, kind)
		if err != nil {
			return err
		}
	}
	if !ok || a.kind != kind {
		p.misses++
		if kind == "Script" {
			p.scriptMisses++
		}
		return p.send("Fetch.failRequest", params{"requestId": id, "errorReason": "BlockedByClient"})
	}
	var headers []params
	for name, values := range a.header {
		for _, value := range values {
			headers = append(headers, params{"name": name, "value": value})
		}
	}
	return p.send("Fetch.fulfillRequest", params{"requestId": id, "responseCode": status, "responseHeaders": headers, "body": base64.StdEncoding.EncodeToString(a.body)})
}

// addDoctype answers a paused live page with its body, plus a doctype if it
// has none. Chrome gives the body decoded, so its encoding no longer applies.
func (p *pipe) addDoctype(page pausedPage, result json.RawMessage) error {
	var data struct {
		Body          string
		Base64Encoded bool
	}
	if err := json.Unmarshal(result, &data); err != nil {
		return err
	}
	body := []byte(data.Body)
	if data.Base64Encoded {
		var err error
		if body, err = base64.StdEncoding.DecodeString(data.Body); err != nil {
			return err
		}
	}
	kind := ""
	var headers []header
	for _, h := range page.ResponseHeaders {
		switch http.CanonicalHeaderKey(h.Name) {
		case "Content-Encoding", "Content-Length", "Transfer-Encoding":
			continue
		case "Content-Type":
			kind = h.Value
		}
		headers = append(headers, h)
	}
	changed := snapshot.AddDoctype(kind, body)
	if len(changed) == len(body) {
		return p.send("Fetch.continueRequest", params{"requestId": page.id})
	}
	return p.send("Fetch.fulfillRequest", params{"requestId": page.id, "responseCode": page.ResponseStatusCode, "responseHeaders": headers, "body": base64.StdEncoding.EncodeToString(changed)})
}

// A blank Chrome reference can otherwise look like a near-perfect match.
func whiteViewport(img image.Image) bool {
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, blue := pixeldiff.RGB(img, x, y)
			if min(r, g, blue) < 248*257 {
				return false
			}
		}
	}
	return true
}
