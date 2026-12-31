package protocol

import (
	"strings"

	"github.com/elsebrowser/else/internal/dom/state"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// CookieRejectButton matches only explicit, single-step actions. Both the
// renderer and the script worker check the tree they actually hold.
func CookieRejectButton(root *html.Node) *html.Node {
	var banner, button *html.Node
	var expected string
	for n := range root.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		id, _ := state.Attr(n, "id")
		switch id {
		case "onetrust-banner-sdk", "CybotCookiebotDialog":
			if banner != nil {
				return nil
			}
			banner = n
			expected = "onetrust-reject-all-handler"
			if id == "CybotCookiebotDialog" {
				expected = "CybotCookiebotDialogBodyButtonDecline"
			}
		case "onetrust-reject-all-handler", "CybotCookiebotDialogBodyButtonDecline":
			if button != nil {
				return nil
			}
			button = n
		}
	}
	if banner == nil || button == nil || button.DataAtom != atom.Button || button.Namespace != "" {
		return nil
	}
	id, _ := state.Attr(button, "id")
	kind, _ := state.Attr(button, "type")
	if id != expected || kind != "" && !strings.EqualFold(kind, "button") {
		return nil
	}
	inside := false
	for n := button; n != nil; n = n.Parent {
		if n == banner {
			inside = true
		}
		if n.DataAtom == atom.Form || n.DataAtom == atom.A || n.DataAtom == atom.Iframe {
			return nil
		}
		for _, a := range n.Attr {
			switch a.Key {
			case "inert", "disabled", "hidden", "form", "formaction", "popovertarget", "commandfor":
				return nil
			case "aria-hidden", "aria-disabled":
				if !strings.EqualFold(a.Val, "false") {
					return nil
				}
			}
		}
	}
	if !inside || button.FirstChild == nil || button.FirstChild != button.LastChild || button.FirstChild.Type != html.TextNode {
		return nil
	}
	label := strings.ToLower(strings.Join(strings.Fields(button.FirstChild.Data), " "))
	if aria, ok := state.Attr(button, "aria-label"); ok && !strings.EqualFold(strings.TrimSpace(aria), label) {
		return nil
	}
	switch label {
	case "reject all", "reject all cookies", "only necessary cookies", "necessary only", "alle ablehnen", "tout refuser", "rechazar todo":
		return button
	case "deny", "decline":
		if expected == "CybotCookiebotDialogBodyButtonDecline" {
			return button
		}
	}
	return nil
}
