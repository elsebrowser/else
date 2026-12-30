package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/policy/csp"
	"github.com/elsebrowser/else/internal/lib/resource"
	"github.com/elsebrowser/else/internal/lib/weburl"
	"github.com/elsebrowser/else/internal/script/protocol"
	"github.com/hajimehoshi/ekuma"
)

type moduleResult struct {
	module *ekuma.Module
	err    error
}

// Use a document-local map. Cache the parsed module before linking so
// cycles, shared dependencies and import() all see the same instance.
type moduleMap struct {
	scanner   *ekuma.VM
	empty     *ekuma.Module
	imports   map[*ekuma.Module][]string
	mappings  importMap
	vm        *ekuma.Realm
	realm     *realm
	base      string
	classic   map[string]string
	entries   map[string]moduleResult
	fetch     protocol.Fetch
	remaining int
	policies  csp.List
	fields    []string // what policies was read from
}

func (s *Session) installModules(r *realm, w protocol.Window, fetch protocol.Fetch) *moduleMap {
	vm := r.machine
	m := &moduleMap{vm: r.vm, realm: r, base: w.Base, classic: map[string]string{}, entries: map[string]moduleResult{}, fetch: fetch, remaining: w.ImportLimit, policies: csp.Parse(w.Policies), fields: w.Policies}
	m.mappings.upgrade = m.policies.Upgrade()
	if r.popup {
		s.popups[r.vm] = r
		return m
	}
	vm.SetImportMeta(func(_ context.Context, mod *ekuma.Module) map[string]any { return map[string]any{"url": mod.Name()} })
	vm.SetModuleLoader(func(ctx context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
		owner := r
		if req.Realm != r.vm {
			owner = s.popups[req.Realm]
			if owner == nil || owner.closed {
				return nil, errors.New("inactive document")
			}
		}
		m := owner.modules
		if len(req.Attributes) > 0 {
			return nil, errors.New("unsupported module attributes")
		}
		base := m.base
		if req.Referrer != nil {
			base = req.Referrer.Name()
		} else if src := m.classic[req.ReferrerName]; src != "" {
			base = src
		}
		b, err := url.Parse(base)
		if err != nil {
			return nil, err
		}
		target, err := m.mappings.resolve(b, req.Specifier)
		if err != nil {
			return nil, err
		}
		return m.load(ctx, target, "", req.Referrer)
	})
	return m
}

// Bind the same parsed source twice. The second VM only lists static
// dependencies, with an empty module for each one. It never evaluates code.
// The page VM still links and evaluates the real modules in its usual order.
func (m *moduleMap) parse(ctx context.Context, name, src string) (*ekuma.Module, error) {
	if m.remaining < 2 || !strings.Contains(src, "import") && !strings.Contains(src, "from") {
		return m.vm.ParseModule(ctx, name, src)
	}
	parsed, err := ekuma.ParseUnboundModule(ctx, name, src)
	if err != nil {
		return nil, err
	}
	mod := m.vm.BindModule(parsed)
	base, err := url.Parse(name)
	if err != nil {
		return mod, nil
	}
	if m.scanner == nil {
		scanner := new(ekuma.VM)
		if err := scanner.SetLocale(browserLocale); err != nil {
			return nil, err
		}
		m.scanner = scanner
		m.empty = m.scanner.NewSyntheticModule("", nil)
		m.imports = make(map[*ekuma.Module][]string)
	}
	var urls []string
	size := 0
	m.scanner.SetModuleLoader(func(_ context.Context, req ekuma.ModuleRequest) (*ekuma.Module, error) {
		if len(req.Attributes) > 0 || len(urls) >= m.remaining {
			return nil, errors.New("stop collecting imports")
		}
		target, err := m.mappings.resolve(base, req.Specifier)
		if err != nil {
			return nil, err
		}
		if _, loaded := m.entries[target]; !loaded && !slices.Contains(urls, target) {
			size += len(target)
			if size > protocol.MaxFetchMessage {
				return nil, errors.New("import hints too large")
			}
			urls = append(urls, target)
		}
		return m.empty, nil
	})
	_ = m.scanner.BindModule(parsed).LoadRequestedModules(ctx)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	m.scanner.SetModuleLoader(nil)
	if len(urls) > 1 {
		m.imports[mod] = urls
	}
	return mod, nil
}

func (m *moduleMap) load(ctx context.Context, raw, integrity string, from *ekuma.Module) (*ekuma.Module, error) {
	if cached, ok := m.entries[raw]; ok {
		return cached.module, cached.err
	}
	request := protocol.FetchRequest{Module: true, Method: "GET", URL: raw}
	// Only start a batch on its first import. Earlier imports may have
	// been loaded through another branch of the graph.
	urls := m.imports[from]
	for len(urls) > 0 {
		if _, loaded := m.entries[urls[0]]; !loaded {
			break
		}
		urls = urls[1:]
	}
	if len(urls) > 0 && urls[0] == raw && m.remaining > 1 {
		n := min(len(urls), resource.MaxModuleBatch, m.remaining)
		request.Imports = urls[1:n]
		m.imports[from] = urls[n:]
	}
	data, err := json.Marshal(request)
	if len(data) > protocol.MaxFetchMessage && len(request.Imports) > 0 {
		request.Imports = nil
		data, err = json.Marshal(request)
	}
	if m.fetch == nil || m.remaining <= 0 || err != nil || len(data) > protocol.MaxFetchMessage {
		return nil, errors.New("module loading unavailable or over budget")
	}
	m.remaining--
	result := moduleResult{err: errors.New("module request failed")}
	if r := m.fetch(request); r != nil && r.Status == 200 {
		if result.err = errors.New("the integrity hash of a module doesn't match: " + raw); csp.Intact(integrity, r.Body) {
			result.module, result.err = m.parse(ctx, r.URL, strings.TrimPrefix(string(r.Body), "\uFEFF"))
		}
	}
	m.entries[raw] = result
	return result.module, result.err
}

// request loads a script from outside the module graph, within the same limit.
func (m *moduleMap) request(request protocol.FetchRequest) *content.FetchResponse {
	if data, err := json.Marshal(request); err != nil || len(data) > protocol.MaxFetchMessage || m.fetch == nil || m.remaining <= 0 {
		return nil
	}
	m.remaining--
	return m.fetch(request)
}

func (m *moduleMap) evaluate(ctx context.Context, src protocol.Script) error {
	var mod *ekuma.Module
	var err error
	if src.URL == "" {
		mod, err = m.parse(ctx, m.base, src.Code)
	} else {
		mod, err = m.load(ctx, src.URL, src.Integrity, nil)
	}
	if err != nil {
		return err
	}
	_, err = mod.Evaluate(ctx)
	return err
}

// Writes run between parser scripts, including nested writes. Directly
// appended external scripts retain their separate post-load queue.
// Both share the import budget. Ordinary innerHTML remains inert.
func (m *moduleMap) inserted(ctx context.Context, d *dom, report func(error), writesOnly bool) error {
	origin, _ := url.Parse(d.window.URL)
	for m.remaining > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		written := len(d.writtenScripts) > 0
		queue := &d.writtenScripts
		if !written {
			if writesOnly || len(d.insertedScripts) == 0 {
				return nil
			}
			queue = &d.insertedScripts
		}
		n := (*queue)[0]
		*queue = (*queue)[1:]
		src, external := state.Attr(n, "src")
		integrity, checked := state.Attr(n, "integrity")
		_, skip := state.Attr(n, "nomodule")
		kind, _ := state.Attr(n, "type")
		vm, base, policies := m.vm, d.base, m.policies
		if f := d.frameOf(n); f != nil {
			vm, policies = f.realm.vm, f.policies
			if f.base != nil && f.base.Scheme == "https" {
				base = f.base
			}
		} else if d.root(n) != d.nodes[1] {
			continue
		}
		if skip {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(kind)) {
		case "", "application/javascript", "text/javascript":
		default:
			continue
		}
		var code, name string
		nonce := d.nonce(n)
		event := "load"
		if external {
			u := m.policies.Upgrade().Resolve(base, src)
			if m.fetch == nil || strings.TrimSpace(src) == "" || u == nil {
				continue
			}
			if !policies.Script(origin, u, nonce, !written) {
				report(errors.New("script blocked by the page's security policy: " + u.String()))
				continue
			}
			foreign := checked && !weburl.SameOrigin(origin, u)
			req := protocol.FetchRequest{Classic: !foreign, Module: foreign, Method: "GET", URL: u.String()}
			if data, err := json.Marshal(req); err != nil || len(data) > protocol.MaxFetchMessage {
				continue
			}
			m.remaining--
			r := m.fetch(req)
			if r != nil && !csp.Intact(integrity, r.Body) {
				report(errors.New("script not run, as its integrity hash doesn't match: " + u.String()))
				r = nil
			}
			if r != nil && r.Status >= 200 && r.Status < 300 {
				name, code = r.URL, strings.TrimPrefix(string(r.Body), "\uFEFF")
				m.classic[name] = name
			} else {
				event = "error"
			}
		} else if n.FirstChild != nil {
			// Text nodes can be added or edited without using the checked
			// script setter. Only run the exact string that it approved.
			if !written && policies.RequiresTrustedTypes() && d.trustedText[n] != n.FirstChild.Data {
				report(errors.New("inserted inline script requires TrustedScript"))
				continue
			}
			if !policies.Inline(nonce, n.FirstChild.Data) {
				report(errors.New("script blocked by the page's security policy: inserted inline script"))
				continue
			}
			m.remaining--
			name, code = "inline script", n.FirstChild.Data
			if written {
				name = "document.write"
			}
		}
		if code != "" {
			rest := d.writtenScripts
			d.writtenScripts = nil
			d.script = n
			err := evaluate(ctx, vm, name, code)
			d.script = nil
			d.writtenScripts = append(d.writtenScripts, rest...)
			if err != nil {
				if !scriptException(err) {
					return err
				}
				report(err)
			}
		}
		if !external {
			continue
		}
		if err := m.realm.tell(ctx, "ready.js", fmt.Sprintf("host.finishScript(%d, %q)", d.id(n), event)); err != nil {
			if !scriptException(err) {
				return err
			}
			report(err)
		}
	}
	return nil
}
