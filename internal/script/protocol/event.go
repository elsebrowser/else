package protocol

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"image"
	"io"

	"github.com/elsebrowser/else/internal/lib/content"
)

// Event is what the reader did, sent to a page whose scripts are still running.
type Event struct {
	CookieCheck bool `json:",omitempty"` // recheck a visible refusal or verify an earlier attempt

	Target  int  // the element under the pointer, by its place in the last tree, or -1
	X, Y    int  // the pointer in the viewport
	Pressed bool // the button is down
	Clicked bool // and has just come up again
	Tick    bool // nothing was done, but a timer is due
	Top     int  // how far down the page the reader has scrolled it
	Keys    []Key
	Uses    []Use
	// Images are the sizes of pictures that have loaded since the scripts were
	// last told, by the address their elements give, and Fonts the web fonts.
	Images        map[string]image.Point
	CanvasSources CanvasSources `json:",omitempty"`
	Fonts         map[string]*content.Document
	Shapes        map[string]*Shape // for shape-outside, by whole address
}

// Use is what the reader did with a form control: typed in it, so that it now
// has a value, or clicked it, which for a text field is to press Return, or
// chose from a menu.
type Use struct {
	Target   int // the control, by its place in the last tree
	Value    *string
	Clicked  bool
	Selected *[]int // the options that a menu now has selected, by their places in it
}

// Key is a key that the reader pressed and let go, by the name that scripts
// have for it, such as "a" or "Enter", with the keys held down with it.
type Key struct {
	Key                       string
	Shift, Control, Alt, Meta bool
}

// MaxKeys is how many keys one event can have, and MaxKey how long the name
// of one can be.
const (
	MaxKeys = 16
	MaxKey  = 32
)

// MaxUses is how many controls one event can have, and MaxValue how long the
// text of one can be.
const (
	MaxUses  = 8
	MaxValue = 4 << 10
)

// MaxImages is how many pictures one event can tell of, and MaxFont how
// large the one font that it can have is.
const (
	MaxImages = 256
	MaxFont   = 2 << 20
)

// MaxEvent is more than any event takes up.
const MaxEvent = 4 << 20

// Turn is what came of an event, besides changes to the page.
type Turn struct {
	CookieOutcome string `json:",omitempty"`

	OpenTab   string  `json:",omitempty"` // detached tab requested during a pointer click
	Over      int     // where the element under the pointer now is, or -1
	Prevented bool    // a click is not to be followed
	Wake      float64 // seconds until the next timer, or 0
	Scroll    *int    // how far down the scripts scrolled the page, if they did
}

// ExpandTurn reads the reply to an event, which is a Turn and a list of
// changes. The tree is nil if the page is as it was. Otherwise from has the
// place in the original of each of its nodes that was there, or -1. Elements
// that were can have other attributes.
func ExpandTurn(raw []byte, original Tree) (turn Turn, tree Tree, from []int, err error) {
	turn, tree, from, err = expandTurn(raw, original)
	if err != nil || tree == nil {
		return turn, nil, nil, err
	}
	return turn, tree, from, nil
}

func expandTurn(raw []byte, original Tree) (Turn, Tree, []int, error) {
	bad := errors.New("invalid script turn")
	var turn Turn
	if len(raw) == 0 || len(raw) > MaxReply {
		return turn, nil, nil, bad
	}
	d := jsontext.NewDecoder(bytes.NewReader(raw), json.RejectUnknownMembers(true))
	if start, err := d.ReadToken(); err != nil || start.Kind() != '[' {
		return turn, nil, nil, bad
	}
	if json.UnmarshalDecode(d, &turn) != nil || !(turn.Wake >= 0) {
		return turn, nil, nil, bad
	}
	value, err := d.ReadValue()
	if err != nil {
		return turn, nil, nil, bad
	}
	changes, err := readChanges(value)
	if err != nil {
		return turn, nil, nil, err
	}
	var from []int
	tree, err := changes.expand(original, &from)
	if err != nil {
		return turn, nil, nil, err
	}
	if changes.none(original) {
		tree = nil
	}
	if end, err := d.ReadToken(); err != nil || end.Kind() != ']' {
		return turn, nil, nil, bad
	}
	if _, err := d.ReadToken(); err != io.EOF {
		return turn, nil, nil, bad
	}
	size := len(original)
	if tree != nil {
		size = len(tree)
	}
	if turn.Over < -1 || turn.Over >= size || turn.Scroll != nil && *turn.Scroll < 0 {
		return turn, nil, nil, bad
	}
	return turn, tree, from, nil
}
