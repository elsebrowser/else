package box

import "testing"

// Words that are seen in the same order go in the same places, however their
// widths were rounded in the order they were written in.
func TestRoundsWordsAsSeen(t *testing.T) {
	b := &Box{Kind: Text}
	word := func(width unit, part float32, level uint8) Item {
		return Item{Text: "a", Box: b, Width: width, part: part, level: level, around: 1}
	}
	// 10.25, 20.5 and 30.25 wide, then a last one of 5.
	forward := []Item{word(10, .25, 2), word(21, -.5, 2), word(30, .25, 2), word(5, 0, 2)}
	backward := []Item{word(5, 0, 1), word(30, .25, 1), word(20, .5, 1), word(10, .25, 1)}
	reorder(forward, 0)
	reorder(backward, 0)
	for i, want := range []unit{0, 10, 31, 61} {
		if a, b := forward[i].X, backward[3-i].X; a != want || b != want {
			t.Errorf("word %d is at %d and %d, want %d", i, a, b, want)
		}
		if i > 0 && forward[i-1].X+forward[i-1].Width != want {
			t.Errorf("there is a gap before word %d", i)
		}
	}
}
