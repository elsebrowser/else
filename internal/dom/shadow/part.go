package shadow

import (
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
)

// PartNames lists what the trees outside a host may call an element inside
// it, given the names the element has within.
func PartNames(host *html.Node, names []string) []string {
	exported, _ := state.Attr(host, "exportparts")
	var out []string
	for item := range strings.SplitSeq(exported, ",") {
		inner, outer, renamed := strings.Cut(item, ":")
		inner, outer = strings.TrimSpace(inner), strings.TrimSpace(outer)
		if !renamed {
			outer = inner
		}
		if outer != "" && slices.Contains(names, inner) {
			out = append(out, outer)
		}
	}
	return out
}
