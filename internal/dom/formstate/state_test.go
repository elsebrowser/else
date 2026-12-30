package formstate

import (
	"slices"
	"testing"

	"github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
)

func element(tag string, attrs ...string) *html.Node {
	n := &html.Node{Type: html.ElementNode, Data: tag}
	for i := 0; i < len(attrs); i += 2 {
		n.Attr = append(n.Attr, html.Attribute{Key: attrs[i], Val: attrs[i+1]})
	}
	return n
}

func TestLiveControlValue(t *testing.T) {
	n := element("input", "value", "original", "required", "", state.ValueMark, "", state.StateMark, "user custom-error")
	if state.ControlValue(n) != "" || !state.Flagged(n, "user") || state.Flagged(n, "custom") {
		t.Fatal("expected an explicitly cleared input with two distinct flags")
	}
	budget := 100
	problems, ok := Validity(n, &budget)
	if !ok || !slices.Equal(problems, []string{"customError", "valueMissing"}) || !Matches(n, "user-invalid", &budget) {
		t.Fatalf("unexpected validity %v, candidate %v", problems, ok)
	}
	textarea := element("textarea")
	textarea.AppendChild(&html.Node{Type: html.TextNode, Data: "\nline one\nline two"})
	if got := state.ControlValue(textarea); got != "line one\nline two" {
		t.Fatalf("textarea value %q", got)
	}
}

func TestDisabledFieldset(t *testing.T) {
	fieldset := element("fieldset", "disabled", "")
	for i := 0; i < 2; i++ {
		legend := element("legend")
		fieldset.AppendChild(legend)
		n := element("input", "type", "number", "value", "2", "min", "3")
		legend.AppendChild(n)
		budget := 100
		_, candidate := Validity(n, &budget)
		if Matches(n, "disabled", &budget) != (i == 1) || candidate != (i == 0) || Matches(n, "out-of-range", &budget) != (i == 0) {
			t.Errorf("unexpected control state in legend %d", i+1)
		}
	}
}

func TestRadioGroup(t *testing.T) {
	form := element("form")
	first := element("input", "type", "radio", "name", "choice", "required", "")
	second := element("input", "type", "RADIO", "name", "choice", "checked", "")
	form.AppendChild(first)
	form.AppendChild(second)
	budget := 100
	if Matches(first, "checked", &budget) || !Matches(second, "checked", &budget) || !Matches(first, "valid", &budget) {
		t.Fatal("the second radio should satisfy the group")
	}
	form.RemoveChild(second)
	if !Matches(first, "indeterminate", &budget) || !Matches(first, "invalid", &budget) {
		t.Fatal("the remaining required radio is unchecked")
	}
}

func TestControlConstraints(t *testing.T) {
	for _, tc := range []struct {
		kind, value, attr, limit, want string
	}{
		{"text", "ABC1", "pattern", "[A-Z]+", "patternMismatch"},
		{"text", "ABC1", "pattern", "a)(b", ""},
		{"month", "10000-01", "max", "9999-12", "rangeOverflow"},
		{"week", "2021-W53", "required", "", "valueMissing"},
		{"date", "2024-02-29", "min", "2024-02-30", ""},
		{"time", "08:30:01", "step", "60", "stepMismatch"},
		{"number", "-3", "step", "1", ""},
	} {
		n := element("input", "type", tc.kind, state.ValueMark, tc.value, tc.attr, tc.limit)
		budget := 100
		got, ok := Validity(n, &budget)
		if !ok || tc.want == "" && len(got) != 0 || tc.want != "" && !slices.Equal(got, []string{tc.want}) {
			t.Errorf("%+v got %v, candidate %v", tc, got, ok)
		}
	}
}
