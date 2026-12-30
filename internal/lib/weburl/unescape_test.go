package weburl

import "testing"

func TestUnescape(t *testing.T) {
	for in, want := range map[string]string{
		"a%20b":         "a b",
		"%3Csvg%3e":     "<svg>",
		"width='100%'":  "width='100%'",
		"50%25 of 100%": "50% of 100%",
		"%":             "%",
		"%4":            "%4",
		"%zz%41":        "%zzA",
	} {
		if got := Unescape(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}
