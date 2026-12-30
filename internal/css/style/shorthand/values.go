package shorthand

import (
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/grammar"
	"github.com/elsebrowser/else/internal/css/syntax"
	"github.com/elsebrowser/else/internal/css/value"
)

func (s *Property) takes(name string, t []syntax.Token) bool {
	_, ok, known := s.read.Standard(name, grammar.TokenText(t))
	return ok && known
}

// run is how many of the tokens are a value of the property.
func (s *Property) run(name string, t []syntax.Token) int {
	for n := min(len(t), 6); n > 0; n-- {
		if s.takes(name, t[:n]) {
			return n
		}
	}
	return 0
}

// classify gives each part of a value to the first property that takes it.
func (s *Property) classify(t []syntax.Token) (map[string]string, bool) {
	order := s.order
	if order == nil {
		order = s.Sets
	}
	// In columns, auto can stand for either width or count. Classify
	// the unambiguous component first.
	if s.Name == "columns" && len(t) > 1 && t[0].Text == "auto" && t[1].Text != "/" {
		t = append([]syntax.Token{t[1], t[0]}, t[2:]...)
	}
	found := map[string]string{}
next:
	for len(t) > 0 {
		if t[0].Text == "/" {
			n := len(t) - 1
			if s.Name != "columns" {
				n = s.run(s.slash, t[1:])
			}
			if s.slash == "" || n == 0 {
				return nil, false
			}
			found[s.slash] = grammar.TokenText(t[1 : n+1])
			t = t[n+1:]
			continue
		}
		for _, name := range order {
			if found[name] != "" || name == s.slash {
				continue
			}
			if n := s.run(name, t); n > 0 {
				found[name] = grammar.TokenText(t[:n])
				t = t[n:]
				continue next
			}
		}
		return nil, false
	}
	return found, true
}

func (s *Property) filled(found map[string]string) []string {
	out := s.first(s.Sets)
	for i, name := range s.Sets {
		if v := found[name]; v != "" {
			out[i] = v
		}
	}
	return out
}

func splitParts(s *Property, t []syntax.Token) ([]string, bool) {
	found, ok := s.classify(t)
	return s.filled(found), ok
}

func joinParts(s *Property, v []string, all bool) string {
	var out []string
	for i, name := range s.Sets {
		if all || v[i] != s.read.Properties[name].First {
			if name == s.slash {
				out = append(out, "/")
			}
			out = append(out, v[i])
		}
	}
	return strings.Join(out, " ")
}

func splitSides(_ *Property, t []syntax.Token) ([]string, bool) { return Sides(t) }
func Sides(t []syntax.Token) ([]string, bool) {
	if len(t) == 0 || len(t) > 4 {
		return nil, false
	}
	out := make([]string, 4)
	for i := range out {
		switch {
		case i < len(t):
			out[i] = t[i].Text
		case i == 3:
			out[i] = out[1]
		default:
			out[i] = out[0]
		}
	}
	return out, true
}

func splitPair(s *Property, t []syntax.Token) ([]string, bool) {
	n := s.run(s.Sets[0], t)
	if n == 0 {
		return nil, false
	}
	if n == len(t) {
		return []string{grammar.TokenText(t), grammar.TokenText(t)}, true
	}
	if !s.takes(s.Sets[1], t[n:]) {
		return nil, false
	}
	return []string{grammar.TokenText(t[:n]), grammar.TokenText(t[n:])}, true
}

// splitBorder reads one border and gives it to every side.
func splitBorder(s *Property, t []syntax.Token) ([]string, bool) {
	side := Property{read: s.read, Sets: s.Sets[:3]}
	v, ok := splitParts(&side, t)
	var out []string
	for range len(s.Sets) / 3 {
		out = append(out, v...)
	}
	return out, ok
}

func joinBorder(s *Property, v []string, all bool) string {
	return joinParts(&Property{read: s.read, Sets: s.Sets[:3]}, v[:3], all)
}

func splitRadius(_ *Property, t []syntax.Token) ([]string, bool) {
	down := t
	if i := slices.IndexFunc(t, func(t syntax.Token) bool { return t.Text == "/" }); i >= 0 {
		t, down = t[:i], t[i+1:]
	}
	x, ok := splitSides(nil, t)
	y, both := splitSides(nil, down)
	if !ok || !both {
		return nil, false
	}
	for i := range x {
		if x[i] != y[i] {
			x[i] += " " + y[i]
		}
	}
	return x, true
}

func joinRadius(_ *Property, v []string, _ bool) string {
	var across, down []string
	for _, v := range v {
		p := syntax.SplitValues(v, false)
		if len(p) == 0 {
			return ""
		}
		across, down = append(across, p[0]), append(down, p[len(p)-1])
	}
	return strings.Join(across, " ") + " / " + strings.Join(down, " ")
}

func splitFlex(_ *Property, t []syntax.Token) ([]string, bool) {
	if len(t) != 3 {
		return nil, false
	}
	return []string{t[0].Text, t[1].Text, t[2].Text}, true
}

// splitList leaves none until last, as it can be the type or the image.
func splitList(s *Property, t []syntax.Token) ([]string, bool) {
	var rest []syntax.Token
	none := 0
	for _, t := range t {
		if t.Folded == "none" {
			none++
		} else {
			rest = append(rest, t)
		}
	}
	found, ok := s.classify(rest)
	if !ok {
		return nil, false
	}
	for _, name := range []string{"list-style-type", "list-style-image"} {
		if none > 0 && found[name] == "" {
			found[name] = "none"
			none--
		}
	}
	return s.filled(found), none == 0
}

// splitFont fails for the names of system fonts, which say nothing about
// the properties that they set.
func splitFont(s *Property, t []syntax.Token) ([]string, bool) {
	size := slices.IndexFunc(t, func(t syntax.Token) bool { return s.takes("font-size", []syntax.Token{t}) })
	if size < 0 {
		return nil, false
	}
	family := size + 1
	if family < len(t) && t[family].Text == "/" {
		family += 2
	}
	if family >= len(t) {
		return nil, false
	}
	found, ok := s.classify(t[:size])
	if !ok || found["font-size"] != "" || found["font-family"] != "" {
		return nil, false
	}
	found["font-size"], found["font-family"] = t[size].Text, grammar.TokenText(t[family:])
	if family > size+1 {
		found["line-height"] = t[family-1].Text
	}
	return s.filled(found), true
}

func joinFont(s *Property, v []string, _ bool) string {
	return joinParts(s, v, false)
}

func splitLines(s *Property, t []syntax.Token) ([]string, bool) {
	out := strings.Split(grammar.TokenText(t), " / ")
	for n := len(out); n < len(s.Sets); n++ {
		from := out[max(n-2, 0)]
		if !syntax.CustomIdent(from) {
			from = "auto"
		}
		out = append(out, from)
	}
	return out, len(out) == len(s.Sets)
}

func joinLines(_ *Property, v []string, _ bool) string { return strings.Join(v, " / ") }

func Layers(t []syntax.Token) [][]syntax.Token {
	var out [][]syntax.Token
	from := 0
	for i := range t {
		if t[i].Text == "," {
			out = append(out, t[from:i])
			from = i + 1
		}
	}
	return append(out, t[from:])
}

// Only a named range can omit its default offset.
func RangeOffsets(value, offset string) string {
	list := syntax.SelectorList(value)
	for i, item := range list {
		list[i] = strings.TrimSuffix(strings.TrimSpace(item), " "+offset)
	}
	return strings.Join(list, ", ")
}

// splitLayers reads a list, and gives each property a list of its own.
func splitLayers(s *Property, t []syntax.Token) ([]string, bool) {
	out := make([]string, len(s.Sets))
	list := Layers(t)
	for n, layer := range list {
		found, ok := s.classify(layer)
		if !ok {
			return nil, false
		}
		if s.Name == "animation-range" && found["animation-range-end"] == "" {
			name, _, _ := strings.Cut(found["animation-range-start"], " ")
			switch name {
			case "cover", "contain", "entry", "exit", "entry-crossing", "exit-crossing", "scroll":
				found["animation-range-end"] = name
			}
		}
		if s.Name == "background" && strings.Contains(found["background-clip"], "border-area") && found["background-origin"] == "" {
			found["background-origin"] = "border-box"
		}
		// One box is for both the origin and the clip.
		if box := found[s.Name+"-origin"]; box != "" && found[s.Name+"-clip"] == "" {
			found[s.Name+"-clip"] = box
		}
		for i, v := range s.filled(found) {
			if s.Sets[i] == "background-color" {
				if n < len(list)-1 && found["background-color"] != "" {
					return nil, false
				}
				out[i] = v
				continue
			}
			if n > 0 {
				out[i] += ", "
			}
			if s.Name == "animation-range" {
				v = s.read.Properties[s.Sets[i]].Specified(v)
			}
			out[i] += v
		}
	}
	return out, true
}

func joinLayers(s *Property, v []string, all bool) string {
	lists := make([][]string, len(v))
	count := 0
	for i, v := range v {
		t, ok := syntax.Tokens(v)
		if !ok {
			return ""
		}
		for _, layer := range Layers(t) {
			lists[i] = append(lists[i], grammar.TokenText(layer))
		}
		if s.Sets[i] == "background-color" {
			continue
		}
		if i > 0 && len(lists[i]) != count {
			return ""
		}
		count = len(lists[i])
	}
	var out []string
	for n := range count {
		if s.Name == "animation-range" {
			start, end := RangeOffsets(lists[0][n], "0%"), RangeOffsets(lists[1][n], "100%")
			key, _, _ := strings.Cut(start, " ")
			switch key {
			case "cover", "contain", "entry", "exit", "entry-crossing", "exit-crossing", "scroll":
				if end == key {
					end = ""
				}
			default:
				if end == "normal" || end == "100%" {
					end = ""
				}
			}
			out = append(out, strings.TrimSpace(start+" "+end))
			continue
		}
		var parts []string
		for i, name := range s.Sets {
			if name == "background-color" {
				if n == count-1 && (all || v[i] != s.read.Properties[name].First) {
					parts = append(parts, v[i])
				}
				continue
			}
			value := lists[i][n]
			write := all || value != s.read.Properties[name].First
			switch name {
			case "background-position", "mask-position":
				write = write || lists[i+1][n] != s.read.Properties[s.slash].First
			case "background-origin", "mask-origin":
				clip := lists[i+1][n]
				if name == "background-origin" && strings.Contains(clip, "border-area") {
					write = value != "border-box"
					break
				}
				write = write || clip != s.read.Properties[s.Name+"-clip"].First && strings.HasSuffix(clip, "-box")
			case "background-clip", "mask-clip":
				origin := lists[i-1][n]
				write = value != origin && (write || origin != s.read.Properties[s.Name+"-origin"].First)
			}
			if s.Name == "animation" && !write && i < len(s.Sets)-1 && lists[len(s.Sets)-1][n] != "none" {
				// A name that is also a keyword comes after that keyword's own value.
				if t, ok := syntax.Tokens(lists[len(s.Sets)-1][n]); ok && s.run(name, t) > 0 {
					write = true
				}
			}
			if write {
				if name == s.slash {
					parts = append(parts, "/")
				}
				parts = append(parts, value)
			}
		}
		if parts == nil {
			parts = []string{s.Empty}
		}
		out = append(out, strings.Join(parts, " "))
	}
	return strings.Join(out, ", ")
}

func splitMarker(_ *Property, t []syntax.Token) ([]string, bool) {
	value := grammar.TokenText(t)
	return []string{value, value, value}, true
}

func joinMarker(_ *Property, v []string, _ bool) string {
	if v[0] != v[1] || v[0] != v[2] {
		return ""
	}
	return v[0]
}

// An auto after the path is a rotation, before it a position.
func splitOffset(s *Property, t []syntax.Token) ([]string, bool) {
	v := s.first(s.Sets)
	if n := s.run("offset-position", t); n > 0 {
		v[0], t = grammar.TokenText(t[:n]), t[n:]
	}
	if n := s.run("offset-path", t); n > 0 {
		v[1], t = s.read.MotionPath(grammar.TokenText(t[:n])), t[n:]
		if v[1] == "" {
			return nil, false
		}
	}
	rest := Property{read: s.read, Sets: s.Sets[2:], slash: s.slash}
	tail, ok := splitParts(&rest, t)
	copy(v[2:], tail)
	return v, ok
}

func joinOffset(s *Property, v []string, all bool) string {
	if turn, ok := strings.CutPrefix(v[3], "auto "); ok {
		if angle, valid := value.Degrees(turn); valid && angle == 0 {
			v[3] = "auto"
		}
	}
	// A distance or rotation needs an explicit path, even when it is none.
	var out []string
	if all || v[0] != "normal" {
		out = append(out, v[0])
	}
	if all || len(out) == 0 || v[1] != "none" || v[2] != "0px" || v[3] != "auto" {
		out = append(out, v[1])
		if all || v[2] != "0px" {
			out = append(out, v[2])
		}
		if all || v[3] != "auto" {
			out = append(out, v[3])
		}
	}
	if all || v[4] != "auto" {
		out = append(out, "/", v[4])
	}
	return strings.Join(out, " ")
}

func splitBorderImage(s *Property, t []syntax.Token) ([]string, bool) {
	out := s.first(s.Sets)
	var seen [5]bool
	take := func(i int) bool {
		if seen[i] || len(t) == 0 {
			return false
		}
		n := s.run(s.Sets[i], t)
		if n == 0 {
			return false
		}
		out[i], _, _ = s.read.Standard(s.Sets[i], grammar.TokenText(t[:n]))
		t = t[n:]
		seen[i] = true
		return true
	}
	slash := func() bool {
		if len(t) == 0 || t[0].Text != "/" {
			return false
		}
		t = t[1:]
		return true
	}
	for len(t) > 0 {
		if take(0) || take(4) {
			continue
		}
		if !take(1) {
			return nil, false
		}
		if slash() {
			width := take(2)
			if slash() {
				if !take(3) {
					return nil, false
				}
			} else if !width {
				return nil, false
			}
		}
	}
	return out, true
}

func joinBorderImage(s *Property, v []string, _ bool) string {
	defaults := s.first(s.Sets)
	var parts []string
	if v[0] != defaults[0] {
		parts = append(parts, v[0])
	}
	if !slices.Equal(v[1:4], defaults[1:4]) {
		parts = append(parts, v[1])
		if v[2] != defaults[2] || v[3] != defaults[3] {
			parts = append(parts, "/")
			if v[2] != defaults[2] {
				parts = append(parts, v[2])
			}
			if v[3] != defaults[3] {
				parts = append(parts, "/", v[3])
			}
		}
	}
	if v[4] != defaults[4] {
		parts = append(parts, v[4])
	}
	if len(parts) == 0 {
		return "none"
	}
	return strings.Join(parts, " ")
}
