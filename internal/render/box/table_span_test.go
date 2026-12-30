package box

import (
	"slices"
	"strings"
	"testing"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Exercise the span-limits.html boundaries with a row count instead of
// allocating both 65,000-row tables.
func TestRowSpanLimits(t *testing.T) {
	for _, tc := range []struct {
		value           string
		remaining, want int
	}{
		{"", 8, 1}, {"-1", 8, 1}, {"0", 70000, 70000},
		{"16385", 70000, 16385}, {"65533", 70000, 65533},
		{"65534", 70000, 65534}, {"65535", 70000, 65534},
		{"5555555", 70000, 65534}, {"65534", 7, 7},
	} {
		n := &html.Node{Attr: []html.Attribute{{Key: "rowspan", Val: tc.value}}}
		if got := rowSpan(n, tc.remaining); got != tc.want {
			t.Errorf("rowspan=%q with %d rows left: got %d, want %d", tc.value, tc.remaining, got, tc.want)
		}
	}
}

func TestColumnSpanLimits(t *testing.T) {
	for _, key := range []string{"colspan", "span"} {
		for value, want := range map[string]int{"0": 1, "999": 999, "1000": 1000, "1001": 1000} {
			n := &html.Node{Attr: []html.Attribute{{Key: key, Val: value}}}
			if got := columnSpan(n, key); got != want {
				t.Errorf("%s=%q: got %d, want %d", key, value, got, want)
			}
		}
	}
}

func TestSampleRowsAtSpanBoundary(t *testing.T) {
	root, err := html.Parse(strings.NewReader(`<table><tr><td rowspan=101>A<td>B` + strings.Repeat("<tr><td>", 200) + "</table>"))
	if err != nil {
		t.Fatal(err)
	}
	var target *html.Node
	rows := 0
	for n := range root.Descendants() {
		if n.DataAtom == atom.Tr {
			rows++
		}
		if rows == 51 && n.DataAtom == atom.Td {
			target = n
		}
	}
	var buf StyleBuffer
	tree, cell := buf.SampleRows(root, target)
	if tree == nil || cell == nil || cell == target || cell.Parent.DataAtom != atom.Tr {
		t.Fatal("no private cell")
	}
	var counts []int
	for n := range tree.Descendants() {
		if n.DataAtom == atom.Tr {
			counts = append(counts, max(1, buf.repeats[n]))
		}
	}
	if !slices.Equal(counts, []int{1, 49, 1, 50, 100}) {
		t.Fatalf("row runs %v", counts)
	}
}
