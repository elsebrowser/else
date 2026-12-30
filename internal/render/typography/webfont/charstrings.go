package webfont

import "encoding/binary"

// A glyph of a CFF font is a short program that can call others, which can
// call others in turn, ten deep. A font of a few kilobytes whose programs
// each call the next several times describes more lines than there is
// memory for. So each glyph is followed as it would be drawn, counting what
// it reads, and a font with a glyph that reads too much is refused.
const (
	maxGlyphSteps = 1 << 16 // numbers and operators read to draw one glyph
	maxFontSteps  = 1 << 27 // and to draw every glyph of a font
	maxCalls      = 10      // programs within programs
	maxOperands   = 48      // numbers waiting for an operator
)

// index is a list of byte strings in a CFF table. Item i is from at[i] to
// at[i+1] of the table.
type index struct{ at []uint32 }

func (x index) count() int { return max(len(x.at)-1, 0) }

func (x index) item(table []byte, i int) []byte {
	if i < 0 || i >= x.count() {
		return nil
	}
	return table[x.at[i]:x.at[i+1]]
}

// readIndex reads the list that starts at an offset, and returns where it
// ends.
func readIndex(table []byte, at int) (list index, end int, ok bool) {
	if at < 0 || at+2 > len(table) {
		return index{}, 0, false
	}
	count := int(binary.BigEndian.Uint16(table[at:]))
	if count == 0 {
		return index{}, at + 2, true
	}
	if at+3 > len(table) {
		return index{}, 0, false
	}
	size := int(table[at+2])
	offsets := at + 3
	data := offsets + (count+1)*size - 1 // the offsets start at one
	if size < 1 || size > 4 || data > len(table) {
		return index{}, 0, false
	}
	list.at = make([]uint32, count+1)
	last := 1
	for i := range list.at {
		offset := 0
		for _, b := range table[offsets+i*size:][:size] {
			offset = offset<<8 | int(b)
		}
		if offset < last || data+offset > len(table) {
			return index{}, 0, false
		}
		last = offset
		list.at[i] = uint32(data + offset)
	}
	return list, data + last, true
}

// dict holds the entries of a CFF dictionary that say where things are.
type dict struct {
	charStrings, private, privateSize, subrs, fdArray, fdSelect int
	keyed                                                       bool // glyphs are in groups, each with its own programs
}

func readDict(data []byte) (d dict, ok bool) {
	var operands []int
	for len(data) > 0 {
		b := data[0]
		data = data[1:]
		switch {
		case b == 28 && len(data) >= 2:
			operands = append(operands, int(int16(binary.BigEndian.Uint16(data))))
			data = data[2:]
		case b == 29 && len(data) >= 4:
			operands = append(operands, int(int32(binary.BigEndian.Uint32(data))))
			data = data[4:]
		case b == 30:
			// A real number, in half bytes up to one that is 15.
			for done := false; !done; data = data[1:] {
				if len(data) == 0 {
					return d, false
				}
				done = data[0]>>4 == 15 || data[0]&15 == 15
			}
			operands = append(operands, 0)
		case b >= 32 && b <= 246:
			operands = append(operands, int(b)-139)
		case b >= 247 && b <= 250 && len(data) >= 1:
			operands = append(operands, (int(b)-247)*256+int(data[0])+108)
			data = data[1:]
		case b >= 251 && b <= 254 && len(data) >= 1:
			operands = append(operands, -(int(b)-251)*256-int(data[0])-108)
			data = data[1:]
		case b <= 21:
			operator := int(b)
			if b == 12 {
				if len(data) == 0 {
					return d, false
				}
				operator = 1200 + int(data[0])
				data = data[1:]
			}
			last := func(back int) int {
				if len(operands) < back {
					return -1
				}
				return operands[len(operands)-back]
			}
			switch operator {
			case 17:
				d.charStrings = last(1)
			case 18:
				d.privateSize, d.private = last(2), last(1)
			case 19:
				d.subrs = last(1)
			case 1230:
				d.keyed = true
			case 1236:
				d.fdArray = last(1)
			case 1237:
				d.fdSelect = last(1)
			}
			operands = operands[:0]
		default:
			return d, false
		}
		if len(operands) > maxOperands {
			return d, false
		}
	}
	return d, true
}

// localSubrs returns the programs that a private dictionary has for its
// glyphs to call, if any.
func localSubrs(table []byte, d dict) (index, bool) {
	if d.privateSize <= 0 {
		return index{}, true
	}
	if d.private < 0 || d.private+d.privateSize > len(table) {
		return index{}, false
	}
	private, ok := readDict(table[d.private : d.private+d.privateSize])
	if !ok {
		return index{}, false
	}
	if private.subrs <= 0 {
		return index{}, true
	}
	list, _, ok := readIndex(table, d.private+private.subrs)
	return list, ok
}

// saneCharStrings reports whether every glyph of a CFF table can be drawn
// by reading a sensible amount.
func saneCharStrings(table []byte) bool {
	if len(table) < 4 || table[0] != 1 {
		return false
	}
	_, at, ok := readIndex(table, int(table[2])) // names
	if !ok {
		return false
	}
	tops, at, ok := readIndex(table, at)
	if !ok || tops.count() != 1 {
		return false
	}
	top, ok := readDict(tops.item(table, 0))
	if !ok {
		return false
	}
	_, at, ok = readIndex(table, at) // strings
	if !ok {
		return false
	}
	global, _, ok := readIndex(table, at)
	if !ok {
		return false
	}
	glyphs, _, ok := readIndex(table, top.charStrings)
	if !ok {
		return false
	}
	// The programs that a glyph can call are those of its group, or the
	// font's if its glyphs are not in groups.
	groups := []index{{}}
	group := func(glyph int) int { return 0 }
	if !top.keyed {
		if groups[0], ok = localSubrs(table, top); !ok {
			return false
		}
	} else {
		fonts, _, ok := readIndex(table, top.fdArray)
		if !ok || fonts.count() == 0 {
			return false
		}
		groups = make([]index, fonts.count())
		for i := range groups {
			d, ok := readDict(fonts.item(table, i))
			if !ok {
				return false
			}
			if groups[i], ok = localSubrs(table, d); !ok {
				return false
			}
		}
		if group = glyphGroups(table, top.fdSelect, glyphs.count()); group == nil {
			return false
		}
	}
	left := maxFontSteps
	for glyph := range glyphs.count() {
		g := group(glyph)
		if g < 0 || g >= len(groups) {
			return false
		}
		steps := glyphSteps(table, glyphs.item(table, glyph), groups[g], global)
		if left -= steps; steps > maxGlyphSteps || left < 0 {
			return false
		}
	}
	return true
}

// glyphGroups returns a function that gives the group of each glyph, or nil
// if the table that says so is wrong.
func glyphGroups(table []byte, at, glyphs int) func(int) int {
	if at < 0 || at >= len(table) {
		return nil
	}
	data := table[at+1:]
	switch table[at] {
	case 0:
		if len(data) < glyphs {
			return nil
		}
		return func(glyph int) int { return int(data[glyph]) }
	case 3:
		// Each range has its first glyph and its group, and after the last
		// is the glyph that ends it.
		if len(data) < 2 {
			return nil
		}
		ranges := int(binary.BigEndian.Uint16(data))
		if data = data[2:]; len(data) < 3*ranges+2 {
			return nil
		}
		i := 0
		return func(glyph int) int {
			// Glyphs are asked for in order.
			for i+1 < ranges && glyph >= int(binary.BigEndian.Uint16(data[3*(i+1):])) {
				i++
			}
			if i >= ranges || glyph < int(binary.BigEndian.Uint16(data[3*i:])) {
				return -1
			}
			return int(data[3*i+2])
		}
	}
	return nil
}

// glyphSteps counts the numbers and operators read to draw a glyph, as the
// code that draws it reads them, and stops where that code would stop. It
// stops counting once there are too many.
func glyphSteps(table, code []byte, local, global index) (steps int) {
	var operands [maxOperands]int32
	var callers [maxCalls][]byte
	waiting, depth, hints := 0, 0, 0
	for len(code) > 0 && steps <= maxGlyphSteps {
		steps++
		b := code[0]
		code = code[1:]
		number, size := int32(0), -1
		switch {
		case b == 28:
			if size = 2; len(code) >= size {
				number = int32(int16(binary.BigEndian.Uint16(code)))
			}
		case b == 255:
			if size = 4; len(code) >= size {
				number = int32(binary.BigEndian.Uint32(code))
			}
		case b >= 32 && b <= 246:
			number, size = int32(b)-139, 0
		case b >= 247 && b <= 250:
			if size = 1; len(code) >= size {
				number = (int32(b)-247)*256 + int32(code[0]) + 108
			}
		case b >= 251:
			if size = 1; len(code) >= size {
				number = -(int32(b)-251)*256 - int32(code[0]) - 108
			}
		}
		if size >= 0 {
			if len(code) < size || waiting == maxOperands {
				return steps
			}
			code = code[size:]
			operands[waiting] = number
			waiting++
			continue
		}
		switch b {
		case 1, 3, 18, 23: // stems, which the masks have a bit for each of
			hints += waiting / 2
			waiting = 0
		case 19, 20: // masks
			hints += waiting / 2
			waiting = 0
			if skip := (hints + 7) / 8; len(code) >= skip {
				code = code[skip:]
			} else {
				return steps
			}
		case 10, 29: // calls
			subrs := local
			if b == 29 {
				subrs = global
			}
			count := subrs.count()
			bias := 32768
			if count < 1240 {
				bias = 107
			} else if count < 33900 {
				bias = 1131
			}
			if waiting == 0 || depth == maxCalls || count == 0 {
				return steps
			}
			waiting--
			i := int(operands[waiting]) + bias
			if i < 0 || i >= count {
				return steps
			}
			callers[depth] = code
			depth++
			code = subrs.item(table, i)
		case 11: // return
			if depth == 0 {
				return steps
			}
			depth--
			code = callers[depth]
		case 12: // the two curves that have an operator of two bytes
			if len(code) == 0 {
				return steps
			}
			takes := 0
			if code[0] == 34 {
				takes = 7
			} else if code[0] == 36 {
				takes = 9
			}
			if takes == 0 || waiting < takes {
				return steps
			}
			code = code[1:]
			waiting -= takes
		case 4, 5, 6, 7, 8, 21, 22, 24, 25, 26, 27, 30, 31: // moves, lines and curves
			waiting = 0
		default: // the end of the glyph, or an operator that isn't drawn
			return steps
		}
	}
	return steps
}
