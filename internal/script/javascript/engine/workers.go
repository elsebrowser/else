package engine

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/policy/csp"
	"github.com/elsebrowser/else/internal/lib/weburl"
	"github.com/elsebrowser/else/internal/script/protocol"

	"github.com/hajimehoshi/ekuma"
)

//go:embed workers.js
var workersAPI string

// maxWorkers is how many workers a page can start, with those that its workers
// start. Each has a VM of its own.
const maxWorkers = 32

// A page and its same-origin popups share a VM with separate globals.
// Workers have independent VMs. All take turns on one goroutine.
type realm struct {
	machine  *ekuma.VM
	vm       *ekuma.Realm
	host     ekuma.Value // what the engine's scripts have for Go
	popup    bool
	parent   *realm // of a dedicated worker
	children []*realm
	modules  *moduleMap
	closed   bool
	shared   bool
	// opaque is whether the worker, or one that started it, is from a data:
	// address. It is of no origin, so nothing of the page's is open to it.
	opaque bool
	port   int // the worker's end of its first pair
	base   *url.URL

	// The functions of workers.js that take a message and an uncaught error.
	receive, uncaught ekuma.Value
	outgoing          [][]byte // the buffers of the next message
}

// packet is a message on its way between two ends.
type packet struct {
	kind, text string
	buffers    [][]byte
}

// end is one end of a message channel between two VMs. It is nowhere while it
// is being passed from one to another, or until a worker has started.
type end struct {
	peer      int
	at        *realm
	waiting   []packet
	scheduled bool
}

type workers struct {
	page    realm
	started int
	next    int
	ends    map[int]*end
	of      map[int]*realm    // the worker by its parent's end
	shared  map[string]*realm // by address, name and type
}

type workerOptions struct {
	URL, Type, Name string
	Shared          bool
	Code            *string // of a blob: or data: address
}

var errWorker = errors.New("invalid worker call")

// bridge gives workers.js its way to the other VMs. Every operation is checked
// against the realm that asks, so one can't use an end that another holds.
func (s *Session) bridge(ctx context.Context, r *realm) error {
	return r.vm.Global().Set(ctx, "workerCall", r.vm.FuncOf("workerCall", func(ctx context.Context, _ ekuma.Value, args []ekuma.Value) (any, error) {
		if len(args) == 0 {
			return nil, errWorker
		}
		w := &s.workers
		op, args := args[0].String(), args[1:]
		held := func() (int, *end) {
			if len(args) == 0 || args[0].Type() != ekuma.TypeNumber {
				return 0, nil
			}
			id := args[0].Int()
			// A worker can send before it is ready to be sent anything.
			if e := w.ends[id]; e != nil && (e.at == r || e.at == nil && id == r.port) {
				return id, e
			}
			return 0, nil
		}
		switch op {
		case "listen":
			if len(args) != 2 || r.receive.Type() != ekuma.TypeUndefined {
				return nil, errWorker
			}
			r.receive, r.uncaught = args[0], args[1]
		case "pair":
			a, b := w.pair(r)
			return []any{a, b}, nil
		case "buffer":
			if len(args) != 2 || args[1].Type() != ekuma.TypeNumber || args[1].Int() < 0 || args[1].Int() > 1<<28 {
				return nil, errWorker
			}
			data := make([]byte, args[1].Int())
			r.outgoing = append(r.outgoing, data[:ekuma.CopyBytesToGo(data, args[0])])
		case "send":
			buffers := r.outgoing
			r.outgoing = nil
			if _, e := held(); e != nil && len(args) == 2 {
				s.send(e.peer, packet{"message", args[1].String(), buffers})
			}
		case "release":
			if _, e := held(); e != nil {
				e.at = nil
			}
		case "keep": // a message that came before its end was passed on
			buffers := r.outgoing
			r.outgoing = nil
			if len(args) == 2 && args[0].Type() == ekuma.TypeNumber {
				if e := w.ends[args[0].Int()]; e != nil && e.at == nil {
					e.waiting = append([]packet{{"message", args[1].String(), buffers}}, e.waiting...)
				}
			}
		case "claim":
			if len(args) == 1 && args[0].Type() == ekuma.TypeNumber {
				if e := w.ends[args[0].Int()]; e != nil && e.at == nil {
					e.at = r
					s.wakeEnd(args[0].Int(), e)
				}
			}
		case "close":
			if id, e := held(); e != nil {
				delete(w.ends, id)
				delete(w.ends, e.peer)
			}
		case "start":
			var o workerOptions
			if len(args) != 1 || json.Unmarshal([]byte(args[0].String()), &o) != nil {
				return nil, errWorker
			}
			return s.startWorker(r, o), nil
		case "terminate":
			if id, _ := held(); id != 0 {
				if child := w.of[id]; child != nil && child.parent == r {
					s.stopWorker(child)
				}
			}
		case "exit":
			if r != &w.page {
				s.stopWorker(r)
			}
		case "import":
			if len(args) != 2 || r == &w.page {
				return nil, errWorker
			}
			return s.importScript(ctx, r, args[0].String(), args[1])
		case "fail":
			if len(args) == 1 && r != &w.page {
				s.workerFailed(r, args[0].String())
			}
		default:
			return nil, errWorker
		}
		return nil, nil
	}))
}

// pair makes both ends of a channel. The first is r's and the second is on
// its way to somewhere.
func (w *workers) pair(r *realm) (int, int) {
	if w.ends == nil {
		w.ends = map[int]*end{}
	}
	w.next += 2
	a, b := w.next-1, w.next
	w.ends[a], w.ends[b] = &end{peer: b, at: r}, &end{peer: a}
	return a, b
}

func (s *Session) send(id int, p packet) {
	e := s.workers.ends[id]
	if e == nil || e.at != nil && e.at.closed {
		return
	}
	if p.kind == "message" {
		s.traceMessage(e)
	}
	e.waiting = append(e.waiting, p)
	s.wakeEnd(id, e)
}

// wakeEnd sees that an end's messages are delivered, one to a task.
func (s *Session) wakeEnd(id int, e *end) {
	if e.at == nil || e.scheduled || len(e.waiting) == 0 {
		return
	}
	e.scheduled = true
	s.timers.enqueue(e.at, false, func(ctx context.Context) error {
		e.scheduled = false
		if e.at == nil || e.at.closed || len(e.waiting) == 0 {
			return nil
		}
		at, p := e.at, e.waiting[0]
		e.waiting = e.waiting[1:]
		s.wakeEnd(id, e)
		return s.deliver(ctx, at, id, p)
	})
}

func (s *Session) deliver(ctx context.Context, r *realm, id int, p packet) error {
	buffers := make([]any, len(p.buffers))
	for i, b := range p.buffers {
		buffers[i] = r.vm.NewArrayBuffer(b)
	}
	_, err := r.receive.Invoke(ctx, id, p.kind, p.text, buffers)
	return err
}

// startWorker gives the end of a new worker that its parent talks to, or that
// of a shared worker that is already there.
func (s *Session) startWorker(parent *realm, o workerOptions) int {
	w := &s.workers
	a, b := w.pair(parent)
	key := o.Type + "\x00" + o.Name + "\x00" + o.URL
	if o.Shared {
		if r := w.shared[key]; r != nil && !r.closed {
			s.connect(r, b)
			return a
		}
	}
	r := &realm{shared: o.Shared, port: b}
	if o.Shared {
		if w.shared == nil {
			w.shared = map[string]*realm{}
		}
		w.shared[key] = r
		// Pages connect through an end that only the host has the other of.
		_, r.port = w.pair(nil)
		s.connect(r, b)
	} else {
		r.parent = parent
		parent.children = append(parent.children, r)
		if w.of == nil {
			w.of = map[int]*realm{}
		}
		w.of[a] = r
	}
	w.started++
	s.dom.trace("worker started")
	excess := w.started > maxWorkers
	// It starts once the page has been shown, as its work can be long.
	s.timers.enqueue(r, true, func(ctx context.Context) error {
		err := errors.New("the page has too many workers")
		if !excess {
			err = s.runWorker(ctx, r, parent, o)
		}
		if err == nil || ctx.Err() != nil {
			return ctx.Err()
		}
		s.report(fmt.Errorf("worker: %w", err))
		s.stopWorker(r)
		if o.Shared {
			delete(w.shared, key)
		}
		s.send(a, packet{kind: "failed"})
		return nil
	})
	return a
}

func (s *Session) connect(r *realm, id int) {
	s.send(r.port, packet{kind: "connect", text: fmt.Sprint(id)})
}

// runWorker loads a worker's script and runs it. The host checks each request
// again, against the page's own policy.
func (s *Session) runWorker(ctx context.Context, r, parent *realm, o workerOptions) error {
	page, err := url.Parse(s.dom.window.URL)
	if err != nil {
		return err
	}
	u, err := url.Parse(o.URL)
	if err != nil {
		return err
	}
	local := u.Scheme == "blob" || u.Scheme == "data"
	r.opaque = parent.opaque || u.Scheme == "data"
	if !local && (parent.opaque || !weburl.SameOrigin(page, u)) {
		return errors.New("its script is of another origin")
	}
	if !parent.modules.policies.Worker(page, u) {
		return errors.New("blocked by the page's security policy: " + o.URL[:min(len(o.URL), 200)])
	}
	window := protocol.Window{URL: o.URL, Base: o.URL, UserAgent: s.dom.window.UserAgent, TraceAPIs: s.dom.window.TraceAPIs, TrustedFontsOnly: s.dom.window.TrustedFontsOnly, FetchLimit: s.dom.window.FetchLimit,
		ScriptRestrictions: s.dom.window.ScriptRestrictions, ImportLimit: s.dom.window.ImportLimit, Policies: append([]string(nil), parent.modules.fields...)}
	var code string
	if local {
		if o.Code == nil {
			return errors.New("there is nothing at its address")
		}
		code = *o.Code
	} else {
		response := parent.modules.request(protocol.FetchRequest{Classic: o.Type != "module", Module: o.Type == "module", Method: "GET", URL: o.URL})
		if response == nil || response.Status != 200 {
			return errors.New("its script could not be loaded")
		}
		final, err := url.Parse(response.URL)
		if err != nil || !weburl.SameOrigin(page, final) {
			return errors.New("its script is of another origin")
		}
		code = strings.TrimPrefix(string(response.Body), "\uFEFF")
		window.URL, window.Base = response.URL, response.URL
		// A script can be sent with a policy for the worker it starts, which
		// counts as well as the page's.
		window.Policies = append(window.Policies, sentPolicies(response)...)
		u = final
	}
	if reason := csp.Parse(window.Policies).Blocked(); reason != "" {
		return errors.New(reason)
	}
	info, err := json.Marshal(map[string]any{"url": window.URL, "origin": page.Scheme + "://" + page.Host, "name": o.Name,
		"shared": o.Shared, "opaque": r.opaque, "module": o.Type == "module", "port": r.port})
	if err != nil {
		return err
	}
	r.machine, r.base = new(ekuma.VM), u
	if err := r.machine.SetLocale(browserLocale); err != nil {
		return err
	}
	r.vm = r.machine.InitialRealm()
	// Only what the language itself has, and what is listed in workers.js, is
	// left in a worker.
	if err := evaluate(ctx, r.vm, "worker.js", "globalThis.workerInfo = {..."+string(info)+", natives: Reflect.ownKeys(globalThis)}"); err != nil {
		return err
	}
	if err := s.install(ctx, r, window, newDOM(nil, window)); err != nil {
		return err
	}
	fetch := r.modules.fetch
	r.modules.fetch = func(request protocol.FetchRequest) *content.FetchResponse {
		// Workers share the page's allowance, and keep to their own policy.
		// The host would ask for a module as the page.
		if s.modules.remaining <= 0 || fetch == nil || r.opaque && request.Module || !r.allowsScript(page, request.URL) {
			return nil
		}
		s.modules.remaining--
		response := fetch(request)
		if response == nil || !r.allowsScript(page, response.URL) {
			return nil
		}
		return response
	}
	if o.Type == "module" {
		err = r.modules.evaluate(ctx, protocol.Script{Code: code})
	} else {
		r.modules.classic[window.URL] = window.URL
		err = runFile(ctx, r.vm, window.URL, code)
	}
	if err != nil {
		if !scriptException(err) {
			return err
		}
		if err := s.workerThrew(ctx, r, err); err != nil {
			return err
		}
	}
	if r.closed {
		return nil
	}
	return s.deliver(ctx, r, r.port, packet{kind: "ready"})
}

func sentPolicies(r *content.FetchResponse) (fields []string) {
	for _, h := range r.Headers {
		if strings.EqualFold(h[0], "Content-Security-Policy") {
			fields = append(fields, h[1])
		}
	}
	return fields
}

func (r *realm) allowsScript(page *url.URL, raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && r.modules.policies.Script(page, u, "", true)
}

// allowsFetch is whether a worker can fetch an address. The host sends each
// request as the page, so a worker of no origin can make none.
func (r *realm) allowsFetch(page string, raw string) bool {
	if r.opaque {
		return false
	}
	self, err := url.Parse(page)
	if err != nil {
		return false
	}
	u, err := url.Parse(raw)
	return err == nil && r.modules.policies.Connect(self, u)
}

func runFile(ctx context.Context, vm *ekuma.Realm, name, code string) error {
	if ManyPages {
		return kept(ctx, vm, name, code)
	}
	return evaluate(ctx, vm, name, code)
}

// importScript runs one script of importScripts, and is false if there is none.
// What it throws goes on to the worker's script.
func (s *Session) importScript(ctx context.Context, r *realm, address string, local ekuma.Value) (any, error) {
	name, code := address, ""
	if local.Type() == ekuma.TypeString {
		page, err := url.Parse(s.dom.window.URL)
		if err != nil || !r.allowsScript(page, address) {
			return false, nil
		}
		code = local.String()
	} else {
		response := r.modules.request(protocol.FetchRequest{Classic: true, Method: "GET", URL: address})
		if response == nil || response.Status != 200 {
			return false, nil
		}
		name, code = response.URL, strings.TrimPrefix(string(response.Body), "\uFEFF")
	}
	r.modules.classic[name] = name
	return true, runFile(ctx, r.vm, name, code)
}

// workerThrew tells a worker of what its own script threw. The worker's
// parent hears of it unless the worker sees to it.
func (s *Session) workerThrew(ctx context.Context, r *realm, err error) error {
	var thrown *ekuma.ScriptError
	if errors.As(err, &thrown) && r.uncaught.Type() == ekuma.TypeFunction {
		if _, err := r.uncaught.Invoke(ctx, thrown.Value); err != nil && !scriptException(err) {
			return err
		}
		return nil
	}
	s.workerFailed(r, err.Error())
	return nil
}

func (s *Session) workerFailed(r *realm, message string) {
	if r.parent == nil {
		s.report(errors.New("shared worker: " + message))
		return
	}
	if e := s.workers.ends[r.port]; e != nil {
		s.send(e.peer, packet{kind: "error", text: message})
	}
}

// stopWorker ends a worker and those that it started. The script that is
// running, if it is the worker's own, goes on to its end.
func (s *Session) stopWorker(r *realm) {
	if r.closed {
		return
	}
	r.closed = true
	if !r.popup {
		s.dom.trace("worker ended")
	}
	s.timers.drop(r)
	s.fetches.drop(r)
	for id, e := range s.workers.ends {
		if e.at == r {
			e.waiting = nil
			if id != r.port {
				e.at = nil
				delete(s.workers.ends, id)
			}
		}
	}
	for _, child := range r.children {
		s.stopWorker(child)
	}
	r.children = nil
}

// enqueue runs a task of a realm in turn with the timers. So that no two VMs
// can keep the page busy for ever between them, tasks are spaced out once
// there have been as many as an event allows timers.
func (q *timers) enqueue(r *realm, later bool, task func(context.Context) error) *timer {
	q.next++
	q.used++
	due := q.now()
	if q.used > maxTimers {
		due = due.Add(4 * time.Millisecond)
	}
	q.pending = append(q.pending, timer{id: q.next, due: due, task: task, realm: r, later: later})
	return &q.pending[len(q.pending)-1]
}
