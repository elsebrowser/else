package typography

import (
	"encoding/binary"
	"os"
	"sync"

	"github.com/coalaura/fonts"
)

// Cache the immutable font data, never a mutable layout or paint face.
// Only fixed filenames below can reach the local SFNT repair path.
var sanFrancisco = [2]func() *WebFont{appleFont("SFNS"), appleFont("SFNSItalic")}
var sanFranciscoMono = [2]func() *WebFont{appleFont("SFNSMono"), appleFont("SFNSMonoItalic")}
var sanFranciscoRounded = appleFont("SFNSRounded")

// SystemFont returns the macOS font for a generic family. The fonts Apple offers
// to download, such as SF Pro and SF Mono, are not these and may not be installed.
func SystemFont(family string, italic bool) *WebFont {
	i := 0
	if italic {
		i = 1
	}
	switch family {
	case "-apple-system", "blinkmacsystemfont", "system-ui", "-apple-system-font":
		return sanFrancisco[i]()
	case "ui-monospace":
		return sanFranciscoMono[i]()
	case "ui-rounded":
		if !italic {
			return sanFranciscoRounded()
		}
	}
	return nil
}

func appleFont(name string) func() *WebFont {
	return sync.OnceValue(func() *WebFont {
		data, err := os.ReadFile("/System/Library/Fonts/" + name + ".ttf")
		if err != nil {
			return nil
		}
		raw, err := fonts.Decode(data)
		if err != nil && fixAppleHead(data) {
			raw, err = fonts.Decode(data)
		}
		if err != nil || !raw.IsVariable() {
			return nil
		}
		v, err := raw.Variations()
		if err != nil {
			return nil
		}
		trak, _ := raw.Table("trak")
		return &WebFont{
			Source: raw, Axes: v.Axes, System: true, variants: new(variants),
			pairs: fontPairs(raw), marks: fontMarks(raw),
			track: normalTrack(trak, raw.UnitsPerEm()),
		}
	})
}

// Some macOS releases ship SFNS with stale head checksums. Recalculate
// only those two fields on our private read buffer, then validate normally.
func fixAppleHead(data []byte) bool {
	be := binary.BigEndian
	if len(data) < 12 || len(data)%4 != 0 || be.Uint32(data) != 0x10000 {
		return false
	}
	end := 12 + 16*int(be.Uint16(data[4:]))
	if end > len(data) {
		return false
	}
	for i := 12; i < end; i += 16 {
		entry := data[i : i+16]
		if string(entry[:4]) != "head" {
			continue
		}
		off, n := int(be.Uint32(entry[8:])), int(be.Uint32(entry[12:]))
		if off < end || off%4 != 0 || n != 54 || off > len(data)-56 {
			return false
		}
		head := data[off : off+56]
		be.PutUint32(head[8:], 0)
		be.PutUint32(entry[4:], sfntSum(head))
		be.PutUint32(head[8:], 0xB1B0AFBA-sfntSum(data))
		return true
	}
	return false
}

func sfntSum(data []byte) uint32 {
	var sum uint32
	for len(data) >= 4 {
		sum += binary.BigEndian.Uint32(data)
		data = data[4:]
	}
	return sum
}
