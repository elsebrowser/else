//go:build !renderer

package graphics

import (
	"context"
	"net/url"

	"github.com/elsebrowser/else/internal/dom/document"
	"github.com/elsebrowser/else/internal/lib/policy/csp"
	"github.com/elsebrowser/else/internal/network/client"
	"github.com/elsebrowser/else/internal/render/layout"
)

func Prepare(ctx context.Context, c *client.Client, p *document.Page) (*layout.Prepared, error) {
	return PrepareWidth(ctx, c, p, 800)
}

func PrepareWidth(ctx context.Context, c *client.Client, p *document.Page, width int) (*layout.Prepared, error) {
	page, _, _, err := PrepareStaged(ctx, c, p, Display{Width: width, Density: 1}, false)
	return page, err
}

func PrepareStaged(ctx context.Context, c *client.Client, p *document.Page, display Display, staged bool) (*layout.Prepared, Finish, *PageResources, error) {
	return (*Session)(nil).PrepareStaged(ctx, c, p, display, staged)
}

// PrepareStaged reuses decoded fonts across navigations in this tab.
func (s *Session) PrepareStaged(ctx context.Context, c *client.Client, p *document.Page, display Display, staged bool) (*layout.Prepared, Finish, *PageResources, error) {
	return s.PrepareChecked(ctx, c, p, display, staged, nil)
}

// Revalidate checks the dependencies of the last rendered document.
func (u *PageResources) Revalidate(ctx context.Context) (*client.Resources, bool) {
	if u == nil {
		return nil, false
	}
	resources, ok := u.loader.(*client.Resources)
	if !ok {
		return nil, false
	}
	return resources.Revalidate(ctx)
}

// PrepareChecked continues with any sheets already fetched for this visit.
func (s *Session) PrepareChecked(ctx context.Context, c *client.Client, p *document.Page, display Display, staged bool, resources *client.Resources) (*layout.Prepared, Finish, *PageResources, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, nil, err
	}
	if resources == nil {
		resources = c.Resources(p.URL)
	}
	resources.Policies = csp.Parse(append(p.ResponsePolicies, p.MetaPolicies...))
	resources.Charge(p.ScriptRequests, p.ScriptBytes)
	display.TrustedFontsOnly = display.TrustedFontsOnly || c.TrustedFontsOnly
	updates := &PageResources{display: display, loader: resources}
	page, finish, err := s.prepare(ctx, resources, p, display, staged, updates, localFilter(resources, c.DisableDomainBlocking))
	if finish == nil || err != nil {
		resources.Close()
	} else {
		updates.closeIdle = resources.Close
		complete := finish
		finish = func(ctx context.Context) bool { defer updates.CloseIdle(); return complete(ctx) }
	}
	return page, finish, updates, err
}

func PrepareWith(ctx context.Context, resources Loader, p *document.Page, display Display, disableDomainBlocking bool) (*layout.Prepared, error) {
	page, _, err := (*Session)(nil).prepare(ctx, resources, p, display, false, nil, localFilter(resources, disableDomainBlocking))
	return page, err
}

func localFilter(loader Loader, disabled bool) MediaFilter {
	if disabled {
		return nil
	}
	f := new(client.ResourceFilter)
	if source, ok := loader.(interface{ Filter() *client.ResourceFilter }); ok {
		f = source.Filter()
	}
	return func(origin *url.URL, items []MediaCandidate) {
		for i, c := range items {
			items[i].Blocked = f.Rule(c.URL, origin, c.Kind) != ""
		}
	}
}
