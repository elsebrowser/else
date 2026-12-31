package style

import (
	"cmp"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/elsebrowser/else/internal/css/colour"
	"github.com/elsebrowser/else/internal/css/property"
	anim "github.com/elsebrowser/else/internal/css/style/animation"
	"github.com/elsebrowser/else/internal/css/style/cascade"
	"github.com/elsebrowser/else/internal/css/style/variable"
	"github.com/elsebrowser/else/internal/css/syntax"
	cssvalue "github.com/elsebrowser/else/internal/css/value"
	dom "github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Motion is the clock of a page that is being watched. It keeps what each
// element's animations and transitions need to go on from one cascade to the
// next. A page without one is shown at rest.
//
// A cascade reads what the last one left and writes to next, so it can be run
// again for the same moment. Commit makes its results the ones to go on from.
type Motion struct {
	Now float64 // in seconds
	// Still is for a reader who wants less motion. Animations are shown as in a
	// page at rest, and styles change at once.
	Still bool
	// Script is set for the scripts of a page, which see less of what moves.
	Script *Script

	ids  int // of transitions
	last map[part]*moves
	next map[part]*moves
	seen []*html.Node // the elements of the cascade being run
}

// movingParts lists the parts of an element that can move, itself first.
var movingParts = []string{"", "::before", "::after", "::backdrop"}

// part is an element, or one of the pseudo-elements that can move.
type part struct {
	node   *html.Node
	pseudo string
}

type moves struct {
	// Insets and sizes whose after-change value is only known at layout.
	measured    map[string]string
	inherited   map[string]bool
	listTree    *html.Node                // tree scope of an author-defined list-style-type
	values      map[string]string         // of the properties that have transitions
	settled     map[string]string         // of the properties on their way here or above, where they end
	following   map[string]string         // those that are written as following the text colour
	custom      map[string]variable.Given // of the custom properties that can have them
	registered  map[string]*variable.Registration
	timing      timing
	transitions map[string]transition // under way or waiting
	animations  map[string]animation
	size        float64 // of the font, once everything has settled
	wake        float64 // when it next looks different
	loop        *animationLoop
	alone       bool // what moves has no effect on the styles of its contents
	shows       bool // an animation sets display, so it goes on while that is none
}

// A script can jump a whole number of iterations to deliver an event.
// At the same point in a repeating animation the style is still current.
type animationLoop struct {
	began, delay, length float64
}

func (l *animationLoop) phase(now float64) float64 {
	turns := (now - l.began - l.delay) / l.length
	return turns - math.Floor(turns)
}

type transition struct {
	anim.Timing
	fromCurrent, toCurrent float64 // currentcolor contribution, retained across interruptions
	insetSize              float64 // font size used to resolve an automatic decoration inset
	from, to               string
	back                   string // the value that it would turn back to
	tainted                bool   // by an attribute
	id                     int
}

type animation struct {
	began  float64
	paused bool
	held   float64 // how far it was when it was paused
}

func (m *Motion) commit(whole bool) {
	if whole || m.last == nil {
		m.last = m.next
	} else {
		for _, n := range m.seen {
			for _, pseudo := range movingParts {
				delete(m.last, part{m.node(n), pseudo})
			}
		}
		maps.Copy(m.last, m.next)
	}
	m.next, m.seen = nil, nil
}

// Commit is for the last of the cascades of a whole page at one moment.
func (m *Motion) Commit() { m.commit(true) }

// Wake returns when the page next looks different if nothing else changes it,
// which is infinite for a page at rest.
// TransitionsOnly distinguishes reversible style changes from animations
// running on the document's timeline.
func (m *Motion) TransitionsOnly() bool {
	active := false
	for _, s := range m.last {
		if len(s.animations) != 0 {
			return false
		}
		active = active || len(s.transitions) > 0
	}
	return active
}

func (m *Motion) Wake() float64 {
	wake := math.Inf(1)
	for _, s := range m.last {
		wake = min(wake, s.wake)
	}
	return wake
}

// due returns the elements that look different by now.
func (m *Motion) due() []Restyle {
	var out []Restyle
	for p, s := range m.last {
		if s.loop != nil && len(s.transitions) == 0 && s.loop.phase(s.wake) == s.loop.phase(m.Now) {
			continue
		}
		if s.wake <= m.Now {
			out = append(out, Restyle{p.node, s.alone})
		}
	}
	return out
}

// Due returns the elements that look different by now, as the scripts know them.
func (m *Motion) Due() []*html.Node {
	var out []*html.Node
	for _, r := range m.due() {
		if !slices.Contains(out, r.Node) {
			out = append(out, r.Node)
		}
	}
	return out
}

// moves returns the part being styled, to be filled in, and how it was left.
func (a *resolver) moves() (next, last *moves) {
	at := part{a.motion.node(a.element), a.part}
	if next = a.motion.next[at]; next == nil {
		next = &moves{wake: math.Inf(1), alone: true}
		if a.motion.next == nil {
			a.motion.next = map[part]*moves{}
		}
		a.motion.next[at] = next
	}
	return next, a.motion.last[at]
}

// watched is whether the styles being resolved are of a part that can move.
func (a *resolver) watched() bool {
	if a.motion == nil || a.motion.Still || a.part == unwatched {
		return false
	}
	return true
}

// unwatched marks styles that do not participate in animations.
const unwatched = "-"

// elapsed returns how long ago an animation began, less its delay.
func (a *resolver) elapsed(name string, value func(string) string) float64 {
	next, last := a.moves()
	now := a.motion.Now
	run := animation{began: now}
	if last != nil {
		if old, ok := last.animations[name]; ok {
			run = old
		}
	}
	if paused := value("animation-play-state") == "paused"; paused != run.paused {
		if run.paused = paused; paused {
			run.held = now - run.began
		} else {
			run.began = now - run.held
		}
	}
	if next.animations == nil {
		next.animations = map[string]animation{}
	}
	for next.animations[name] != (animation{}) {
		name += "\x00" // The same frames can be in the list again.
	}
	first := len(next.animations) == 0
	next.loop = nil
	next.animations[name] = run
	delay := anim.Seconds(value("animation-delay"))
	if run.paused {
		return run.held - delay
	}
	at := now - run.began - delay
	if at < 0 {
		next.wake = min(next.wake, run.began+delay)
	} else if length := anim.Seconds(value("animation-duration")); length > 0 && at < length*anim.Repeats(value) {
		next.wake = min(next.wake, now)
		if first && a.motion.Script != nil && value("animation-iteration-count") == "infinite" && !strings.HasPrefix(value("animation-direction"), "alternate") {
			next.loop = &animationLoop{run.began, delay, length}
		}
	}
	return at
}

// keep records a transition for the next cascade.
func (m *moves) keep(name string, run transition, now float64) {
	if m.transitions == nil {
		m.transitions = map[string]transition{}
	}
	m.transitions[name] = run
	m.wake = min(m.wake, max(now, run.Begin))
}

// timing is the values of the transition properties, by name.
type timing map[string][]string

// at returns the value of one of the properties for a transition in the list.
func (t timing) at(name string, i int) string {
	if list := t[name]; len(list) > 0 {
		return syntax.ASCIILower(list[i%len(list)])
	}
	return properties[name].First
}

// runs is whether any transition takes time.
func (t timing) runs() bool {
	return slices.ContainsFunc(t["transition-duration"], func(s string) bool { return anim.Seconds(s) > 0 })
}

// target returns which transition in the list is that of a property, or -1. The
// last one that names it wins.
func (t timing) target(name string) int { return t.targetIn(nil, name) }
func (t timing) targetIn(c *Computed, name string) int {
	targets := t["transition-property"]
	if targets == nil {
		return 0
	}
	for i, target := range slices.Backward(targets) {
		if target = standardName(target); c.motionCovers(target, name) || target == "all" && strings.HasPrefix(name, "--") {
			return i
		}
	}
	return -1
}

func (a *resolver) timing(c *Computed, ordered []cascade.Declaration) timing {
	t := timing{}
	for _, d := range ordered {
		name := strings.TrimPrefix(d.Name, "-webkit-")
		if !strings.HasPrefix(name, "transition") {
			continue
		}
		for _, d := range split(name, strings.TrimSpace(c.vars.Expand(d.Value)), false) {
			switch keyword := syntax.ASCIILower(d.Value); {
			case keyword == "inherit":
				if above := a.above(); above != nil {
					t[d.Name] = above.timing[d.Name]
				}
				continue
			case syntax.WideKeyword(keyword):
				d.Value = properties[d.Name].First
			}
			t[d.Name] = syntax.SelectorList(d.Value)
			if d.Name == "transition-property" {
				for i, name := range t[d.Name] {
					t[d.Name][i] = c.motionName(name)
				}
			}
		}
	}
	if len(t) > 0 {
		next, _ := a.moves()
		next.timing = t
	}
	return t
}

// above returns what the part being styled inherits from.
func (a *resolver) above() *moves {
	if a.motion == nil {
		return nil
	}
	n := a.element
	if a.part == "" {
		if n = n.Parent; n != nil && n.Data == dom.ShadowRoot && n.Parent != nil {
			n = n.Parent
		}
	}
	if n == nil {
		return nil
	}
	at := part{a.motion.node(n), ""}
	if s := a.motion.next[at]; s != nil {
		return s
	}
	return a.motion.last[at]
}

// settle records where a property on its way ends.
func (m *moves) settle(name, value string) {
	if m.settled == nil {
		m.settled = map[string]string{}
	}
	m.settled[name] = value
}

// follows is whether the declarations leave a property to be inherited.
func follows(name string, ordered []cascade.Declaration) bool {
	for _, d := range slices.Backward(ordered) {
		if covers(standardName(cascade.PhysicalName(d.Name)), name) {
			switch low := syntax.ASCIILower(d.Value); low {
			case "inherit":
				return true
			case "currentcolor":
				return name == "color"
			default:
				return low == "unset" && properties[name].Inherited
			}
		}
	}
	return properties[name].Inherited
}

// appears is whether the part being styled is shown now, and was not before.
func (a *resolver) appears(c *Computed, ordered []cascade.Declaration) bool {
	_, last := a.moves()
	return last == nil && a.none == 0 && shows(c, ordered)
}

// shows is whether an element has a box, going by its own declarations.
func shows(c *Computed, ordered []cascade.Declaration) bool {
	display := syntax.ASCIILower(strings.TrimSpace(c.vars.Expand(own("display", ordered))))
	if !slices.ContainsFunc(ordered, func(d cascade.Declaration) bool { return d.Name == "display" }) {
		return c.Display != None
	}
	return display != "none"
}

// turn starts a transition, from a value which may be that of one under way.
// It is false if the property changes at once instead.
func (a *resolver) turn(t timing, i int, from, to string, run transition, running, blends bool) (transition, bool) {
	started := transition{from: from, to: to, back: from, Timing: anim.Timing{
		Duration: anim.Seconds(t.at("transition-duration", i)),
		Delay:    anim.Seconds(t.at("transition-delay", i)),
		Easing:   t.at("transition-timing-function", i),
	}}
	var reversed *anim.Timing
	if running && run.back == to {
		reversed = &run.Timing
		started.back = run.to
	}
	started.Start(a.motion.Now, reversed)
	a.motion.ids++
	started.id = a.motion.ids
	return started, max(0, started.Duration)+started.Delay > 0 && (blends || t.at("transition-behavior", i) == "allow-discrete")
}

// transitions returns the values of the properties that are on their way from
// what they were in the last cascade to what they are now.
//
// An element that has only now appeared comes from the declarations before,
// which are those of @starting-style with the rest.
func (a *resolver) transitions(c, parent *Computed, root float64, ordered, before []cascade.Declaration) (out []cascade.Declaration) {
	timing := a.timing(c, ordered)
	next, last := a.moves()
	above := a.above()
	if above != nil {
		// What is inherited from something on its way ends where that does.
		for name, value := range above.settled {
			if follows(name, ordered) {
				next.settle(name, value)
			}
		}
	}
	if !timing.runs() {
		if last == nil || len(last.transitions) == 0 {
			// Its values are only of use if it gets a transition, which then
			// has nothing to start from on the first change.
			// A script can give it one at any moment, and then read the style.
			if len(timing) == 0 && a.motion.Script == nil {
				return nil
			}
		}
	}
	next.values = map[string]string{}
	set := func(name string) {
		name = standardName(c.motionName(name))
		if _, done := next.values[name]; done || !movable(name) {
			return
		}
		next.values[name] = a.current(c, parent, name, ordered)
		if timing.runs() && follows(name, ordered) {
			if next.inherited == nil {
				next.inherited = map[string]bool{}
			}
			next.inherited[name] = true
		}
		// A custom counter style is a tree-scoped name. Two references
		// can serialize identically while referring to different rules.
		if name == "list-style-type" && a.scopes != nil && a.counterTrees[nil][next.values[name]] != nil {
			for _, d := range slices.Backward(ordered) {
				if d.Name == name || d.Name == "list-style" {
					next.listTree = a.anchorTree(d.Sheet)
					break
				}
			}
		}
		if written := syntax.ASCIILower(own(name, ordered)); name != "color" && strings.Contains(written, "currentcolor") {
			if next.following == nil {
				next.following = map[string]string{}
			}
			next.following[name] = written
		}
	}
	for _, d := range slices.Concat(ordered, before) {
		if s := shorthandNames[standardName(d.Name)]; s != nil {
			for _, name := range slices.Concat(s.Sets, s.Reset) {
				set(name)
			}
		} else {
			set(d.Name)
		}
	}
	if c.usualLook {
		set("background-color")
	}
	set("color")   // which can also change by inheritance
	set("display") // and what the browser itself shows and hides, such as dialogs
	if c.Overlay {
		set("overlay")
	}
	if last == nil && len(before) > 0 && syntax.ASCIILower(own("display", before)) != "none" {
		last = &moves{values: map[string]string{}}
		for name := range next.values {
			last.values[name] = a.current(c, parent, name, before)
		}
	}
	if last == nil || last.values == nil || a.none > 0 {
		return nil
	}
	for name := range last.values {
		set(name)
	}
	tries := slices.ContainsFunc(ordered, func(d cascade.Declaration) bool {
		return (d.Name == "position-try" || d.Name == "position-try-fallbacks") && d.Value != "none"
	})
	size := 0.0
	var covered map[string]bool
	for _, play := range a.played() {
		for _, frame := range play.Frames {
			for _, d := range frame.Declarations {
				if covered == nil {
					covered = map[string]bool{}
				}
				covered[d.Name] = true
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(next.values)) {
		target := timing.targetIn(c, name)
		if target < 0 {
			continue
		}
		to := next.values[name]
		from, known := last.values[name]
		if slices.Contains(anchorDimensions[:], name) && (tries || strings.Contains(to, "anchor(") || strings.Contains(to, "anchor-size(")) {
			if next.measured == nil {
				next.measured = map[string]string{}
			}
			// Several style reads may occur between layouts.
			if previous, ok := last.measured[name]; ok {
				from = previous
			}
			next.measured[name] = from
			if run, ok := last.transitions[name]; ok {
				next.keep(name, run, a.motion.Now)
			}
			continue
		}
		if !known {
			from = a.current(c, parent, name, nil)
		}
		// The same number of ems is another length once the font's size changes.
		if emUnit.MatchString(from) || emUnit.MatchString(to) {
			if size == 0 {
				size = a.sizeOf(c, parent, root, ordered)
			}
			// An unchanged em length tracks the inherited font transition,
			// including its final sample, without starting a second animation.
			if from == to && name != "font-size" && follows("font-size", ordered) &&
				(next.settled["font-size"] != "" || last.settled["font-size"] == cssvalue.Plain(size)+"px") {
				if _, running := last.transitions[name]; !running {
					continue
				}
			}
			to = inPixels(to, size, name, parent)
			if from = inPixels(from, cmp.Or(last.size, size), name, parent); !timing.runs() {
				from = to
			}
		}
		run, running := last.transitions[name]
		// Inheriting a running transition samples the parent directly.
		// A change from an explicit value to inherit can still start one here.
		if !running && (covered[name] || next.inherited[name] && last.inherited[name] && next.settled[name] != "") {
			continue
		}
		// What follows the text colour has not changed when that colour does.
		if written := next.following[name]; written != "" && written == last.following[name] && !running {
			continue
		}
		if from != to || name == "list-style-type" && next.listTree != last.listTree || running && run.to != to {
			value := from
			var weight float64
			if last.following[name] == "currentcolor" {
				weight = 1
			}
			if running {
				var at float64
				value, at = a.along(name, run)
				weight = run.fromCurrent + (run.toCurrent-run.fromCurrent)*at
			}
			run, running = a.turn(timing, target, value, to, run, running, a.mixes(name, value, to))
			run.fromCurrent = weight
			if next.following[name] == "currentcolor" {
				run.toCurrent = 1
			}
		}
		if !running || run.Ended(a.motion.Now) {
			continue
		}
		if name == "text-decoration-inset" {
			run.insetSize = a.sizeOf(c, parent, root, ordered)
		}
		next.keep(name, run, a.motion.Now)
		next.settle(name, run.to)
		next.alone = next.alone && a.keeps(name)
		value, at := a.along(name, run)
		if run.fromCurrent != 0 || run.toCurrent != 0 {
			if side, ok := strings.CutPrefix(name, "border-"); ok && strings.HasSuffix(side, "-color") {
				for _, i := range sides(strings.TrimSuffix(side, "-color")) {
					c.Borders[i].CurrentWeight = run.fromCurrent + (run.toCurrent-run.fromCurrent)*at
				}
			}
		}
		if name == "overlay" { // which no rule can set
			c.Overlay = value == "auto"
			continue
		}
		d := cascade.Declaration{}
		d.Name, d.Value = name, value
		out = append(out, d)
	}
	// Nothing is on its way in what isn't shown, unless that itself is.
	if len(out) > 0 && !shows(c, ordered) && next.transitions["display"] == (transition{}) {
		next.transitions, next.settled, next.wake = nil, nil, math.Inf(1)
		return nil
	}
	return out
}

var emUnit = regexp.MustCompile(`(?i)(^|[\s(,*/])([-+]?[0-9.]+)em([\s),*/]|$)`)

// inPixels gives a value with its ems as the pixels that they come to.
func inPixels(value string, size float64, name string, parent *Computed) string {
	if name == "font-size" && parent != nil {
		size = parent.Size
	}
	return emUnit.ReplaceAllStringFunc(value, func(s string) string {
		part := emUnit.FindStringSubmatch(s)
		v, _ := strconv.ParseFloat(part[2], 64)
		return part[1] + cssvalue.Plain(v*size) + "px" + part[3]
	})
}

// sizeOf gives the size that the font of the part being styled ends at.
func (a *resolver) sizeOf(c, parent *Computed, root float64, ordered []cascade.Declaration) float64 {
	sized := *c
	switch value := a.current(c, parent, "font-size", ordered); syntax.ASCIILower(value) {
	case "", "inherit", "unset":
		sized.Size = parent.Size
	default:
		if size, ok := fontSize(syntax.ASCIILower(value), parent.Size, root, c.viewport); ok {
			sized.Size = size
		}
	}
	return sized.Size
}

// along returns the value of a property that is on its way, and how far it is.
func (a *resolver) along(name string, t transition) (string, float64) {
	if a.motion.Now < t.Begin {
		return t.from, 0
	}
	at := t.Progress(a.motion.Now)
	if name == "text-decoration-inset" {
		t.from, t.to = insetEnds(t.from, t.to, t.insetSize)
	}
	return a.mix(name, t.from, t.to, at), at
}

// mixes is whether a property can be between two values. One that can only
// change over from one to the other does so at once.
func (a *resolver) mixes(name, from, to string) bool {
	if from == "" || to == "" || from == to {
		return false
	}
	if name == "visibility" || name == "text-decoration-inset" {
		return true
	}
	if trackList(name) {
		_, ok := anim.MixTracks(from, to, .5)
		return ok
	}
	// What cannot be mixed comes back as one of the ends, with its keywords as
	// numbers.
	from, to = inNumbers(name, from), inNumbers(name, to)
	if properties[name].Interpolation == property.InterpolateEdges {
		from, to = borderImageEdges(from), borderImageEdges(to)
	}
	half := a.mix(name, from, to, .5)
	return half != from && half != to
}

// current returns the value of a property without its animations, or nothing
// if it isn't known. Colours are always known.
func (a *resolver) current(c, parent *Computed, name string, ordered []cascade.Declaration) string {
	value := strings.TrimSpace(c.vars.ExpandAt(own(name, ordered, c), true))
	if above := a.above(); above != nil && above.settled[name] != "" {
		if follows(name, ordered) {
			return above.settled[name]
		}
	}
	given := slices.ContainsFunc(ordered, func(d cascade.Declaration) bool { return c.motionCovers(standardName(c.motionName(d.Name)), name) })
	low := syntax.ASCIILower(value)
	switch name {
	case "overlay":
		if c.Overlay {
			return "auto"
		}
		return "none"
	case "display":
		if !given {
			return c.DisplayText()
		}
		// A legend is always a block, however it is written.
		if a.part == "" && a.element.DataAtom == atom.Legend && !syntax.WideKeyword(low) {
			return blockified(low)
		}
	case "grid-template-columns", "grid-template-rows":
		return tracksGiven(parent, name, value)
	case "color":
		switch {
		case !given:
			return colour.LegacyText(c.currentColour())
		case low == "inherit" || low == "unset" || low == "currentcolor":
			return colour.LegacyText(parent.currentColour())
		}
	case "background-color":
		if !given {
			return colour.LegacyText(colour.AsWritten(c.Background, c.writtenBackground))
		}
	case "margin-top", "margin-right", "margin-bottom", "margin-left":
		if !given {
			return a.browsers(c, name)
		}
	}
	if properties[name].Inherited && (low == "unset" || !given) {
		low = "inherit"
	}
	switch low {
	case "inherit":
		if value = widely(name, low, parent); value == low {
			return ""
		}
		low = syntax.ASCIILower(value)
	case "revert":
		return a.browsers(c, name)
	case "revert-layer":
		return ""
	case "initial", "unset":
		value = own(name, nil)
		low = syntax.ASCIILower(value)
	}
	if filterList(name) {
		value = a.filterEndpoints(c, parent, name, value)
		low = syntax.ASCIILower(value)
	}
	if strings.Contains(low, "currentcolor") {
		// In the text colour itself it is the colour of what the element is in,
		// and asking for the element's own would go round for ever.
		ink := colour.LegacyText(parent.currentColour())
		if name != "color" {
			ink = a.current(c, parent, "color", ordered)
		}
		value = strings.ReplaceAll(low, "currentcolor", ink)
	}
	return colour.LightDark(value, c.Dark)
}

// movable leaves out the properties that say how to move, or that never do.
func movable(name string) bool {
	switch name {
	case "direction", "text-combine-upright", "unicode-bidi", "will-change", "all", "container", "container-type", "container-name":
		return false
	}
	return !strings.HasPrefix(name, "transition") && !strings.HasPrefix(name, "animation") && !strings.HasPrefix(name, "--")
}

var anchorDimensions = [...]string{"top", "right", "bottom", "left", "width", "height"}

// AnchorTransition samples only the selected placement. Trying a fallback
// must not start a transition, nor should a moving box change which try fits.
func (m *Motion) AnchorTransition(node *html.Node, c *Computed, values [6]string) bool {
	if m == nil || m.Still {
		return false
	}
	state := m.last[part{m.node(node), ""}]
	if state == nil || state.values == nil {
		return false
	}
	a := resolver{motion: m, element: node}
	changed := false
	for i, name := range anchorDimensions {
		to := values[i]
		if to == "" {
			continue
		}
		from := state.values[name]
		if prior, ok := state.measured[name]; ok {
			from = prior
			delete(state.measured, name)
		}
		state.values[name] = to
		// The first layout replaces authored queries with computed
		// lengths. It has no prior geometry to transition from.
		if !state.timing.runs() || from == "" || strings.Contains(from, "anchor(") || strings.Contains(from, "anchor-size(") {
			continue
		}
		index := state.timing.targetIn(c, name)
		if index < 0 {
			continue
		}
		run, running := state.transitions[name]
		if !running && from != to || running && run.to != to {
			if running {
				from, _ = a.along(name, run)
			}
			run, running = a.turn(state.timing, index, from, to, run, running, a.mixes(name, from, to))
		}
		if !running || run.Ended(m.Now) {
			delete(state.transitions, name)
			continue
		}
		state.keep(name, run, m.Now)
		sample, _ := a.along(name, run)
		if !c.anchorProperty(name, sample, c.Anchor.root, nil) {
			apply(c, name, sample, c.Anchor.root)
		}
		changed = true
	}
	return changed
}

func trackList(name string) bool {
	return name == "grid-template-columns" || name == "grid-template-rows"
}

// tracksGiven returns the track list that a keyframe gives a grid.
func tracksGiven(parent *Computed, name, value string) string {
	switch syntax.ASCIILower(value) {
	case "inherit":
		if value = parent.ColumnsText; name == "grid-template-rows" {
			value = parent.RowsText
		}
	case "initial", "unset":
		value = ""
	}
	if value == "" {
		return "none"
	}
	return value
}
