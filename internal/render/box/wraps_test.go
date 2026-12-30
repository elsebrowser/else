package box

import "testing"

// A word can pass the end of a line by the slack only if the exact width of the
// text of its box so far does too, not just its rounded one.
func TestWraps(t *testing.T) {
	one, two := &Box{}, &Box{}
	word := func(b *Box, part float32) Item { return Item{Text: "a", Box: b, Width: 10, part: part} }
	for i, c := range []struct {
		over   unit
		before []Item
		word   Item
		want   bool
	}{
		{0, nil, word(one, .4), false},
		{1, nil, word(one, .4), true},
		{1, nil, word(one, -.4), false},
		{2, nil, word(one, -.4), true},
		{1, []Item{word(one, .4)}, word(one, -.2), true},
		{1, []Item{word(one, -.4)}, word(one, .2), false},
		{1, []Item{word(two, .4)}, word(one, -.2), false}, // rounded up already
	} {
		l := liner{word: []Item{c.word}}
		if got := l.wraps(c.over, c.before); got != c.want {
			t.Errorf("case %d: wraps %v, want %v", i, got, c.want)
		}
	}
}
