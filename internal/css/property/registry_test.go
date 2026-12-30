package property

import "testing"

// The metadata tests do not need to parse shorthand values.
func definitions() map[string]Definition {
	defs, _ := New(Readers{Shorthand: func(string) func(string) string { return nil }})
	return defs
}

func TestPropertyDefaults(t *testing.T) {
	properties := definitions()
	for _, tc := range []struct{ name, omitted, computed string }{
		{"column-count", "auto", "auto"},
		{"animation-duration", "auto", "0s"},
		{"grid-lanes-direction", "column", "normal"},
		{"text-autospace", "normal", "no-autospace"},
		{"font-width", "normal", "100%"},
	} {
		p := properties[tc.name]
		if p.First != tc.omitted || p.Initial != tc.computed {
			t.Errorf("%s: shorthand gives %q, computed initial %q", tc.name, p.First, p.Initial)
		}
	}
}

func TestInheritedProperties(t *testing.T) {
	for name, p := range definitions() {
		if p.Inherited && p.Independent {
			t.Errorf("%s inherits but skips descendant restyling", name)
		}

	}
}
