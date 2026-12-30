package anchor

import "testing"

func TestPhysicalAreas(t *testing.T) {
	axes := Axes{Vertical: true, Right: true}
	self := Axes{Bottom: true}
	for raw, want := range map[string][2]string{
		"block-start inline-end":           {"right", "bottom"},
		"self-block-start self-inline-end": {"right", "bottom"},
		"span-x-start top":                 {"span-right", "top"},
		"center span-all":                  {"center", "span-all"},
		"bottom left":                      {"left", "bottom"},
	} {
		area, ok := Parse(raw)
		if got := axes.Layout(area, self); !ok || got != want {
			t.Errorf("%s: layout %v want %v", raw, got, want)
		}
		if got := axes.Query(area, self); got != want {
			t.Errorf("%s: query %v want %v", raw, got, want)
		}
	}
	if _, ok := Parse("any"); ok {
		t.Fatal("query wildcard accepted in declaration")
	}
	query, ok := ParseQuery("inline-start")
	if !ok || axes.Query(query, self) != [2]string{"any", "top"} {
		t.Fatal(query)
	}
}
