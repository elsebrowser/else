package shape

import (
	"strings"

	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"
)

// Path writes a shape that was read from a path() as one again.
func (s *Text) Path() string {
	var b strings.Builder
	letters := map[string]string{"move": "M", "line": "L", "hline": "H", "vline": "V", "arc": "A", "close": "Z"}
	for i, c := range s.commands {
		letter := letters[c.verb]
		switch {
		case c.verb == "curve" && len(c.controls) == 1:
			letter = "Q"
		case c.verb == "curve":
			letter = "C"
		case c.verb == "smooth" && len(c.controls) == 1:
			letter = "S"
		case c.verb == "smooth":
			letter = "T"
		}
		if c.by && c.verb != "close" {
			letter = strings.ToLower(letter)
		}
		if i > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(letter)
		words := func(text string) {
			for _, word := range strings.Fields(text) {
				b.WriteString(" " + strings.TrimSuffix(word, "px"))
			}
		}
		for _, control := range c.controls {
			words(control.at)
		}
		if c.verb == "arc" {
			flag := map[bool]string{true: " 1", false: " 0"}
			turn, _, _ := value.Dimension(c.turn)
			words(strings.Join(c.radii, " ") + " " + value.Plain(turn) + flag[c.large] + flag[c.cw])
		}
		words(c.to)
	}
	if s.evenOdd {
		return "path(evenodd, " + syntax.StringText(b.String()) + ")"
	}
	return "path(" + syntax.StringText(b.String()) + ")"
}

// pathVerb is what a letter in a path stands for in a shape().
type pathVerb struct {
	name     string
	numbers  int
	controls int
}

var pathVerbs = map[byte]pathVerb{
	'm': {"move", 2, 0}, 'l': {"line", 2, 0}, 'h': {"hline", 1, 0}, 'v': {"vline", 1, 0}, 'z': {"close", 0, 0},
	'c': {"curve", 6, 2}, 'q': {"curve", 4, 1}, 's': {"smooth", 4, 1}, 't': {"smooth", 2, 0}, 'a': {"arc", 7, 0},
}

// pathArgs reads what is in the brackets of a path().
func pathArgs(args []syntax.Token) (d string, evenOdd, ok bool) {
	if len(args) == 3 && args[1].Text == "," {
		evenOdd, args = args[0].Folded == "evenodd", args[2:]
	}
	if len(args) != 1 {
		return "", false, false
	}
	d, _, ok = syntax.Quoted(args[0].Text)
	return d, evenOdd, ok
}

// pathCommands calls each with every command of a path, whose numbers it can
// change. It reports false if the path is not valid.
func pathCommands(d string, each func(letter byte, numbers []float64)) bool {
	count := 0
	for d = strings.TrimSpace(d); d != ""; d = strings.TrimSpace(d) {
		letter := d[0]
		verb, known := pathVerbs[letter|0x20]
		if d = d[1:]; !known || count == 0 && letter|0x20 != 'm' {
			return false
		}
		if verb.numbers == 0 {
			each(letter, nil)
			count++
			continue
		}
		end := strings.IndexFunc(d, func(r rune) bool { return r|0x20 != 'e' && (r|0x20 >= 'a' && r|0x20 <= 'z') })
		if end < 0 {
			end = len(d)
		}
		numbers, ok := value.PathNumbers(d[:end], 7*maxCommands, letter|0x20 == 'a')
		if !ok || len(numbers) == 0 || len(numbers)%verb.numbers != 0 {
			return false
		}
		d = d[end:]
		for ; len(numbers) > 0; numbers = numbers[verb.numbers:] {
			if count > maxCommands {
				return false
			}
			each(letter, numbers[:verb.numbers])
			count++
			switch letter { // More points after the first are lines to them.
			case 'm':
				letter = 'l'
			case 'M':
				letter = 'L'
			}
		}
	}
	return count > 0
}

// PathText writes a path() in its standard form, with every place measured
// from the origin if whole is set.
func PathText(args []syntax.Token, whole bool) (string, bool) {
	d, evenOdd, ok := pathArgs(args)
	if !ok {
		return "", false
	}
	var b strings.Builder
	var at, start [2]float64
	ok = pathCommands(d, func(letter byte, numbers []float64) {
		if whole && letter >= 'a' && letter != 'z' {
			for i := range numbers {
				switch {
				case letter == 'v':
					numbers[i] += at[1]
				case letter != 'a':
					numbers[i] += at[i%2]
				case i > 4:
					numbers[i] += at[i-5]
				}
			}
			letter -= 'a' - 'A'
		}
		switch n := len(numbers); letter {
		case 'z', 'Z':
			letter, at = 'Z', start
		case 'H':
			at[0] = numbers[0]
		case 'V':
			at[1] = numbers[0]
		default:
			if n > 1 {
				at = [2]float64{numbers[n-2], numbers[n-1]}
			}
			if letter == 'M' {
				start = at
			}
		}
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteByte(letter)
		for _, v := range numbers {
			b.WriteString(" " + value.Plain(v))
		}
	})
	if evenOdd {
		return "path(evenodd, " + syntax.StringText(b.String()) + ")", ok
	}
	return "path(" + syntax.StringText(b.String()) + ")", ok
}

// ReadPath reads the arguments of a path() as the commands of a shape().
func ReadPath(args []syntax.Token) (*Text, bool) {
	d, evenOdd, ok := pathArgs(args)
	if !ok {
		return nil, false
	}
	s := &Text{evenOdd: evenOdd}
	ok = pathCommands(d, func(letter byte, numbers []float64) {
		verb := pathVerbs[letter|0x20]
		c := commandText{verb: verb.name, by: letter >= 'a' && verb.numbers > 0 && len(s.commands) > 0}
		px := func(i int) string { return value.Plain(numbers[i]) + "px" }
		for i := range verb.controls {
			c.controls = append(c.controls, controlText{at: px(2*i) + " " + px(2*i+1)})
		}
		if verb.numbers > 0 {
			c.to = px(verb.numbers - 1)
		}
		if verb.numbers > 1 {
			c.to = px(verb.numbers-2) + " " + c.to
		}
		if verb.name == "arc" {
			c.radii = []string{px(0), px(1)}
			c.turn = value.Plain(numbers[2]) + "deg"
			c.large, c.cw = numbers[3] == 1, numbers[4] == 1
		}
		s.commands = append(s.commands, c)
	})
	return s, ok && len(s.commands) > 1
}

// MotionPath preserves the position of a path with a single move.
func MotionPath(args []syntax.Token) (string, bool) {
	shape, ok := ReadPath(args)
	if !ok {
		if shape == nil || len(shape.commands) != 1 {
			return "", false
		}
		// A lone moveto has a position but no tangent.
		shape.commands = append(shape.commands, commandText{verb: "line", to: shape.commands[0].to})
	}
	return shape.String(), true
}
