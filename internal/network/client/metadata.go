package client

import (
	"context"
	"net/http"
	"net/url"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/weburl"
)

// Navigation describes the source of a top-level request, independently
// of the previous page used for cookie isolation. A typed URL has no source.
type Navigation struct {
	Source    *url.URL
	Activated bool
	Reload    bool // Revalidate the document while retaining fresh subresources.
	Upgrade   weburl.Upgrade
}

type navigationKey struct{}

func WithNavigation(ctx context.Context, n Navigation) context.Context {
	return context.WithValue(ctx, navigationKey{}, n)
}

func navigation(ctx context.Context) Navigation {
	n, _ := ctx.Value(navigationKey{}).(Navigation)
	return n
}

// Redirects can only make the chain less trusted.
func fetchSite(source, target *url.URL, previous string) string {
	if source == nil || source.Hostname() == "" {
		return "none"
	}
	if previous == "cross-site" {
		return previous
	}
	if weburl.SameOrigin(source, target) {
		if previous == "same-site" {
			return previous
		}
		return "same-origin"
	}
	if source.Scheme == target.Scheme && sameSite(source, target) {
		return "same-site"
	}
	return "cross-site"
}

func setMetadata(req *http.Request, kind string, source *url.URL) {
	h := req.Header
	if h.Values("Accept-Language") == nil {
		h.Set("Accept-Language", content.BrowserLanguage)
	}
	dest, mode := "empty", "cors"
	switch kind {
	case "Document":
		n := navigation(req.Context())
		source = n.Source
		dest, mode = "document", "navigate"
		if n.Activated {
			h.Set("Sec-Fetch-User", "?1")
		}
	case "Frame":
		dest, mode = "iframe", "navigate"
	case "Stylesheet":
		dest, mode = "style", "no-cors"
	case "Image":
		dest, mode = "image", "no-cors"
	case "SharedImage":
		dest = "image"
	case "Script":
		dest, mode = "script", "no-cors"
	case "Module":
		dest = "script"
	case "Font":
		dest = "font"
	case "Video", "VideoSize":
		dest, mode = "video", "no-cors"
	}
	if mode == "navigate" {
		h.Set("Upgrade-Insecure-Requests", "1")
	}
	h.Set("Sec-Fetch-Dest", dest)
	h.Set("Sec-Fetch-Mode", mode)
	h.Set("Sec-Fetch-Site", fetchSite(source, req.URL, h.Get("Sec-Fetch-Site")))
}
