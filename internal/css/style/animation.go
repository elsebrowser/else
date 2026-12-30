package style

import (
	"cmp"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/css/colour"
	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/property"
	anim "github.com/elsebrowser/else/internal/css/style/animation"
	"github.com/elsebrowser/else/internal/css/style/cascade"
	"github.com/elsebrowser/else/internal/css/style/shape"
	"github.com/elsebrowser/else/internal/css/style/variable"
	"github.com/elsebrowser/else/internal/css/syntax"
	cssvalue "github.com/elsebrowser/else/internal/css/value"

	"golang.org/x/net/html"
)

// animated returns what the animations of an element set, as a page that
// doesn't move shows them: one that ends soon has ended, and any other is
// where it starts, which a negative delay puts part of the way along. The
// declarations are in the order of the cascade.
//
// It sets custom properties in the element's own scope, as others can refer to
// them, but for those that are protected.
func (a *resolver) animated(c, parent *Computed, ordered []cascade.Declaration, scrollable bool, scope func() *variable.Scope, protected map[string]bool) (out []cascade.Declaration) {
	scripted := a.played()
	if len(a.sheetState.Frames) == 0 && len(a.framed) == 0 && len(scripted) == 0 {
		return nil
	}
	var values map[string][]string
	var from cascade.Declaration
	for _, d := range ordered {
		// The rules made of what scripts animate also have the easing of
		// each animation as a whole, which style sheets have no way to give.
		name := strings.TrimPrefix(strings.TrimPrefix(d.Name, "-webkit-"), "-else-")
		if !strings.HasPrefix(name, "animation") {
			continue
		}
		set := []parser.Declaration{{Name: name, Value: strings.TrimSpace(c.vars.Expand(d.Value))}}
		if name == "animation" {
			value := set[0].Value
			var ok bool
			if set, ok = a.shorthands[value]; !ok {
				if set, ok = longhands(name, value); !ok {
					continue
				}
				a.shorthands = remember(a.shorthands, value, set)
			}
		}
		for _, s := range set {
			if s.Name == "animation-name" && strings.ContainsAny(s.Value, `"'`) {
				if _, ok := Specified(s.Name, s.Value); !ok {
					continue // an empty string is not a name
				}
			}
			if low := syntax.ASCIILower(s.Value); low == "inherit" {
				s.Value = cmp.Or(widely(s.Name, "initial", nil), properties[s.Name].First)
				if parent != nil {
					s.Value = cmp.Or(strings.Join(parent.motion[s.Name], ", "), properties[s.Name].First)
				}
			} else if syntax.WideKeyword(low) {
				s.Value = properties[s.Name].First
			}
			if values == nil {
				values = map[string][]string{}
			}
			if values[s.Name] = syntax.SelectorList(s.Value); s.Name == "animation-name" {
				from = d
			}
		}
	}
	c.motion = values
	type running struct {
		names []string
		steps map[string][]step
		at    float64
		first bool // before it begins
	}
	var plays, played []running
	custom := map[string][]move{}
	for i, name := range values["animation-name"] {
		name = strings.Trim(name, `"'`)
		frames, ok := a.frames(name, from.Sheet)
		if !ok || slices.ContainsFunc(scripted, func(p Played) bool { return p.Name == name }) {
			continue
		}
		// A list that is shorter than the names starts again.
		value := func(name string) string {
			if list := values[name]; len(list) > 0 {
				return syntax.ASCIILower(list[i%len(list)])
			}
			return properties[name].First
		}
		at, before, shown := 0.0, false, true
		if timeline := value("animation-timeline"); timeline == "auto" && a.clocked(frames) {
			at, before, shown = anim.Progress(value, a.elapsed(name, value))
		} else if timeline == "auto" {
			at, before, shown = anim.Progress(value, anim.Settled(value))
		} else {
			// The default block axis of scroll(self) is active only when the
			// element has a vertical scroll range, including overflow:hidden.
			c.SelfScrollTimeline = timeline == "scroll(self)"
			shown = c.SelfScrollTimeline && scrollable
		}
		if before || shown {
			// It counts as will-change, even while it waits to begin.
			for _, block := range frames {
				for _, d := range block.Declarations {
					if name := c.motionName(d.Name); !slices.Contains(c.playing, name) {
						c.playing = append(c.playing, name)
					}
				}
			}
		}
		if !shown {
			continue
		}
		if easing := values["animation-easing"]; len(easing) > 0 {
			at = anim.Ease(easing[i%len(easing)], at)
		}
		play := running{at: at, first: before}
		play.names, play.steps = c.steps(frames, value("animation-timing-function"), value("animation-composition"))
		plays = append(plays, play)
		for _, name := range play.names {
			if strings.HasPrefix(name, "--") && !protected[name] {
				custom[name] = append(custom[name], between(play.steps[name], at, before))
			}
		}
	}
	for _, p := range scripted {
		if p.Off {
			continue
		}
		names, steps := c.steps(p.Frames, "linear", p.Composition)
		for _, name := range names {
			if strings.HasPrefix(name, "--") && !protected[name] {
				m := between(steps[name], anim.Ease(p.Easing, p.At), false)
				m.turns = p.Turns
				custom[name] = append(custom[name], m)
			}
		}
		played = append(played, running{names: names, steps: steps, at: anim.Ease(p.Easing, p.At)})
	}
	if len(custom) > 0 {
		v := scope()
		v.Moving = map[string]func(){}
		for name, moves := range custom {
			if a.watched() {
				next, _ := a.moves()
				if _, turning := next.transitions[name]; turning {
					continue // A transition wins over an animation.
				}
				next.alone = next.alone && a.keepsCustom(v, name, ordered)
			}
			v.Moving[name] = func() { a.play(c, parent, v, name, ordered, moves) }
		}
		for name := range custom {
			if move := v.Moving[name]; move != nil {
				delete(v.Moving, name)
				move()
			}
		}
		v.Moving = nil
	}
	// What a script plays comes after what the sheets do.
	for _, play := range append(plays, played...) {
		for _, d := range a.sample(c, parent, play.names, play.steps, play.at, play.first, append(slices.Clip(ordered), out...)) {
			if out = append(out, from.With(d)); a.watched() {
				next, _ := a.moves()
				next.alone = next.alone && a.keeps(d.Name)
				next.shows = next.shows || d.Name == "display"
			}
		}
	}
	return out
}

// step is what an animation sets a property to at a point from 0 to 1 along it.
type step struct {
	at                         float64
	easing, composition, value string
	own                        bool // the element's own value
}

// steps returns the steps of each property that an animation sets, which begin
// at 0 and end at 1.
// Resolve logical longhands before combining keyframes. A change of
// writing mode can merge two interpolation tracks or split one in two.
func (c *Computed) motionName(name string) string {
	if strings.HasPrefix(name, "--") {
		return name
	}
	if c.RTL {
		name, _ = turned(name, "")
	}
	if c.Sideways {
		name, _ = c.verticalProperty(name, "")
	}
	if prefix, side, ok := strings.Cut(name, "-"); ok {
		switch prefix {
		case "margin", "padding", "border":
			name = prefix + "-" + physicalBorder(side)
		case "inset":
			if mapped := physicalBorder(side); mapped != side {
				name = mapped
			}
		}
	}
	return cascade.PhysicalName(name)
}

func (c *Computed) steps(frames parser.Frames, easing, composition string) (names []string, steps map[string][]step) {
	steps = map[string][]step{}
	for _, f := range frames {
		how := easing
		if f.Easing != "" {
			how = syntax.ASCIILower(f.Easing)
		}
		join := composition
		if f.Composition != "" {
			join = syntax.ASCIILower(f.Composition)
		}
		for _, d := range f.Declarations {
			set, ok := longhands(d.Name, d.Value)
			if !ok {
				set = []parser.Declaration{d}
			}
			for _, d := range set {
				switch d.Name {
				case "direction", "writing-mode", "text-combine-upright", "unicode-bidi", "container", "container-type", "container-name":
					continue
				}
				d.Name = c.motionName(d.Name)
				if strings.HasPrefix(d.Name, "--") {
					d.Name = variable.Name(d.Name)
				}
				list := steps[d.Name]
				if list == nil {
					names = append(names, d.Name)
				}
				// The last of a step's values wins.
				if n := len(list); n > 0 && list[n-1].at == f.At {
					list = list[:n-1]
				}
				steps[d.Name] = append(list, step{f.At, how, join, d.Value, slices.Contains([]string{"revert-layer", "revert-rule"}, syntax.ASCIILower(d.Value))})
			}
		}
	}
	for _, name := range names {
		list := steps[name]
		if list[0].at > 0 {
			list = append([]step{{at: 0, easing: easing, own: true}}, list...)
		}
		if list[len(list)-1].at < 1 {
			list = append(list, step{at: 1, easing: easing, own: true})
		}
		steps[name] = list
	}
	return names, steps
}

// between returns where an animation is between two steps. Before it begins, a
// step that jumps at its start has not jumped yet.
func between(list []step, at float64, before bool) move {
	i := 0
	for i < len(list)-2 && list[i+1].at <= at {
		i++
	}
	m := move{from: list[i], to: list[i+1], last: list[len(list)-1]}
	m.part = (at - m.from.at) / (m.to.at - m.from.at)
	if m.part > 0 || !before {
		m.part = anim.Ease(m.from.easing, m.part)
	}
	return m
}

// sample returns what an animation sets the properties that are not custom ones
// to, given what is under it.
func (a *resolver) sample(c, parent *Computed, names []string, steps map[string][]step, at float64, before bool, ordered []cascade.Declaration) (out []parser.Declaration) {
	for _, name := range names {
		// How things move does not itself move.
		if strings.HasPrefix(name, "--") || strings.HasPrefix(name, "animation") || strings.HasPrefix(name, "transition") {
			continue
		}
		m := between(steps[name], at, before)
		from, to, part := m.from, m.to, m.part
		// A keyword for the first or the inherited value is that value.
		for _, s := range []*step{&from, &to} {
			if !s.own {
				s.value = widely(name, s.value, parent)
			}
		}
		insets := func(from, to string) (string, string) {
			root := parent.Size
			if a.root != nil {
				root = a.root.Size
			}
			return insetEnds(from, to, a.sizeOf(c, parent, root, ordered))
		}
		value := func(s step) string {
			text := s.value
			if s.own {
				text = own(name, ordered, c)
			}
			if syntax.ASCIILower(text) == "revert" {
				text = a.browsers(c, name)
			}
			text = strings.TrimSpace(c.vars.Expand(text))
			if strings.HasPrefix(name, "offset-") || name == "font-size" || name == "font-width" || name == "font-stretch" {
				text = widely(name, text, parent)
			}
			if filterList(name) {
				text = a.filterEndpoints(c, parent, name, text)
			}
			// The colour of the text may itself be on its way.
			if name != "color" && strings.Contains(syntax.ASCIILower(text), "currentcolor") {
				at := ordered
				if slices.Contains(names, "color") {
					for _, d := range a.sample(c, parent, []string{"color"}, steps, m.part, before, ordered) {
						at = append(slices.Clip(at), cascade.Declaration{Declaration: d})
					}
				}
				if ink := a.current(c, parent, "color", at); ink != "" {
					text = strings.ReplaceAll(syntax.ASCIILower(text), "currentcolor", ink)
				}
			}
			if !s.own && !trackList(name) && (s.composition == "add" || s.composition == "accumulate") {
				under := strings.TrimSpace(c.vars.Expand(own(name, ordered, c)))
				if name == "font-size" {
					under = widely(name, under, parent)
				}
				if filterList(name) {
					under = a.filterEndpoints(c, parent, name, under)
				}
				if name == "text-decoration-inset" {
					under, text = insets(under, text)
				}
				if sum, ok := combine(name, under, text, s.composition == "accumulate"); ok {
					text = sum
				}
			}
			return text
		}
		shadows := name == "box-shadow" || name == "text-shadow" // whose ends have as many as each other
		if !filterList(name) && properties[standardName(name)].Interpolation != property.InterpolateLayers && name != "rotate" && name != "translate" && name != "scale" && name != "border-image-width" && name != "text-decoration-thickness" && name != "text-underline-offset" && name != "text-decoration-inset" && name != "offset-position" && name != "offset-anchor" && name != "offset-distance" && !trackList(name) && !shadows && !shape.Redrawn(name, from.value, to.value) && !(name == "transform" && still(from.value) != still(to.value)) && (part == 0 || part == 1) {
			// Even the ends are in the colour space that the change goes through.
			if coloured(name) {
				if text, ok := colour.Between(value(from), value(to), part); ok && strings.HasPrefix(text, "oklab") {
					out = append(out, parser.Declaration{Name: name, Value: text})
					continue
				}
			}
			if part == 1 {
				from = to
			}
			if from.own {
				continue
			}
			// SVG gives these as they are written, unless they are in motion.
			svg := name == "flood-color" || name == "lighting-color" || name == "stop-color"
			if svg || from.composition == "add" || from.composition == "accumulate" {
				from.value = value(from)
			}
			out = append(out, parser.Declaration{Name: name, Value: from.value})
			continue
		}
		for _, s := range []*step{&from, &to} {
			s.value = value(*s)
			if trackList(name) {
				s.value = tracksGiven(parent, name, s.value)
				if !s.own && (s.composition == "add" || s.composition == "accumulate") {
					under := tracksGiven(parent, name, strings.TrimSpace(c.vars.Expand(own(name, ordered, c))))
					if sum, ok := anim.AddTracks(under, s.value); ok {
						s.value = sum
					}
				}
			}
		}
		if name == "text-decoration-inset" {
			from.value, to.value = insets(from.value, to.value)
		}
		if value := a.mix(name, from.value, to.value, part); value != "" {
			out = append(out, parser.Declaration{Name: name, Value: value})
		}
	}
	return out
}

// browsers gives the value that a property of the element being styled has
// without the rules of the page. It is for before any of them are applied.
func (a *resolver) browsers(c *Computed, name string) string {
	plain := *c
	if a.part == "" && a.element != nil {
		plain.defaultMargins(a.element)
	}
	for _, d := range parser.Declarations(plain.Resolved()) {
		if d.Name == name {
			return d.Value
		}
	}
	return ""
}

// widely gives the value that initial, inherit or unset stands for in a step
// of an animation, where that is known, and the value itself otherwise.
func widely(name, value string, parent *Computed) string {
	name = standardName(name)
	if name == "font-size" && parent != nil {
		low := syntax.ASCIILower(strings.TrimSpace(value))
		switch low {
		case "inherit", "unset":
			return cssvalue.Plain(parent.Size) + "px"
		case "initial", "smaller", "larger", "xx-small", "x-small", "small", "medium", "large", "x-large", "xx-large", "xxx-large":
			size, _ := fontSize(low, parent.Size, 16, parent.viewport)
			return cssvalue.Plain(size) + "px"
		}
		if n, u, ok := cssvalue.Dimension(low); ok && u == "%" {
			return cssvalue.Plain(parent.Size*n/100) + "px"
		}
	}
	switch low := syntax.ASCIILower(strings.TrimSpace(value)); low {
	case "initial", "inherit", "unset":
		if low == "initial" || low == "unset" && properties[name].Independent {
			return cmp.Or(own(name, nil), value)
		}
		if low == "unset" && !properties[name].Inherited || parent == nil {
			return value
		}
		if name == "clip-path" {
			if parent.ClipPath == nil {
				return "none"
			}
			return computedShape(parent, parent.ClipPath, parent.ClipPath.source, false)
		}
		return cmp.Or(parent.ResolvedValue(name), parent.Declared(name), value)
	}
	return value
}

// frames finds the steps of an animation from the tree that a rule naming it is
// in, or from the trees around that.
func (a *resolver) frames(name string, from *html.Node) (parser.Frames, bool) {
	if a.scopes == nil {
		found, ok := a.sheetState.Frames[name]
		return found, ok
	}
	if from == nil {
		from = a.element
	}
	for root := a.scopes[from]; ; root = a.scopes[root.Parent] {
		if found, ok := a.framed[root][name]; ok || root == nil || root.Parent == nil {
			return found, ok
		}
	}
}

// motionCovers expands logical shorthands before mapping their edges to the
// physical properties used as transition keys.
func (c *Computed) motionCovers(property, name string) bool {
	if covers(property, name) {
		return true
	}
	if c == nil || !strings.Contains(property, "-inline") && !strings.Contains(property, "-block") {
		return false
	}
	if sh := shorthandNames[property]; sh != nil {
		for _, part := range sh.Sets {
			if c.motionName(part) == name {
				return true
			}
		}
	}
	return false
}

// own returns the value that the sheets give a property, or its first one. It
// is empty for a property whose first value isn't known.
func own(name string, ordered []cascade.Declaration, flow ...*Computed) string {
	for _, d := range slices.Backward(ordered) {
		if standardName(d.Name) == name || len(flow) > 0 && flow[0].motionName(d.Name) == name {
			return d.Value
		}
		// Reading a shorthand is slow, so leave those that don't set it.
		var c *Computed
		if len(flow) > 0 {
			c = flow[0]
		}
		if shorthandNames[d.Name] == nil || !c.motionCovers(d.Name, name) {
			continue
		}
		set, _ := longhands(d.Name, d.Value)
		for _, s := range set {
			if s.Name == name || c != nil && c.motionName(s.Name) == name {
				return s.Value
			}
		}
	}
	switch name {
	case "font-size":
		return "16px"
	case "font-width", "font-stretch":
		return "100%"
	case "tab-size":
		return "8"
	case "letter-spacing":
		return "normal"
	case "background-position-x", "background-position-y":
		return "0%"
	case "perspective-origin", "transform-origin", "object-position":
		return "50% 50%"
	case "outline-offset", "border-spacing":
		return "0px"
	case "caption-side":
		return "top"
	case "box-sizing":
		return "content-box"
	case "opacity", "flex-shrink":
		return "1"
	case "flex-grow", "order":
		return "0"
	case "flex-basis":
		return "auto"
	case "transform", "translate", "rotate", "scale":
		return "none"
	case "background-color":
		return "transparent"
	}
	if strings.HasPrefix(name, "margin-") || strings.HasPrefix(name, "padding-") {
		return "0px"
	}
	return properties[name].First
}

// HasKeyframes includes frames declared in shadow trees. Pages without them
// need no style pass to discover new CSS animations on each frame.
func (c *Compiled) HasKeyframes() bool {
	return len(c.a.sheetState.Frames) > 0 || len(c.a.framed) > 0
}

// Animated reports whether style rules name an animation for an element.
func (c Computed) Animated() bool {
	if c.declared == nil || !slices.ContainsFunc(c.declared.list, func(d parser.Declaration) bool { return d.Name == "all" || strings.Contains(d.Name, "animation") }) {
		return false
	}
	name := c.Declared("animation-name")
	return name != "" && name != "none"
}

// HasProgressTimeline reports whether frame sampling can affect a CSS animation.
func (c *Computed) HasProgressTimeline() bool {
	if len(c.motion["animation-name"]) == 0 {
		return false
	}
	for _, line := range c.motion["animation-timeline"] {
		if line != "auto" && line != "none" {
			return true
		}
	}
	return false
}

// TimelineVisible reports whether the animation can reference the declaring
// tree. Names in ancestor trees are visible, including on slotted elements.
func (c Computed) TimelineVisible(kind string, target Computed) bool {
	trees := c.timelineTrees[kind]
	return len(trees) == 0 || slices.Contains(target.timelineTrees["animation"], trees[0])
}
