//go:build wpt

package resource

// Hard limits for the WPT runner and its script workers.
const (
	MaxFontSize    = 2048
	MaxGridBreadth = 131_072
	MaxSnapshot    = 16 << 20
	MaxNodes       = 500_000
	MaxColumns     = 5_000
	MaxGridTracks  = 10_000
)
