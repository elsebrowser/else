    const listeners = new WeakMap(), eventState = new WeakMap();
    const captures = options => Object(options) === options ? !!options.capture : !!options;
    class EventTarget {
        addEventListener(type, listener, options) {
            if (arguments.length < 2) throw TypeError("Missing listener");
            if (listener != null && Object(listener) !== listener) throw TypeError("Invalid listener");
            type = String(type);
            const capture = captures(options), once = !!options?.once, specified = options?.passive, signal = options?.signal;
            const passive = specified !== undefined ? !!specified :
                ["touchstart","touchmove","wheel","mousewheel"].includes(type) &&
                (this === window || this instanceof Document || this instanceof Element &&
                    (this === this.ownerDocument.documentElement || this === this.ownerDocument.body));
            if (signal !== undefined && !abortSteps.has(signal)) throw TypeError("Invalid signal");
            if (listener == null || signal?.aborted) return;
            if (!listeners.has(this)) listeners.set(this, new Map());
            const events = listeners.get(this);
            if (!events.has(type)) events.set(type, new Set());
            const entries = events.get(type);
            for (const entry of entries) {
                if (entry.listener === listener && entry.capture === capture) return;
            }
            // A markup handler already present when a listener is added
            // runs before that listener, including during nested clicks.
            const inlineBefore = !capture && handles.has(this) && this.nodeType===1 && this.hasAttribute("on"+type);
            const entry = {listener, capture, once, passive, inlineBefore};
            entry.remove = () => {
                entries.delete(entry);
                if (!entries.size) events.delete(type);
                if (signal) abortSteps.get(signal).delete(entry.remove);
            };
            entries.add(entry);
            if (signal) abortSteps.get(signal).add(entry.remove);
        }
        removeEventListener(type, listener, options) {
            if (arguments.length < 2) throw TypeError("Missing listener");
            const capture = captures(options);
            for (const entry of listeners.get(this)?.get(String(type)) || []) {
                if (entry.listener === listener && entry.capture === capture) return entry.remove();
            }
        }
        dispatchEvent(event) {
            return dispatch(this, event);
        }
    }
    window.EventTarget = EventTarget;
    function needs(given, count) { if (given.length < count) throw TypeError("Missing argument"); }
    const mediaKey = {};
    // Each list with the size of its window and what it last told the page. Those
    // that something listens to are kept, in the order they were made.
    const mediaLists = new WeakMap(), heardLists = new Set();
    let mediaCount = 0;
    const mediaNow = list => {
        const {size, doc = document} = mediaLists.get(list);
        return matchesMedia(list.media, ...size?.() ?? [null, null], /prefers-color-scheme/i.test(list.media) && invoke(doc, "prefersDark"));
    };
    class MediaQueryList extends EventTarget {
        constructor(key, query, size, doc) {
            super();
            if (key !== mediaKey) throw TypeError("Illegal constructor");
            mediaLists.set(this, {size, doc, order:mediaCount++, media:call("media", 1, String(query), "").join(", ")});
            mediaLists.get(this).told = mediaNow(this);
        }
        get media() { return mediaLists.get(this).media; }
        get matches() { return mediaNow(this); }
        addEventListener(type, ...more) {
            super.addEventListener(type, ...more);
            if (String(type) === "change") heardLists.add(this);
        }
        addListener(listener) { needs(arguments, 1); this.addEventListener("change", listener); }
        removeListener(listener) { needs(arguments, 1); this.removeEventListener("change", listener); }
    }
    window.MediaQueryList = MediaQueryList;
    window.matchMedia = function matchMedia(query) { ofWindow(this); needs(arguments, 1); return new MediaQueryList(mediaKey, query); };
    function reportMedia() {
        const lists = [...heardLists].sort((a, b) => mediaLists.get(a).order - mediaLists.get(b).order);
        const changed = lists.filter(list => {
            const state = mediaLists.get(list), now = mediaNow(list);
            return now !== state.told && (state.told = now, true);
        });
        for (const list of changed) dispatch(list, new MediaQueryListEvent("change", {media:list.media, matches:list.matches}));
    }
    window.Event = class Event {
        constructor(type, init = {}) {
            if (!arguments.length) throw TypeError("Missing event type");
            eventState.set(this, {timeStamp: window.performance?.now() ?? 0, type: String(type), bubbles: !!init?.bubbles, composed: !!init?.composed,
                cancelable: !!init?.cancelable, target: null, currentTarget: null, phase: 0});
        }
        initEvent(type, bubbles = false, cancelable = false) {
            if (!arguments.length) throw TypeError("Missing event type");
            const state = eventState.get(this);
            if (state.path) return;
            Object.assign(state, {type: String(type), bubbles: !!bubbles, cancelable: !!cancelable,
                target: null, uninitialized: false, trusted: false, stopped: false, immediate: false, canceled: false});
        }
        get timeStamp() { return eventState.get(this).timeStamp; }
        get isTrusted() { return !!eventState.get(this).trusted; }
        get srcElement() { return this.target; }
        get type() { return eventState.get(this).type; }
        get bubbles() { return eventState.get(this).bubbles; }
        get composed() { return eventState.get(this).composed; }
        get cancelable() { return eventState.get(this).cancelable; }
        get target() { return eventState.get(this).target; }
        get currentTarget() { return eventState.get(this).currentTarget; }
        get eventPhase() { return eventState.get(this).phase; }
        get defaultPrevented() { return !!eventState.get(this).canceled; }
        get returnValue() { return !this.defaultPrevented; }
        set returnValue(value) { if (!value) this.preventDefault(); }
        get cancelBubble() { return !!eventState.get(this).stopped; }
        set cancelBubble(value) { if (value) this.stopPropagation(); }
        stopPropagation() { eventState.get(this).stopped = true; }
        stopImmediatePropagation() { eventState.get(this).immediate = true; this.stopPropagation(); }
        preventDefault() {
            const state = eventState.get(this);
            if (state.cancelable && !state.passive) state.canceled = true;
        }
        composedPath() {
            const {path, visible} = eventState.get(this);
            if (!path) return [];
            return path.filter(item => item.closed.every(root => visible.includes(root))).map(item => item.node);
        }
    };
    for (const target of [Event, Event.prototype]) {
        for (const [value, key] of ["NONE","CAPTURING_PHASE","AT_TARGET","BUBBLING_PHASE"].entries())
            Object.defineProperty(target, key, {value, enumerable:true});
    }
    // The older way to fill in an event that createEvent made.
    function initialize(event, type, bubbles, cancelable, values) {
        if (eventState.get(event).path) return;
        event.initEvent(type, bubbles, cancelable);
        Object.assign(event, values);
    }
    window.CustomEvent = class CustomEvent extends Event {
        initCustomEvent(type, bubbles, cancelable, detail = null) {
            if (!arguments.length) throw TypeError("Missing event type");
            initialize(this, type, bubbles, cancelable, {detail});
        }
        constructor(type, init = {}) { super(type, init); this.detail = init?.detail ?? null; }
    };
    window.UIEvent = class UIEvent extends Event {
        initUIEvent(type, bubbles, cancelable, view = null, detail = 0) { initialize(this, type, bubbles, cancelable, {view, detail}); }
        constructor(type, init = {}) {
            super(type, init);
            init ??= {};
            this.view = init.view ?? null;
            if (this.view !== null && Object(this.view) !== this.view) throw TypeError("Invalid view");
            this.detail = init.detail ?? 0;
            for (const key of ["ctrlKey", "shiftKey", "altKey", "metaKey"]) this[key] = !!init[key];
        }
        getModifierState(key) { return !!this[{Control: "ctrlKey", Shift: "shiftKey", Alt: "altKey", Meta: "metaKey"}[key]]; }
    };
    window.ContentVisibilityAutoStateChangeEvent = class ContentVisibilityAutoStateChangeEvent extends Event {
        constructor(type, init = {}) { super(type, init); Object.defineProperty(this, "skipped", {value: Boolean(init?.skipped), enumerable: true}); }
    };
    window.FocusEvent = class FocusEvent extends UIEvent {
        get relatedTarget() { return eventState.get(this).related; }
        constructor(type, init = {}) { super(type, init); eventState.get(this).related = init?.relatedTarget ?? null; }
    };
    window.MediaQueryListEvent = class MediaQueryListEvent extends Event {
        constructor(type, init = {}) {
            super(type, init);
            Object.assign(eventState.get(this), {media:String(init?.media ?? ""), matches:!!init?.matches});
        }
        get media() { return eventState.get(this).media; }
        get matches() { return eventState.get(this).matches; }
    };
    // Where the inside of what a mouse event is on starts, which for a shape is
    // that of the whole drawing.
    function paddingCorner(event) {
        let el = event.target;
        if (!(el instanceof Element) || !el.isConnected) return null;
        while (el.parentElement?.closest("svg") && el.namespaceURI === "http://www.w3.org/2000/svg") el = el.parentElement.closest("svg");
        const box = el.getBoundingClientRect();
        return {x:box.x + (el.clientLeft || 0), y:box.y + (el.clientTop || 0)};
    }
    window.MouseEvent = class MouseEvent extends UIEvent {
        initMouseEvent(type, bubbles, cancelable, view = null, detail = 0, screenX = 0, screenY = 0, clientX = 0, clientY = 0,
            ctrlKey = false, altKey = false, shiftKey = false, metaKey = false, button = 0, relatedTarget = null) {
            if (eventState.get(this).path) return;
            initialize(this, type, bubbles, cancelable, {view, detail, screenX, screenY, clientX, clientY, ctrlKey, altKey, shiftKey, metaKey, button});
            eventState.get(this).related = relatedTarget;
        }
        get relatedTarget() { return eventState.get(this).related; }
        constructor(type, init = {}) {
            super(type, init);
            init ??= {};
            for (const key of ["clientX", "clientY", "screenX", "screenY", "button", "buttons"]) this[key] = Number(init[key]) || 0;
            eventState.get(this).related = init?.relatedTarget ?? null;
        }
        get pageX() { return this.clientX + ((this.view ?? window).scrollX || 0); }
        get pageY() { return this.clientY + ((this.view ?? window).scrollY || 0); }
        get offsetX() { return this.clientX - (paddingCorner(this)?.x ?? -this.pageX + this.clientX); }
        get offsetY() { return this.clientY - (paddingCorner(this)?.y ?? -this.pageY + this.clientY); }
        get x() { return this.clientX; }
        get y() { return this.clientY; }
    };
    window.WheelEvent = class WheelEvent extends MouseEvent {
        constructor(type, init = {}) {
            super(type, init);
            init ??= {};
            for (const key of ["deltaX","deltaY","deltaZ","deltaMode"]) this[key] = Number(init[key] ?? 0);
        }
    };
    for (const target of [WheelEvent, WheelEvent.prototype])
        Object.assign(target, {DOM_DELTA_PIXEL:0, DOM_DELTA_LINE:1, DOM_DELTA_PAGE:2});
    window.SubmitEvent = class SubmitEvent extends Event {
        constructor(type, init = {}) { super(type, init); this.submitter = init?.submitter ?? null; }
    };
    window.PointerEvent = class PointerEvent extends MouseEvent {
        constructor(type, init = {}) {
            super(type, init);
            init ??= {};
            this.pointerId = init.pointerId ?? 0;
            this.pointerType = init.pointerType ?? "";
            this.isPrimary = !!init.isPrimary;
        }
    };
    window.KeyboardEvent = class KeyboardEvent extends UIEvent {
        initKeyboardEvent(type, bubbles, cancelable, view = null, key = "", location = 0, ctrlKey = false, altKey = false, shiftKey = false, metaKey = false) {
            initialize(this, type, bubbles, cancelable, {view, key, location, ctrlKey, altKey, shiftKey, metaKey});
        }
        constructor(type, init = {}) {
            super(type, init);
            init ??= {};
            this.key = String(init.key ?? "");
            this.code = String(init.code ?? "");
            this.repeat = !!init.repeat;
            this.isComposing = !!init.isComposing;
            for (const key of ["location", "charCode", "keyCode", "which"]) this[key] = init[key] >>> 0;
        }
    };
    window.InputEvent = class InputEvent extends UIEvent {
        constructor(type, init = {}) {
            super(type, init);
            init ??= {};
            this.data = init.data ?? null;
            this.isComposing = !!init.isComposing;
            this.inputType = String(init.inputType ?? "");
        }
    };
    window.CompositionEvent = class CompositionEvent extends UIEvent {
        constructor(type, init) { super(type, init); this.data = String(init?.data ?? ""); }
        initCompositionEvent(type, bubbles, cancelable, view = null, data = "") {
            initialize(this, type, bubbles, cancelable, {view, data});
        }
    };
    window.ErrorEvent = class ErrorEvent extends Event {
        constructor(type, init) {
            super(type, init);
            this.message = String(init?.message ?? "");
            this.filename = String(init?.filename ?? "");
            this.lineno = init?.lineno >>> 0;
            this.colno = init?.colno >>> 0;
            this.error = init?.error ?? null;
        }
    };
    let currentEvent, reportingError = false;
    Object.defineProperty(window, "event", {
        configurable:true, enumerable:true, get() { return currentEvent; },
        set(value) { Object.defineProperty(this, "event", {value, writable:true, configurable:true, enumerable:true}); }
    });
    const uncaught = globalThis.workerInfo && (window.uncaught = {report: reportListenerError, fail() {}});
    function reportListenerError(error) {
        // What the page doesn't handle is rejected, so that it reaches the console.
        if (reportingError) return void Promise.reject(error);
        reportingError = true;
        try {
            let message = "Uncaught exception";
            try { message = String(error); } catch {}
            if (dispatch(window, new ErrorEvent("error", {message, error, cancelable:true}), true)) {
                if (uncaught) uncaught.fail(message); // a worker's parent hears of it
                else Promise.reject(error);
            }
        } finally {
            reportingError = false;
        }
    }
    // Hide a related node from listeners outside its shadow tree. When both
    // ends of a transition become the same host there is no external event.
    function relatedFor(related, node) {
        if (!roots.size || !(related instanceof Node)) return related;
        for (let root = related.getRootNode(); root instanceof ShadowRoot; root = related.getRootNode()) {
            for (let at = node; at instanceof Node; at = at.getRootNode().host) {
                if (at.getRootNode() === root) return related;
            }
            related = root.host;
        }
        return related;
    }
    function dispatch(target, event, trusted = false) {
        const state = eventState.get(event);
        if (!state) throw TypeError("Expected an Event");
        if (state.path || state.uninitialized) throw new DOMException("Event cannot be dispatched", "InvalidStateError");
        const path = [];
        state.trusted = trusted;
        const origin = roots.size && target instanceof Node ? target.getRootNode() : null;
        let adjusted = target;
        const originalRelated = state.related;
        for (let node = target; node; ) {
            const closed = [];
            if (roots.size && node instanceof Node) {
                for (let root = node.getRootNode(); root instanceof ShadowRoot; root = root.host.getRootNode()) {
                    if (root.mode === "closed") closed.push(root);
                }
            }
            const related = relatedFor(originalRelated, node);
            if (related === adjusted && originalRelated !== target) break;
            path.push({node, adjusted, closed, related, inShadow: roots.size && node instanceof Node && node.getRootNode() instanceof ShadowRoot});
            if (node === window.document && event.type !== "load") node = window;
            else if (node instanceof Document && event.type !== "load" && node.defaultView?.frameElement) node = node.defaultView;
            else if (node instanceof ShadowRoot) {
                if (!event.composed && node === origin) break;
                if (adjusted.getRootNode() === node) adjusted = node.host;
                node = node.host;
            } else node = node instanceof Node ? (roots.size && assigned(node)) || node.parentNode : null;
        }
        const clearTarget = origin instanceof ShadowRoot && adjusted.getRootNode() instanceof ShadowRoot;
        const visit = (item, capturing) => {
            const previous = currentEvent;
            if (!item.inShadow) currentEvent = event;
            try { invokeListeners(item, capturing); }
            finally { currentEvent = previous; }
        };
        const invokeListeners = ({node, adjusted, closed, related}, capturing) => {
            state.related = related;
            state.target = adjusted;
            state.currentTarget = node;
            state.visible = closed;
            state.phase = node === adjusted ? 2 : capturing ? 1 : 3;
            const entries = listeners.get(node)?.get(event.type);
            let inlineRan = false;
            const runInline = () => {
                if (capturing || inlineRan || state.immediate || propertyHandlers.get(node)?.has(event.type) ||
                    !(node instanceof Node || node === window || node instanceof AbortSignal)) return;
                inlineRan = true;
                try {
                    const handler = handlerFor(node, event.type);
                    if (handler && handler.call(node,event)===false) event.preventDefault();
                } catch (error) { reportListenerError(error); }
            };
            for (const entry of Array.from(entries || [])) {
                if (entry.inlineBefore) runInline();
                if (state.immediate) break;
                if (!entries.has(entry) || entry.capture !== capturing) continue;
                if (entry.once) entry.remove();
                state.passive = entry.passive;
                try {
                    const cb = entry.listener;
                    if (typeof cb === "function") cb.call(node, event);
                    else cb.handleEvent(event);
                } catch (error) {
                    reportListenerError(error);
                } finally {
                    state.passive = false;
                }
            }
            runInline();
        };
        // Choose once from the dispatch path, before a listener can move
        // the target. Stopping propagation does not cancel activation.
        const action = event.type === "click" && window.document && event instanceof MouseEvent ?
            path.find(({node, adjusted}) => (node === adjusted || event.bubbles) && activates(node))?.node : null;
        state.path = path;
        let toggle;
        try {
            if (action?.localName === "input") toggle = preClick(action);
            for (let i = path.length - 1; i >= 0 && !state.stopped; i--) visit(path[i], true);
            for (const item of path) {
                if (state.stopped) break;
                if (item.node === item.adjusted || event.bubbles) visit(item, false);
            }
        } finally {
            state.target = clearTarget ? null : adjusted;
            state.related = clearTarget ? null : relatedFor(originalRelated, adjusted);
            state.currentTarget = state.path = state.visible = null;
            state.phase = 0;
            state.stopped = state.immediate = false;
        }
        const accepted = !state.canceled;
        if (toggle) toggle(accepted);
        else if (action && accepted) defaultClick(action, target, event);
        return accepted;
    }
    // An event handler is a function a script assigned to onclick and the
    // like, or else the code in the attribute of that name. The body's
    // attribute stands for the window's.
    // A handler property keeps its listener position when reassigned. Clearing
    // it and setting it again puts it at the end of the listener list.
    const propertyHandlers = new WeakMap();
    function installHandler(proto, type) {
        const check = receiver => {
            if (proto === window ? receiver !== window :
                Object.hasOwn(proto, "constructor") && !Object.prototype.isPrototypeOf.call(proto, receiver))
                throw TypeError("Illegal invocation");
        };
        const name = "on" + type;
        const descriptor = Object.getOwnPropertyDescriptor({
            get [name]() {
                check(this);
                return propertyHandlers.get(this)?.get(type)?.fn ?? null;
            },
            set [name](fn) {
                check(this);
                if (!propertyHandlers.has(this)) propertyHandlers.set(this, new Map());
                const handlers = propertyHandlers.get(this), old = handlers.get(type);
                if (typeof fn !== "function") {
                    if (old) this.removeEventListener(type, old.run);
                    handlers.set(type, null);
                } else if (old) old.fn = fn;
                else {
                    const entry = {fn, run(event) {
                        if (this === proto && type === "error" && event instanceof ErrorEvent) {
                            if (entry.fn.call(this, event.message, event.filename, event.lineno, event.colno, event.error) === true) event.preventDefault();
                        } else if (entry.fn.call(this, event) === false) event.preventDefault();
                    }};
                    handlers.set(type, entry);
                    this.addEventListener(type, entry.run);
                }
            }
        }, name);
        Object.defineProperty(proto, name, descriptor);
    }
    const compiled = new WeakMap(), Compile = Function, handlers = call("handlers", 1, "", "");
    function handlerFor(n, type) {
        const name = "on" + type;
        const own = n[name];
        if (typeof own === "function") return own;
        const el = n === window ? window.document?.body : n;
        if (own != null || !handlers || !el || el.nodeType !== 1 || n === window.document.body && type === "load") return null;
        const code = el.getAttribute(name);
        if (code === null) return null;
        let cache = compiled.get(el);
        if (!cache) compiled.set(el, cache = new Map());
        if (cache.get(name)?.code !== code) {
            let run = null;
            try { run = new Compile("event", code); } catch (error) { Promise.reject(error); }
            cache.set(name, {code, run});
        }
        return cache.get(name).run;
    }
    window.dispatchTrusted = (target, event) => dispatch(target, event, true);
    window.dispatchEvent = event => dispatch(window, event);
    window.addEventListener = EventTarget.prototype.addEventListener.bind(window);
    window.removeEventListener = EventTarget.prototype.removeEventListener.bind(window);
    // Legacy numeric codes, which older scripts and tests still compare.
    const errorCodes = {IndexSizeError:1, DOMStringSizeError:2, HierarchyRequestError:3, WrongDocumentError:4, InvalidCharacterError:5,
        NoDataAllowedError:6, NoModificationAllowedError:7, NotFoundError:8, NotSupportedError:9, InUseAttributeError:10, InvalidStateError:11,
        SyntaxError:12, InvalidModificationError:13, NamespaceError:14, InvalidAccessError:15, ValidationError:16, TypeMismatchError:17,
        SecurityError:18, NetworkError:19, AbortError:20, URLMismatchError:21, QuotaExceededError:22, TimeoutError:23,
        InvalidNodeTypeError:24, DataCloneError:25};
    window.DOMException = class DOMException extends Error {
        #name;
        get name() { return this.#name; }
        get code() { return Object.hasOwn(errorCodes, this.#name) ? errorCodes[this.#name] : 0; }
        constructor(message = "", name = "Error") {
            super(message);
            this.#name = String(name);
        }
    };
    for (const key of ["name", "code"]) Object.defineProperty(DOMException.prototype, key, {enumerable:true});
    // The legacy constants, such as DOMException.SYNTAX_ERR.
    for (const [name, code] of Object.entries(errorCodes)) {
        const legacy = name === "InUseAttributeError" ? "INUSE_ATTRIBUTE_ERR" :
            name === "URLMismatchError" ? "URL_MISMATCH_ERR" :
            name.replace(/Error$/, "").replace(/([a-z])([A-Z])/g, "$1_$2").toUpperCase() + "_ERR";
        for (const target of [DOMException, DOMException.prototype]) Object.defineProperty(target, legacy, {value: code, enumerable: true});
    }
    const abortSteps = new WeakMap(), reasons = new WeakMap();
    function abort(signal, reason = new DOMException("Operation aborted", "AbortError")) {
        if (reasons.has(signal)) return;
        reasons.set(signal, reason);
        const steps = abortSteps.get(signal);
        for (const step of steps) step();
        steps.clear();
        const event = new Event("abort");
        dispatch(signal, event);
    }
    window.AbortSignal = class AbortSignal extends EventTarget {
        constructor() { throw TypeError("Illegal constructor"); }
        get aborted() { return reasons.has(this); }
        get reason() { return reasons.get(this); }
        throwIfAborted() { if (this.aborted) throw this.reason; }
        static abort(reason) {
            const controller = new AbortController();
            controller.abort(reason);
            return controller.signal;
        }
        static timeout(ms) {
            const controller = new AbortController();
            setTimeout(() => controller.abort(new DOMException("Timed out", "TimeoutError")), ms);
            return controller.signal;
        }
        static any(signals) {
            const controller = new AbortController();
            for (const signal of signals) {
                if (!(signal instanceof AbortSignal)) throw TypeError("Invalid signal");
                if (signal.aborted) { controller.abort(signal.reason); break; }
                abortSteps.get(signal).add(() => controller.abort(signal.reason));
            }
            return controller.signal;
        }
    };
    window.AbortController = class AbortController {
        constructor() {
            const signal = Object.create(AbortSignal.prototype);
            abortSteps.set(signal, new Set());
            Object.defineProperty(this, "signal", {value: signal});
        }
        abort(reason) { abort(this.signal, reason); }
    };
