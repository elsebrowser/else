package client

import (
	"context"
	"net/url"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/policy/csp"
	"github.com/elsebrowser/else/internal/lib/weburl"
)

func (r *Resources) ChallengeOrigin(u *url.URL) bool { return r.ChallengeHosts.Allows(u) }

// ChallengeDocument uses the same frame checks and response as display. The
// child has its own origin, policies and resource cache, never the tab's jar.
func (r *Resources) ChallengeDocument(ctx context.Context, u *url.URL) *content.Document {
	if !r.ChallengeHosts.Allows(u) || weburl.SameOrigin(r.origin, u) || r.challengeChild {
		return nil
	}
	doc := r.LoadScriptAsset(ctx, u, Frame, 0)
	if doc == nil || !r.ChallengeHosts.Allows(doc.URL) {
		return nil
	}
	if r.challenges == nil {
		r.challenges = make(map[string]*Resources)
	}
	key := doc.URL.String()
	if r.challenges[key] == nil {
		c := r.requestClient()
		c.cookies, c.cache, c.loadCookies = nil, nil, nil
		child := c.Resources(doc.URL)
		child.http = r.http
		child.challengeChild = true
		child.Policies = csp.Parse(doc.Policies)
		r.challenges[key] = child
	}
	return doc
}

// WithChallenge shares the parent request and byte budgets. The worker can
// only select a frame previously admitted by this document's loader.
func (r *Resources) WithChallenge(key string, run func(*Resources)) {
	child := r.challenges[key]
	if child == nil {
		return
	}
	r.Wait()
	child.remaining, child.bytes, child.fetches = r.remaining, r.bytes, r.fetches
	run(child)
	child.Wait()
	r.remaining, r.bytes, r.fetches = child.remaining, child.bytes, child.fetches
}

// LoadFrameAsset is the renderer's narrow interface to an admitted child.
// Never fall back to the top document's credentials or cache for a missing frame.
func (r *Resources) LoadFrameAsset(ctx context.Context, frame string, u *url.URL, kind ResourceKind, pixels int) (doc *content.Document) {
	r.WithChallenge(frame, func(child *Resources) {
		switch kind {
		case Image:
			doc = child.LoadImage(ctx, u, pixels)
		case Sheet, Font, SharedImage:
			doc = child.Load(ctx, u, kind)
		}
	})
	return doc
}
