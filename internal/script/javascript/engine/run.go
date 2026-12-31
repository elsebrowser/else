package engine

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/elsebrowser/else/internal/css/media"
	"github.com/elsebrowser/else/internal/dom/state"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/script/protocol"

	"github.com/hajimehoshi/ekuma"
	_ "github.com/hajimehoshi/ekuma/intl"
	"golang.org/x/net/html"
)

// Keep Intl and navigator consistent without consulting the host locale.
// Set this on each VM before running scripts. Realms share their VM's locale.
const browserLocale = content.BrowserLanguage

//go:embed interfaces.js
var interfacesAPI string

//go:embed api-trace.js
var apiTrace string

//go:embed xhr.js
var xhrAPI string

//go:embed webrtc.js
var webrtcAPI string

//go:embed platform.js
var platformAPI string

//go:embed limits.js
var limitsAPI string

//go:embed clone.js
var cloneAPI string

//go:embed traversal.js
var traversalAPI string

//go:embed geometry.js
var geometryAPI string

//go:embed dom.js dom/*.js
var domFiles embed.FS

var domAPI = assembleDOM()

// Keep the DOM bindings in one private scope, in the order declared by dom.js.
func assembleDOM() string {
	read := func(name string) string {
		data, err := domFiles.ReadFile(name)
		if err != nil {
			panic(err)
		}
		return string(data)
	}
	var script strings.Builder
	for line := range strings.SplitAfterSeq(read("dom.js"), "\n") {
		if name, ok := strings.CutPrefix(line, "    // include "); ok {
			line = read(strings.TrimSpace(name))
		}
		script.WriteString(line)
	}
	return script.String()
}

//go:embed indexeddb.js
var indexedDBAPI string

//go:embed range.js
var rangeAPI string

//go:embed fonts.js
var fontsAPI string

//go:embed typed.js
var typedAPI string

//go:embed animate.js
var animateAPI string

//go:embed intersection.js
var intersectionAPI string

// noEval stops scripts from running text as code.
const noEval = `(() => {
    const refuse = () => { throw new EvalError("Dynamic JavaScript compilation is blocked"); };
    for (const f of [function(){}, async function(){}, function*(){}, async function*(){}]) {
        const proto = Object.getPrototypeOf(f), Refused = function() { refuse(); };
        Refused.prototype = proto;
        Object.defineProperty(proto, "constructor", {value: Refused, configurable: true, writable: true});
        if (proto === Function.prototype) Object.defineProperty(globalThis, "Function", {value: Refused, configurable: true, writable: true});
    }
    globalThis.eval = refuse;
})()`

type scriptRealm interface {
	ParseScript(context.Context, string, string) (*ekuma.Script, error)
	BindScript(*ekuma.UnboundScript) *ekuma.Script
}

func evaluate(ctx context.Context, vm scriptRealm, name, src string) error {
	script, err := vm.ParseScript(ctx, name, src)
	if err != nil {
		return err
	}
	_, err = script.Evaluate(ctx)
	return err
}

// ask runs what the engine's scripts keep in host for Go to use. It isn't
// among the page's globals, so the page can neither see nor change it.
func (r *realm) ask(ctx context.Context, name, src string) (ekuma.Value, error) {
	script, err := r.vm.ParseScript(ctx, name, "(host => ("+src+"))")
	if err != nil {
		return ekuma.Value{}, err
	}
	fn, err := script.Evaluate(ctx)
	if err != nil {
		return ekuma.Value{}, err
	}
	return fn.Invoke(ctx, r.host)
}

func (r *realm) tell(ctx context.Context, name, src string) error {
	_, err := r.ask(ctx, name, src)
	return err
}

// compiled keeps each of the engine's own scripts as it was first compiled.
// A process that runs many documents compiles them for the first alone.
var compiled sync.Map // name to *ekuma.UnboundScript

// ownSets gives a built-in script the window, which a worker has no name for, and a Map and a Set with their own copies of what
// they do, as a page can change what every other one does. It is one line, so
// the lines of the script keep their numbers.
const ownSets = `const window = globalThis, host = globalThis.elseHost; const [Map, Set] = [globalThis.Map, globalThis.Set].map(base => { class Kept extends base {} for (const key of Reflect.ownKeys(base.prototype)) if (key !== "constructor") Object.defineProperty(Kept.prototype, key, Object.getOwnPropertyDescriptor(base.prototype, key)); return Kept; }); `

func builtin(ctx context.Context, vm scriptRealm, name, src string) error {
	script, ok := compiled.Load(name)
	if !ok {
		parsed, err := ekuma.ParseUnboundScript(ctx, name, "{"+ownSets+src+"\n}")
		if err != nil {
			return err
		}
		script, _ = compiled.LoadOrStore(name, parsed)
	}
	_, err := vm.BindScript(script.(*ekuma.UnboundScript)).Evaluate(ctx)
	return err
}

// ManyPages is set by a process that runs one test page after another. The
// scripts that pages load from files are kept as they were compiled, as the
// pages share them, and a page's clock skips the waits for its timers.
var ManyPages bool

var shared = map[string]*ekuma.UnboundScript{}

// kept runs a script from a file, compiling it only if its text is new.
func kept(ctx context.Context, vm scriptRealm, name, src string) error {
	key := name + "\x00" + src
	script := shared[key]
	if script == nil {
		var err error
		if script, err = ekuma.ParseUnboundScript(ctx, name, src); err != nil {
			return err
		}
		if len(shared) >= 256 {
			clear(shared)
		}
		shared[key] = script
	}
	_, err := vm.BindScript(script).Evaluate(ctx)
	return err
}

func RunScripts(ctx context.Context, scripts []protocol.Script, root *html.Node, w protocol.Window, report func(error)) error {
	return RunDocument(ctx, scripts, root, w, report, nil)
}

// RunDocument runs a page's scripts once and leaves the document as they
// made it, ready to be laid out.
func RunDocument(ctx context.Context, scripts []protocol.Script, root *html.Node, w protocol.Window, report func(error), fetch protocol.Fetch) error {
	s, err := Start(ctx, scripts, root, w, report, nil, fetch)
	if s != nil {
		defer s.dom.decodeIDs(s.dom.nodes[1])
		defer s.dom.restoreTemplates()
	}
	if err != nil {
		return err
	}
	if err := s.settle(ctx); err != nil {
		return err
	}
	// The renderer cannot dereference a script realm's object URLs.
	for n, data := range s.dom.blobImages {
		mark(n, "src", data, true)
	}
	for n, bitmap := range s.dom.canvases {
		if n.Parent != nil {
			mark(n, state.CanvasMark, bitmap.encode(), true)
		}
	}
	s.dom.compose(root)
	for n, link := range s.dom.challenges {
		if link.current() && link.markup != "" {
			mark(n, state.FrameMark, link.markup, true)
		}
	}
	return nil
}

// Start runs a page's scripts as it loads. They can go on running afterwards,
// a Turn at a time. The session is only good for that if there is no error.
// What they write to the console goes to its own function, if there is one.
func Start(ctx context.Context, scripts []protocol.Script, root *html.Node, w protocol.Window, report func(error), console func(protocol.Note), fetch protocol.Fetch) (*Session, error) {
	s := &Session{report: report, console: console, fetch: fetch}
	return s, s.start(ctx, scripts, root, w)
}

// StartParallel is for the supervised worker whose host supports concurrent reads.
func StartParallel(ctx context.Context, scripts []protocol.Script, root *html.Node, w protocol.Window, report func(error), console func(protocol.Note), fetch protocol.Fetch) (*Session, error) {
	s := &Session{report: report, console: console, fetch: fetch}
	s.fetches.parallel = true
	return s, s.start(ctx, scripts, root, w)
}

// install gives the VM of a page or a worker everything that its scripts can
// use. A worker has an empty document of its own, which its scripts never see.
func (s *Session) install(ctx context.Context, r *realm, w protocol.Window, d *dom) error {
	vm := r.vm
	if err := evaluate(ctx, vm, "host.js", "globalThis.elseHost = Object.create(null)"); err != nil {
		return err
	}
	var err error
	if r.host, err = vm.Global().Get(ctx, "elseHost"); err != nil {
		return err
	}
	d.console = s.console
	if w.Cookies {
		d.cookies = s.fetch
	}
	if err := vm.Global().Set(ctx, "document", map[string]any{}); err != nil {
		return err
	}
	if s.console != nil {
		trace := w.TraceAPIs
		if err := vm.Global().Set(ctx, "consoleWrite", vm.FuncOf("consoleWrite", func(_ context.Context, _ ekuma.Value, args []ekuma.Value) (any, error) {
			if trace && len(args) == 1 {
				return ExceptionDetails(args[0]), nil
			}
			if len(args) == 2 {
				s.console(protocol.Note{Level: args[0].String(), Text: args[1].String()})
			}
			return nil, nil
		})); err != nil {
			return err
		}
	}
	if err := installWindow(ctx, vm, w); err != nil {
		return err
	}
	if err := vm.Global().Set(ctx, "domCall", vm.FuncOf("domCall", d.call)); err != nil {
		return err
	}
	if err := builtin(ctx, vm, "traversal.js", traversalAPI); err != nil {
		return err
	}
	network := s.fetch != nil && w.FetchLimit > 0
	if network {
		if err := builtin(ctx, vm, "xhr.js", xhrAPI); err != nil {
			return err
		}
	}
	if err := builtin(ctx, vm, "limits.js", limitsAPI); err != nil {
		return err
	}
	if err := builtin(ctx, vm, "geometry.js", geometryAPI); err != nil {
		return err
	}
	if r == &s.workers.page {
		if err := s.installFrameLink(ctx, r, d); err != nil {
			return err
		}
	}
	if err := s.installPopup(ctx, r, w, d); err != nil {
		return err
	}
	if err := builtin(ctx, vm, "dom.js", domAPI); err != nil {
		return err
	}
	if err := builtin(ctx, vm, "indexeddb.js", indexedDBAPI); err != nil {
		return err
	}
	if err := builtin(ctx, vm, "range.js", rangeAPI); err != nil {
		return err
	}
	if err := builtin(ctx, vm, "intersection.js", intersectionAPI); err != nil {
		return err
	}
	media.ReduceMotion(w.ReducedMotion)
	media.SetScripting(true)
	if err := installURLs(ctx, vm); err != nil {
		return err
	}
	if err := installEncoding(ctx, vm); err != nil {
		return err
	}
	detach := vm.FuncOf("detachBuffer", func(_ context.Context, _ ekuma.Value, args []ekuma.Value) (any, error) {
		r.machine.DetachArrayBuffer(args[0])
		return nil, nil
	})
	if err := vm.Global().Set(ctx, "detachBuffer", detach); err != nil {
		return err
	}
	if err := builtin(ctx, vm, "clone.js", cloneAPI); err != nil {
		return err
	}
	if err := s.timers.install(ctx, r); err != nil {
		return err
	}
	if err := installBodies(ctx, vm); err != nil {
		return err
	}
	if err := builtin(ctx, vm, "platform.js", platformAPI); err != nil {
		return err
	}
	if err := builtin(ctx, vm, "fonts.js", fontsAPI); err != nil {
		return err
	}
	if err := builtin(ctx, vm, "typed.js", typedAPI); err != nil {
		return err
	}
	if err := builtin(ctx, vm, "animate.js", animateAPI); err != nil {
		return err
	}
	if network {
		if err := s.fetches.install(ctx, r, w.URL); err != nil {
			return err
		}
	} else if err := builtin(ctx, vm, "fetch.js", fetchAPI); err != nil {
		return err
	}
	// Module evaluation and async component updates reject promises.
	// Format failures without invoking page-defined getters.
	if !r.popup {
		r.machine.SetUnhandledRejection(func(_ context.Context, _, reason ekuma.Value) {
			s.report(fmt.Errorf("unhandled rejection: %w", &ekuma.ScriptError{Value: reason}))
		})
	}
	r.modules = s.installModules(r, w, s.fetch)
	if err := s.bridge(ctx, r); err != nil {
		return err
	}
	if err := builtin(ctx, vm, "webrtc.js", webrtcAPI); err != nil {
		return err
	}
	if err := builtin(ctx, vm, "workers.js", workersAPI); err != nil {
		return err
	}
	if err := builtin(ctx, vm, "interfaces.js", interfacesAPI); err != nil {
		return err
	}
	if w.TraceAPIs && s.console != nil {
		if err := vm.Global().Set(ctx, "traceError", vm.FuncOf("traceError", traceError)); err != nil {
			return err
		}
		if err := builtin(ctx, vm, "api-trace.js", apiTrace); err != nil {
			return err
		}
	}
	if err := evaluate(ctx, vm, "host.js", "delete globalThis.elseHost"); err != nil {
		return err
	}
	if w.ScriptRestrictions.DynamicCode || !r.modules.policies.Eval() {
		return builtin(ctx, vm, "eval.js", noEval)
	}
	return nil
}

func (s *Session) start(ctx context.Context, scripts []protocol.Script, root *html.Node, w protocol.Window) error {
	started := time.Now()
	vm, callbacks, queue := &s.vm, &s.timers, &s.fetches
	if err := vm.SetLocale(browserLocale); err != nil {
		return err
	}
	if w.Width <= 0 {
		w.Width = 800
	}
	if w.Height <= 0 {
		w.Height = 600
	}
	if w.Base == "" {
		w.Base = w.URL
	}
	d := newDOM(root, w)
	s.dom = d
	if s.parentLink == nil { // a frame's requests go through its page
		s.fetch = d.traceFetch(s.fetch)
	}
	report, fetch := s.report, s.fetch
	queue.warn = d.warn
	queue.remaining = w.FetchLimit
	s.workers.page.machine = vm
	s.workers.page.vm = vm.InitialRealm()
	if err := s.install(ctx, &s.workers.page, w, d); err != nil {
		return err
	}
	s.modules = s.workers.page.modules
	waited := waitsForPicture(d.nodes[1])
	modules := s.modules
	if err := s.runScripts(ctx, &s.workers.page, d, scripts, nil); err != nil {
		return err
	}
	// Once the document scripts have finished, a slow interactive page can
	// paint before its timers and frame callbacks run. The renderer always
	// asks for a first turn. Static snapshots still settle here.
	if w.Live && s.parentLink == nil && !ManyPages && w.Frames == 0 && time.Since(started) >= 2*time.Second {
		return nil
	}
	// A callback can add a script, which can set off more callbacks. The load
	// event is one, as it waits for the page's frames.
	settle := func() error {
		for {
			if err := callbacks.run(ctx, queue, fetch, report, s.workerThrew); err != nil {
				return err
			}
			if len(d.insertedScripts) == 0 || modules.remaining <= 0 {
				return nil
			}
			if err := modules.inserted(ctx, d, report, false); err != nil {
				return err
			}
		}
	}
	if err := settle(); err != nil {
		return err
	}
	// Let animation event microtasks run after scroll and media changes
	// but before invoking the callbacks for this frame.
	viewport := func(calls ...string) error {
		for _, call := range calls {
			if err := s.workers.page.tell(ctx, "viewport.js", call); err != nil {
				if !scriptException(err) {
					return err
				}
				report(err)
			}
		}
		return nil
	}
	// Capture the before-change style before the first frame callback
	// can change a class, including styles of generated boxes.
	if d.frames && d.styles == nil {
		if _, _, err := d.computed(d.nodes[1], ""); err != nil {
			return err
		}
	}
	d.frames = false
	for _, calls := range [][]string{{"host.prepareFrame(), host.findAnimations()", "host.deliverFrame()"}, {"host.deliverResize()"}, {"host.deliverIntersections()"}} {
		callbacks.limit = 0
		if calls[0] == "host.deliverResize()" {
			callbacks.limit = resizeLimit
		}
		if err := viewport(calls...); err != nil {
			return err
		}
		if err := queue.drain(ctx, fetch); err != nil {
			return err
		}
	}
	callbacks.limit = resizeLimit
	if err := settle(); err != nil {
		return err
	}
	callbacks.limit = 0
	// A page given more frames runs on while its scripts wait for one.
	frame := 1
	frames := func() error {
		for ; frame < w.Frames; frame++ {
			if err := settle(); err != nil {
				return err
			}
			// What content-visibility: auto skips is settled a frame after a change.
			if !d.frames && !d.needsVisibilityFrame() {
				break
			}
			d.frames = false
			if ManyPages {
				callbacks.ahead += time.Second / 60 // a test page's frames come with no wait
			}
			if err := viewport("host.prepareFrame(), host.tickTimeline()", "host.deliverFrame(), host.deliverResize(), host.deliverIntersections()"); err != nil {
				return err
			}
		}
		if w.Frames > 1 {
			return settle()
		}
		return nil
	}
	if err := frames(); err != nil {
		return err
	}
	// A test page's later timers come due one after another, with no wait.
	for skips := 0; ManyPages; skips++ {
		if waited && !waitsForPicture(d.nodes[1]) {
			return s.call(ctx, "animate.js", "host.holdAnimations()") // its picture is of this moment
		}
		within, before, shown := "null", d.motion.Now, frame
		d.told = false
		if wait := callbacks.nextDue(); wait >= 0 {
			within = strconv.FormatInt(wait.Milliseconds(), 10)
		}
		if err := s.call(ctx, "animate.js", "host.findAnimations()"); err != nil {
			return err
		}
		if err := s.call(ctx, "animate.js", "host.deliverAnimations("+within+")"); err != nil {
			return err
		}
		passed := d.motion.Now - before
		callbacks.ahead += time.Duration(passed * float64(time.Second))
		if err := settle(); err != nil {
			return err
		}
		if err := frames(); err != nil {
			return err
		}
		if skips == maxSkips {
			return nil
		}
		if passed > 0 || frame > shown || d.told { // a frame or an event may have set more going
			continue
		}
		ahead := callbacks.ahead
		if !callbacks.skip() {
			return nil
		}
		if wait := callbacks.ahead - ahead; wait > 0 {
			if err := s.call(ctx, "animate.js", fmt.Sprintf("host.tickTimeline(%g)", float64(wait.Microseconds())/1000)); err != nil {
				return err
			}
		}
		if err := frames(); err != nil {
			return err
		}
	}
	return s.animate(ctx)
}

// waitsForPicture reports whether a test page says that it is not ready to have
// its picture taken.
func waitsForPicture(doc *html.Node) bool {
	for n := range doc.ChildNodes() {
		if n.Type == html.ElementNode {
			class, _ := state.Attr(n, "class")
			return slices.Contains(strings.Fields(class), "reftest-wait")
		}
	}
	return false
}

// maxAnimations is how many times in a row animations end while a page loads.
const maxAnimations = 16

func scriptException(err error) bool {
	var script *ekuma.ScriptError
	var syntax *ekuma.SyntaxError
	return (errors.As(err, &script) && script.Unwrap() == nil) || errors.As(err, &syntax)
}

// pauseBody exposes only the parsed prefix of the body while a blocking
// inline script runs. Resume at the original parents, after anything the
// script appended, even when it removed its own script element.
func (d *dom) pauseBody(script *html.Node) func() {
	if script == nil || script.Parent == nil {
		return nil
	}
	body := script.Parent
	for body != nil && (body.Data != "body" || body.Type != html.ElementNode) {
		body = body.Parent
	}
	if body == nil {
		return nil
	}
	type pending struct{ parent, node *html.Node }
	var tail []pending
	for n := script; n != body; n = n.Parent {
		for n.NextSibling != nil {
			k := n.NextSibling
			n.Parent.RemoveChild(k)
			tail = append(tail, pending{n.Parent, k})
		}
	}
	if len(tail) == 0 {
		return nil
	}
	d.documentIDs = nil
	d.changed()
	return func() {
		for _, k := range tail {
			if k.node.Parent == nil {
				k.parent.AppendChild(k.node)
				if d.hasDefinitions && k.node.Type == html.ElementNode {
					d.resumed = append(d.resumed, k.node)
				}
			}
		}
		d.documentIDs = nil
		d.changed()
	}
}

func (s *Session) runScripts(ctx context.Context, r *realm, d *dom, scripts []protocol.Script, delays map[string]time.Duration) error {
	modules, vm, report := r.modules, r.vm, s.report
	var completed, failed int
	if d.window.LogResponses {
		defer func() {
			d.trace("startup scripts at %s completed=%d errors=%d", d.traceAddress(d.window.URL), completed, failed)
		}()
	}
	result := func(src protocol.Script, err error) {
		if !d.window.LogResponses {
			return
		}
		state := "completed"
		if err != nil {
			state = "failed"
			failed++
		} else {
			completed++
		}
		if src.URL != "" {
			d.trace("script %s %s", d.traceAddress(src.URL), state)
		}
	}
	var elements []*html.Node
	for n := range d.nodes[1].Descendants() {
		if n.Type == html.ElementNode && n.Namespace == "" && n.Data == "script" {
			elements = append(elements, n)
		}
	}
	// A later successful page script can still initialize the document.
	// Keep the original fallback if startup ends with a failed inline script.
	var inlineFailure error
	blockers := make(map[*html.Node]bool)

	// Split consecutive inline scripts from the end. Each following
	// sibling is then detached and restored only once per run.
	var resumes []func()
	defer func() {
		for _, resume := range resumes {
			if resume != nil {
				resume()
			}
		}
	}()
	for i, src := range scripts {
		if r.closed {
			return nil
		}
		if src.ImportMap {
			if err := modules.mappings.add(d.base, src.Code); err != nil {
				report(err)
			}
			continue
		}
		name := src.Name
		if name == "" {
			name = fmt.Sprintf("inline-%d.js", i+1)
		}
		if src.Module {
			err := modules.evaluate(ctx, src)
			result(src, err)
			if err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				report(fmt.Errorf("module: %w", err))
			} else {
				inlineFailure = nil
			}
			continue
		}
		modules.classic[name] = src.URL
		if src.Element > 0 && src.Element <= len(elements) {
			node := elements[src.Element-1]
			// An async script can arrive after parsing. Only a connected render
			// blocker delays the first frame, never the other startup scripts.
			if delay := delays[src.URL]; delay > 0 {
				if _, async := state.Attr(node, "async"); async {
					blocking, _ := state.Attr(node, "blocking")
					if slices.Contains(strings.Fields(blocking), "render") {
						blockers[node] = true
					}
					task := s.timers.enqueue(r, delay > waitLimit, func(ctx context.Context) error {
						d.script = node
						err := runFile(ctx, vm, name, src.Code)
						result(src, err)
						d.script = nil
						if err != nil {
							s.report(err)
						}
						delete(blockers, node)
						if !r.closed && len(blockers) == 0 {
							return r.tell(ctx, "popup.js", "host.showPopup()")
						}
						return nil
					})
					task.due = task.due.Add(delay)
					continue
				}
			}
			d.script = node
		}
		if len(resumes) == 0 && d.script != nil && src.URL == "" {
			end := i + 1
			for end < len(scripts) {
				next := scripts[end]
				if next.Module || next.ImportMap || next.URL != "" || next.Element <= scripts[end-1].Element || next.Element > len(elements) {
					break
				}
				end++
			}
			resumes = make([]func(), end-i)
			for j := end - 1; j >= i; j-- {
				resumes[j-i] = d.pauseBody(elements[scripts[j].Element-1])
			}
		}
		var err error
		if ManyPages && src.URL != "" {
			err = kept(ctx, vm, name, src.Code)
		} else {
			err = evaluate(ctx, vm, name, src.Code)
		}
		result(src, err)
		d.script = nil
		if len(resumes) > 0 {
			if resume := resumes[0]; resume != nil {
				resume()
			}
			resumes = resumes[1:]
			if len(d.resumed) > 0 && !r.closed && ctx.Err() == nil {
				if problem := r.tell(ctx, "resume-body.js", "host.resumeBody()"); problem != nil {
					return problem
				}
			}
		}
		if err != nil {
			if !scriptException(err) || ctx.Err() != nil {
				return err
			}
			if src.Name == "" {
				if src.Element == 0 {
					return err // Direct script execution has no following page element.
				}
				inlineFailure = err
			}
			report(fmt.Errorf("%s: %w", name, err))
		} else {
			inlineFailure = nil
		}
		if err := modules.inserted(ctx, d, report, true); err != nil {
			return err
		}
	}
	if inlineFailure != nil && !r.popup {
		return inlineFailure
	}
	for _, event := range []string{"host.deliverSlots()", "host.findAnimations()", "host.finishDocument()"} {
		if r.closed {
			return nil
		}
		if err := r.tell(ctx, "ready.js", event); err != nil {
			if !scriptException(err) {
				return err
			}
			report(err)
		}
	}
	if err := modules.inserted(ctx, d, report, false); err != nil {
		return err
	}
	if r.popup && !r.closed {
		for node := range blockers {
			if d.root(node) == d.nodes[1] {
				return nil
			}
		}
		return r.tell(ctx, "popup.js", "host.showPopup()")
	}
	return nil
}
