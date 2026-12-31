package session

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/url"
	"slices"

	"github.com/elsebrowser/else/internal/browser/navigation"

	"github.com/elsebrowser/else/internal/dom/document"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/network/client"
)

const historyLimit = 100
const inactiveLimit = 10

// Only the native engines opt into retaining inactive source documents.
type entry struct {
	navigation.Response
	id       uint64
	lastUsed uint64
	top      int
	address  string
	title    string
	opener   *url.URL // the page it was opened from, if any
}

type operation int

const (
	openPage operation = iota
	submitForm
	back
	forward
	reload
)

func (s *Session) CanGoBack() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cursor > 0
}

func (s *Session) CanGoForward() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cursor+1 < len(s.history)
}

func (s *Session) Back(ctx context.Context) error    { return s.navigate(ctx, back, "", nil, nil) }
func (s *Session) Forward(ctx context.Context) error { return s.navigate(ctx, forward, "", nil, nil) }
func (s *Session) Reload(ctx context.Context) error  { return s.navigate(ctx, reload, "", nil, nil) }

// Opener returns the page that a visit was first opened from, which is nil
// if there was none. The visit is the one a reload, "back" or "forward" goes
// to, and for anything else ok is false. A page that another site opened is
// still that site's request when it is loaded again, so cookies kept from
// other sites are still held back.
func (s *Session) Opener(action string) (opener *url.URL, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	index := s.cursor
	switch action {
	case "reload":
	case "back":
		index--
	case "forward":
		index++
	default:
		return nil, false
	}
	if index < 0 || index >= len(s.history) {
		return nil, false
	}
	return s.history[index].opener, true
}

// Snapshot ties a native renderer to one visit, even for duplicate URLs.
// The engine owns its lifetime independently of the address list.
type Snapshot struct {
	source   *content.Document
	blocking navigation.BlockingPolicy
	id       uint64
	key      LayoutKey
	Page     *document.Page
	Top      int
}

func (s *Session) Snapshot(top int, key LayoutKey) *Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cursor < 0 || s.loader.ScriptError != nil {
		return nil
	}
	e := &s.history[s.cursor]
	if e.Source == nil {
		return nil
	}
	e.top = top
	e.lastUsed = s.generation
	return &Snapshot{id: e.id, key: key, Page: s.page, Top: top, source: e.Source, blocking: e.Blocking}
}

// DiscardDocument releases the current document and all saved bodies after
// the host has drained work. Keep the cursor, URLs and reload policies.
func (s *Session) DiscardDocument() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.page = nil
	for i := range s.history {
		s.history[i].Source = nil
	}
}

// ClearSnapshots releases inactive source documents without losing history.
func (s *Session) ClearSnapshots() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.history {
		if i != s.cursor {
			s.history[i].Source = nil
		}
	}
}

// A navigation can add at most one inactive document. Entries without
// a Snapshot call (CLI, submissions) retain only their history metadata.
func (s *Session) pruneSources() {
	oldest, count := -1, 0
	for i := range s.history {
		e := &s.history[i]
		if i == s.cursor || e.Source == nil {
			continue
		}
		if e.lastUsed == 0 {
			e.Source = nil
			continue
		}
		count++
		if oldest < 0 || e.lastUsed < s.history[oldest].lastUsed {
			oldest = i
		}
	}
	if count > inactiveLimit {
		s.history[oldest].Source = nil
	}
}

// LayoutKey identifies the original document, including the final URL's query and fragment.
// View settings, response policies and external resources are checked separately.
type LayoutKey struct {
	URL, Body [sha256.Size]byte
}

func KeyFor(doc *content.Document) LayoutKey {
	return LayoutKey{sha256.Sum256([]byte(doc.URL.String())), sha256.Sum256(doc.Body)}
}

// LayoutLookup returns a matching visit only if its renderer is ready.
// History matches a visit ID. Fresh responses must match the document and policy.
type LayoutLookup func(context.Context, func(*Snapshot) bool) *Snapshot

func (s *Session) ReloadMatching(ctx context.Context, lookup LayoutLookup) error {
	return s.navigate(ctx, reload, "", nil, &restorePage{lookup: lookup})
}

type restorePage struct {
	lookup  LayoutLookup
	rebuild func(int)
}

// Visit performs a normal navigation, including redirects, cookie handling
// and HTTP freshness checks. Only after that can a matching static page
// supply its rendering. The new history entry has its own ID and opener.
func (s *Session) Visit(ctx context.Context, address string, follow bool, lookup LayoutLookup) error {
	var source *document.Page
	if follow {
		source = s.Page()
		u, err := url.Parse(address)
		if err != nil {
			return errors.New("invalid link")
		}
		if err := checkLink(source, u); err != nil {
			return err
		}
		address = u.String()
	}
	return s.navigateFrom(ctx, source, openPage, address, nil, &restorePage{lookup: lookup})
}

func (s *Session) revisit(ctx context.Context, reuse *restorePage, doc *content.Document) *document.Page {
	if doc.HistoryCookies == [32]byte{} {
		return nil
	}
	key := KeyFor(doc)
	old := reuse.lookup(ctx, func(v *Snapshot) bool {
		src := v.source
		return v.key == key && src.URL.String() == doc.URL.String() && v.blocking == s.loader.BlockingPolicy() && src.MediaType == doc.MediaType &&
			src.HistoryCookies == doc.HistoryCookies && slices.Equal(src.Links, doc.Links) &&
			slices.Equal(src.Policies, doc.Policies) && s.loader.Client.HistoryCookiesMatch(doc.URL, doc.HistoryCookies)
	})
	if old == nil {
		return nil
	}
	page := *old.Page
	page.URL = doc.URL
	page.Certificate = doc.Certificate
	page.Source = doc.Body
	page.ParseTime = 0
	return &page
}

// Traverse prefers the live renderer. Older visits rebuild from the
// original response, including its link and security policy headers.
func (s *Session) Traverse(ctx context.Context, forwards bool, lookup LayoutLookup, rebuild func(int)) error {
	action := back
	if forwards {
		action = forward
	}
	return s.navigate(ctx, action, "", nil, &restorePage{lookup: lookup, rebuild: rebuild})
}

func (s *Session) traverse(ctx context.Context, target *entry, restore *restorePage) (*document.Page, error) {
	doc := target.Source
	if doc == nil || target.Blocking != s.loader.BlockingPolicy() || !s.loader.Client.HistoryCookiesMatch(doc.URL, doc.HistoryCookies) {
		return nil, nil
	}
	if saved := restore.lookup(ctx, func(v *Snapshot) bool { return v.id == target.id }); saved != nil {
		return saved.Page, nil
	}
	restore.rebuild(target.top)
	return s.loader.Prepare(ctx, *doc, &target.Response, 0)
}

func (s *Session) navigate(ctx context.Context, action operation, address string, post *client.FormBody, restore *restorePage) error {
	return s.navigateFrom(ctx, nil, action, address, post, restore)
}

// Recheck the document that authorized a link or form while taking ownership
// of the navigation. An obsolete action must not cancel a newer one.
func (s *Session) navigateFrom(ctx context.Context, source *document.Page, action operation, address string, post *client.FormBody, restore *restorePage) error {
	s.mu.Lock()
	if source != nil && source != s.page {
		s.mu.Unlock()
		return context.Canceled
	}
	if err := ctx.Err(); err != nil {
		s.mu.Unlock()
		return err
	}
	index := s.cursor
	current := s.page
	switch action {
	case back:
		index--
	case forward:
		index++
	case reload:
		current = nil
	}
	if action == submitForm && current == nil {
		s.mu.Unlock()
		return errors.New("no form document")
	}
	newEntry := action == openPage || action == submitForm
	next := entry{}
	next.FromForm = action == submitForm
	if newEntry && current != nil {
		next.opener = current.URL
	}
	if !newEntry {
		if index < 0 || index >= len(s.history) {
			s.mu.Unlock()
			return errors.New("no page at that history position")
		}
		address = s.history[index].address
		next = s.history[index]
		if action == reload && next.FromForm {
			restore = nil
		}
	}
	if s.cancel != nil {
		s.cancel()
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s.cancel = cancel
	s.generation++
	generation := s.generation
	// A fragment-only visit inherits document policy. A full load
	// replaces it with the final response's policy.
	var page, form *document.Page
	if action == submitForm {
		form = current
	} else if current != nil {
		var response navigation.Response
		page, response = navigation.Fragment(current, address, s.history[s.cursor].Response)
		if page != nil {
			next.Response = response
			next.id = generation
		}
	}
	s.mu.Unlock()

	// Never hold the session lock during network I/O, callbacks or parsing.
	var err error
	if restore != nil && (action == back || action == forward) && page == nil {
		page, err = s.traverse(ctx, &next, restore)
		restore = nil
	}
	if page == nil && err == nil {
		next.id = generation
		var reuse navigation.Reuse
		if restore != nil {
			reuse = func(doc *content.Document) *document.Page { return s.revisit(ctx, restore, doc) }
		}
		page, err = s.loader.Load(ctx, address, form, post, &next.Response, reuse)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if generation != s.generation {
		return context.Canceled
	}
	s.cancel = nil
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return err
	}

	// Commit the cursor and any branch changes only after a successful load.
	next.FromForm, next.address, next.title = page.FromForm, page.URL.String(), page.Title
	next.lastUsed = 0
	if newEntry {
		clear(s.history[index+1:])
		s.history = append(s.history[:index+1], next)
		if len(s.history) > historyLimit {
			s.history[0] = entry{}
			s.history = s.history[1:]
		}
		index = len(s.history) - 1
	} else {
		s.history[index] = next
	}
	s.cursor = index
	s.pruneSources()
	s.page = page
	return nil
}

// ClearHistory forgets the Back and Forward lists but keeps the current
// document and its reload policy.
func (s *Session) ClearHistory() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cursor >= 0 {
		// An in-flight traversal holds an index into the old list.
		if s.cancel != nil && len(s.history) > 1 {
			s.cancel()
		}
		s.history = []entry{s.history[s.cursor]}
		s.cursor = 0
	}
}
