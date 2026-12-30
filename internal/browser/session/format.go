package session

import (
	"context"
	"errors"
	"net/url"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/network/client"
)

// Representation reads the current document without committing a navigation.
func (s *Session) Representation(ctx context.Context, format string) (content.Document, error) {
	p := s.Page()
	formats := p.Formats()
	if len(formats) == 0 {
		return content.Document{}, errors.New("no current document")
	}
	if format == formats[0] || format == "TXT" {
		return content.Document{URL: p.URL, MediaType: p.MediaType, Body: p.Source, Policies: p.ResponsePolicies}, nil
	}
	if format == "MD" && p.MediaType == "text/html" && p.Alternates["MD"] == "" {
		if p.Search != nil {
			return content.Document{URL: p.URL, MediaType: "text/markdown", Search: p.Search}, nil
		}
		// Convert the retained response in the isolated renderer.
		return content.Document{URL: p.URL, MediaType: p.MediaType, Body: p.Source, Policies: p.ResponsePolicies}, nil
	}
	kind := client.Markdown
	if format == "JSON" {
		kind = client.JSON
	} else if format != "MD" {
		return content.Document{}, errors.New("unknown page format")
	}
	u, err := url.Parse(p.Alternates[format])
	if err != nil || !u.IsAbs() {
		return content.Document{}, errors.New("format not advertised")
	}
	resources := s.loader.Client.Resources(p.URL)
	defer resources.Close()
	doc := resources.Load(ctx, u, kind)
	if doc == nil {
		return content.Document{}, errors.New("could not load advertised " + format + " version")
	}
	return *doc, nil
}
