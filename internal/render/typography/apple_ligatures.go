package typography

import (
	ot "github.com/elsebrowser/else/internal/render/typography/opentype"

	"golang.org/x/image/font/sfnt"
)

// appleLigatures lists the common ligatures that a font's morx table turns on
// by itself, among some glyphs. The table has a state machine rather than a
// list, so this follows it from each glyph that starts a ligature.
func appleLigatures(t ot.Table, glyphs []uint16) (out []found) {
	chain := t.At(8)
	for range min(t.U32(4), 16) {
		defaults, size, features := chain.U32(0), chain.U32(4), min(chain.U32(8), 1024)
		common := 0
		for i := range features {
			if f := chain.At(16 + 12*i); f.U16(0) == 1 && f.U16(2) == 2 {
				common |= f.U32(4)
			}
		}
		sub := chain.At(16 + 12*features)
		for range min(chain.U32(12), 256) {
			n := sub.U32(0)
			if n < 12 || n > len(sub) {
				break
			}
			if sub.U32(4)&0xff == 2 && sub.U32(8)&defaults&common != 0 {
				out = append(out, ligatureStates(sub[12:n], glyphs)...)
			}
			sub = sub.At(n)
		}
		chain = chain.At(size)
	}
	return out
}

// ligatureStates follows one state machine.
func ligatureStates(t ot.Table, glyphs []uint16) (out []found) {
	const longest = 4 // a machine can take a letter any number of times
	classes := t.U32(0)
	lookup, states, entries := t.Offset32(4), t.Offset32(8), t.Offset32(12)
	actions, components, ligatures := t.Offset32(16), t.Offset32(20), t.Offset32(24)
	class := map[uint16]int{}
	for _, g := range glyphs {
		if c := lookup.AppleClass(int(g), true); c >= 4 && c < classes {
			class[g] = c
		}
	}
	var follow func(state int, stack []uint16)
	follow = func(state int, stack []uint16) {
		for _, g := range glyphs {
			c, ok := class[g]
			if !ok || len(out) == maxLigatures {
				continue
			}
			entry := entries.At0(6 * states.U16(2*(state*classes+c)))
			next, flags := entry.U16(0), entry.U16(2)
			if flags&0x8000 == 0 { // the glyph is not part of a ligature
				continue
			}
			row := append(stack[:len(stack):len(stack)], g)
			if flags&0x2000 != 0 {
				if glyph := joined(actions.At0(4*entry.U16(4)), row, components, ligatures); glyph != 0 {
					out = append(out, found{row[0], ligature{rest: row[1:], glyph: glyph}})
				}
				continue
			}
			if len(row) < longest {
				follow(next, row)
			}
		}
	}
	follow(0, nil)
	return out
}

// joined returns the glyph that some actions make of all of a row of glyphs,
// or 0 if they join only the last of them.
func joined(t ot.Table, row []uint16, components, ligatures ot.Table) uint16 {
	sum := 0
	for i := range row {
		action := t.U32(4 * i)
		offset := action & 0x3fffffff
		if offset&0x20000000 != 0 {
			offset -= 0x40000000
		}
		sum += components.U16(2 * (int(row[len(row)-1-i]) + offset))
		if action&0xc0000000 != 0 {
			if i == len(row)-1 {
				return uint16(ligatures.U16(2 * sum))
			}
			return 0
		}
	}
	return 0
}

// staticLigatures finds the common ligatures of a static font that have a
// character of their own, which then stands for them.
func staticLigatures(f *sfnt.Font, morx ot.Table) *ligatures {
	if len(morx) == 0 {
		return nil
	}
	var buf sfnt.Buffer
	l := &ligatures{glyphs: map[rune]uint16{}, first: map[uint16][]ligature{}}
	var letters []uint16
	for r := rune('!'); r < 0x250; r++ {
		if g, err := f.GlyphIndex(&buf, r); err == nil && g != 0 {
			l.glyphs[r] = uint16(g)
			letters = append(letters, uint16(g))
		}
	}
	char := map[uint16]rune{}
	for r := rune(0xfb00); r <= 0xfb06; r++ {
		if g, err := f.GlyphIndex(&buf, r); err == nil && g != 0 {
			char[uint16(g)] = r
		}
	}
	for _, c := range appleLigatures(morx, letters) {
		if c.r = char[c.glyph]; c.r != 0 {
			l.first[c.first] = append(l.first[c.first], c.ligature)
		}
	}
	if len(l.first) == 0 {
		return nil
	}
	return l
}
