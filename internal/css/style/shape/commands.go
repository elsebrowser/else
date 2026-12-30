// Package shape parses CSS shape() and path() commands, aligns them for
// interpolation and traces their outlines at a given box size.
package shape

import (
	"math"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/grammar"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"
	"github.com/elsebrowser/else/internal/render/paint"
)

// maxCommands is how many commands a shape() can have.
const maxCommands = 4096

// Text is a shape() as it is written, in its standard form.
type Text struct {
	evenOdd  bool
	commands []commandText // the first moves to where it starts from
}

type commandText struct {
	verb     string
	by       bool
	to       string // a position, a pair of lengths or one length
	controls []controlText
	radii    []string
	cw       bool
	large    bool
	turn     string // empty for none
}

type controlText struct {
	at   string
	from string // empty for the usual place, which is the start for by and the origin for to
}

// commandReader reads the words of one command.
type commandReader struct {
	readPosition func(string) (string, bool)
	t            []syntax.Token
	ok           bool
}

func (r *commandReader) word(name string) bool {
	if len(r.t) == 0 || r.t[0].Function || r.t[0].Folded != name {
		return false
	}
	r.t = r.t[1:]
	return true
}

var (
	shapeLength = grammar.Bounds{Low: math.Inf(-1), High: math.Inf(1)}
	lengthKinds = []int{value.KindLength, value.KindPercent}
)

func (r *commandReader) length() string {
	if len(r.t) == 0 {
		r.ok = false
		return ""
	}
	text, ok := shapeLength.Number(r.t[0], lengthKinds)
	r.ok = r.ok && ok
	r.t = r.t[1:]
	return text
}

// until takes the words before any of some others.
func (r *commandReader) until(names ...string) string {
	n := 0
	for n < len(r.t) && !slices.Contains(names, r.t[n].Folded) {
		n++
	}
	var words []string
	for _, t := range r.t[:n] {
		words = append(words, t.Text)
	}
	r.t = r.t[n:]
	return strings.Join(words, " ")
}

func (r *commandReader) position(names ...string) string {
	text, ok := r.readPosition(r.until(names...))
	r.ok = r.ok && ok && !syntax.WideKeyword(text)
	return text
}

func (r *commandReader) control(by bool) controlText {
	var c controlText
	if by {
		c.at = r.length() + " " + r.length()
	} else {
		c.at = r.position("/", "from")
	}
	if !r.word("from") {
		return c
	}
	for _, t := range strings.Fields(c.at) {
		// Only a pair of lengths can be measured from somewhere.
		if t == "left" || t == "right" || t == "top" || t == "bottom" || t == "center" {
			r.ok = false
		}
	}
	switch {
	case r.word("start"):
		c.from = "start"
	case r.word("end"):
		c.from = "end"
	case r.word("origin"):
		c.from = "origin"
	default:
		r.ok = false
	}
	if by && c.from == "start" || !by && c.from == "origin" {
		c.from = ""
	}
	return c
}

// Read parses shape() arguments using the object-position grammar for coordinates.
func Read(args []syntax.Token, position func(string) (string, bool)) (*Text, bool) {
	s := &Text{}
	for i, r := 0, (commandReader{ok: true, readPosition: position}); ; i++ {
		n := slices.IndexFunc(args, func(t syntax.Token) bool { return t.Text == "," })
		last := n < 0
		if last {
			n = len(args)
		}
		if r.t = args[:n]; i == 0 {
			s.evenOdd = r.word("evenodd")
			if !s.evenOdd {
				r.word("nonzero")
			}
			if !r.word("from") {
				return nil, false
			}
			s.commands = append(s.commands, commandText{verb: "move", to: r.position()})
		} else {
			s.commands = append(s.commands, r.command())
		}
		if !r.ok || len(r.t) > 0 || i > maxCommands {
			return nil, false
		}
		if last {
			return s, i > 0
		}
		args = args[n+1:]
	}
}

func (r *commandReader) command() commandText {
	var c commandText
	for _, verb := range []string{"move", "line", "hline", "vline", "curve", "smooth", "arc", "close"} {
		if r.word(verb) {
			c.verb = verb
			break
		}
	}
	switch c.verb {
	case "":
		r.ok = false
		return c
	case "close":
		return c
	}
	if c.by = r.word("by"); !c.by && !r.word("to") {
		r.ok = false
		return c
	}
	switch side := (c.verb == "hline" || c.verb == "vline"); {
	case side && !c.by && len(r.t) > 0 && slices.Contains(axisSides[c.verb], r.t[0].Folded):
		c.to = r.t[0].Folded
		r.t = r.t[1:]
	case side:
		c.to = r.length()
	case c.by:
		c.to = r.length() + " " + r.length()
	default:
		c.to = r.position("with", "of")
	}
	switch c.verb {
	case "curve", "smooth":
		if !r.word("with") {
			r.ok = r.ok && c.verb == "smooth"
			return c
		}
		c.controls = append(c.controls, r.control(c.by))
		if c.verb == "curve" && r.word("/") {
			c.controls = append(c.controls, r.control(c.by))
		}
	case "arc":
		if !r.word("of") {
			r.ok = false
			return c
		}
		c.radii = append(c.radii, r.length())
		if len(r.t) > 0 {
			if _, ok := shapeLength.Number(r.t[0], lengthKinds); ok {
				c.radii = append(c.radii, r.length())
			}
		}
		r.arc(&c)
	}
	return c
}

// arc reads the words that follow the radii, in any order.
func (r *commandReader) arc(c *commandText) {
	var sweep, size, turn bool
	for len(r.t) > 0 && r.ok {
		switch word := r.t[0].Folded; {
		case !sweep && (word == "cw" || word == "ccw"):
			sweep, c.cw = true, word == "cw"
		case !size && (word == "large" || word == "small"):
			size, c.large = true, word == "large"
		case !turn && word == "rotate" && len(r.t) > 1:
			r.t = r.t[1:]
			text, ok := shapeLength.Number(r.t[0], []int{value.KindAngle})
			if x, err := value.Number(r.t[0].Text); err == nil && x == 0 {
				text, ok = "0deg", true
			}
			turn, r.ok = true, ok
			if x, _, plain := value.Dimension(text); !plain || x != 0 {
				c.turn = text
			}
		default:
			r.ok = false
			return
		}
		r.t = r.t[1:]
	}
}

// axisSides are the names of places along an axis, from its start.
var axisSides = map[string][]string{
	"hline": {"left", "x-start", "center", "right", "x-end"},
	"vline": {"top", "y-start", "center", "bottom", "y-end"},
}

func (s *Text) String() string {
	var b strings.Builder
	b.WriteString("shape(")
	if s.evenOdd {
		b.WriteString("evenodd ")
	}
	for i, c := range s.commands {
		if i == 0 {
			b.WriteString("from " + c.to)
			continue
		}
		b.WriteString(", " + c.verb)
		if c.verb == "close" {
			continue
		}
		if c.by {
			b.WriteString(" by " + c.to)
		} else {
			b.WriteString(" to " + c.to)
		}
		for i, control := range c.controls {
			b.WriteString([]string{" with ", " / "}[i] + control.at)
			if control.from != "" {
				b.WriteString(" from " + control.from)
			}
		}
		if len(c.radii) > 0 {
			b.WriteString(" of " + strings.Join(c.radii, " "))
		}
		if c.cw {
			b.WriteString(" cw")
		}
		if c.large {
			b.WriteString(" large")
		}
		if c.turn != "" {
			b.WriteString(" rotate " + c.turn)
		}
	}
	return b.String() + ")"
}

// placed changes every length, once the named places are shares of the box.
func (s *Text) placed(change func(string) string) {
	place := func(text string) string { return value.PositionText(text, change) }
	for i := range s.commands {
		c := &s.commands[i]
		c.to = place(c.to)
		for i := range c.controls {
			c.controls[i].at = place(c.controls[i].at)
		}
		for i := range c.radii {
			c.radii[i] = change(c.radii[i])
		}
	}
}

func (s *Text) Align(other *Text, part float64) bool {
	if s.evenOdd != other.evenOdd || len(s.commands) != len(other.commands) {
		return false
	}
	same := func(s string) string { return s }
	s.placed(same)
	other.placed(same)
	for i := range s.commands {
		a, b := &s.commands[i], &other.commands[i]
		if a.verb != b.verb || a.by != b.by || len(a.controls) != len(b.controls) {
			return false
		}
		for i := range a.controls {
			if a.controls[i].from != b.controls[i].from {
				return false
			}
		}
		if a.verb != "arc" {
			continue
		}
		// Interpolate each flag as zero or one. A positive result
		// enables it, including when progress is outside [0,1].
		a.cw = a.cw && part < 1 || b.cw && part > 0
		a.large = a.large && part < 1 || b.large && part > 0
		b.cw, b.large = a.cw, a.large
		if a.turn != "" || b.turn != "" {
			for _, c := range []*commandText{a, b} {
				if c.turn == "" {
					c.turn = "0deg"
				}
				if turn, ok := value.Radians(c.turn); ok {
					c.turn = value.Plain(turn*180/math.Pi) + "deg"
				}
			}
		}
		// One share is of the whole box, and two are of its sides.
		if len(a.radii) != len(b.radii) {
			for _, c := range []*commandText{a, b} {
				if len(c.radii) == 1 {
					if strings.Contains(c.radii[0], "%") {
						return false
					}
					c.radii = append(c.radii, c.radii[0])
				}
			}
		}
	}
	return true
}

// Computed writes resolved positions and angles.
func (s *Text) Computed(change func(string) string) string {
	s.placed(change)
	for i := range s.commands {
		if turn, ok := value.Radians(s.commands[i].turn); ok {
			s.commands[i].turn = value.FormatNumber(math.Round(turn*180/math.Pi*1e4)/1e4) + "deg"
		}
	}
	return s.String()
}

// Resolve converts the parsed coordinates to drawing commands and reports the fill rule.
func (text *Text) Resolve(extent func(string) (paint.Extent, bool)) ([]Command, bool, bool) {
	ok := true
	text.placed(func(s string) string { return s })
	extents := func(text string) (out [2]paint.Extent) {
		for i, field := range syntax.SplitValues(text, false) {
			e, valid := extent(field)
			ok = ok && valid
			out[i] = e
		}
		return out
	}
	var commands []Command
	for _, t := range text.commands {
		command := Command{Verb: t.verb, By: t.by, To: extents(t.to), CW: t.cw, Large: t.large, Even: len(t.radii) == 1}
		if t.verb == "vline" {
			command.To[1] = command.To[0]
		}
		for _, control := range t.controls {
			from := control.from
			if from == "" {
				from = "origin"
				if t.by {
					from = "start"
				}
			}
			command.Controls = append(command.Controls, Control{At: extents(control.at), From: from})
		}
		command.Radii = extents(strings.Join(t.radii, " "))
		if command.Even {
			command.Radii[1] = command.Radii[0]
		}
		if t.turn != "" {
			turn, valid := value.Radians(t.turn)
			ok = ok && valid
			command.Turn = turn
		}
		commands = append(commands, command)
	}
	return commands, text.evenOdd, ok
}
