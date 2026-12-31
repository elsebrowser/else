package ipc

import "time"

// LibraryStats contains counts only. SavedBytes uses the encoded size of the
// original response body, excluding headers and connection setup.
type LibraryStats struct {
	Downloaded  int64 `json:"downloaded"`
	Revalidated int64 `json:"revalidated"`
	Verified    int64 `json:"verified"`
	Reused      int64 `json:"reused"`
	Blocked     int64 `json:"blocked"`
	SavedBytes  int64 `json:"savedBytes"`
}

// RequestInfo describes one HTTP exchange or a resource blocked before transport.
// Bytes counts body bytes read by the browser after transport decompression.
type RequestInfo struct {
	LocalResponse     *LocalResponse `json:"localResponse,omitempty"` // progress only, never retained in Network
	Library           string         `json:"library,omitempty"`
	ScriptRevalidated bool           `json:"scriptRevalidated,omitempty"`
	// Present on all script cache hits, including 304s. Zero means unknown size.
	LibrarySavedBytes *int64 `json:"librarySavedBytes,omitempty"`
	// CookiesReceived counts Set-Cookie headers, including malformed ones.
	// CookiesBlocked counts parseable writes denied by policy. Never pass names or values to the inspector.
	CookiesSent     int           `json:"cookiesSent,omitempty"`
	CookiesBlocked  int           `json:"cookiesBlocked,omitempty"`
	CookiesReceived int           `json:"cookiesReceived,omitempty"`
	CookiesAccepted int           `json:"cookiesAccepted,omitempty"`
	CookieRejection string        `json:"cookieRejection,omitempty"`
	FromCache       bool          `json:"fromCache,omitempty"` // Local hit without a network round trip.
	BlockedBy       string        `json:"blockedBy,omitempty"`
	URL             string        `json:"url"`
	Kind            string        `json:"kind"`
	Status          int           `json:"status"`
	Bytes           int64         `json:"bytes"`
	Start           time.Duration `json:"start"`
	Duration        time.Duration `json:"duration"`
	Error           string        `json:"error"`
}

type CookieInfo struct {
	Origin, Name, Domain, Path string
	HTTPOnly, Strict           bool
}

type StoredCookie struct {
	Origin, Name, Domain, Path, Value string
	Quoted, Secure, HTTPOnly, Strict  bool
	Expires                           int64
}

// LocalResponse is a development-only summary and redacted source excerpt.
// It contains no raw headers, input values, cookie data or script literals.
type LocalResponse struct {
	Method   string `json:"method"`
	Kind     string `json:"kind"`
	Protocol string `json:"protocol"`
	Media    string `json:"media"`
	Cache    string `json:"cache,omitempty"`
	Summary  string `json:"summary,omitempty"`
	Body     string `json:"body,omitempty"`
}
