package content

import (
	"errors"
	"fmt"
	"image"
	"mime"
	"net/url"
)

// ImageCache belongs to one approved HTTP response. The pixels are immutable.
// A renderer never receives the handle over its pipe.
type ImageCache interface {
	Lookup(width int) image.Image
	Store(width int, img image.Image)
}

// NavigationTiming records whole milliseconds for the final document.
// Start is the Unix time at dispatch. The other times are relative to it.
type NavigationTiming struct {
	Start, RedirectEnd, FetchStart      int64
	DomainLookupStart, DomainLookupEnd  int64
	ConnectStart, SecureConnectionStart int64
	ConnectEnd, RequestStart            int64
	ResponseStart, ResponseEnd          int64
	Status, RedirectCount               int
	BodySize, EncodedSize, TransferSize int // decoded, as it was sent, and with its headers
	Secure                              bool
	Protocol                            string // by its ALPN name, or empty from the cache
	Type                                string
}

// Certificate describes the verified leaf of the final document response.
type Certificate struct {
	Subject     string `json:"subject"`
	Issuer      string `json:"issuer"`
	ValidFrom   string `json:"validFrom"`
	ValidUntil  string `json:"validUntil"`
	Fingerprint string `json:"fingerprint"`
}

// Document holds a supported media type and its bounded response body.
type Document struct {
	Certificate *Certificate     `json:"-"`
	Search      *Search          `json:"-"` // Only for a locally selected MD view.
	Navigation  NavigationTiming `json:"-"`
	// Zero excludes this document from in-memory history restoration.
	HistoryCookies [32]byte    `json:"-"`
	Decoded        ImageCache  `json:"-"`
	Pixels         image.Image // Validated native image or video preview from the supervisor.
	Language       string      // Content-Language response field.
	Links          []string    // Link response fields.
	Policies       []string    // Enforced Content-Security-Policy response fields.
	URL            *url.URL    // Final request URL after redirects.
	MediaType      string
	Shared         bool        // The response lets the page that asked read it, as Access-Control-Allow-Origin says.
	Readable       bool        // A canvas that shows it may be read back.
	Size           image.Point // Of a picture too large for the limits, or a video, with no body.
	Body           []byte
}

// MediaType ignores charset parameters because we always assume UTF-8.
func MediaType(header string) (string, error) {
	if header == "" {
		return "", errors.New("missing Content-Type")
	}
	kind, _, err := mime.ParseMediaType(header)
	if err != nil {
		return "", errors.New("invalid Content-Type")
	}
	if FeedType(kind) {
		return kind, nil
	}
	switch kind {
	case "text/html", "text/plain", "text/markdown":
		return kind, nil
	default:
		return "", fmt.Errorf("unsupported Content-Type %q", kind)
	}
}

// FetchResponse carries the final response with cookie headers removed.
type FetchResponse struct {
	Headers         [][2]string
	URL, StatusText string
	Status          int
	// An offline server can delay delivery until a clock tick or another request.
	DelayMS int    `json:",omitempty"`
	WaitFor string `json:",omitempty"`
	Body    []byte
}

// ScriptRestrictions are browser settings applied in addition to each document's CSP.
type ScriptRestrictions struct {
	InlineHandlers bool `json:"inlineHandlers"`
	DynamicCode    bool `json:"dynamicCode"`
}
