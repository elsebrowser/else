// Package resource defines the common page loader contract without a transport.
package resource

import (
	"net/url"
	"time"
)

const (
	MaxConcurrentResources       = 12
	MaxModuleBatch               = 6
	ResourceTimeout              = 30 * time.Second
	MaxResourceRequests          = 200
	MaxFetchRequests             = 32
	MaxResourceBytes       int64 = 64 << 20
	MaxFrameBytes          int64 = 1 << 20
	MaxDocumentBytes             = 10 << 20
	MaxImageBytes          int64 = 10 << 20
)

type ResourceKind int

const (
	Sheet ResourceKind = iota
	Image
	Font
	Frame
	Markdown
	JSON
	Script
	Fetch
	Video
	Module
	VideoSize // Only the start of a movie, for its size.
	// An image from another origin that is only used if that lets the page read it.
	SharedImage
)

// Transfer describes a first hop in priority order. Only images use Pixels.
type Transfer struct {
	URL    *url.URL
	Kind   ResourceKind
	Pixels int
}
