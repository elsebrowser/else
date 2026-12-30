// Package webfont decodes downloaded fonts.
package webfont

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"net/url"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/weburl"
	"github.com/elsebrowser/else/internal/render/typography"

	"github.com/coalaura/fonts"
	"golang.org/x/image/font/opentype"
)

// Parse decodes a downloaded font, taking its size from what remains of the
// page's budget. It returns nil for one that could not draw text.
func Parse(doc *content.Document, remaining *int) *typography.WebFont {
	limit := min(*remaining, MaxDecodedBytes)
	if doc.MediaType == "font/woff2" {
		raw := decodeWOFF2(doc.Body, limit)
		if raw == nil {
			return nil
		}
		*remaining -= raw.DataSize()
		return decodedFace(raw, nil)
	}
	body := doc.Body
	if doc.MediaType == "font/woff" {
		body = expandWOFF(body, limit)
	}
	if len(body) > limit {
		return nil
	}

	*remaining -= len(body)
	// Only raw sfnt signatures may enter the generic decoder here.
	// A mislabelled compressed file must not bypass the budget.
	if !validSFNT(body) {
		return nil
	}
	raw, err := fonts.Decode(body)
	if err != nil {
		// Browsers accept fonts whose checksums are out of date, but the
		// decoder doesn't.
		body = freshChecksums(body)
		if raw, err = fonts.Decode(body); err != nil {
			return nil
		}
	}
	return decodedFace(raw, body)
}

// The smallest usable font has a header, five required tables and outlines.
const minFontBytes = 12 + 6*16 + 54 + 36 + 6 + 4 + 4

// validSFNT reports whether data is a single raw font whose table directory
// names each table once and keeps every table inside the file.
func validSFNT(data []byte) bool {
	if len(data) < minFontBytes {
		return false
	}
	switch string(data[:4]) {
	case "OTTO", "\x00\x01\x00\x00", "true":
	default:
		return false
	}
	be := binary.BigEndian
	count := int(be.Uint16(data[4:]))
	if count < 6 || 12+16*count > len(data) {
		return false
	}
	seen := map[string]bool{}
	for i := range count {
		record := data[12+16*i:]
		tag := string(record[:4])
		offset, size := uint64(be.Uint32(record[8:])), uint64(be.Uint32(record[12:]))
		if seen[tag] || offset < uint64(12+16*count) || offset+size > uint64(len(data)) {
			return false
		}
		seen[tag] = true
	}
	return true
}

// freshChecksums is a copy of a font that passed validSFNT with the checksums of
// its tables, and of all of it, worked out again.
func freshChecksums(font []byte) []byte {
	be := binary.BigEndian
	out := bytes.Clone(font)
	sum := func(data []byte) (total uint32) {
		for ; len(data) >= 4; data = data[4:] {
			total += be.Uint32(data)
		}
		for i, b := range data {
			total += uint32(b) << (24 - 8*i)
		}
		return total
	}
	var head []byte
	for i := range int(be.Uint16(out[4:])) {
		record := out[12+16*i:]
		offset, size := be.Uint32(record[8:]), be.Uint32(record[12:])
		table := out[offset : offset+size]
		if string(record[:4]) == "head" && size >= 12 {
			head = table
			be.PutUint32(head[8:], 0)
		}
		be.PutUint32(record[4:], sum(table))
	}
	if head != nil {
		be.PutUint32(head[8:], 0xb1b0afba-sum(out))
	}
	return out
}

// decodedFace rejects fonts that decode but could not draw text.
func decodedFace(raw *fonts.Font, body []byte) *typography.WebFont {
	if raw == nil || raw.UnitsPerEm() < 16 || raw.UnitsPerEm() > 16384 || raw.GlyphCount() == 0 {
		return nil
	}
	for tag, size := range map[fonts.Tag]int{"head": 54, "hhea": 36, "maxp": 6, "hmtx": 4, "cmap": 4} {
		if table, _ := raw.Table(tag); len(table) < size {
			return nil
		}
	}
	head, _ := raw.Table("head")
	if binary.BigEndian.Uint32(head[12:]) != 0x5f0f3cf5 {
		return nil
	}
	if glyf, ok := raw.Table("glyf"); ok {
		if offsets, err := raw.GlyphOffsets(); err != nil || !raw.HasTable("loca") || !saneGlyphs(glyf, offsets) {
			return nil
		}
	} else if cff, ok := raw.Table("CFF "); ok {
		if !saneCharStrings(cff) {
			return nil
		}
	} else if !raw.HasTable("CFF2") {
		return nil
	}
	if _, err := raw.Metrics(false); err != nil {
		return nil
	}
	if avar, ok := raw.Table("avar"); ok {
		if err := raw.SetTable("avar", wholeAxisMaps(avar)); err != nil {
			return nil
		}
	}
	vars, err := raw.Variations()
	if err != nil {
		return nil
	}
	// CharacterMap expands every range. For large static maps use
	// sfnt's binary search instead, without constructing a map per rune.
	cmap, _ := raw.Table("cmap")
	var face *typography.WebFont
	if saneMaps(cmap) {
		if chars, err := raw.CharacterMap(); err != nil || len(chars) == 0 {
			return nil
		}
		face = typography.NewWebFont(raw, vars.Axes)
	} else {
		if len(vars.Axes) != 0 || !boundedMaps(cmap, int(raw.GlyphCount())) {
			return nil
		}
		if body == nil {
			body, err = fonts.Encode(raw)
			if err != nil || len(body) > MaxDecodedBytes {
				return nil
			}
		}
		f, err := opentype.Parse(body)
		if err != nil {
			return nil
		}
		face = typography.NewStaticFont(f, body, 0)
	}
	os2, _ := raw.Table("OS/2")
	face.Heavy = len(vars.Axes) == 0 && len(os2) >= 6 && binary.BigEndian.Uint16(os2[4:]) >= 600
	return face
}

// wholeAxisMaps writes out the maps that an avar table leaves empty, for axes
// whose values it does not change. The font decoder refuses empty ones.
func wholeAxisMaps(avar []byte) []byte {
	be := binary.BigEndian
	if len(avar) < 8 || be.Uint32(avar) != 1<<16 {
		return avar
	}
	out := slices.Clone(avar[:8])
	rest := avar[8:]
	for range be.Uint16(avar[6:]) {
		if len(rest) < 2 {
			return avar
		}
		size := 2 + 4*int(be.Uint16(rest))
		if size > len(rest) {
			return avar
		}
		if size == 2 {
			// The numbers have 14 bits after the point.
			out = append(out, 0, 3, 0xc0, 0, 0xc0, 0, 0, 0, 0, 0, 0x40, 0, 0x40, 0)
		} else {
			out = append(out, rest[:size]...)
		}
		rest = rest[size:]
	}
	return out
}

// Inline decodes a font that a sheet holds in the address itself.
func Inline(u *url.URL) *content.Document {
	_, text, ok := strings.Cut(u.Opaque, ";base64,")
	if !ok {
		return nil
	}
	body, err := base64.StdEncoding.DecodeString(weburl.Unescape(text))
	if err != nil {
		return nil
	}
	return Document(body)
}

// Document holds the bytes of a font, whose type is known by how they start.
func Document(body []byte) *content.Document {
	doc := &content.Document{Body: body, MediaType: "font/ttf"}
	if bytes.HasPrefix(body, []byte("wOF2")) {
		doc.MediaType = "font/woff2"
	} else if bytes.HasPrefix(body, []byte("wOFF")) {
		doc.MediaType = "font/woff"
	}
	return doc
}
