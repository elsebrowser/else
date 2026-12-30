package webfont

import "encoding/binary"

// A font is small, but its tables can describe far more work than their
// size: a glyph made of other glyphs that each double the count, or a
// character map that repeats one range of every character. No font made to
// be read does either, so one that does is refused when it is loaded.
const (
	maxGlyphDepth = 8       // glyphs within glyphs
	maxGlyphParts = 512     // simple glyphs drawn for one glyph
	maxMaps       = 16      // character maps in one font
	maxMapped     = 1 << 19 // characters in all of a font's maps
)

// saneGlyphs reports whether each glyph of a glyf table is made of few
// others. offsets has the start of each glyph and the end of the last.
func saneGlyphs(glyf []byte, offsets []uint32) bool {
	be := binary.BigEndian
	// parts counts the simple glyphs that make each glyph, or is -1 while
	// the glyph is being counted, which finds one that includes itself.
	parts := make([]int, max(len(offsets)-1, 0))
	levels := make([]int, len(parts)) // glyphs within each glyph
	const refused = maxGlyphParts + 1
	var count func(glyph, depth int) (int, int)
	count = func(glyph, depth int) (int, int) {
		if glyph >= len(parts) || depth > maxGlyphDepth || parts[glyph] < 0 {
			return refused, 0
		}
		if parts[glyph] > 0 {
			return parts[glyph], levels[glyph]
		}
		start, end := int(offsets[glyph]), int(offsets[glyph+1])
		if start > end || end > len(glyf) {
			return refused, 0
		}
		data := glyf[start:end]
		if len(data) < 10 || int16(be.Uint16(data)) >= 0 {
			parts[glyph] = 1
			return 1, 0
		}
		parts[glyph] = -1
		total, level := 0, 0
		for data = data[10:]; total <= maxGlyphParts; {
			if len(data) < 4 {
				return refused, 0
			}
			flags := be.Uint16(data)
			n, within := count(int(be.Uint16(data[2:])), depth+1)
			total, level = total+n, max(level, within+1)
			// Two offsets as bytes or words, then a scale, two, or a matrix.
			size := 6
			if flags&0x1 != 0 {
				size += 2
			}
			switch {
			case flags&0x8 != 0:
				size += 2
			case flags&0x40 != 0:
				size += 4
			case flags&0x80 != 0:
				size += 8
			}
			if flags&0x20 == 0 {
				break
			}
			if len(data) < size {
				return refused, 0
			}
			data = data[size:]
		}
		if level > maxGlyphDepth {
			total = refused
		}
		parts[glyph], levels[glyph] = min(total, refused), level
		return parts[glyph], level
	}
	for glyph := range parts {
		if n, _ := count(glyph, 0); n > maxGlyphParts {
			return false
		}
	}
	return true
}

// saneMaps reports whether a cmap table maps a sane number of characters.
// Each map counts, as the same one listed twice is read twice.
func saneMaps(cmap []byte) bool { return boundedMaps(cmap, 0) }

// With a glyph count, budget format 12 as ranges for the static reader.
// Only ordered, disjoint ranges mapping to real glyphs qualify.
func boundedMaps(cmap []byte, glyphs int) bool {
	be := binary.BigEndian
	if len(cmap) < 4 {
		return false
	}
	maps := int(be.Uint16(cmap[2:]))
	if maps > maxMaps || len(cmap) < 4+8*maps {
		return false
	}
	mapped := 0
	for i := range maps {
		offset := uint64(be.Uint32(cmap[4+8*i+4:]))
		if offset+2 > uint64(len(cmap)) {
			return false
		}
		sub := cmap[offset:]
		switch format := be.Uint16(sub); format {
		case 0:
			mapped += 256
		case 4:
			if len(sub) < 8 {
				return false
			}
			segments := int(be.Uint16(sub[6:])) / 2
			if len(sub) < 16+4*segments {
				return false
			}
			for s := range segments {
				end, start := int(be.Uint16(sub[14+2*s:])), int(be.Uint16(sub[16+2*segments+2*s:]))
				mapped += max(end-start+1, 0)
			}
		case 6:
			if len(sub) < 10 {
				return false
			}
			mapped += int(be.Uint16(sub[8:]))
		case 10:
			if len(sub) < 20 {
				return false
			}
			mapped += int(min(be.Uint32(sub[16:]), maxMapped+1))
		case 12, 13:
			if len(sub) < 16 {
				return false
			}
			groups := uint64(be.Uint32(sub[12:]))
			if uint64(len(sub)) < 16+12*groups {
				return false
			}
			var last uint32
			for g := range groups {
				start, end := be.Uint32(sub[16+12*g:]), be.Uint32(sub[20+12*g:])
				if format == 12 && glyphs > 0 {
					first := be.Uint32(sub[24+12*g:])
					if start > end || end > 0x10ffff || g > 0 && start <= last || uint64(first)+uint64(end-start) >= uint64(glyphs) {
						return false
					}
					last = end
					mapped++
				} else if end >= start {
					mapped += int(min(uint64(end)-uint64(start)+1, maxMapped+1))
				}
				if mapped > maxMapped {
					return false
				}
			}
		case 14: // variation selectors, which choose among mapped characters
		default:
			mapped += 1 << 16 // the most that an older format holds
		}
		if mapped > maxMapped {
			return false
		}
	}
	return true
}
