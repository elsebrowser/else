package session

import (
	"context"
	"fmt"
	"net/url"

	"github.com/elsebrowser/else/internal/dom/document"
	"github.com/elsebrowser/else/internal/dom/forms"
	"github.com/elsebrowser/else/internal/lib/ipc"
	"github.com/elsebrowser/else/internal/lib/weburl"
	"github.com/elsebrowser/else/internal/network/client"
)

// Submit validates UI fields against the active document, never a renderer-selected URL.
func (s *Session) Submit(ctx context.Context, page *document.Page, controls *forms.Document, address string, data *ipc.Submission) error {
	if data == nil {
		return fmt.Errorf("missing submission")
	}
	if len(data.Fields) > forms.MaxControls+forms.MaxOptions {
		return fmt.Errorf("too many form fields")
	}
	if page == nil || controls == nil || data.Form < 1 || data.Form > len(controls.Forms) {
		return fmt.Errorf("form unavailable")
	}
	form := controls.Forms[data.Form-1]
	if data.Submitter != nil {
		i := *data.Submitter
		if i < 0 || i >= len(controls.Controls) {
			return fmt.Errorf("invalid submitter")
		}
		c := controls.Controls[i]
		if c.Form != data.Form || c.Disabled || c.Kind != "submit" {
			return fmt.Errorf("invalid submitter")
		}
		if c.Override != nil {
			form = *c.Override
		}
	}
	if form.Action == "" || form.Action != address {
		return fmt.Errorf("invalid form destination")
	}

	dest, err := url.Parse(form.Action)
	if err != nil || page != s.Page() || !weburl.SameOrigin(page.URL, dest) {
		return fmt.Errorf("cross-origin form blocked")
	}
	for _, field := range controls.Controls {
		if field.Form == data.Form && field.Kind == "password" && (form.Method != "post" || page.URL.Scheme != "https") {
			return fmt.Errorf("password forms require HTTPS and POST")
		}
	}

	switch form.Method {
	case "post":
		body, typ, length, err := forms.Post(data, form.Encoding)
		if err != nil {
			return err
		}
		return s.navigateFrom(ctx, page, submitForm, form.Action, &client.FormBody{Data: body, ContentType: typ, Length: length, Streamed: data.Stream != nil}, nil)
	case "get":
		dest.RawQuery = forms.Encode(data.Fields)
		return s.navigateFrom(ctx, page, submitForm, dest.String(), nil, nil)
	}
	return fmt.Errorf("unsupported form method")
}
