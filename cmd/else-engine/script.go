package main

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/url"
	"slices"

	"github.com/elsebrowser/else/internal/dom/document"
	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/lib/policy/csp"
	"github.com/elsebrowser/else/internal/lib/resource"
	"github.com/elsebrowser/else/internal/render/graphics"
	"github.com/elsebrowser/else/internal/script/prepare"
	"github.com/elsebrowser/else/internal/script/protocol"
	"github.com/elsebrowser/else/internal/supervisor/rendererpipe"

	dom "golang.org/x/net/html"
)

const firstScriptWake = math.SmallestNonzeroFloat64

// Only the initial document bind can request a script worker. All changes
// are applied before extracting links, form controls or layout geometry.
func (l *remoteLoader) parseHTML(m rendererpipe.Message, body []byte, u *url.URL) (document.Page, error) {
	// Install the same additional restrictions in the resource broker before
	// any script, stylesheet or other request can leave the renderer.
	headers := m.Policies
	installed := false
	install := func(root *dom.Node) error {
		installed = true
		meta := html.MetaPolicies(root)
		if len(meta) == 0 {
			return nil
		}
		m.Policies = append(m.Policies, meta...)
		l.err = l.pipe.Send(rendererpipe.Message{Type: "meta", Serial: l.serial, Policies: meta}, nil)
		return l.err
	}
	if m.ScriptAgent != "" {
		page, err := html.ParseWithScripts(body, u, func(root *dom.Node) error {
			if err := install(root); err != nil {
				return err
			}
			base := html.BaseURL(root, u)
			window := protocol.Window{Live: m.Request.Motion, ChallengeHosts: m.Request.ChallengeHosts, URL: u.String(), Base: base.String(), UserAgent: m.ScriptAgent, TraceAPIs: m.Request.TraceAPIs, LogResponses: m.Request.LogResponses, TrustedFontsOnly: m.Request.TrustedFontsOnly, ScriptRestrictions: m.Request.ScriptRestrictions, Navigation: m.Navigation, Cookies: m.Cookies, Policies: m.Policies, Width: m.Request.Width, Height: m.Request.Viewport, ReducedMotion: m.Request.ReducedMotion}
			return prepare.Page(context.Background(), root, window, l, base, l.skipped, func(ctx context.Context, window protocol.Window, scripts []protocol.Script, size int64) error {
				// The supervisor can launch the selected sandbox while we build
				// the DOM snapshot. No document bytes are sent until runScripts.
				modules := slices.ContainsFunc(scripts, func(s protocol.Script) bool { return s.Module })
				l.err = l.pipe.Send(rendererpipe.Message{Type: "warmScript", Serial: l.serial, Modules: modules}, nil)
				if l.err != nil {
					return l.err
				}
				req := protocol.Request{Window: window, Scripts: scripts, Tree: protocol.Snapshot(root)}
				return l.runScripts(ctx, root, base, req, size, modules)
			})
		})
		if l.err != nil {
			return document.Page{}, l.err
		}
		if err == nil {
			page.SetResponsePolicies(headers)
			return page, nil
		}
		l.lost(err)
	}
	l.live, l.reuse, l.clean = nil, false, false
	// Reparse the original bytes with noscript enabled on policy denial,
	// worker timeout or an invalid DOM. Never publish a partial mutation.
	page, err := html.ParseAt(body, u)
	if err == nil && !installed {
		err = install(page.DOM)
	}
	page.SetResponsePolicies(headers)
	return page, err
}

func (l *remoteLoader) runScripts(ctx context.Context, root *dom.Node, base *url.URL, req protocol.Request, size int64, modules bool) error {
	data, err := json.Marshal(req)
	if err != nil || len(data) > protocol.MaxRequest || ctx.Err() != nil || l.err != nil {
		return errors.New("script request unavailable")
	}
	msg := rendererpipe.Message{Type: "script", Serial: l.serial, URL: req.Window.Base, SourceBytes: size, Modules: modules}
	// Freeze the addresses before the worker can mutate the DOM or its base.
	seen := make(map[rendererpipe.Check]bool)
	remaining := rendererpipe.MaxAssetBytes
	graphics.DeclaredAssets(root, base, req.Window.Sheets, csp.Parse(req.Window.Policies).Upgrade(), func(u *url.URL, kind resource.ResourceKind) {
		if remaining < 0 {
			return
		}
		key := rendererpipe.AssetKey(u, kind)
		if seen[key] {
			return
		}
		remaining -= len(key.URL)
		if len(msg.Assets) >= rendererpipe.MaxAssets || len(key.URL) > 64<<10 || remaining < 0 {
			remaining = -1
			return
		}
		seen[key] = true
		msg.Assets = append(msg.Assets, key)
	})
	if remaining < 0 {
		return errors.New("script asset list too large")
	}
	// Report skipped scripts before waiting for the rest of the page's JavaScript.
	msg.Note, l.note = l.note, ""
	if l.err = l.pipe.Send(msg, data); l.err != nil {
		return l.err
	}
	reply, delta, err := l.pipe.Receive(1024, protocol.MaxReply)
	if err != nil || reply.Type != "snapshot" || reply.Serial != l.serial {
		l.err = errors.New("invalid script reply")
		return l.err
	}
	if len(delta) == 0 {
		return errNoScripts
	}
	tree, err := protocol.ExpandReply(delta, req.Tree)
	if err != nil {
		return err
	}
	// Compare before applying renderer-only annotations to the tree.
	l.clean = slices.EqualFunc(tree, req.Tree, func(a, b protocol.Node) bool {
		return a.Depth == b.Depth && a.Type == b.Type && a.Data == b.Data && a.Namespace == b.Namespace && slices.Equal(a.Attr, b.Attr)
	})
	// The original parsed tree already passed CheckTree. An unchanged
	// reload also keeps the active renderer's event target map.
	if l.clean && reply.Reuse && l.note == "" {
		l.reuse = true
		return nil
	}
	if !l.clean {
		if err := tree.Apply(root); err != nil {
			return err
		}
	}
	l.live = follow(tree, root)
	// The scripts go on with what they set off as soon as the page is shown.
	l.live.wake = firstScriptWake
	return nil
}
