package box

import "testing"

func BenchmarkJoinUnbrokenLine(b *testing.B) {
	items := make([]Item, 256)
	for i := range items {
		items[i] = Item{Text: "界", X: unit(i), Width: 1, soft: i > 0}
	}
	b.ReportAllocs()
	for b.Loop() {
		joined(items)
	}
}

func TestJoinLinePieces(t *testing.T) {
	a, b := new(Box), new(Box)
	in := []Item{
		{Box: a, Text: "a", Width: 1}, {Box: a, Text: "b", X: 1, Width: 2, soft: true}, {Box: a, Text: "c", X: 3, Width: 1, soft: true},
		{Box: a, Text: "d", X: 5, Width: 1, soft: true}, {Box: b, Text: "e", X: 6, Width: 1, soft: true},
		{Box: b, Text: " ", space: true, X: 7, Width: 1, soft: true}, {Box: b, Text: "f", X: 8, Width: 1, soft: true},
	}
	out := joined(in)
	if len(out) != 5 || out[0].Text != "abc" || out[0].Width != 4 || out[1].Text != "d" || out[2].Text != "e" || out[3].Text != " " || out[4].Text != "f" {
		t.Fatal(out)
	}
	if in[0].Text != "a" || in[0].Width != 1 {
		t.Fatal("changed cached tokens")
	}
}
