//go:build !wpt

package resource

// Hard limits for browser documents.
const (
	MaxFontSize    = 512
	MaxGridBreadth = 16_384
	MaxSnapshot    = 2 << 20
	MaxNodes       = 100_000
	MaxColumns     = 1_000
	MaxGridTracks  = 1_000
)
