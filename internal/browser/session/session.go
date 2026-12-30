package session

import (
	"context"
	"errors"
	"net/url"
	"sync"

	"github.com/elsebrowser/else/internal/browser/navigation"
	"github.com/elsebrowser/else/internal/dom/document"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/weburl"
	"github.com/elsebrowser/else/internal/network/client"
	"github.com/elsebrowser/else/internal/script/protocol"
	"golang.org/x/net/html"
)

// Session holds one browsing context. A new navigation cancels the previous load.
type Session struct {
	loader navigation.Loader
	window protocol.Window

	mu         sync.Mutex
	generation uint64
	cancel     context.CancelFunc
	page       *document.Page
	history    []entry
	cursor     int
}

func New(c *client.Client) *Session {
	s := &Session{cursor: -1}
	s.loader.Client = c
	s.loader.Window = s.viewport
	return s
}

// NewRemote leaves parsing to an isolated renderer. The session still owns
// redirects, history, form policy and the authoritative final URL.
func NewRemote(c *client.Client, prepare func(context.Context, content.Document) (document.Page, error)) *Session {
	return &Session{cursor: -1, loader: navigation.Loader{Client: c, Remote: prepare}}
}

// EnableJavaScript opts this session into the experimental helper. Call before
// the first navigation. Failed workers leave the original document intact.
func (s *Session) EnableJavaScript(report func(error)) {
	s.loader.ScriptError = report
}

// SetViewport supplies the initial CSS viewport for the next navigation.
func (s *Session) SetViewport(width, height int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.window.Width, s.window.Height = width, height
}

// NewWithLocalPages includes application-owned pages in normal navigation history.
func NewWithLocalPages(c *client.Client, pages map[string]*document.Page) *Session {
	s := New(c)
	s.loader.Local = pages
	return s
}

// Page returns the current read-only page, or nil before the first successful Open.
func (s *Session) Page() *document.Page {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.page
}

// Open replaces the current page only after a successful load.
func (s *Session) Open(ctx context.Context, address string) error {
	return s.navigate(ctx, openPage, address, nil, nil)
}

// SubmitForm retains only the result URL in history. A nil body selects GET.
func (s *Session) SubmitForm(ctx context.Context, address string, post *client.FormBody) error {
	return s.navigate(ctx, submitForm, address, post, nil)
}

// Follow opens a link already resolved against its document base.
func (s *Session) Follow(ctx context.Context, link document.Link) error {
	page := s.Page()
	if err := checkLink(page, link.URL); err != nil {
		return err
	}
	if page != nil {
		ctx = client.WithNavigation(ctx, client.Navigation{Source: page.URL, Upgrade: page.Upgrade})
	}
	return s.navigateFrom(ctx, page, openPage, link.URL.String(), nil, nil)
}

func checkLink(current *document.Page, u *url.URL) error {
	if u == nil || !u.IsAbs() {
		return errors.New("link has no supported destination")
	}
	if client.LocalDestination(u) {
		if current == nil || !weburl.SameOrigin(current.URL, u) {
			return errors.New("link to local network blocked")
		}
	}
	return nil
}

// Stop cancels the active navigation without changing the published page.
func (s *Session) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		s.cancel()
	}
}

func (s *Session) viewport() protocol.Window {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.window
}

// Target returns the active page's fragment target.
func (s *Session) Target() *html.Node { return s.Page().Target() }
