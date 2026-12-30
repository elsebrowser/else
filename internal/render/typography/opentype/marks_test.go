package opentype

import "testing"

// markTable is a GPOS table with one lookup, which puts glyph 9 on glyph 5.
var markTable = Table{
	0, 1, 0, 0, 0, 0, 0, 10, 0, 24, // version, scripts, features, lookups
	0, 1, 'm', 'a', 'r', 'k', 0, 8, 0, 0, 0, 1, 0, 0, // features
	0, 1, 0, 4, 0, 4, 0, 0, 0, 1, 0, 8, // lookups
	0, 1, 0, 12, 0, 18, 0, 1, 0, 24, 0, 36, // mark to base
	0, 1, 0, 1, 0, 9, // marks
	0, 1, 0, 1, 0, 5, // bases
	0, 1, 0, 0, 0, 6, 0, 1, 0, 3, 0, 4, // mark array
	0, 1, 0, 4, 0, 1, 1, 0, 0xff, 0xfe, // base array
}

func TestMarkAnchors(t *testing.T) {
	tables := markTable.MarkBases()
	if len(tables) != 1 {
		t.Fatalf("%d tables", len(tables))
	}
	on, of, ok := tables[0].Anchors(5, 9)
	if !ok || on.U16(2) != 256 || int16(on.U16(4)) != -2 || of.U16(2) != 3 || of.U16(4) != 4 {
		t.Fatal(on, of, ok)
	}
	if _, _, ok := tables[0].Anchors(9, 5); ok {
		t.Fatal("placed a letter on a mark")
	}
}

func FuzzMarkAnchors(f *testing.F) {
	f.Add([]byte(markTable), 5, 9)
	f.Fuzz(func(t *testing.T, data []byte, base, mark int) {
		for _, table := range Table(data).MarkBases() {
			table.Anchors(base, mark)
		}
	})
}
