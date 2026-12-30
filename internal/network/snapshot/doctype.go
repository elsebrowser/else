package snapshot

import (
	"bytes"
	"mime"
	"net/http"
	"regexp"
	"unicode/utf8"

	"github.com/elsebrowser/else/internal/dom/html"
)

// AddDoctype puts a doctype on an HTML page that has none, so that Chrome lays
// it out in standards mode, as Else does. Other bodies are returned unchanged.
func AddDoctype(contentType string, body []byte) []byte {
	if contentType == "" {
		contentType = http.DetectContentType(body)
	}
	kind, _, _ := mime.ParseMediaType(contentType)
	// An ASCII doctype would corrupt a UTF-16 page.
	if kind != "text/html" || len(body) == 0 || bytes.IndexByte(body[:min(4, len(body))], 0) >= 0 {
		return body
	}
	text, marked := bytes.CutPrefix(body, []byte("\ufeff"))
	page := html.WithDoctype(text)
	if len(page) == len(text) {
		return body
	}
	if marked {
		page = append([]byte("\ufeff"), page...)
	}
	return page
}

var metaCharset = regexp.MustCompile(`(?i)<meta[^>]+charset`)

// AddCharset marks a recorded UTF-8 page that names no encoding as UTF-8, which
// Else always assumes, and reports whether it did. Browser exports can lose the
// encoding, and Chrome would then read the page as Windows-1252.
func AddCharset(header http.Header, body []byte) bool {
	kind, params, _ := mime.ParseMediaType(header.Get("Content-Type"))
	// Browsers look for a meta element in the first 1024 bytes.
	if kind != "text/html" || params["charset"] != "" || !utf8.Valid(body) || metaCharset.Match(body[:min(1024, len(body))]) {
		return false
	}
	header.Set("Content-Type", "text/html; charset=utf-8")
	return true
}
