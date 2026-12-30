package graphics

import (
	"net/url"
	"strings"
	"sync"

	"github.com/elsebrowser/else/internal/css/selector"
	domframe "github.com/elsebrowser/else/internal/dom/frame"
	parser "github.com/elsebrowser/else/internal/dom/html"
	"github.com/elsebrowser/else/internal/dom/srcset"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/policy"
	"github.com/elsebrowser/else/internal/lib/resource"

	"github.com/elsebrowser/else/internal/render/layout"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

var genericAds = sync.OnceValue(func() *selector.Index { return selector.NewIndex(policy.GenericSelectors()) })

// WarmCosmeticRules overlaps index construction with HTML parsing.
// hideAds uses the same once-only indexes and still matches the final DOM.
func WarmCosmeticRules(u *url.URL) {
	if _, _, generic := policy.CosmeticRules(u); generic {
		genericAds()
	}
}

// Empty ad slots can reserve space even without a resource request.
// Leave unmarked ancestors alone since they may also contain page content.
func hideAds(p *layout.Prepared, density float64, filter MediaFilter) {
	if p.Page.DOM == nil {
		return
	}
	specific, except, generic := policy.CosmeticRules(p.Page.URL)
	var common, site *selector.Index
	if generic {
		common = genericAds()
	}
	if len(specific) > 0 {
		site = selector.NewIndex(specific)
	}
	match := common.Matcher(site, except)
	p.HiddenAds = nil
	hide := func(n *html.Node) {
		if p.HiddenAds == nil {
			p.HiddenAds = make(map[*html.Node]bool)
		}
		p.HiddenAds[n] = true
	}
	var batch []MediaCandidate
	flush := func() {
		if len(batch) == 0 {
			return
		}
		filter(p.Page.URL, batch)
		for _, item := range batch {
			if item.Blocked {
				hide(item.node)
			}
		}
		batch = batch[:0]
	}
	for n := range p.Page.DOM.Descendants() {
		if match(n) {
			hide(n)
			continue
		}
		if u, kind := mediaSource(p, n, density); u != nil {
			batch = append(batch, MediaCandidate{node: n, URL: u, Kind: kind})
			if len(batch) == 64 {
				flush()
			}
		}
	}
	flush()
}

// MediaFilter marks blocked slots before layout, including media never fetched.
type MediaFilter func(origin *url.URL, items []MediaCandidate)
type MediaCandidate struct {
	node    *html.Node
	URL     *url.URL
	Kind    resource.ResourceKind
	Blocked bool
}

func mediaSource(p *layout.Prepared, n *html.Node, density float64) (*url.URL, resource.ResourceKind) {
	if n.DataAtom != atom.Img && n.DataAtom != atom.Video && !domframe.IsFrame(n) && parser.Embedded(n) == "" {
		return nil, 0
	}
	kind := resource.Image
	src, _ := state.Attr(n, "src")
	if domframe.IsFrame(n) {
		kind, src = resource.Frame, domframe.Source(n)
		if _, inline := domframe.Srcdoc(n); inline {
			return nil, 0
		}
	} else if n.DataAtom == atom.Video {
		src, _ = state.Attr(n, "poster")
		if img := videoFallback(n); img != nil {
			fallback, _ := state.Attr(img, "src")
			src = srcset.Source(img, fallback, p.Width, p.ViewportHeight, density).URL
		}
	} else if embedded := parser.Embedded(n); embedded != "" {
		src = embedded
	} else if selected := srcset.Source(n, src, p.Width, p.ViewportHeight, density).URL; selected != "" {
		src = selected
	}
	if strings.TrimSpace(src) == "" {
		return nil, 0
	}
	u := p.Page.Upgrade.Resolve(p.Page.BaseURL, src)
	return u, kind
}
