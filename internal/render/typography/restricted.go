//go:build !wpt || !wptfonts

package typography

// Only a dedicated WPT build may exercise non-contextual font substitutions.
const RelaxedWPTFonts = false
