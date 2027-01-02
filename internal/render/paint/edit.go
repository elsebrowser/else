package paint

import (
	"image"

	"golang.org/x/image/math/fixed"
)

// Edit replaces some of a list's commands. From and To are where they were, and
// Start and End where the ones in their place are in the new list.
type Edit struct{ From, To, Start, End int }

// mark identifies a list's commands by its address, without keeping them in
// memory. It has a size so that no two share one.
type mark struct{ _ byte }

// Mark identifies the commands of a list, which must not change afterwards.
func (l *List) Mark() { l.mark, l.from, l.edits = new(mark), nil, nil }

// Edited returns a list with some commands replaced and all else the same. The
// edits are in order and don't overlap.
func (l *List) Edited(commands []Command, edits []Edit) *List {
	next := *l
	next.Commands = commands
	next.mark, next.from, next.edits = new(mark), l.mark, edits
	return &next
}

// Edits returns what was replaced in another list to make this one. It is false
// if this one wasn't made from that, so that they have to be compared in full.
func (l *List) Edits(old *List) ([]Edit, bool) {
	return l.edits, l.from != nil && l.from == old.mark
}

// Move translates a command.
func (c *Command) Move(delta image.Point) {
	c.Bounds = c.Bounds.Add(delta)
	c.Clip = moveClip(c.Clip, delta)
	c.Rounds = c.Rounds.Moved(delta)
	if c.Text != "" {
		c.Dot = c.Dot.Add(fixed.P(delta.X, delta.Y))
	}
	c.Letters = c.Letters.Moved(delta)
}

// Move translates the box of an element.
func (b *ElementBox) Move(delta image.Point) {
	b.Bounds = b.Bounds.Add(delta)
	b.Clip = moveClip(b.Clip, delta)
}

// Several commands can share one clip, so never change it in place.
func moveClip(clip *image.Rectangle, delta image.Point) *image.Rectangle {
	if clip == nil {
		return nil
	}
	moved := clip.Add(delta)
	return &moved
}
