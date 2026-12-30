package box

import (
	"strings"
	"unicode"
	"unicode/utf8"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/lib/affine"
	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/render/typography"
	"github.com/elsebrowser/else/internal/render/typography/bidi"
)

// orient keeps wide clusters upright within a sideways run. Preserve the
// original break opportunity and leading space only on the first piece.
func (br *breaker) orient(it Item) bool {
	s := &it.Box.Style.Inherited
	var advance float64
	start := 0
	emit := func(part string, upright bool) {
		t := it
		t.Text, t.upright, t.part = part, upright, 0
		t.hyphen = it.hyphen && start+len(part) == len(it.Text)
		if upright {
			t.vert = true
			t.Width = br.e.uprightWidth(s, advance)
		} else {
			_, t.Width = br.e.faces.Measure(s.Style, part)
		}
		br.push(t)
		it.soft, it.lead = false, 0
		start += len(part)
	}
	for i, cluster := range typography.Clusters(it.Text) {
		r, _ := utf8.DecodeRuneInString(cluster)
		wide := fullWidth(r) || r >= 0x3000 && r < 0x3100
		if !wide && !s.UprightText {
			continue
		}
		advance = s.Style.VerticalAdvance(r)
		if s.UprightText {
			if r == '\t' || unicode.Is(unicode.Mongolian, r) {
				continue
			}
		} else if strings.ContainsRune("－＜＝＞", r) {
			continue
		}
		if i > start {
			emit(it.Text[start:i], false)
		}
		emit(cluster, true)
	}
	if start > 0 && start < len(it.Text) {
		emit(it.Text[start:], false)
	}
	return start > 0
}

// uprightWidth is the length of the line that an upright letter takes, from its
// advance in ems. That is 0 in a font that has no heights for its glyphs.
func (e *engine) uprightWidth(s *styles.Inherited, advance float64) unit {
	if advance == 0 {
		advance = 1
	}
	return units(advance*e.faces.UsedSize(s.Style) + s.LetterSpacing)
}

// combine makes a horizontal composition act as one character on a vertical
// line. A longer run of digits stays together in its ordinary orientation.
func (br *breaker) combine(text string, limit uint8) {
	s := &br.run.box.Style.Inherited
	if limit == 1 {
		br.passed += len(text)
		if folds(s) {
			text = strings.Join(strings.FieldsFunc(text, func(r rune) bool { return strings.ContainsRune(" \t\r\n\f", r) }), " ")
			// An inline containing only spaces still forms a composition.
			// Ignore collapsed whitespace between block children.
			if text == "" && len(br.run.box.Chain) > 0 {
				text = " "
			}
		}
		br.upright(typography.Visible(br.transform(s, text)))
		return
	}
	start := 0
	for i := 0; i < len(text); {
		if text[i] < '0' || text[i] > '9' {
			i++
			continue
		}
		j := i
		for j < len(text) && text[j] >= '0' && text[j] <= '9' {
			j++
		}
		if j-i <= int(limit) {
			br.words(text[start:i])
			br.upright(text[i:j])
			br.passed += j - i
			start = j
		}
		i = j
	}
	br.words(text[start:])
}

func (br *breaker) upright(text string) {
	if text == "" {
		return
	}
	k := br.run.box
	br.push(Item{Box: k, Chain: k.Chain, Text: text, Width: units(k.Style.Size), extent: br.run.extent, up: br.run.up, anchor: br.run.anchor, upright: true})
	br.spaced, br.opened, br.beside = false, 0, neighbour{}
	br.last = atText
}

// Upright glyphs use the physical line box. Compress only the horizontal
// advance, keeping the font's full height and the ancestor transform.
func (p *painter) upright(cmd *paint.Command, target *spot, line Line, bounds rect, it Item) {
	cell := line.verticalRect(bounds.Sub(target.at), false, 0).Add(target.at)
	s := it.style()
	if it.vert {
		s = s.VerticalForm()
	}
	s, slant := s.Upright()
	s, width := p.e.faces.Combined(s, it.Text)
	cmd.Style = p.font(s)
	level, _ := bidi.Base([]rune(it.Text))
	cmd.RTL, cmd.Joined = level == 1, false
	if parent := it.Box.Parent; parent != nil && (parent.Style.Bidi == "bidi-override" || parent.Style.Bidi == "isolate-override") {
		cmd.RTL = parent.Style.RTL
	}
	lineSize := p.e.leading(&it.Box.Style.Inherited)
	font := p.e.glyphs(&it.Box.Style.Inherited)
	// Keep the glyph on its own baseline even when a taller sibling
	// determines the line box, or vertical-align moves this run.
	x := cell.Max.X - line.Ascent + it.up + (lineSize.rise-lineSize.drop)/2
	y := (cell.Min.Y + cell.Max.Y) / 2
	cmd.Dot = pt(x-width/2, y+px(((lineSize.rise-lineSize.drop)/2).Round()))
	cmd.Bounds = snap(box(cmd.Dot.X, cmd.Dot.Y-font.rise, cmd.Dot.X+width, cmd.Dot.Y+font.drop))
	em := units(p.e.faces.UsedSize(s))
	if narrow := width > em && em > 0; narrow || slant != 0 {
		m := affine.Matrix{1, 0, 0, slant, 1, 0}.Around(pixels(x), pixels(y))
		if narrow {
			m = m.Mul(affine.Matrix{float64(em) / float64(width), 0, 0, 0, 1, 0}.Around(pixels(x), pixels(y)))
		}
		if target.m != nil {
			m = target.m.Mul(m)
		}
		target.m = &m
	}
}
