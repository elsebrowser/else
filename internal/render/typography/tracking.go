package typography

import "encoding/binary"

// The normal horizontal track in Apple's 'trak' table is a series of
// size-dependent advance adjustments, independent of the opsz axis.
// https://developer.apple.com/fonts/TrueType-Reference-Manual/RM06/Chap6trak.html
type trackingPoint struct{ size, em float64 }
type tracking []trackingPoint

func normalTrack(data []byte, units uint16) tracking {
	be := binary.BigEndian
	if units == 0 || len(data) < 12 || be.Uint32(data) != 0x10000 || be.Uint16(data[4:]) != 0 {
		return nil
	}
	h := int(be.Uint16(data[6:]))
	if h < 12 || h > len(data)-8 {
		return nil
	}
	count, n := int(be.Uint16(data[h:])), int(be.Uint16(data[h+2:]))
	sizes := int(be.Uint32(data[h+4:]))
	if n == 0 || h+8+8*count > len(data) || sizes < 0 || sizes > len(data)-4*n {
		return nil
	}
	for i := range count {
		entry := data[h+8+i*8:]
		if be.Uint32(entry) != 0 {
			continue
		}
		values := int(be.Uint16(entry[6:]))
		if values > len(data)-2*n {
			return nil
		}
		points := make(tracking, n)
		for j := range points {
			size := float64(int32(be.Uint32(data[sizes+4*j:]))) / 65536
			if size <= 0 || j > 0 && size <= points[j-1].size {
				return nil
			}
			points[j] = trackingPoint{size, float64(int16(be.Uint16(data[values+2*j:]))) / float64(units)}
		}
		return points
	}
	return nil
}

func (t tracking) at(size float64) float64 {
	if len(t) == 0 || size <= 0 {
		return 0
	}
	for i, b := range t {
		if size <= b.size {
			if i == 0 {
				return b.em
			}
			a := t[i-1]
			return a.em + (b.em-a.em)*(size-a.size)/(b.size-a.size)
		}
	}
	return t[len(t)-1].em
}
