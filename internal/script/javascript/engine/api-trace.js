// Developer opt-in. Only emit known API names, never arbitrary property keys,
// values, arguments, storage keys or script source. Bound output per realm.
(() => {
    const log = console.debug, seen = new Set();
    const {get, has, getOwnPropertyDescriptor, apply, construct} = Reflect;
    const {defineProperty, create, getPrototypeOf, setPrototypeOf} = Object;
    // Only tag successful calls. In particular a failing message conversion
    // must still throw the original value. Read the resulting own data slot,
    // never the options bag (its cause getter may have side effects).
    const tag = globalThis.traceError, isError = Error.isError;
    delete globalThis.traceError;
    const base = Error;
    for (const name of ["Error", "TypeError", "RangeError", "ReferenceError", "SyntaxError",
                        "EvalError", "URIError", "AggregateError", "SuppressedError"]) {
        const desc = getOwnPropertyDescriptor(globalThis, name);
        const fn = desc?.value;
        if (typeof fn !== "function" || !desc.configurable) continue;
        function mark(error, operation) {
            const cause = getOwnPropertyDescriptor(error, "cause");
            if (!cause) tag(error, operation);
            else {
                const value = cause.value;
                tag(error, operation, typeof value === "string" || isError(value) ? value : undefined);
            }
            return error;
        }
        const wrapped = new Proxy(fn, {
            apply(target, receiver, args) {
                return mark(apply(target, receiver, args), name + "()");
            },
            construct(target, args, derived) {
                return mark(construct(target, args, derived), "new " + name + "()");
            }
        });
        if (getPrototypeOf(fn) === base) setPrototypeOf(fn, globalThis.Error);
        defineProperty(fn.prototype, "constructor", {value: wrapped});
        defineProperty(globalThis, name, {...desc, value: wrapped});
    }
    const scope = typeof WorkerGlobalScope === "undefined" ? "window" : "worker";
    function record(operation, object, key, present) {
        emit(operation + " " + object + "." + key + (present ? " (present)" : " (missing)"));
    }
    function emit(entry) {
        if (seen.size >= 64) return;
        if (seen.has(entry)) return;
        seen.add(entry);
        log("[Else] " + entry);
        if (seen.size === 64) log("[Else] API trace limit reached for this context.");
    }
    // A synchronous exception is visible here even when the caller catches
    // it. Rethrow the original without reading the exception or its message.
    // Never attach promise handlers: that would affect rejection reporting.
    function traced(fn, name) {
        const invoke = (operation, run, target, receiver, args) => {
            let result;
            try {
                result = run(target, receiver, args);
            } catch (error) {
                emit(operation + name + " threw");
                throw error;
            }
            emit(operation + name + " returned " + (result === null ? "null" : typeof result));
            return result;
        };
        return new Proxy(fn, {
            apply(target, receiver, args) {
                return invoke("call ", apply, target, receiver, args);
            },
            construct(target, args, derived) {
                return invoke("new ", construct, target, args, derived);
            }
        });
    }
    function methods(owner, name, keys) {
        if (!owner) return;
        for (const key of keys.split(" ")) {
            const d = getOwnPropertyDescriptor(owner, key);
            if (!d?.configurable || typeof d.value !== "function") continue;
            defineProperty(owner, key, {...d, value: traced(d.value, name + "." + key)});
        }
    }
    methods(globalThis.Crypto?.prototype, "crypto", "randomUUID getRandomValues");
    methods(globalThis.URL, "URL", "createObjectURL revokeObjectURL canParse parse");
    const interfaces = {
        Worker: "postMessage terminate",
        BroadcastChannel: "postMessage close",
        TextEncoder: "encode encodeInto",
        TextDecoder: "decode",
        URL: "toString toJSON",
        PerformanceObserver: "observe disconnect takeRecords",
        Blob: "slice text bytes arrayBuffer stream",
        RTCPeerConnection: "createDataChannel createOffer createAnswer setLocalDescription setRemoteDescription addIceCandidate getStats close",
        ReadableStream: "getReader cancel tee pipeTo",
        XMLHttpRequest: "open send abort setRequestHeader getResponseHeader"
    };
    for (const [name, keys] of Object.entries(interfaces))
        methods(globalThis[name]?.prototype, name, keys);
    if (globalThis.performance)
        methods(getPrototypeOf(performance), "performance", "now mark measure getEntries getEntriesByName getEntriesByType");
    function watch(name, names) {
        const fields = new Set(names.split(/\s+/));
        if (!globalThis[name]) return;
        globalThis[name] = new Proxy(globalThis[name], {
            get(target, key, receiver) {
                if (fields.has(key)) record("read", name, key, has(target, key));
                return get(target, key, receiver);
            },
            has(target, key) {
                const found = has(target, key);
                if (fields.has(key)) record("checked", name, key, found);
                return found;
            },
            getOwnPropertyDescriptor(target, key) {
                const descriptor = getOwnPropertyDescriptor(target, key);
                if (fields.has(key)) record("own descriptor", name, key, !!descriptor);
                return descriptor;
            }
        });
    }
    watch("navigator", `userAgent userAgentData platform language languages hardwareConcurrency
        vendor vendorSub appCodeName appName appVersion product productSub cookieEnabled
        onLine maxTouchPoints deviceMemory storage storageBuckets permissions mediaDevices
        connection serviceWorker clipboard credentials gpu locks plugins mimeTypes
        doNotTrack globalPrivacyControl webdriver pdfViewerEnabled geolocation sendBeacon
        getBattery getGamepads share canShare vibrate javaEnabled`);
    watch("crypto", "subtle getRandomValues randomUUID");

    const globals = new Set(`WebAssembly Worker SharedWorker ServiceWorker MessageChannel
        WebSocket WebTransport EventSource Blob FileReader URL URLSearchParams TextEncoder TextDecoder
        indexedDB localStorage sessionStorage caches fetch XMLHttpRequest crypto
        OffscreenCanvas WebGLRenderingContext WebGL2RenderingContext CanvasRenderingContext2D
        AudioContext OfflineAudioContext RTCPeerConnection PerformanceObserver performance
        IntersectionObserver ResizeObserver MutationObserver requestIdleCallback requestAnimationFrame
        isSecureContext crossOriginIsolated SharedArrayBuffer BroadcastChannel structuredClone
        AbortController CompressionStream DecompressionStream ReadableStream TransformStream TextEncoderStream`.split(/\s+/));
    // Never fabricate absent globals. Observe misses by delegating to the
    // original prototype, including Else's named element and frame lookup.
    const parent = create(getPrototypeOf(globalThis));
    setPrototypeOf(globalThis, new Proxy(parent, {
        get(target, key, receiver) {
            const value = get(target, key, receiver);
            if (globals.has(key)) record("read", scope, key, value !== undefined);
            return value;
        },
        has(target, key) {
            const found = has(target, key);
            if (globals.has(key)) record("checked", scope, key, found);
            return found;
        }
    }));
    // Existing globals bypass the prototype. Only wrap configurable data
    // properties, retaining the value, enumerability and assignment behaviour.
    for (const key of globals) {
        const desc = getOwnPropertyDescriptor(globalThis, key);
        if (!desc?.configurable || !("value" in desc)) continue;
        if (typeof desc.value === "function" && (key === "structuredClone" || key === "fetch" || has(interfaces, key))) {
            const fn = desc.value;
            desc.value = traced(fn, key);
            const ctor = fn.prototype && getOwnPropertyDescriptor(fn.prototype, "constructor");
            if (ctor?.configurable && ctor.value === fn)
                defineProperty(fn.prototype, "constructor", {...ctor, value: desc.value});
        }
        defineProperty(globalThis, key, {
            configurable: true, enumerable: desc.enumerable,
            get() {
                record("read", scope, key, true);
                return desc.value;
            },
            set: desc.writable ? function(value) {
                defineProperty(this, key, {...desc, value});
            } : undefined
        });
    }
    log("[Else] Browser API tracing enabled for this " + scope + ".");
})();
