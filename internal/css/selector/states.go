package selector

import (
	"strings"

	"github.com/elsebrowser/else/internal/dom/formstate"
	"github.com/elsebrowser/else/internal/dom/shadow"
	dom "github.com/elsebrowser/else/internal/dom/state"

	"golang.org/x/net/html"
)

func stateMatches(n *html.Node, state string, budget *int) bool {
	if names, ok := strings.CutPrefix(state, "active-view-transition-type:"); ok {
		for name := range strings.SplitSeq(names, "\x00") {
			if dom.Flagged(n, "transition-type-"+name) {
				return true
			}
		}
		return false
	}
	if strings.HasPrefix(state, "state-") {
		return dom.Flagged(n, state)
	}
	switch state {
	case "has-slotted":
		for range shadow.FlattenedNodes(n) {
			return true
		}
		return false
	case "focus", "focus-visible":
		ring, focused := dom.Attr(n, dom.FocusMark)
		return focused && (state == "focus" || ring == "visible" || formstate.TextField(n))
	case "focus-within":
		_, within := dom.Attr(n, dom.FocusWithinMark)
		return within
	case "hover":
		_, over := dom.Attr(n, dom.HoverMark)
		return over
	case "active":
		_, pressed := dom.Attr(n, dom.ActiveMark)
		return pressed
	case "open":
		_, open := dom.Attr(n, "open")
		return open && (n.Data == "details" || n.Data == "dialog") || n.Data == "select" && dom.Flagged(n, "open")
	case "defined":
		// Only a custom element waits to be defined, which a script does.
		return n.Namespace != "" || !strings.Contains(n.Data, "-") || dom.Flagged(n, "defined")
	case "paused":
		return (n.Data == "video" || n.Data == "audio") && !dom.Flagged(n, "playing")
	case "muted":
		_, muted := dom.Attr(n, "muted")
		return (n.Data == "video" || n.Data == "audio") && (dom.Flagged(n, "muted") || muted && !dom.Flagged(n, "unmuted"))
	case "modal":
		return dom.Flagged(n, "modal") || dom.Flagged(n, "fullscreen")
	case "active-view-transition", "popover-open", "target", "playing", "seeking", "buffering", "stalled", "volume-locked", "fullscreen",
		"autofill", "picture-in-picture":
		return dom.Flagged(n, state)
	case "empty":
		for c := range n.ChildNodes() {
			*budget--
			if *budget < 0 || c.Type == html.ElementNode || c.Type == html.TextNode && c.Data != "" {
				return false
			}
		}
		return true
	}
	return formstate.Matches(n, state, budget)
}
