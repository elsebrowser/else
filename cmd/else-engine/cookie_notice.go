package main

import (
	"image"
	"strings"

	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/weburl"
	"github.com/elsebrowser/else/internal/render/layout"
	"github.com/elsebrowser/else/internal/render/paint"
	"github.com/elsebrowser/else/internal/script/protocol"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func noticesEnabled(r request, p *layout.Prepared) bool {
	u := p.Page.URL
	return r.CookieOptOut && u != nil && (u.Scheme == "https" || weburl.LocalHTTP(u)) && (r.Format == "" || r.Format == "HTML") && p.Page.DOM != nil
}

// Only the reviewed informational notice. Never acknowledge it or remove DOM nodes.
func goNotice(p *layout.Prepared) *html.Node {
	if p.Page.URL.Host != "pkg.go.dev" {
		return nil
	}
	var found *html.Node
	for n := range p.Page.DOM.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		class, _ := state.Attr(n, "class")
		_, inert := state.Attr(n, "inert")
		modal, _ := state.Attr(n, "aria-modal")
		_, open := state.Attr(n, "open")
		look := p.Styles[n]
		if inert || modal == "true" || n.DataAtom == atom.Dialog && open || strings.Contains(strings.ToLower(class), "backdrop") || (n.DataAtom == atom.Body || n.DataAtom == atom.Html) && look.ClipY && !look.ScrollY {
			return nil
		}
		if n.DataAtom != atom.Section || (class != "Cookie-notice js-cookieNotice" && class != "Cookie-notice js-cookieNotice Cookie-notice--visible") {
			continue
		}
		if _, hidden := state.Attr(n, "hidden"); hidden || look.Invisible || look.Fade == 1 {
			return nil
		}
		if _, computed := p.Styles[n]; computed && look.Display == style.None {
			return nil
		}
		if found != nil {
			return nil
		}
		found = n
	}
	if found == nil {
		return nil
	}
	var tags []string
	var text strings.Builder
	for n := range found.Descendants() {
		switch n.Type {
		case html.ElementNode:
			tags = append(tags, n.Data)
			if n.DataAtom == atom.A {
				if href, _ := state.Attr(n, "href"); href != "https://policies.google.com/technologies/cookies" {
					return nil
				}
			}
			if n.DataAtom == atom.Button {
				if class, _ := state.Attr(n, "class"); class != "go-Button" {
					return nil
				}
			}
		case html.TextNode:
			text.WriteString(n.Data + " ")
		}
	}
	if strings.Join(tags, " ") != "div a div button" || strings.Join(strings.Fields(text.String()), " ") != "go.dev uses cookies from Google to deliver and enhance the quality of its services and to analyze traffic. Learn more. Okay" {
		return nil
	}
	return found
}

func (e *engine) cookieOutcome() string {
	if e.prepared.HiddenNotice != nil {
		return "hidden"
	}
	return e.consent.outcome
}

const maxConsentChecks = 12

// Bound late discovery to the first few seconds. No timer survives an
// interaction, a reveal, or a completed refusal.
type consentState struct {
	deadline float64
	next     float64
	tries    int
	stopped  bool
	outcome  string
}

func (e *engine) checkConsent(r request, event protocol.Event) bool {
	c := &e.consent
	if c.stopped || c.outcome == "rejected" {
		return false
	}
	if !r.CookieOptOut || !noticesEnabled(e.shown, e.prepared) || event.Clicked || event.Pressed || len(event.Uses) > 0 || len(event.Keys) > 0 {
		c.stopped = true
		c.next = 0
		return false
	}
	if c.tries == 0 {
		c.deadline = r.Time + 5
	}
	if r.Time > c.deadline || c.tries >= maxConsentChecks {
		c.next = 0
		c.stopped = true
		return false
	}
	if r.Time < c.next || c.tries > 0 && c.next == 0 {
		return false
	}
	c.tries++
	c.next = 0
	if c.tries < maxConsentChecks {
		c.next = r.Time + 0.4
	}
	if c.outcome == "attempted" {
		return true
	}
	button := protocol.CookieRejectButton(e.prepared.Page.DOM)
	if button == nil {
		// A missing control can only appear after the page changes. Let
		// the page sleep until its next script turn reports a new tree.
		c.next = 0
		return false
	}
	for n := button; n != nil; n = n.Parent {
		look := e.prepared.Styles[n]
		if look.Invisible || look.Untouchable || look.Fade == 1 {
			return false
		}
	}
	for _, list := range []*paint.List{e.list, e.list.Fixed} {
		if list == nil {
			continue
		}
		for _, box := range list.Hits {
			if box.Node != button || box.Bounds.Empty() {
				continue
			}
			point := box.Bounds.Min.Add(box.Bounds.Size().Div(2))
			if !box.In(point) {
				continue
			}
			offset := image.Pt(0, r.Top)
			if list != e.list {
				point = point.Add(offset)
			}
			fixed := point.Sub(offset)
			if !fixed.In(image.Rect(0, 0, e.shown.Width, e.shown.Viewport)) {
				continue
			}
			for n := layout.Over(e.list, layout.Pointer{Page: point, Fixed: fixed}); n != nil; n = n.Parent {
				if n == button {
					return true
				}
			}
		}
	}
	return false
}
