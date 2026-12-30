package content

import (
	"encoding/binary"
	"image"
)

// MovieSize returns the size at which an MP4, QuickTime or WebM movie is shown, from
// the track header near its start. The data can be cut short. The size is zero
// if the header is not in it.
func MovieSize(data []byte) image.Point {
	if len(data) >= 4 && binary.BigEndian.Uint32(data) == 0x1a45dfa3 {
		// Segment, Tracks, TrackEntry, Video.
		return webmSize(data, []uint64{0x18538067, 0x1654ae6b, 0xae, 0xe0})
	}
	return movieSize(data, 0)
}

func movieSize(data []byte, depth int) image.Point {
	for len(data) >= 8 {
		size, start := uint64(binary.BigEndian.Uint32(data)), 8
		if size == 1 && len(data) >= 16 {
			size, start = binary.BigEndian.Uint64(data[8:]), 16
		} else if size == 0 {
			size = uint64(len(data)) // it runs to the end of the file
		}
		if size < uint64(start) {
			break
		}
		end := int(min(size, uint64(len(data))))
		body := data[start:end]
		switch kind := string(data[4:8]); {
		case depth == 0 && kind == "moov" || depth == 1 && kind == "trak":
			// Sound has a track too, with no size.
			if p := movieSize(body, depth+1); p.X > 0 {
				return p
			}
		case depth == 2 && kind == "tkhd" && len(body) > 0:
			matrix := 40
			if body[0] == 1 {
				matrix = 52 // its times are longer
			} else if body[0] != 0 {
				return image.Point{}
			}
			if len(body) < matrix+44 {
				return image.Point{}
			}
			// The size has 16 bits of fraction.
			field := func(at int) int { return int(binary.BigEndian.Uint32(body[matrix+at:])) }
			p := image.Pt(field(36)>>16, field(40)>>16)
			if field(0) == 0 && field(4) != 0 {
				p.X, p.Y = p.Y, p.X // it is turned on its side
			}
			if p.X < 1 || p.Y < 1 {
				return image.Point{}
			}
			return p
		}
		data = data[end:]
	}
	return image.Point{}
}

// EBML encodes the field length in the position of the first set bit.
// Element IDs keep that bit, sizes do not.
func ebmlField(data []byte, id bool) (uint64, []byte) {
	if len(data) == 0 || data[0] == 0 {
		return 0, nil
	}
	mask, n := byte(128), 1
	for data[0]&mask == 0 {
		mask >>= 1
		n++
	}
	if n > len(data) || id && n > 4 {
		return 0, nil
	}
	v := uint64(data[0])
	if !id {
		v &^= uint64(mask)
	}
	for _, b := range data[1:n] {
		v = v<<8 | uint64(b)
	}
	return v, data[n:]
}

func webmSize(data []byte, path []uint64) image.Point {
	var p image.Point
	for len(data) > 0 {
		id, rest := ebmlField(data, true)
		size, body := ebmlField(rest, false)
		if body == nil {
			break
		}
		end := min(uint64(len(body)), size)
		data = body[end:]
		if len(path) > 0 {
			if id == path[0] {
				if found := webmSize(body[:end], path[1:]); found.X > 0 {
					return found
				}
			}
			continue
		}
		if end != size || size > 4 || id != 0xb0 && id != 0xba {
			continue
		}
		v := 0
		for _, b := range body[:end] {
			v = v<<8 | int(b)
		}
		if v < 1 || v > 65535 {
			continue
		}
		if id == 0xb0 {
			p.X = v
		} else {
			p.Y = v
		}
		if p.X > 0 && p.Y > 0 {
			return p
		}
	}
	return image.Point{}
}
