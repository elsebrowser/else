package box

import (
	"strings"
	"unicode"
	"unicode/utf8"

	styles "github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/render/typography"
	"github.com/elsebrowser/else/internal/render/typography/bidi"
	"github.com/elsebrowser/else/internal/render/typography/linebreak"

	"golang.org/x/image/font"
	"golang.org/x/text/width"
)

// Spacing between scripts, and around full-width punctuation, as CSS Text 4
// asks for it: text-autospace, text-spacing-trim and word-space-transform.

const wideSpace = '\u3000'

// neighbour is the character that the text so far ends with, when what comes
// next can be spaced from it.
type neighbour struct {
	ch   rune
	size float64
	wide bool // it is as wide as an ideograph
	shut int  // one more than the item it is, if that can be trimmed for what comes next
}

// ideograph reports whether a character is one that letters are spaced from.
func ideograph(ch rune) bool {
	return ch >= 0x3041 && ch <= 0x30ff && !unicode.IsPunct(ch) || ch >= 0x31c0 && ch <= 0x31ff || ch >= 0x2e80 && unicode.Is(unicode.Han, ch)
}

func fullWidth(ch rune) bool {
	kind := width.LookupRune(ch).Kind()
	return kind == width.EastAsianWide || kind == width.EastAsianFullwidth
}

// widened is a character as text-transform: full-width changes it.
func widened(ch rune) rune {
	if wide := width.LookupRune(ch).Wide(); wide != 0 {
		return wide
	}
	return ch
}

// autospace returns the space between two characters that are next to each other.
func autospace(s *styles.Inherited, a, b rune) unit {
	if s.Autospace == "no-autospace" || ideograph(a) == ideograph(b) {
		return 0
	}
	if ideograph(b) {
		a, b = b, a
	}
	all := s.Autospace == "" || s.Autospace == "auto"
	switch {
	case unicode.IsLetter(b):
		if !all && !strings.Contains(s.Autospace, "ideograph-alpha") {
			return 0
		}
	case unicode.Is(unicode.Nd, b):
		if !all && !strings.Contains(s.Autospace, "ideograph-numeric") {
			return 0
		}
	case all && strings.ContainsRune("!#%&*?@", b) && tongue(s) == "zh":
	default:
		return 0
	}
	if fullWidth(b) {
		return 0
	}
	return units(s.AutospaceSize * s.Size)
}

func tongue(s *styles.Inherited) string {
	lang, _, _ := strings.Cut(strings.ToLower(s.Language), "-")
	return lang
}

// traditional reports whether text is in Traditional Chinese, whose stops are
// in the middle of their squares.
func traditional(s *styles.Inherited) bool {
	lang := strings.ToLower(s.Language)
	return tongue(s) == "zh" && (strings.Contains(lang, "hant") || strings.HasSuffix(lang, "-tw") || strings.HasSuffix(lang, "-hk") || strings.HasSuffix(lang, "-mo"))
}

func opens(ch rune) bool {
	return ch == '‘' || ch == '“' || ch >= 0x3000 && unicode.Is(unicode.Ps, ch)
}

func closes(s *styles.Inherited, ch rune) bool {
	switch ch {
	case '’', '”':
		return true
	case '、', '。', '，', '．':
		return !traditional(s)
	case '：', '；':
		return tongue(s) == "zh" && !traditional(s)
	}
	return ch >= 0x3000 && unicode.Is(unicode.Pe, ch)
}

// centred reports whether a character has room on both sides of it, given that
// it neither opens nor closes.
func centred(ch rune) bool {
	return strings.ContainsRune("\u00b7\u2027\u30fb\u3000、。，．：；", ch)
}

// slim returns how much narrower the font can make full-width punctuation.
func (br *breaker) slim(s *styles.Inherited, ch rune) unit {
	if s.SpacingTrim == "space-all" {
		return 0
	}
	for _, tag := range []string{"halt", "palt", "vhal", "vpal", "hwid", "pwid"} {
		if strings.Contains(s.Features, tag) {
			return 0
		}
	}
	return font.MeasureString(br.run.face, string(ch)) - font.MeasureString(br.e.faces.Face(s.Half()), string(ch))
}

// halve makes an item half as wide, or as wide as it was.
func (it *Item) halve(on bool) {
	if it.slim == 0 || it.thin == on {
		return
	}
	if it.thin = on; on {
		it.Width -= it.slim
	} else {
		it.Width += it.slim
	}
}

// style is what an item's text is measured and drawn with.
func (it *Item) style() typography.Style {
	if it.cursive {
		s := it.Box.Style.Style
		s.LetterSpacing = 0
		return s
	}
	if it.thin {
		return it.Box.Style.Style.Half()
	}
	return it.Box.Style.Style
}

// word adds text that has no space in it that can collapse, or is only a space.
// It goes in as several items where there are spaces to add or take away.
func (br *breaker) word(text string, soft bool) {
	s := &br.run.box.Style.Inherited
	widens := strings.Contains(s.TextTransform, "full-width")
	plain := br.beside.ch < 0x2e80
	for i := 0; i < len(text) && plain; i++ {
		plain = text[i] < 0xe2
	}
	if plain || collapses(text) {
		br.piece(text, soft, false)
		if rest := strings.TrimRightFunc(text, unicode.IsMark); collapses(text) {
			br.beside = neighbour{}
		} else if rest != "" {
			last, _ := utf8.DecodeLastRuneInString(rest)
			if widens {
				last = widened(last)
			}
			br.beside = neighbour{ch: last, size: s.Size}
		}
		return
	}
	start, cut := 0, false
	flush := func(end int) {
		if end > start {
			br.piece(text[start:end], soft && !cut, cut)
			start, cut = end, true
		}
	}
	for i, ch := range text {
		// A neutral closing quote uses the same punctuation metrics
		// whether it follows the RTL text directly or in another inline.
		if i > 0 && unicode.Is(unicode.Quotation_Mark, ch) && bidi.RightToLeft(br.beside.ch) {
			flush(i)
		}
		if ch == linebreak.ZeroSpace && s.WordSpace != "" {
			flush(i)
			br.swap(s)
			start, soft = i+len(zeroText), false
			continue
		}
		if unicode.IsMark(ch) || ch == linebreak.SoftHyphen {
			continue // part of the character before it
		}
		if widens {
			ch = widened(ch)
		}
		before := br.beside
		at := s
		if i == 0 && br.opened > 0 {
			// The space is outside a box that starts here.
			if out := br.tokens[len(br.tokens)-br.opened].Box.Parent; out != nil {
				at = &out.Style.Inherited
			}
		}
		if gap := autospace(at, before.ch, ch); gap != 0 {
			flush(i)
			br.lead = gap
		}
		now := neighbour{ch: ch, size: s.Size, wide: ch >= 0x3000}
		opening, closing := opens(ch), closes(s, ch)
		if before.shut > 0 && (closing || centred(ch) || unicode.In(ch, unicode.Pe, unicode.Pf) || opening && s.Size > before.size) {
			flush(i)
			br.tokens[before.shut-1].halve(true)
		}
		all := s.SpacingTrim == "trim-all"
		if opening || closing || all && ch != wideSpace && centred(ch) {
			if slim := br.slim(s, ch); slim > 0 {
				now.wide = true
				flush(i)
				_, size := utf8.DecodeRuneInString(text[i:])
				end := i + size
				for end < len(text) {
					mark, size := utf8.DecodeRuneInString(text[end:])
					if !unicode.IsMark(mark) {
						break
					}
					end += size
				}
				flush(end)
				it := &br.tokens[len(br.tokens)-1]
				it.slim, it.opens = slim, opening
				after := opens(before.ch) || centred(before.ch) || unicode.In(before.ch, unicode.Ps, unicode.Pi) ||
					before.wide && before.size >= s.Size && closes(s, before.ch)
				it.halve(all || opening && after)
				if closing {
					now.shut = len(br.tokens)
				}
			}
		}
		br.beside = now
	}
	flush(len(text))
}

// swap adds the space that word-space-transform puts in place of a zero-width
// one. It joins the spaces beside it as one written there would.
func (br *breaker) swap(s *styles.Inherited) {
	if br.spaced && folds(s) {
		return
	}
	text := " "
	if s.WordSpace == "ideographic-space" {
		text = string(wideSpace)
	}
	carried := br.run.rest
	text, w := typography.MeasureCached(br.run.widths, s.Style, br.run.face, br.transform(s, text), &br.run.rest)
	k := br.run.box
	br.push(Item{Text: text, Box: k, Chain: k.Chain, Width: w, part: float32(br.run.rest - carried), space: true, swapped: true, extent: br.run.extent, up: br.run.up, anchor: br.run.anchor})
	br.spaced, br.last, br.prev, br.opened = folds(s), atSpace, linebreak.ZeroSpace, 0
	br.beside = neighbour{}
}

// filled reports whether any of the items is more than the edge of a box.
func filled(items []Item) bool {
	for i := range items {
		if items[i].Text != "" || items[i].Frag != nil {
			return true
		}
	}
	return false
}

// swaps returns the width of the replaced spaces at the end of the current line,
// which take no room if nothing but the edges of boxes follows.
func (l *liner) swaps() (sum unit) {
	for i := len(l.items) - 1; i >= 0; i-- {
		if it := &l.items[i]; it.swapped {
			sum += it.Width
		} else if it.Text != "" || it.Frag != nil {
			break
		}
	}
	return sum
}

// head fits the start of the word to the start of a line, if it is there. No
// space goes before it, and an opening bracket can be trimmed.
func (l *liner) head() {
	if filled(l.items) {
		return
	}
	for i := range l.word {
		it := &l.word[i]
		l.wordWidth -= it.lead
		it.lead = 0
		if it.Text == "" && it.Frag == nil {
			continue
		}
		if it.opens {
			before := it.Width
			switch it.Box.Style.SpacingTrim {
			case "trim-start", "trim-both", "trim-all":
				it.halve(true)
			case "space-first":
				it.halve(l.wrapped)
			default:
				it.halve(false)
			}
			l.wordWidth += it.Width - before
		}
		return
	}
}

// foot trims the closing bracket at the end of the word when that makes it fit
// on the line, which it is too wide for by over.
func (l *liner) foot(over unit) bool {
	it := lastWord(l.word)
	if it == nil || it.opens || it.thin || it.slim < over {
		return false
	}
	// Chrome does this for brackets and quotes, not for the stops and commas.
	if last, _ := utf8.DecodeLastRuneInString(it.Text); !unicode.In(last, unicode.Pe, unicode.Pf) {
		return false
	}
	it.halve(true)
	l.wordWidth -= it.slim
	return true
}
