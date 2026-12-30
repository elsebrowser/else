package style

import (
	"strings"

	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/style/cascade"
	"github.com/elsebrowser/else/internal/css/style/variable"
	"github.com/elsebrowser/else/internal/css/syntax"
)

// ExpandVariables resolves CSS custom properties in a presentation attribute.
func (c *Inherited) ExpandVariables(value string) string {
	return c.vars.Expand(value)
}

// VariableItems gives Typed OM the matching registered type and the computed
// values in its list. Universal and unregistered properties stay token streams.
func (c Computed) VariableItems(name, value string) []string {
	if c.vars == nil {
		return nil
	}
	r := c.vars.Registered[name]
	if r == nil || r.Syntax == nil {
		return nil
	}
	part, values, ok := r.Syntax.Items(value)
	if !ok {
		return nil
	}
	return append([]string{part.Name}, values...)
}

func ValidPropertySyntax(text string) bool            { return variable.ValidPropertySyntax(text) }
func CheckRegistration(rule parser.Registration) bool { return variable.CheckRegistration(rule) }

// move is where an animation is between two of the steps of a property.
type move struct {
	from, to step
	part     float64
	last     step    // the step at the end of the animation
	turns    float64 // how many times that is added, as it builds on earlier turns
}

// play sets a custom property to where its animations have brought it. Each
// animation builds on what those before it give.
func (a *resolver) play(c, parent *Computed, v *variable.Scope, name string, ordered []cascade.Declaration, moves []move) {
	r, st := v.Registered[name], variable.NewSubstitution()
	raw, ok := v.Own(name)
	if !ok {
		raw = "unset"
	}
	value, known := v.ResolveGiven(name, raw, st, false)
	for _, m := range moves {
		// Explicit replacement at both ends drops the underlying value.
		// A neutral or additive endpoint still depends on it.
		if !m.from.own && !m.to.own && (m.from.composition == "" || m.from.composition == "replace") && (m.to.composition == "" || m.to.composition == "replace") {
			st.Tainted = false
		}
		ends := [2]step{m.from, m.to}
		var valid [2]bool
		for i := range ends {
			s := &ends[i]
			if s.own {
				s.value, valid[i] = value, known
				continue
			}
			s.value, valid[i] = v.ResolveGiven(name, s.value, st, true)
			if m.turns > 0 && !m.last.own && valid[i] {
				if last, ok := v.ResolveGiven(name, m.last.value, st, true); ok {
					if sum, ok := r.Add(a.inked(c, parent, r, s.value, ordered), a.inked(c, parent, r, last, ordered), m.turns, true); ok {
						s.value = sum
					}
				}
			}
			if (s.composition == "add" || s.composition == "accumulate") && valid[i] && known {
				if sum, ok := r.Add(a.inked(c, parent, r, value, ordered), a.inked(c, parent, r, s.value, ordered), 1, s.composition == "accumulate"); ok {
					s.value = sum
				}
			}
		}
		switch {
		case m.part == 0 || !valid[0] && m.part < .5 || !valid[1] && valid[0] && m.part < .5:
			value, known = ends[0].value, valid[0]
		case m.part == 1 || !valid[0] || !valid[1]:
			value, known = ends[1].value, valid[1]
		default:
			value, known = r.Mix(a.inked(c, parent, r, ends[0].value, ordered), a.inked(c, parent, r, ends[1].value, ordered), m.part), true
		}
	}
	if !known {
		value = "initial"
	}
	v.Move(name, value, st.Tainted)
}

// inked puts the colour of an element in place of currentcolor.
func (a *resolver) inked(c, parent *Computed, r *variable.Registration, value string, ordered []cascade.Declaration) string {
	if r == nil || r.Syntax == nil || !strings.Contains(syntax.ASCIILower(value), "currentcolor") {
		return value
	}
	if kind, _, _ := r.Syntax.Items(value); kind.Name != "<color>" {
		return value
	}
	return strings.ReplaceAll(syntax.ASCIILower(value), "currentcolor", a.current(c, parent, "color", ordered))
}

// givenKey is a value written for a typed custom property.
type givenKey struct {
	r   *variable.Registration
	raw string
}

// remember keeps what was worked out from a value. A script can give a new
// value for every frame, so it starts again when there are many.
func remember[K comparable, V any](known map[K]V, key K, value V) map[K]V {
	if known == nil || len(known) >= 4096 {
		known = map[K]V{}
	}
	known[key] = value
	return known
}

// customTransitions moves the custom properties that are on their way from what
// they were in the last cascade to what they are now. It returns those that have
// to wait for the size of the font, for which it is then called again.
func (a *resolver) customTransitions(c, parent *Computed, v *variable.Scope, ordered, before []cascade.Declaration, names []string) (later []string) {
	next, last := a.moves()
	timing := a.timing(c, ordered)
	first := names == nil
	next.registered = v.Registered
	// Elements at rest that only have the values of a shared rule are alike.
	plain := first && v.Shared != nil && len(v.Values)+len(v.Still) == 0 && !timing.runs() && (last == nil || len(last.transitions) == 0)
	if plain && v.Shared.Givens != nil {
		next.custom = v.Shared.Givens
		return nil
	}
	if first {
		names = changeable(v, timing, last, a.motion.Script != nil)
	}
	for _, name := range names {
		r := v.Registered[name]
		typed := r != nil && r.Syntax != nil
		still := func(raw string, st *variable.Substitution) (string, bool) {
			st.Still = true
			value, ok := v.ResolveGiven(name, raw, st, false)
			if !ok || !typed || first && variable.FontUnit.MatchString(value) {
				return value, ok
			}
			return r.Computed(value, v.Numbers, v.Dark)
		}
		raw, ok := v.Own(name)
		if moved, was := v.Still[name]; was {
			raw = moved.Value
		} else if !ok {
			raw = "unset"
		}
		st := variable.NewSubstitution()
		// Most values are the same for every element that has them.
		key, same := givenKey{r, raw}, first && typed && !r.Inherits && !strings.EqualFold(raw, "inherit") && !strings.ContainsAny(raw, "(\\") && !strings.Contains(syntax.ASCIILower(raw), "cq")
		plain = plain && same
		to, ok := "", false
		if same {
			to, ok = a.givens[key]
		}
		if !ok {
			if to, ok = still(raw, st); !ok {
				if typed {
					continue
				}
				to = variable.Missing
			}
			if same && !st.Tainted && !variable.FontUnit.MatchString(to) {
				a.givens = remember(a.givens, key, to)
			}
		}
		if first && typed && variable.FontUnit.MatchString(to) {
			later = append(later, name)
			continue
		}
		if next.custom == nil {
			next.custom = make(map[string]variable.Given, len(names))
		}
		next.custom[name] = variable.Given{Value: to, Tainted: st.Tainted}
		target := timing.target(name)
		if target < 0 || last == nil && len(before) == 0 {
			continue
		}
		var from variable.Given
		var run transition
		var known, running bool
		if last != nil {
			from, known = last.custom[name]
			run, running = last.transitions[name]
		} else {
			raw := own(name, before)
			if raw == "" {
				continue
			}
			start := variable.NewSubstitution()
			from.Value, known = still(raw, start)
			if !known {
				continue
			}
			from.Tainted = start.Tainted
		}
		if !known {
			if typed && last.registered[name] == nil {
				continue // It is only registered now, which changes no value.
			}
			st := variable.NewSubstitution()
			if from.Value, known = still("unset", st); !known {
				if typed {
					continue
				}
				from.Value = variable.Missing
			}
			from.Tainted = st.Tainted
		}
		if typed && from.Value != to {
			// It may have been registered as something else.
			if from.Value, known = r.Computed(from.Value, v.Numbers, v.Dark); !known {
				continue
			}
		}

		if typed && running {
			_, okFrom := r.Syntax.Match(run.from)
			_, okTo := r.Syntax.Match(run.to)
			running = okFrom && okTo
			if !running {
				continue
			}
		}
		// Equal serialized values can still differ in whether they may
		// select a URL. Retarget a running transition in that case too.
		if from.Value != to || running && (run.to != to || from.Tainted != st.Tainted) {
			value := from.Value
			if running {
				value, _ = a.along(name, run)
			}
			ends := func(s string) string { return a.inked(c, parent, r, s, ordered) }
			run, running = a.turn(timing, target, value, to, run, running, r.Blends(ends(value), ends(to)))
			run.from, run.tainted = ends(run.from), from.Tainted || st.Tainted
		}
		if !running || run.Ended(a.motion.Now) {
			continue
		}
		next.keep(name, run, a.motion.Now)
		next.alone = next.alone && a.keepsCustom(v, name, ordered)
		moving := run
		moving.to = a.inked(c, parent, r, run.to, ordered)
		value, _ := a.along(name, moving)
		v.Move(name, value, run.tainted)
	}
	if plain && len(later) == 0 {
		v.Shared.Givens = next.custom
	}
	return later
}

// changeable returns the custom properties that have a transition, or that may
// be given one later.
func changeable(v *variable.Scope, t timing, last *moves, scripted bool) []string {
	names := []string{}
	for name, r := range v.Registered {
		if _, own := v.Own(name); r.Syntax != nil && (own || t.runs() && t.target(name) >= 0) {
			names = append(names, name)
		}
	}
	// A script may set transition-behavior and a new value together.
	// Remember the old value of each directly specified property once.
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		seen[name] = true
	}
	// Those of any other kind can only change over from one value to another.
	discrete := func(name string) {
		if i := t.target(name); (scripted || i >= 0 && t.at("transition-behavior", i) == "allow-discrete") && !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	if scripted || len(t["transition-behavior"]) > 0 {
		for name := range v.Values {
			discrete(name)
		}
		if v.Shared != nil {
			for name := range v.Shared.Values {
				discrete(name)
			}
		}
		if last != nil && len(t["transition-behavior"]) > 0 {
			for name := range last.custom {
				discrete(name)
			}
		}
	}
	return names
}

// keepsCustom is keeps for a custom property, which can also change whatever
// refers to it.
func (a *resolver) keepsCustom(v *variable.Scope, name string, ordered []cascade.Declaration) bool {
	private := func(name string) bool {
		r := v.Registered[name]
		return r != nil && !r.Inherits
	}
	if !private(name) || !a.keeps(name) {
		return false
	}
	for _, d := range ordered {
		if strings.Contains(d.Value, "(") && !a.keeps(d.Name) {
			return false
		}
	}
	alone := func(values map[string]string) bool {
		for name, raw := range values {
			if strings.Contains(raw, "(") && !private(name) {
				return false
			}
		}
		return true
	}
	return alone(v.Values) && (v.Shared == nil || alone(v.Shared.Values))
}
