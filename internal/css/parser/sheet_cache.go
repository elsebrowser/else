package parser

import (
	"maps"

	"github.com/elsebrowser/else/internal/css/media"
)

// ParseExcluding runs the ordinary parser, leaving an empty placeholder
// for each excluded rule. Never publish a filtered sheet in SheetCache.
func (src Source) ParseExcluding(width int, state *SheetState, mask []byte) []Rule {
	state.excluded = mask
	defer func() { state.excluded = nil }()
	return src.parse(width, state)
}

// SheetCache retains parsed sheets across sequential layout reads in one
// document. Selectors are still bound to the current tree on each compile.
type SheetCache struct {
	texts        map[string]string
	textBytes    int
	entries      map[sheetKey]cachedSheet
	bytes, rules int
	// Keys has the names that each selector in a rule's list needs a page to
	// have, so that a rule without them need not be parsed again.
	Keys map[string][][]string
}

// Text shares one immutable copy between import scanning and the cascade.
// Look up by content because scripts can edit a sheet at the same URL.
func (c *SheetCache) Text(body []byte) string {
	if c == nil {
		return string(body)
	}
	if text, ok := c.texts[string(body)]; ok {
		return text
	}
	text := string(body)
	if len(c.texts) < 64 && len(text) <= MaxBytes-c.textBytes {
		if c.texts == nil {
			c.texts = make(map[string]string)
		}
		c.texts[text] = text
		c.textBytes += len(text)
	}
	return text
}

type sheetKey struct {
	src           string
	width, height int
	reducedMotion bool
	scripted      bool
	dark          bool
}

type cachedSheet struct {
	rules  []Rule
	frames map[string]Frames
}

// Layer order, registrations and font features depend on prior sheets.
// Only reuse sheets for which keyframes are the sole global effect.
func (s *SheetState) independent() bool {
	return s.ViewTransition == nil && s.PositionTries == nil && s.layers == nil && s.Registered == nil && s.FeatureValues == nil
}

func (c *SheetCache) Parse(source Source, width int, state *SheetState) []Rule {
	src := source.Text
	if c == nil || state == nil || !state.independent() {
		return source.parse(width, state)
	}
	key := sheetKey{src, width, state.Height, media.ReducedMotion(), media.Scripting(), state.Dark}
	entry, ok := c.entries[key]
	if !ok {
		if len(c.entries) >= 64 || len(src) > MaxBytes-c.bytes || c.rules >= maxRules {
			return source.parse(width, state)
		}
		// Isolate this sheet's keyframes so replay preserves source order.
		prior := state.Frames
		state.Frames = nil
		entry.rules = source.parse(width, state)
		entry.frames, state.Frames = state.Frames, prior
		if state.independent() && len(entry.rules) <= maxRules-c.rules {
			if c.entries == nil {
				c.entries = make(map[sheetKey]cachedSheet)
			}
			c.entries[key] = entry
			c.bytes += len(src)
			c.rules += len(entry.rules)
		}
	}
	if len(entry.frames) > 0 {
		if state.Frames == nil {
			state.Frames = make(map[string]Frames)
		}
		maps.Copy(state.Frames, entry.frames)
	}
	return entry.rules
}
