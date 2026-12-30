package memo

import "testing"

func TestBound(t *testing.T) {
	var c Cache[int, string]
	c.Put(1, "a", 2)
	c.Put(2, "b", 2)
	c.Put(1, "c", 2)
	if c[1] != "c" || c[2] != "b" {
		t.Fatal(c)
	}
	c.Put(3, "d", 2)
	if len(c) != 1 || c[3] != "d" {
		t.Fatal(c)
	}
}
