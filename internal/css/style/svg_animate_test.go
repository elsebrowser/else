package style

import (
	"testing"

	"github.com/elsebrowser/else/internal/dom/html"
)

func TestDrawnAnimations(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{`<animate attributeName=fill from=blue to=green dur=100s />`, "blue"},
		{`<animate attributeName=fill values="blue; lime;green" dur=1s repeatCount=indefinite />`, "blue"},
		{`<animate attributeName=fill values="blue;green;" dur=0:02 fill=freeze />`, "green"},
		{`<animate attributeName=fill from=blue to=green dur=2s />`, "red"},
		{`<animate attributeName=fill from=blue to=green dur=2min begin=1s />`, "red"},
		{`<animate attributeName=fill from=blue to=green dur=2min begin=a.click />`, "red"},
		{`<animate attributeName=fill from=blue to=green />`, "red"},
		{`<animate attributeName=fill to=green dur=2min />`, "red"},
		{`<animate attributeName=r from=1 to=2 dur=2min />`, "red"},
		{`<set attributeName=fill to=green />`, "green"},
		{`<set attributeName=fill to=green begin=click />`, "red"},
		{`<animate attributeName=fill from=blue to=green dur=10s calcMode=discrete data-else-animation=100ms />`, "blue"},
		{`<animate attributeName=fill values=blue;lime;green dur=9s calcMode=discrete data-else-animation=4s />`, "lime"},
		{`<animate attributeName=stroke-width values=0;8 dur=8s data-else-animation=2s /><set attributeName=fill to=green />`, "green"},
		{`<animate attributeName=fill values=";" dur=nan repeatCount=nan />`, "red"},
	} {
		page, err := html.Parse([]byte(`<style>circle{fill:red}</style><svg><circle r=5>` + tc.in + `</circle></svg>`))
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for n, c := range Compute(page.DOM) {
			if n.Data == "circle" {
				found = true
				if c.SVGFill != tc.want {
					t.Errorf("%s: %q, want %q", tc.in, c.SVGFill, tc.want)
				}
			}
		}
		if !found {
			t.Fatal("no circle")
		}
	}
}

func TestSVGClockUnits(t *testing.T) {
	for text, want := range map[string]float64{"2": 2, " 50ms ": .05, "1.5s": 1.5, "2min": 120, "1h": 3600, "01:02": 62, "2e2ms": .2} {
		if got, ok := clock(text); !ok || got != want {
			t.Errorf("%q: got %g, valid %t", text, got, ok)
		}
	}
	for _, text := range []string{"1 ms", "2px", "1mss", "%", "s"} {
		if _, ok := clock(text); ok {
			t.Errorf("accepted %q", text)
		}
	}
}
