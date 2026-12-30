// Package prepare discovers startup scripts in a parsed document. Both
// renderers use the same CSP, noscript, source and stylesheet rules.
package prepare

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/elsebrowser/else/internal/css/parser"
	"github.com/elsebrowser/else/internal/css/sheet"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/policy/csp"
	"github.com/elsebrowser/else/internal/lib/resource"
	"github.com/elsebrowser/else/internal/lib/weburl"
	"github.com/elsebrowser/else/internal/script/protocol"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

var ErrPolicy = errors.New("the page's security policy prevents script execution")

type Loader interface {
	Prefetch(context.Context, []resource.Transfer)
	Load(context.Context, *url.URL, resource.ResourceKind) *content.Document
}

type Run func(context.Context, protocol.Window, []protocol.Script, int64) error

// Page runs classic and module scripts after parsing, before layout. The
// window includes both response and head policies. Skipped hears of each script that is left out.
func Page(ctx context.Context, root *html.Node, window protocol.Window, resources Loader, base *url.URL, skipped func(string), run Run) error {
	policies := csp.Parse(window.Policies)
	if reason := policies.Blocked(); reason != "" {
		return fmt.Errorf("%w: %s", ErrPolicy, strings.TrimPrefix(reason, "the page's security policy "))
	}
	self, _ := url.Parse(window.URL)
	var elements []*html.Node
	position := make(map[*html.Node]int)
	var fallback, links []*html.Node
	for n := range root.Descendants() {
		if n.Type != html.ElementNode || n.Namespace != "" {
			continue
		}
		switch n.DataAtom {
		case atom.Link:
			links = append(links, n)
		case atom.Noscript:
			fallback = append(fallback, n)
		case atom.Script:
			// Match the worker's document order after template contents and
			// noscript fallbacks have been detached.
			if inert(n) {
				continue
			}
			position[n] = len(position) + 1
			if executable(n) {
				elements = append(elements, n)
			}
		}
	}
	// Scan the entire document for policy before issuing any requests.
	loading, cancelLoad := context.WithTimeout(ctx, resource.ResourceTimeout)
	defer cancelLoad()
	type candidate struct {
		source    protocol.Script
		external  resource.Transfer
		integrity string
		deferred  bool
	}
	var plan []candidate
	var queue []resource.Transfer
	blocked := false
	entries := make(map[string]bool)
	for _, n := range elements {
		var item candidate
		source := &item.source
		kind, _ := state.Attr(n, "type")
		source.ImportMap = strings.EqualFold(strings.TrimSpace(kind), "importmap")
		source.Module = strings.EqualFold(strings.TrimSpace(kind), "module")
		nonce, _ := state.Attr(n, "nonce")
		if src, external := state.Attr(n, "src"); external {
			if source.ImportMap || strings.TrimSpace(src) == "" {
				continue
			}
			u := policies.Upgrade().Resolve(base, src)
			if u == nil {
				continue
			}
			if !policies.Script(self, u, nonce, false) {
				blocked = true
				skipped("blocked by the page's security policy: " + u.String())
				continue
			}
			integrity, checked := state.Attr(n, "integrity")
			transfer := resource.Transfer{URL: u, Kind: resource.Script}
			if source.Module || checked && !weburl.SameOrigin(self, u) {
				// Cross-origin integrity checks require a CORS response.
				transfer.Kind = resource.Module
			}
			if source.Module {
				source.URL = u.String()
				source.Integrity = integrity
				if entries[source.URL] {
					continue
				}
				entries[source.URL] = true
			} else {
				item.external, item.integrity = transfer, integrity
				_, item.deferred = state.Attr(n, "defer")
			}
			queue = append(queue, transfer)
		} else if n.FirstChild != nil {
			source.Code = n.FirstChild.Data
			if !policies.Inline(nonce, source.Code) {
				blocked = true
				skipped("blocked by the page's security policy: inline script")
				continue
			}
		}
		if source.Code != "" || source.URL != "" || item.external.URL != nil {
			if source.URL == "" {
				source.Element = position[n]
			}
			plan = append(plan, item)
		}
	}
	// The worker also needs the page's styles. Fetch the first hops together
	// only after checking every script, then consume them in document order.
	if len(plan) > 0 {
		selection := sheet.Selection{Dark: state.PrefersDark(root)}
		for _, n := range links {
			if href, ok := selection.LinkedSheet(n); ok && !inert(n) {
				if u := policies.Upgrade().Resolve(base, href); u != nil {
					queue = append(queue, resource.Transfer{URL: u, Kind: resource.Sheet})
				}
			}
		}
		if len(queue) > 1 {
			resources.Prefetch(loading, queue)
		}
	}
	var scripts, deferred []protocol.Script
	remaining := resource.MaxResourceBytes
	for _, item := range plan {
		source := item.source
		if u := item.external.URL; u != nil {
			doc := resources.Load(loading, u, item.external.Kind)
			if doc == nil {
				reason := "not loaded"
				if reporter, ok := resources.(interface {
					ScriptBlockReason(*url.URL, resource.ResourceKind) string
				}); ok {
					if why := reporter.ScriptBlockReason(u, item.external.Kind); why != "" {
						reason = "blocked by " + why
					}
				}
				skipped(reason + ": " + u.String())
				continue
			}
			if !csp.Intact(item.integrity, doc.Body) {
				skipped("not run, as its integrity hash doesn't match: " + u.String())
				continue
			}
			source.Name, source.URL, source.Code = doc.URL.EscapedPath(), doc.URL.String(), string(doc.Body)
			if source.Code == "" {
				continue
			}
		}
		remaining -= int64(len(source.Code))
		if remaining < 0 {
			return errors.New("script source budget exceeded")
		}
		if item.deferred || source.Module {
			deferred = append(deferred, source)
		} else {
			scripts = append(scripts, source)
		}
	}
	scripts = append(scripts, deferred...)
	if blocked && len(scripts) == 0 {
		return errors.New("the page's security policy allows none of them")
	}
	if err := loading.Err(); err != nil {
		return err
	}
	if len(fallback) > 0 {
		// Only the worker needs these placeholders. The returned snapshot is
		// rendered as a static document, where noscript would otherwise show.
		defer func() {
			var placeholders []*html.Node
			for n := range root.Descendants() {
				if n.Namespace == "" && n.DataAtom == atom.Noscript {
					placeholders = append(placeholders, n)
				}
			}
			for _, n := range placeholders {
				n.Parent.RemoveChild(n)
			}
		}()
	}
	for _, n := range fallback {
		// Hydration expects the noscript element at its original position.
		// Detach only the fallback content, which must stay inert.
		for n.FirstChild != nil {
			n.RemoveChild(n.FirstChild)
		}
	}
	if len(scripts) > 0 {
		budget := parser.MaxBytes
		window.FetchLimit = resource.MaxFetchRequests
		window.ImportLimit = resource.MaxResourceRequests
		if window.Sheets == nil {
			window.Sheets = make(map[string]*content.Document)
		}
		sheet.ResolveWithPolicy(root, base, &budget, window.ImportLimit, func(u *url.URL) *content.Document {
			doc := resources.Load(loading, u, resource.Sheet)
			if doc == nil || len(doc.Body) <= budget {
				window.Sheets[u.String()] = doc
			}
			return doc
		}, nil, policies.Upgrade())
		if err := loading.Err(); err != nil {
			return err
		}
		return run(loading, window, scripts, resource.MaxResourceBytes-remaining)
	}
	return nil
}

func executable(n *html.Node) bool {
	kind, _ := state.Attr(n, "type")
	if _, skip := state.Attr(n, "nomodule"); skip && !strings.EqualFold(strings.TrimSpace(kind), "module") {
		return false
	}
	for _, a := range n.Attr {
		switch a.Key {
		case "type":
			switch strings.ToLower(strings.TrimSpace(a.Val)) {
			case "", "module", "importmap", "text/javascript", "application/javascript", "text/ecmascript", "application/ecmascript":
			default:
				return false
			}
		}
	}
	return true
}

func inert(n *html.Node) bool {
	for p := n.Parent; p != nil; p = p.Parent {
		if p.Namespace == "" && (p.DataAtom == atom.Template || p.DataAtom == atom.Noscript) {
			return true
		}
	}
	return false
}
