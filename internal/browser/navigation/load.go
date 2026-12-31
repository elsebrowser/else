// Package navigation loads and prepares pages for a browsing session.
package navigation

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/elsebrowser/else/internal/browser/reader"
	"github.com/elsebrowser/else/internal/dom/document"
	"github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/policy"
	"github.com/elsebrowser/else/internal/lib/policy/csp"
	"github.com/elsebrowser/else/internal/lib/weburl"
	"github.com/elsebrowser/else/internal/network/client"
	"github.com/elsebrowser/else/internal/render/media"
	"github.com/elsebrowser/else/internal/script/protocol"
	"github.com/elsebrowser/else/internal/script/runner"
	dom "golang.org/x/net/html"
)

// Loader uses the local parser unless Remote is set.
type Loader struct {
	Client      *client.Client
	Local       map[string]*document.Page
	Remote      func(context.Context, content.Document) (document.Page, error)
	Window      func() protocol.Window
	ScriptError func(error)
}

// Response carries the source and policy needed to restore a visit.
type Response struct {
	Source   *content.Document
	Blocking BlockingPolicy
	FromForm bool
}

// A retained renderer must have loaded its scripts under the current policy.
type BlockingPolicy struct {
	DomainsDisabled, CrossSiteDisabled bool
}

func (l *Loader) BlockingPolicy() BlockingPolicy {
	return BlockingPolicy{l.Client.DisableDomainBlocking, l.Client.DisableCrossSiteBlocking}
}

// Reuse checks whether an existing renderer can display a freshly fetched document.
type Reuse func(*content.Document) *document.Page

// Load follows immediate refreshes. A form page supplies the origin and action policy for a new submission.
func (l *Loader) Load(ctx context.Context, address string, form *document.Page, post *client.FormBody, next *Response, reuse Reuse) (*document.Page, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if p := l.Local[address]; p != nil {
		next.Source = nil
		return p, nil
	}
	start := time.Now()
	var doc content.Document
	var err error
	if l.Remote != nil && address == "about:commands" {
		doc = content.Document{URL: &url.URL{Scheme: "about", Opaque: "commands"}, MediaType: "text/markdown"}
	} else if l.Remote != nil && (weburl.IsHelpPage(address) || address == "about:welcome" || address == "about:else" || address == "about:settings" || address == "about:favourites" || address == "about:rss" || address == "about:history") {
		doc = content.Document{URL: &url.URL{Scheme: "about", Opaque: strings.TrimPrefix(address, "about:")}, MediaType: "text/html"}
	} else if next.FromForm {
		// History stores the final address only. Never replay a POST.
		origin, parseErr := url.Parse(address)
		if parseErr != nil {
			return nil, errors.New("invalid form address")
		}
		var rules policy.FormActions
		if form != nil {
			origin = form.URL
			rules = form.FormActions
		}
		doc, err = l.Client.FetchForm(ctx, origin, address, post, rules)
	} else {
		doc, err = l.Client.FetchContext(ctx, address)
	}
	if err != nil {
		return nil, err
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if reuse != nil {
		if page := reuse(&doc); page != nil {
			page.FetchTime = time.Since(start)
			next.Source = &doc
			next.Blocking = l.BlockingPolicy()
			return page, nil
		}
	}
	page, err := l.Prepare(ctx, doc, next, time.Since(start))
	// A page may send readers on at once, as one made for scripts sends
	// those without them to its plain version.
	for hops := 0; err == nil && page.Refresh != nil && hops < maxRefreshes; hops++ {
		target := page.Refresh
		if target.String() == page.URL.String() || client.LocalDestination(target) && !weburl.SameOrigin(page.URL, target) {
			break
		}
		refresh := client.WithNavigation(ctx, client.Navigation{Source: page.URL, Upgrade: page.Upgrade})
		doc, err = l.Client.FetchContext(refresh, target.String())
		if err != nil {
			return nil, err
		}
		next.FromForm = false
		page, err = l.Prepare(ctx, doc, next, time.Since(start))
	}
	return page, err
}

// maxRefreshes bounds a chain of pages that each send the reader on.
const maxRefreshes = 5

// Prepare builds a page from a response, including its header policies.
func (l *Loader) Prepare(ctx context.Context, doc content.Document, next *Response, fetch time.Duration) (*document.Page, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	fetched := time.Now()
	prepare := l.Remote
	if prepare == nil {
		prepare = l.parse
	}
	page, err := prepare(ctx, doc)
	if err != nil {
		return nil, err
	}
	page.URL = doc.URL
	page.Certificate = doc.Certificate
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if doc.MediaType == "text/html" {
		for _, field := range doc.Links {
			page.AddLinkHeader(field)
		}
	}
	page.SetResponsePolicies(doc.Policies)
	for _, value := range doc.Policies {
		page.FormActions.Add(value)
	}
	page.FromForm = next.FromForm
	next.Source = nil
	if !next.FromForm && l.ScriptError == nil && doc.HistoryCookies != [32]byte{} {
		next.Source = &doc
	}
	next.Blocking = l.BlockingPolicy()
	page.Source = doc.Body
	page.FetchTime = fetch
	page.ParseTime = time.Since(fetched)
	page.MediaType = doc.MediaType
	page.BodyBytes = len(doc.Body)
	return &page, nil
}

func (l *Loader) parse(ctx context.Context, doc content.Document) (document.Page, error) {
	page := document.Page{URL: doc.URL, BaseURL: doc.URL}
	var err error
	if content.FeedType(doc.MediaType) {
		return reader.FeedPage(doc, nil)
	}
	switch doc.MediaType {
	case "text/html":
		media.WarmImages(doc.Body)
		if l.ScriptError != nil {
			resources := l.Client.Resources(doc.URL)
			defer resources.Close()
			sheets := make(map[string]*content.Document)
			page, err = html.ParseWithScripts(doc.Body, doc.URL, func(root *dom.Node) error {
				state.SetContentLanguage(root, doc.Language)
				window := l.Window()
				window.URL = doc.URL.String()
				window.UserAgent = resources.UserAgent()
				window.Navigation = doc.Navigation
				window.Cookies = resources.CookiesEnabled()
				window.Sheets = sheets
				window.Policies = append(doc.Policies, html.MetaPolicies(root)...)
				resources.Policies = csp.Parse(window.Policies)
				base := html.BaseURL(root, doc.URL)
				window.Base = base.String()
				return runner.Page(ctx, root, window, resources, base, l.ScriptError)
			})
			if err != nil {
				if ctx.Err() != nil {
					return document.Page{}, ctx.Err()
				}
				if !errors.Is(err, runner.ErrPolicy) {
					l.ScriptError(fmt.Errorf("JavaScript skipped: %w", err))
				}
				page, err = html.ParseAt(doc.Body, doc.URL)
			}
			page.ScriptSheets = sheets
			page.ScriptRequests, page.ScriptBytes = resources.Usage()
		} else {
			page, err = html.ParseAt(doc.Body, doc.URL)
		}
		if err != nil {
			return document.Page{}, err
		}
		state.SetContentLanguage(page.DOM, doc.Language)
	case "text/markdown":
		page, err = reader.Parse(doc)
		if err != nil {
			return document.Page{}, err
		}
	case "text/plain":
		page.Body = []document.Block{{Text: document.PlainText(doc.Body), Preformatted: true}}
	}
	return page, nil
}
