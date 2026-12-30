package engine

import (
	"cmp"
	"encoding/json"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/style"

	"golang.org/x/net/html"
)

// moved has elements styled again, as the motion that scripts see in them has
// changed. The rest of the page can stay as it is, unless it isn't styled.
func (d *dom) moved(nodes ...*html.Node) {
	if len(nodes) == 0 {
		return
	}
	d.unplace()
	d.highlights = nil
	if d.styles != nil && d.cascade != nil && !d.contained && len(d.restyled)+len(nodes) <= maxRestyled {
		for _, n := range nodes {
			if n = d.shown(n); n != nil && !slices.Contains(d.restyled, n) {
				d.restyled = append(d.restyled, n)
			}
		}
		return
	}
	d.styles, d.restyled, d.glances = nil, nil, 0
}

// tick moves the clock on, and reports whether anything looks different.
func (d *dom) tick(now float64) bool {
	d.motion.Now = now
	due := d.motion.Due()
	d.moved(due...)
	moved := len(due) > 0
	for _, f := range d.framed {
		moved = f.tick(now) || moved
	}
	return moved
}

// forget ends the motion of what is about to leave its place in the page.
func (d *dom) forget(n *html.Node) {
	if n.Parent == nil {
		return
	}
	// Looking up animations needs no frame dimensions. Measuring the
	// frame here would cache the layout halfway through a DOM edit.
	motion := d.motion
	if len(d.framed) != 0 {
		if f := d.framed[d.root(n)]; f != nil {
			motion = f.motion
		}
	}
	motion.Forget(n)
	if len(d.shadows) == 0 {
		return
	}
	// What is in a shadow root is not among the descendants of its host.
	for host, root := range d.shadows {
		for up := host; up != nil; up = up.Parent {
			if up == n {
				motion.Forget(root)
				break
			}
		}
	}
}

// rendered is whether an element, or a part of it, has a box.
func (d *dom) rendered(n *html.Node, pseudo string) (bool, error) {
	_, ok, err := d.computed(n, pseudo)
	return ok && !hides(d.styles, d.shown(n)), err
}

// play sets what scripts' animations of an element do to its custom properties.
func (d *dom) play(n *html.Node, description string) error {
	var list []struct {
		Pseudo      string
		Name        string
		Off         bool
		At, Turns   float64
		Easing      string
		Composition string
		Frames      []struct {
			At                  float64
			Easing, Composition string
			Values              map[string]string
		}
	}
	if err := json.Unmarshal([]byte(description), &list); err != nil {
		return err
	}
	var played []style.Played
	for _, from := range list {
		p := style.Played{Pseudo: from.Pseudo, Name: from.Name, Off: from.Off, At: from.At, Turns: from.Turns, Easing: from.Easing, Composition: from.Composition}
		for _, f := range from.Frames {
			frame := parser.Frame{At: f.At, Easing: f.Easing, Composition: f.Composition}
			for name, value := range f.Values {
				frame.Declarations = append(frame.Declarations, parser.Declaration{Name: name, Value: value})
			}
			// Web Animations gives longhands precedence over shorthands,
			// and physical properties precedence over logical ones.
			slices.SortFunc(frame.Declarations, func(a, b parser.Declaration) int {
				na, nb := len(style.Longhands(a.Name)), len(style.Longhands(b.Name))
				if (na == 0) != (nb == 0) {
					return cmp.Compare(nb, na)
				}
				logical := func(name string) bool {
					return strings.Contains(name, "inline") || strings.Contains(name, "block") || strings.HasPrefix(name, "border-start-") || strings.HasPrefix(name, "border-end-")
				}
				if logical(a.Name) != logical(b.Name) {
					if logical(a.Name) {
						return -1
					}
					return 1
				}
				if na != nb {
					return cmp.Compare(nb, na)
				}
				return cmp.Compare(a.Name, b.Name)
			})
			p.Frames = append(p.Frames, frame)
		}
		played = append(played, p)
	}
	// Advancing another animation can resend an unchanged sample for
	// this element. The clock already invalidates any motion due on it.
	if reflect.DeepEqual(d.motion.Script.Played[n], played) {
		return nil
	}
	if len(played) == 0 {
		delete(d.motion.Script.Played, n)
	} else {
		d.motion.Script.Played[n] = played
	}
	// A script can cancel an animation after removing its target. Keep
	// the new state for reinsertion without invalidating the live page.
	if d.root(n) == d.nodes[1] {
		d.moved(n)
	}
	return nil
}

// turning lists the transitions of an element, with times in milliseconds.
func (d *dom) turning(n *html.Node, pseudo string) (any, error) {
	out := []any{}
	if _, _, err := d.own(n, pseudo); err != nil {
		return nil, err
	}
	for _, t := range d.motion.Turning(n, pseudo) {
		ms := func(seconds float64) float64 { return math.Round(seconds*1e6) / 1e3 }
		out = append(out, []any{t.Name, t.ID, t.From, t.To, ms(t.Began), ms(t.Delay), ms(t.Length), t.Easing})
	}
	return out, nil
}

// turn puts a transition at a time, or ends it without one.
func (d *dom) turn(n *html.Node, description string) error {
	var t struct {
		Pseudo string
		ID     int
		At     *float64
	}
	if err := json.Unmarshal([]byte(description), &t); err != nil {
		return err
	}
	at := 0.0
	if t.At != nil {
		at = *t.At / 1000
	}
	if d.motion.Turn(n, t.Pseudo, t.ID, at, t.At == nil) {
		d.moved(n)
	}
	return nil
}

// animated lists the elements in a tree, and the parts of them, that may have
// an animation from a style rule or a transition. A page that listens for the
// events of either asks on every frame, and few of its elements have any.
// Include previously animated parts so scripts can see cancellations.
func (d *dom) animated(root *html.Node, known string) ([]any, error) {
	held := map[*html.Node][]string{}
	nodes := d.nodes
	if d.outer != nil {
		nodes = d.outer.nodes // which numbers those of its frames
	}
	for part := range strings.SplitSeq(known, " ") {
		id, pseudo, _ := strings.Cut(part, ",")
		if i, err := strconv.Atoi(id); err == nil && i > 0 && i < len(nodes) {
			held[nodes[i]] = append(held[nodes[i]], pseudo)
		}
	}
	out := []any{}
	if _, _, err := d.computed(root, ""); err != nil { // all are styled at once
		return nil, err
	}
	look := func(n *html.Node) {
		if n.Type != html.ElementNode {
			return
		}
		c := d.styles[d.shown(n)]
		add := func(pseudo string, animated bool) {
			if animated || slices.Contains(held[n], pseudo) || d.motion.Turns(n, pseudo) {
				out = append(out, []any{d.id(n), pseudo})
			}
		}
		add("", c.Animated())
		add("::marker", c.Marker != nil && d.styles[c.Marker].Animated())
		add("::before", c.Before != nil && d.styles[c.Before].Animated())
		add("::after", c.After != nil && d.styles[c.After].Animated())
		add("::backdrop", c.Behind != nil && d.styles[c.Behind].Animated())
	}
	look(root)
	for n := range root.Descendants() {
		look(n)
	}
	return out, nil
}

var animationFields = []string{"name", "duration", "timing-function", "delay", "iteration-count", "direction", "fill-mode", "play-state", "composition", "timeline", "range-start", "range-end"}

// animationRows gives the value of each of animationFields, or only the name
// for a part without an animation, after whether it has a box.
func (d *dom) animationRows(n *html.Node, pseudo string) ([]any, error) {
	if d.root(n) != d.nodes[1] {
		return []any{false, ""}, nil
	}
	c, ok, err := d.computed(n, pseudo)
	if err != nil {
		return nil, err
	}
	if !ok || (pseudo == "::marker" || pseudo == "::backdrop") && d.styles.Generated(d.shown(n), pseudo[2:]) == nil {
		return []any{false, ""}, nil
	}
	out := []any{c.Display != style.None && !hides(d.styles, d.shown(n))}
	for i, field := range animationFields {
		name := "animation-" + field
		out = append(out, cmp.Or(c.Declared(name), c.ResolvedValue(name)))
		if i == 0 && !c.Animated() {
			break
		}
	}
	return out, nil
}

// timelineTargets limits frame sampling to elements that use CSS progress timelines.
func (d *dom) timelineTargets() ([]any, error) {
	out := []any{}
	if d.cascade != nil && !d.cascade.HasKeyframes() {
		return out, nil
	}
	if d.styles == nil || len(d.restyled) > 0 {
		sheets, err := d.sheets()
		if err != nil {
			return nil, err
		}
		d.compile(sheets)
		if !d.cascade.HasKeyframes() {
			return out, nil
		}
		d.restyle(sheets)
	}
	for n := range d.view().Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		c := d.styles[n]
		add := func(pseudo string, v style.Computed) {
			if v.HasProgressTimeline() {
				if el := d.original(n); el != nil {
					out = append(out, []any{d.id(el), pseudo})
				}
			}
		}
		add("", c)
		if c.Marker != nil {
			add("::marker", d.styles[c.Marker])
		}
		if c.Before != nil {
			add("::before", d.styles[c.Before])
		}
		if c.After != nil {
			add("::after", d.styles[c.After])
		}
	}
	return out, nil
}
