// Message ports, and the workers that a page starts. A worker is another VM,
// which the host's calls are the only way to. What goes there is written out
// as text and bytes, and never holds anything of this VM.
((call, info) => {
    const workerURL = globalThis.trustedWorkerURL;
    delete globalThis.trustedWorkerURL;
    delete globalThis.workerCall;
    delete globalThis.workerInfo;
    const {extract, readLocal} = window.workerHelpers, cloning = window.cloneHooks, handler = window.installIDBHandler, uncaught = window.uncaught;
    for (const name of ["workerHelpers", "cloneHooks", "installIDBHandler", "uncaught"]) delete globalThis[name];
    cloning.dispatch = window.dispatchTrusted;
    delete window.dispatchTrusted;
    const def = Object.defineProperty, {parse, stringify} = JSON;
    const Bytes = Uint8Array, PageMap = globalThis.Map, PageSet = globalThis.Set;
    const views = [Uint8Array, Int8Array, Uint8ClampedArray, Uint16Array, Int16Array, Uint32Array, Int32Array, BigUint64Array, BigInt64Array,
        Float32Array, Float64Array, DataView, ...(typeof Float16Array === "function" ? [Float16Array] : [])];
    const errors = [TypeError, RangeError, EvalError, SyntaxError, URIError, ReferenceError, Error];
    const wrappers = [Boolean, String, Number, BigInt];

    const failures = new WeakMap(); // the shared worker by its port
    const states = new WeakMap(), here = new Map(); // here has the ports whose other end is in another VM
    class MessagePort extends EventTarget {
        constructor() { throw TypeError("Illegal constructor"); }
        start() { begin(this); }
        close() {
            const state = states.get(this);
            if (state.peer) states.get(state.peer).peer = null;
            if (state.id) { here.delete(state.id); call("close", state.id); }
            state.peer = null;
            state.id = 0;
            state.queue.length = 0;
        }
        postMessage(message, options = []) {
            if (!arguments.length) throw TypeError("Missing message");
            post(this, message, options);
        }
        get onmessage() { return states.get(this).handler ?? null; }
        set onmessage(fn) {
            const state = states.get(this);
            if (!state.handler && typeof fn === "function") {
                state.listener = event => state.handler.call(this, event);
                this.addEventListener("message", state.listener);
            } else if (state.handler && typeof fn !== "function") this.removeEventListener("message", state.listener);
            state.handler = typeof fn === "function" ? fn : null;
            if (state.handler) begin(this);
        }
    }
    handler(MessagePort.prototype, "messageerror");
    handler(MessagePort.prototype, "close");
    const portPrototype = MessagePort.prototype;
    function blank(id = 0, target) {
        const port = Object.create(portPrototype);
        states.set(port, {id, target, peer: null, queue: [], started: false});
        if (id) here.set(id, port);
        return port;
    }
    const transferOf = options => Array.isArray(options) || options?.[Symbol.iterator] ? [...options] : options?.transfer;
    function post(port, message, options) {
        const state = states.get(port);
        const transfer = transferOf(options);
        if (transfer && [...transfer].includes(port)) throw new DOMException("A port cannot carry itself", "DataCloneError");
        const {result: data, ports} = cloning.clone(message, transfer);
        if (state.id) call("send", state.id, encode(data, ports));
        else if (state.peer) {
            states.get(state.peer).queue.push({data, ports});
            flush(state.peer);
        }
    }
    function begin(port) { states.get(port).started = true; flush(port); }
    function flush(port) {
        const state = states.get(port);
        if (!state.started || state.scheduled || !state.queue.length) return;
        state.scheduled = true;
        setTimeout(() => {
            state.scheduled = false;
            deliver(port);
            flush(port);
        }, 0);
    }
    const {setTimeout} = window;
    function deliver(port) {
        const state = states.get(port);
        if (!state.started || !state.queue.length) return;
        const {data, ports} = state.queue.shift();
        const event = new MessageEvent("message", {ports});
        event.data = data;
        cloning.dispatch(state.target ?? port, event);
    }
    class MessageChannel {
        constructor() {
            const a = blank(), b = blank();
            states.get(a).peer = b;
            states.get(b).peer = a;
            Object.defineProperties(this, {port1:{value:a}, port2:{value:b}});
        }
    }
    // A port that is passed on becomes another object, and the old one is dead.
    cloning.isPort = value => states.has(value) && !states.get(value).target;
    cloning.isLive = port => !states.get(port).moved;
    cloning.blank = () => blank();
    cloning.move = (from, to) => {
        const old = states.get(from), state = states.get(to);
        Object.assign(state, {peer: old.peer, id: old.id, queue: old.queue});
        if (state.peer) states.get(state.peer).peer = to;
        if (state.id) here.set(state.id, to);
        states.set(from, {peer: null, id: 0, queue: [], moved: true});
    };
    // Gives the end that a port stands for to another VM.
    function release(port) {
        const state = states.get(port);
        if (state.id) {
            here.delete(state.id);
            call("release", state.id);
        } else {
            const [a, b] = call("pair");
            state.id = b;
            if (state.peer) {
                const peer = states.get(state.peer);
                peer.peer = null;
                peer.id = a;
                here.set(a, state.peer);
            }
        }
        const {id, queue} = state;
        states.set(port, {peer: null, id: 0, queue: [], moved: true});
        for (const {data, ports} of queue.reverse()) call("keep", id, encode(data, ports));
        return id;
    }

    // A value is itself in JSON if that says all there is to it, and otherwise
    // an array: a kind and its text, or the number of an object in the list.
    const byteLength = Function.call.bind(Object.getOwnPropertyDescriptor(ArrayBuffer.prototype, "byteLength").get);
    function encode(value, ports) {
        const nodes = [], ids = new Map(), objects = [], buffers = [], moved = new Map();
        // Passing a port on can send messages of its own, so that comes first.
        const passed = ports.map(port => { const id = release(port); moved.set(port, id); return id; });
        const store = bytes => buffers.push(bytes) - 1;
        const ref = v => {
            switch (typeof v) {
            case "string": case "boolean": return v;
            case "undefined": return ["u"];
            case "bigint": return ["b", String(v)];
            case "number": return Number.isFinite(v) && !Object.is(v, -0) ? v : ["n", Object.is(v, -0) ? "-0" : String(v)];
            }
            if (v === null) return null;
            if (!ids.has(v)) ids.set(v, objects.push(v) - 1);
            return [ids.get(v)];
        };
        const fields = v => Object.keys(v).map(key => [key, ref(v[key])]);
        const describe = v => {
            if (moved.has(v)) return ["port", moved.get(v)];
            if (Array.isArray(v)) return ["array", v.length, fields(v)];
            if (v instanceof PageMap) return ["map", [...v].map(([key, item]) => [ref(key), ref(item)])];
            if (v instanceof PageSet) return ["set", [...v].map(ref)];
            if (v instanceof ArrayBuffer) return ["buffer", store(new Bytes(v)), v.resizable ? v.maxByteLength : -1];
            if (ArrayBuffer.isView(v)) return ["view", views.findIndex(type => v instanceof type), ref(v.buffer), v.byteOffset, v instanceof DataView ? v.byteLength : v.length];
            if (v instanceof File) return ["file", store(extract(v)[0]), v.type, v.name, v.lastModified];
            if (v instanceof Blob) return ["blob", store(extract(v)[0]), v.type];
            if (v instanceof Date) return ["date", ref(+v)];
            if (v instanceof RegExp) return ["regexp", v.source, v.flags];
            if (v instanceof DOMException) return ["exception", v.message, v.name];
            if (v instanceof Error) return ["error", errors.findIndex(type => v instanceof type), Object.hasOwn(v, "message") ? v.message : null, Object.hasOwn(v, "cause") ? ref(v.cause) : 0, Object.hasOwn(v, "cause")];
            const kind = wrappers.findIndex(type => v instanceof type);
            if (kind >= 0) return ["wrapper", ref(v.valueOf())];
            const shape = cloning.geometry.findIndex(type => v instanceof type);
            if (shape >= 0) return ["geometry", shape, Object.entries(cloning.fieldsOf(v)).map(([key, item]) => [key, ref(item)])];
            return ["object", fields(v)];
        };
        const root = ref(value);
        for (let i = 0; i < objects.length; i++) nodes.push(describe(objects[i]));
        for (const bytes of buffers) call("buffer", bytes, bytes.length);
        return stringify([root, nodes, passed]);
    }
    function decode(text, buffers) {
        const [root, nodes, passed] = parse(text), made = new Array(nodes.length), arrived = new Map();
        const arrive = id => {
            if (!arrived.has(id)) arrived.set(id, blank(id));
            return arrived.get(id);
        };
        const value = v => {
            if (!Array.isArray(v)) return v;
            if (typeof v[0] === "number") return made[v[0]] ??= make(nodes[v[0]]);
            return v[0] === "u" ? undefined : v[0] === "b" ? BigInt(v[1]) : Number(v[1]);
        };
        // Only a view and a shape need other objects before they are made.
        const make = ([kind, a, b, c, d]) => {
            switch (kind) {
            case "port": return arrive(a);
            case "array": return new Array(a);
            case "map": return new PageMap();
            case "set": return new PageSet();
            case "buffer": {
                if (b < 0) return buffers[a];
                const buffer = new ArrayBuffer(byteLength(buffers[a]), {maxByteLength: b});
                new Bytes(buffer).set(new Bytes(buffers[a]));
                return buffer;
            }
            case "view": return new views[a](value(b), c, d);
            case "file": return new File([buffers[a]], c, {type: b, lastModified: d});
            case "blob": return new Blob([buffers[a]], {type: b});
            case "date": return new Date(value(a));
            case "regexp": return new RegExp(a, b);
            case "exception": return new DOMException(a, b);
            case "error": return b === null ? new errors[a]() : new errors[a](b);
            case "wrapper": return Object(value(a));
            case "geometry": return cloning.build(a, Object.fromEntries(b.map(([key, item]) => [key, value(item)])));
            }
            return {};
        };
        const fill = (object, fields) => {
            for (const [key, item] of fields) def(object, key, {value: value(item), enumerable: true, writable: true, configurable: true});
        };
        for (let i = 0; i < nodes.length; i++) {
            const node = nodes[i], object = made[i] ??= make(node);
            switch (node[0]) {
            case "array": fill(object, node[2]); break;
            case "object": fill(object, node[1]); break;
            case "map": for (const [key, item] of node[1]) object.set(value(key), value(item)); break;
            case "set": for (const item of node[1]) object.add(value(item)); break;
            case "error": if (node[4]) def(object, "cause", {value: value(node[3]), writable: true, configurable: true}); break;
            }
        }
        const ports = passed.map(arrive), data = value(root);
        for (const id of arrived.keys()) call("claim", id);
        return {data, ports};
    }

    let control = 0;
    function receive(id, kind, text, buffers) {
        if (kind === "ready") {
            control = id;
            if (!info.shared) begin(implicit);
            call("claim", id);
            return;
        }
        if (kind === "connect" && id === control) {
            const port = blank(Number(text));
            const event = new MessageEvent("connect", {data: "", source: port, ports: [port]});
            call("claim", Number(text));
            cloning.dispatch(globalThis, event);
            return;
        }
        const port = here.get(id);
        if (!port) return;
        const state = states.get(port);
        if (kind === "message") {
            state.queue.push(decode(text, buffers));
            if (!state.scheduled) deliver(port);
        } else if (kind === "failed") cloning.dispatch(state.target ?? failures.get(port), new Event("error"));
        else if (kind === "error") {
            if (cloning.dispatch(state.target, new ErrorEvent("error", {message: text, cancelable: true})))
                setTimeout(() => { throw new Error(text); }, 0);
        }
    }
    call("listen", receive, error => uncaught?.report(error));

    // The address of a worker's script, and its text if this VM has it.
    function scriptAt(url) {
        let address;
        try { address = new URL(url, window.document?.baseURI ?? location.href).href; }
        catch { throw new DOMException("Invalid script address", "SyntaxError"); }
        let code = null;
        if (/^(blob|data):/.test(address)) {
            try { code = new TextDecoder().decode(readLocal(address)); } catch {}
        }
        return {address, code};
    }
    function start(target, url, options, shared) {
        const {address, code} = scriptAt(workerURL(url, shared ? "SharedWorker" : "Worker"));
        const type = String(options?.type ?? "classic"), name = String(options?.name ?? "");
        if (type !== "classic" && type !== "module") throw TypeError("Invalid worker type");
        return call("start", stringify({URL: address, Type: type, Name: name, Shared: shared, Code: code}));
    }
    const owned = new WeakMap();
    class Worker extends EventTarget {
        constructor(url, options = {}) {
            if (!arguments.length) throw TypeError("Missing script address");
            super();
            const port = blank(start(this, url, options, false), this);
            states.get(port).started = true;
            owned.set(this, port);
        }
        postMessage(message, options = []) {
            if (!arguments.length) throw TypeError("Missing message");
            post(owned.get(this), message, options);
        }
        terminate() {
            const {id} = states.get(owned.get(this));
            if (!here.delete(id)) return;
            call("terminate", id);
        }
    }
    for (const type of ["message", "messageerror", "error"]) handler(Worker.prototype, type);
    Object.assign(window, {MessagePort, MessageChannel, Worker});
    let implicit;
    if (!info) {
        window.installWindowMessaging(cloning.clone);
        delete window.installWindowMessaging;
        class SharedWorker extends EventTarget {
            #port;
            constructor(url, options = {}) {
                if (!arguments.length) throw TypeError("Missing script address");
                super();
                const id = start(this, url, typeof options === "string" ? {name: options} : options, true);
                this.#port = blank(id);
                failures.set(this.#port, this);
            }
            get port() { return this.#port; }
        }
        handler(SharedWorker.prototype, "error");
        window.SharedWorker = SharedWorker;
        return;
    }

    // From here on this is a worker, which has none of the page's own things.
    const exposed = ["trustedTypes", "TrustedHTML", "TrustedScript", "TrustedScriptURL", "TrustedTypePolicy", "TrustedTypePolicyFactory", "console", "Crypto", "crypto", "isSecureContext", "performance", "queueMicrotask", "structuredClone", "reportError",
        "setTimeout", "clearTimeout", "setInterval", "clearInterval", "fetch", "Headers", "Request", "Response", "FormData", "Blob", "File",
        "URL", "URLSearchParams", "TextEncoder", "TextDecoder", "ReadableStream", "WritableStream", "ReadableStreamDefaultReader", "WritableStreamDefaultWriter",
        "TransformStream", "TransformStreamDefaultController", "TextEncoderStream", "atob", "btoa", "Event", "EventTarget", "CustomEvent", "MessageEvent", "ErrorEvent",
        "ProgressEvent", "XMLHttpRequestUpload", "XMLHttpRequestEventTarget", "DOMException", "AbortController", "AbortSignal", "XMLHttpRequest", "MessagePort", "MessageChannel", "Worker",
        "Performance", "PerformanceEntry", "PerformanceMark", "PerformanceMeasure", "PerformanceObserver", "PerformanceObserverEntryList",
        "CSS", "CSSStyleValue", "CSSKeywordValue", "CSSUnparsedValue", "CSSVariableReferenceValue",
        "CSSNumericValue", "CSSUnitValue", "CSSNumericArray", "CSSMathValue", "CSSMathSum", "CSSMathProduct",
        "CSSMathMin", "CSSMathMax", "CSSMathNegate", "CSSMathInvert", "CSSMathClamp",
        "indexedDB", "IDBFactory", "IDBDatabase", "IDBRequest", "IDBOpenDBRequest", "IDBTransaction", "IDBObjectStore", "IDBIndex", "IDBRecord",
        "IDBKeyRange", "DOMPoint", "DOMPointReadOnly", "DOMRect", "DOMRectReadOnly", "DOMQuad", "DOMMatrix", "DOMMatrixReadOnly",
        "FontFace", "FontFaceSet", "FontFaceSetLoadEvent", "addEventListener", "removeEventListener", "dispatchEvent", "onerror"];
    const {userAgent, platform, language, languages, hardwareConcurrency} = navigator;
    const {fonts} = document;
    host.startFonts(true);
    const keep = new Set([...info.natives, ...exposed]);
    if (info.opaque) keep.delete("indexedDB"); // it has no storage to open
    for (const key of Reflect.ownKeys(globalThis)) if (!keep.has(key)) Reflect.deleteProperty(globalThis, key);
    def(globalThis, "fonts", {value: fonts, enumerable: true, configurable: true});
    class WorkerGlobalScope extends EventTarget {
        constructor() { throw TypeError("Illegal constructor"); }
    }
    class DedicatedWorkerGlobalScope extends WorkerGlobalScope {}
    class SharedWorkerGlobalScope extends WorkerGlobalScope {}
    class WorkerLocation { toString() { return this.href; } }
    class WorkerNavigator {}
    const at = new URL(info.url), place = new WorkerLocation(), agent = new WorkerNavigator();
    for (const key of ["href", "protocol", "host", "hostname", "port", "pathname", "search", "hash"]) def(place, key, {value: at[key], enumerable: true});
    // A blob is of the origin that made it, and a data: address is of none.
    def(place, "origin", {value: info.opaque ? "null" : info.origin, enumerable: true});
    for (const [key, value] of Object.entries({userAgent, platform, language, languages, hardwareConcurrency, onLine: true})) def(agent, key, {value, enumerable: true});
    const scope = info.shared ? SharedWorkerGlobalScope : DedicatedWorkerGlobalScope;
    Object.setPrototypeOf(globalThis, scope.prototype);
    Object.assign(globalThis, {self: globalThis, name: info.name, location: place, navigator: agent, origin: place.origin,
        WorkerGlobalScope, WorkerLocation, WorkerNavigator, [scope.name]: scope,
        close() { call("exit"); },
        importScripts(...urls) {
            if (info.module) throw TypeError("A module worker imports its scripts");
            for (const {address, code} of urls.map(url => scriptAt(workerURL(url, "WorkerGlobalScope importScripts"))))
                if (!call("import", address, code)) throw new DOMException("The script could not be loaded: " + address.slice(0, 200), "NetworkError");
        }});
    uncaught.fail = message => call("fail", message);
    if (info.shared) handler(globalThis, "connect");
    else {
        implicit = blank(info.port, globalThis);
        globalThis.postMessage = function postMessage(message, options = []) {
            if (!arguments.length) throw TypeError("Missing message");
            post(implicit, message, options);
        };
        handler(globalThis, "message");
        handler(globalThis, "messageerror");
    }
})(workerCall, globalThis.workerInfo);
