package ipc

import (
	"encoding/binary"
	"errors"
	"math"
)

// Little-endian run, link and cursor counts followed by text runs, link
// fragments and then cursor areas.
// Each record has four signed bounds and four unsigned fields (group, flags,
// UTF-8 byte count, end count), signed x positions per UTF-16 unit, then unpadded text.
func EncodeGeometry(runs, links, cursors []Run) ([]byte, error) {
	groups := [...][]Run{runs, links, cursors}
	size := uint64(12)
	for _, group := range groups {
		for _, r := range group {
			size += 32 + 4*uint64(len(r.Ends)) + uint64(len(r.Text))
			if size > math.MaxUint32 || size > math.MaxInt {
				return nil, errors.New("layout geometry too large")
			}
		}
	}
	data := make([]byte, 0, size)
	put := func(v int) { data = binary.LittleEndian.AppendUint32(data, uint32(v)) }
	signed := func(v int) bool {
		if v < math.MinInt32 || v > math.MaxInt32 {
			return false
		}
		put(v)
		return true
	}
	for _, group := range groups {
		put(len(group))
	}
	for _, group := range groups {
		for _, r := range group {
			if !signed(r.Bounds.Min.X) || !signed(r.Bounds.Min.Y) || !signed(r.Bounds.Max.X) || !signed(r.Bounds.Max.Y) {
				return nil, errors.New("layout bounds exceed binary-v2 range")
			}
			put(r.Group)
			flags := 0
			if r.Inert {
				flags |= 1
			}
			if r.Joined {
				flags |= 2
			}
			if r.RTL {
				flags |= 4
			}
			if r.Paragraph {
				flags |= 8
			}
			put(flags)
			put(len(r.Text))
			put(len(r.Ends))
			for _, x := range r.Ends {
				if !signed(x) {
					return nil, errors.New("text position exceeds binary-v2 range")
				}
			}
			data = append(data, r.Text...)
		}
	}
	return data, nil
}
