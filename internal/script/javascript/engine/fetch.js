// The host applies the credentials mode and origin checks on each hop.
((request, cancel) => {
    delete globalThis.cancelFetch;
    delete globalThis.queueFetch;

    function token(value) {
        const text = String(value);
        if (!/^[!#$%&'*+.^_`|~0-9A-Za-z-]+$/.test(text)) throw TypeError("Invalid HTTP token");
        return text;
    }
    function headerValue(value) {
        const text = String(value).replace(/^[ \t\r\n]+|[ \t\r\n]+$/g, "");
        if (/[\0\r\n\u0100-\uffff]/.test(text)) throw TypeError("Invalid header value");
        return text;
    }
    const noCors = new WeakSet();
    const immutable = new WeakSet(), responseHeaders = new WeakSet();
    const iterators = new WeakMap();
    const headerIterator = Object.create(Object.getPrototypeOf(Object.getPrototypeOf([][Symbol.iterator]())));
    headerIterator.next = function() { return iterators.get(this)(); };
    class Headers {
        #fields = new Map();
        #sorted;
        constructor(init = {}) {
            if (Object(init) !== init) throw TypeError("Invalid headers");
            const pairs = init[Symbol.iterator] == null ? Object.entries(init) : init;
            for (const pair of pairs) {
                if (!pair?.[Symbol.iterator]) throw TypeError("Expected a header pair");
                const values = [...pair];
                if (values.length !== 2) throw TypeError("Expected a header pair");
                this.append(values[0], values[1]);
            }
        }
        #name(args, count = 1) {
            if (args.length < count) throw TypeError("Missing header argument");
            return token(args[0]).toLowerCase();
        }
        #write(args, append) {
            if (immutable.has(this)) throw TypeError("Immutable headers");
            const name = this.#name(args, 2), value = headerValue(args[1]);
            if (noCors.has(this) && name === "range") return;
            if (responseHeaders.has(this) && (name === "set-cookie" || name === "set-cookie2")) return;
            this.#sorted = null;
            if (append && this.#fields.has(name)) this.#fields.get(name).push(value);
            else this.#fields.set(name, [value]);
        }
        append(name, value) { this.#write(arguments, true); }
        set(name, value) { this.#write(arguments, false); }
        delete(name) {
            if (immutable.has(this)) throw TypeError("Immutable headers");
            this.#sorted = null;
            this.#fields.delete(this.#name(arguments));
        }
        has(name) { return this.#fields.has(this.#name(arguments)); }
        get(name) { return this.#fields.get(this.#name(arguments))?.join(", ") ?? null; }
        getSetCookie() { return Array.from(this.#fields.get("set-cookie") || []); }
        // Iterators resume at the same index in the current sorted list after a mutation.
        #iterator(part) {
            let i = 0;
            const iterator = Object.create(headerIterator);
            iterators.set(iterator, () => {
                if (!this.#sorted) {
                    this.#sorted = [];
                    for (const name of Array.from(this.#fields.keys()).sort()) {
                        const values = this.#fields.get(name);
                        if (name === "set-cookie") {
                            for (const value of values) this.#sorted.push([name, value]);
                        } else this.#sorted.push([name, values.join(", ")]);
                    }
                }
                if (i >= this.#sorted.length) {
                    i = Infinity;
                    return {value: undefined, done: true};
                }
                const pair = this.#sorted[i++];
                return {value: part === undefined ? pair.slice() : pair[part], done: false};
            });
            return iterator;
        }
        entries() { return this.#iterator(); }
        keys() { return this.#iterator(0); }
        values() { return this.#iterator(1); }
        forEach(callback, thisArg) {
            if (typeof callback !== "function") throw TypeError("Expected a callback");
            for (const [name, value] of this) callback.call(thisArg, value, name, this);
        }
    }
    Headers.prototype[Symbol.iterator] = Headers.prototype.entries;

    const {extract, decodeForm} = window.bodyHelpers;
    delete window.bodyHelpers;
    const worker = globalThis.workerInfo;
    // Only internal snapshots are shared. Reads that expose bytes return copies.
    // Streams are read incrementally in the realm. The host protocol carries
    // the final bytes in a single bounded request message.
    const disturbed = new WeakSet();
    let acquireReader, acquireWriter, hasDemand;
    const transforms = new WeakMap();
    function highWaterMark(strategy) {
        const mark = strategy?.highWaterMark;
        const value = mark === undefined ? 1 : Number(mark);
        if (!(value >= 0)) throw RangeError("Invalid high water mark");
        return value;
    }
    class ReadableStreamDefaultReader {
        #handle;
        constructor(stream) { this.#handle = acquireReader(stream, this); }
        read() { return this.#handle.read(); }
        cancel(reason) { return this.#handle.cancel(reason); }
        releaseLock() { this.#handle.releaseLock(); }
    }
    class WritableStreamDefaultWriter {
        #handle;
        constructor(stream) { this.#handle = acquireWriter(stream, this); }
        get desiredSize() { return this.#handle.desiredSize(); }
        write(value) { return this.#handle.write(value); }
        close() { return this.#handle.close(); }
        abort(reason) { return this.#handle.abort(reason); }
        releaseLock() { this.#handle.releaseLock(); }
    }
    class ReadableStream {
        #chunks = []; #pending = []; #state = "open"; #reason; #reader;
        #pulling = true; #source; #controller;
        #highWaterMark;
        constructor(source = {}, strategy = {}) {
            this.#source = source;
            this.#highWaterMark = highWaterMark(strategy);
            const stream = this;
            this.#controller = {
                get desiredSize() {
                    if (stream.#state === "errored") return null;
                    return stream.#state === "closed" ? 0 : stream.#highWaterMark - stream.#chunks.length;
                },
                enqueue(value) {
                    if (stream.#state !== "open") throw TypeError("Stream closed");
                    if (stream.#pending.length) stream.#pending.shift().resolve({value, done:false});
                    else stream.#chunks.push(value);
                },
                close() {
                    if (stream.#state !== "open") throw TypeError("Stream closed");
                    stream.#state = "closed";
                    for (const read of stream.#pending.splice(0)) read.resolve({done:true, value:undefined});
                },
                error(error) {
                    if (stream.#state !== "open") return;
                    stream.#state = "errored"; stream.#reason = error;
                    stream.#chunks.length = 0;
                    for (const read of stream.#pending.splice(0)) read.reject(error);
                }
            };
            Promise.resolve(source.start?.(this.#controller)).then(() => {
                this.#pulling = false; this.#pull();
            }, this.#controller.error);
        }
        get locked() { return !!this.#reader; }
        static {
            hasDemand = stream => stream.#pending.length > 0 || stream.#chunks.length < stream.#highWaterMark;
        }
        async #pull() {
            if (this.#pulling || this.#state !== "open" || !this.#source.pull || !hasDemand(this)) return;
            this.#pulling = true;
            const waiting = this.#pending.length;
            try { await this.#source.pull(this.#controller); }
            catch (e) { this.#controller.error(e); }
            this.#pulling = false;
            if (this.#pending.length && this.#pending.length !== waiting) this.#pull();
        }
        async #cancel(reason) {
            disturbed.add(this);
            this.#chunks.length = 0;
            if (this.#state === "errored") throw this.#reason;
            if (this.#state === "closed") return;
            this.#controller.close();
            await this.#source.cancel?.(reason);
        }
        async cancel(reason) {
            if (this.locked) throw TypeError("Stream locked");
            return this.#cancel(reason);
        }
        getReader(options) {
            if (options?.mode !== undefined) throw TypeError("Expected a default reader");
            return new ReadableStreamDefaultReader(this);
        }
        static { acquireReader = (stream, reader) => stream.#acquire(reader); }
        #acquire(reader) {
            if (this.locked) throw TypeError("Stream locked");
            this.#reader = reader;
            const check = () => { if (this.#reader !== reader) throw TypeError("Reader released"); };
            return {
                read: async () => {
                    check(); disturbed.add(this);
                    if (this.#chunks.length) {
                        const value = this.#chunks.shift(); this.#pull();
                        return {value, done:false};
                    }
                    if (this.#state === "errored") throw this.#reason;
                    if (this.#state === "closed") return {done:true, value:undefined};
                    return new Promise((resolve,reject) => { this.#pending.push({resolve,reject}); this.#pull(); });
                },
                cancel: async reason => { check(); return this.#cancel(reason); },
                releaseLock: () => {
                    if (this.#reader !== reader) return;
                    this.#reader = null;
                    for (const read of this.#pending.splice(0)) read.reject(TypeError("Reader released"));
                }
            };
        }
        tee() {
            const reader = this.getReader();
            const controllers = [], cancelled = [false, false], reasons = [];
            let reading, finished = false, settle;
            const cancellation = new Promise(resolve => { settle = resolve; });
            // Both branches can ask for the next chunk at once. Only one
            // read may be outstanding, and either branch can drive it.
            function pull() {
                if (finished || reading) return reading;
                reading = reader.read().then(({done, value}) => {
                    reading = null;
                    if (finished) return;
                    for (const [i, c] of controllers.entries()) {
                        if (!cancelled[i]) done ? c.close() : c.enqueue(value);
                    }
                    if (done) { finished = true; settle(); }
                }, error => {
                    if (finished) return;
                    finished = true;
                    for (const [i, c] of controllers.entries()) if (!cancelled[i]) c.error(error);
                    settle();
                });
                return reading;
            }
            return [0, 1].map(i => new ReadableStream({
                start(c) { controllers[i] = c; },
                pull,
                cancel(reason) {
                    cancelled[i] = true;
                    reasons[i] = reason;
                    if (cancelled[1-i] && !finished) {
                        finished = true;
                        settle(reader.cancel(reasons));
                    }
                    return cancellation;
                }
            }));
        }
        async pipeTo(destination, options = {}) {
            const {preventClose, preventAbort, preventCancel, signal} = options;
            if (!(destination instanceof WritableStream) || destination.locked || this.locked)
                throw TypeError("Expected unlocked streams");
            if (signal !== undefined && !(signal instanceof AbortSignal)) throw TypeError("Invalid signal");
            const reader = this.getReader(), writer = destination.getWriter();
            disturbed.add(this);
            let aborting;
            const stop = () => {
                const reason = signal.reason;
                aborting = Promise.all([preventAbort || writer.abort(reason), preventCancel || reader.cancel(reason)]);
                aborting.catch(() => {});
                if (preventCancel) reader.releaseLock();
            };
            if (signal?.aborted) stop();
            else signal?.addEventListener("abort", stop, {once:true});
            try {
                while (!aborting) {
                    let next;
                    try { next = await reader.read(); }
                    catch (error) {
                        if (aborting) break;
                        if (!preventAbort) await writer.abort(error);
                        throw error;
                    }
                    if (aborting) break;
                    if (next.done) {
                        if (!preventClose) await writer.close();
                        return;
                    }
                    try { await writer.write(next.value); }
                    catch (error) {
                        if (aborting) break;
                        if (!preventCancel) await reader.cancel(error);
                        throw error;
                    }
                }
                await aborting;
                throw signal.reason;
            } finally {
                signal?.removeEventListener("abort", stop);
                reader.releaseLock();
                writer.releaseLock();
            }
        }
        pipeThrough(pair, options) {
            if (!(pair?.readable instanceof ReadableStream) || !(pair.writable instanceof WritableStream) ||
                pair.writable.locked || this.locked || options?.signal !== undefined && !(options.signal instanceof AbortSignal))
                throw TypeError("Invalid transform or locked stream");
            this.pipeTo(pair.writable, options).catch(() => {});
            return pair.readable;
        }
        async *[Symbol.asyncIterator]() {
            const reader = this.getReader();
            try { for (;;) { const next = await reader.read(); if (next.done) return; yield next.value; } }
            finally { reader.releaseLock(); }
        }
    }
    class WritableStream {
        #writer; #tail; #sink; #closed = false;
        #highWaterMark; #pending = 0; #failed = false;
        constructor(sink = {}, strategy = {}) {
            this.#highWaterMark = highWaterMark(strategy);
            this.#sink = sink;
            this.#tail = Promise.resolve(sink.start?.());
        }
        get locked() { return !!this.#writer; }
        #queue(op, value) {
            if (this.#closed) return Promise.reject(TypeError("Stream closed"));
            if (op === "write") this.#pending++;
            else this.#closed = true;
            // An abort cannot wait behind a transform write blocked on a reader.
            if (op === "abort" && transforms.has(this)) return transforms.get(this).cancel(value);
            return this.#tail = this.#tail.then(() => this.#sink[op]?.(value)).then(() => {
                if (op === "write") this.#pending--;
            }, error => {
                this.#failed = true;
                throw error;
            });
        }
        getWriter() { return new WritableStreamDefaultWriter(this); }
        static { acquireWriter = (stream, writer) => stream.#acquire(writer); }
        #acquire(writer) {
            if (this.locked) throw TypeError("Stream locked");
            this.#writer = writer;
            const queue = (op, value) => this.#writer === writer ? this.#queue(op, value) : Promise.reject(TypeError("Writer released"));
            return {
                desiredSize: () => {
                    if (this.#writer !== writer) throw TypeError("Writer released");
                    if (this.#failed || transforms.get(this)?.failed) return null;
                    return this.#closed && !this.#pending ? 0 : this.#highWaterMark - this.#pending;
                },
                write: value => queue("write", value), close: () => queue("close"), abort: reason => queue("abort", reason),
                releaseLock: () => { if (this.#writer === writer) this.#writer = null; }
            };
        }
        close() { return this.locked ? Promise.reject(TypeError("Stream locked")) : this.#queue("close"); }
        abort(reason) { return this.locked ? Promise.reject(TypeError("Stream locked")) : this.#queue("abort", reason); }
    }
    const transformKey = {};
    class TransformStreamDefaultController {
        #output; #stop;
        constructor(key, output, stop) {
            if (key !== transformKey) throw TypeError("Illegal constructor");
            this.#output = output;
            this.#stop = stop;
        }
        get desiredSize() { return this.#output.desiredSize; }
        enqueue(chunk) { this.#output.enqueue(chunk); }
        error(reason) { this.#stop(reason); }
        terminate() { this.#stop(TypeError("Transform terminated"), true); }
    }
    class TransformStream {
        #readable; #writable;
        get readable() { return this.#readable; }
        get writable() { return this.#writable; }
        constructor(transformer = {}, writableStrategy = {}, readableStrategy = {}) {
            transformer ??= {};
            if (transformer.readableType !== undefined || transformer.writableType !== undefined)
                throw RangeError("Unsupported stream type");
            const {start, transform, flush, cancel} = transformer;
            for (const fn of [start, transform, flush, cancel])
                if (fn !== undefined && typeof fn !== "function") throw TypeError("Invalid transformer method");

            let output, wake, reason, state = "open";
            const stop = (error, terminate = false) => {
                if (state !== "open") return;
                state = terminate ? "terminated" : "errored";
                reason = error;
                if (terminate) output.close();
                else output.error(error);
                wake?.();
            };
            const cancelStream = async error => {
                if (state !== "open") return;
                stop(error);
                if (cancel) await Reflect.apply(cancel, transformer, [error]);
            };
            this.#readable = new ReadableStream({
                start(c) { output = c; },
                pull() { wake?.(); },
                cancel: cancelStream
            }, {highWaterMark: readableStrategy?.highWaterMark ?? 0});
            const controller = new TransformStreamDefaultController(transformKey, output, stop);
            this.#writable = new WritableStream({
                start() {
                    if (start) return Promise.resolve(Reflect.apply(start, transformer, [controller])).catch(stop);
                },
                write: async chunk => {
                    // Check on each write: a transform can drop a chunk or emit several.
                    while (state === "open" && !hasDemand(this.#readable))
                        await new Promise(resolve => { wake = resolve; });
                    wake = undefined;
                    if (state !== "open") throw reason;
                    try {
                        if (transform) await Reflect.apply(transform, transformer, [chunk, controller]);
                        else controller.enqueue(chunk);
                    } catch (error) { stop(error); throw error; }
                },
                async close() {
                    if (state !== "open") throw reason;
                    try {
                        if (flush) await Reflect.apply(flush, transformer, [controller]);
                        if (state === "errored") throw reason;
                        if (state === "open") {
                            output.close();
                            state = "closed";
                        }
                    } catch (error) { stop(error); throw error; }
                }
            }, writableStrategy);
            transforms.set(this.#writable, {
                cancel: cancelStream,
                get failed() { return state === "errored" || state === "terminated"; }
            });
        }
    }
    const encodeText = TextEncoder.prototype.encode.bind(new TextEncoder());
    class TextEncoderStream {
        #stream;
        constructor() {
            let pending = "";
            this.#stream = new TransformStream({
                transform(chunk, controller) {
                    // A UTF-16 pair can straddle writes. Keep its first code
                    // unit until the next chunk or the end of the stream.
                    let text = pending + `${chunk}`;
                    const last = text.charCodeAt(text.length - 1);
                    pending = "";
                    if (last >= 0xd800 && last <= 0xdbff) {
                        pending = text.slice(-1);
                        text = text.slice(0, -1);
                    }
                    if (text) controller.enqueue(encodeText(text));
                },
                flush(controller) {
                    if (pending) controller.enqueue(encodeText(pending));
                }
            });
        }
        get encoding() { return "utf-8"; }
        get readable() { return this.#stream.readable; }
        get writable() { return this.#stream.writable; }
    }
    // Keep the original stream untouched until the entire transfer list
    // has been validated. The receiving end pulls one cloned chunk at a time.
    if (globalThis.cloneHooks) {
        const clone = globalThis.cloneHooks.clone;
        const locked = Object.getOwnPropertyDescriptor(ReadableStream.prototype,"locked").get;
        globalThis.cloneHooks.streams = {
            has: source => source instanceof ReadableStream,
            locked: source => locked.call(source),
            prepare(source) {
                let reader;
                const stream = new ReadableStream({
                    async pull(controller) {
                        if (!reader) return;
                        const {value,done} = await reader.read();
                        if (done) controller.close();
                        else controller.enqueue(clone(value).result);
                    },
                    cancel(reason) { return reader.cancel(clone(reason).result); }
                });
                return {stream, start() { reader = new ReadableStreamDefaultReader(source); }};
            }
        };
    }
    Object.assign(globalThis, {ReadableStream, WritableStream, ReadableStreamDefaultReader, WritableStreamDefaultWriter,
        TransformStream, TransformStreamDefaultController, TextEncoderStream});
    async function drain(stream, signal) {
        const reader = stream.getReader(), chunks = [];
        const stop = () => reader.cancel(signal.reason).catch(() => {});
        signal?.addEventListener("abort", stop);
        let length = 0;
        try {
            for (;;) {
                const {value, done} = await reader.read();
                signal?.throwIfAborted();
                if (done) break;
                if (!(value instanceof Uint8Array)) throw TypeError("Expected byte chunks");
                length += value.byteLength;
                if (length > 65536) throw TypeError("Request exceeds worker message size");
                if (value.length) chunks.push(value.slice());
            }
        } catch (e) { reader.cancel(e).catch(() => {}); throw e; }
        finally { signal?.removeEventListener("abort", stop); reader.releaseLock(); }
        const bytes = new Uint8Array(length);
        let offset = 0;
        for (const chunk of chunks) { bytes.set(chunk, offset); offset += chunk.length; }
        return bytes;
    }
    const bodies = new WeakMap();
    function initBody(owner, body, headers) {
        if (body instanceof ReadableStream) { bodies.set(owner, {bytes:body, used:false}); return; }
        const [bytes, type] = extract(body);
        if (type && !headers.has("content-type")) headers.set("content-type", type);
        bodies.set(owner, {bytes, used:false});
    }
    function unread(owner) {
        const body = bodies.get(owner);
        if (body.used || disturbed.has(body.bytes) || body.bytes instanceof ReadableStream && body.bytes.locked) throw TypeError("Body already consumed");
        return body.bytes;
    }
    function consume(owner) {
        const bytes = unread(owner);
        if (bytes === null) return new Uint8Array();
        bodies.set(owner, {bytes:null, used:true});
        return bytes;
    }
    async function readBody(owner) {
        const body = consume(owner);
        return body instanceof ReadableStream ? drain(body) : body;
    }
    class Body {
        get bodyUsed() { const body = bodies.get(this); return body.used || disturbed.has(body.bytes); }
        async text() { return new TextDecoder().decode((await readBody(this))); }
        async bytes() { return (await readBody(this)).slice(); }
        async arrayBuffer() { return (await readBody(this)).slice().buffer; }
        async blob() { return new Blob([(await readBody(this))], {type:this.headers.get("content-type") || ""}); }
        async formData() { return decodeForm((await readBody(this)), this.headers.get("content-type") || ""); }
        async json() { return JSON.parse(await this.text()); }
    }
    function credentialsMode(value = "same-origin") {
        const mode = String(value);
        if (!["omit", "same-origin", "include"].includes(mode)) throw TypeError("Invalid credentials mode");
        return mode;
    }
    const copying = Symbol();
    class Request extends Body {
        constructor(input, init = {}, copy) {
            super();
            if (!arguments.length) throw TypeError("Missing URL");
            const source = input instanceof Request ? input : null;
            const url = new URL(source ? source.url : input, location.href || undefined);
            if (url.username || url.password) throw TypeError("URL contains credentials");
            let method = token(init.method ?? source?.method ?? "GET");
            const upper = method.toUpperCase();
            if (["CONNECT","TRACE","TRACK"].includes(upper)) throw TypeError("Forbidden method");
            if (["DELETE","GET","HEAD","OPTIONS","POST","PUT"].includes(upper)) method = upper;
            const headers = new Headers(init.headers ?? source?.headers);
            const mode = init.mode ?? source?.mode ?? "cors";
            if (mode === "no-cors") {
                headers.delete("range");
                noCors.add(headers);
            }
            const inherited = source && init.body == null;
            const body = inherited ? unread(source) : init.body;
            if (body instanceof ReadableStream && ((!inherited && init.duplex !== "half") || body.locked || disturbed.has(body) || mode === "no-cors" || init.keepalive)) throw TypeError("Invalid stream request");
            if (body != null && (method === "GET" || method === "HEAD")) throw TypeError("Unexpected body");
            const signal = init.signal === undefined ? source?.signal : init.signal;
            const follower = signal == null ? new AbortController().signal : AbortSignal.any([signal]);
            Object.defineProperties(this, {
                url: {value: url.href}, mode:{value:mode}, method: {value: method}, headers: {value: headers},
                signal: {value: follower}, credentials: {value: credentialsMode(init.credentials === undefined ? source?.credentials : init.credentials)},
                redirect: {value: init.redirect ?? source?.redirect ?? "follow"},
                integrity: {value: init.integrity ?? source?.integrity ?? ""}
            });
            if (inherited) {
                bodies.set(this, {bytes: body, used: false});
                if (copy !== copying && body !== null) bodies.get(source).used = true;
            } else initBody(this, body, headers);
        }
        get duplex() { return "half"; }
        get body() {
            const body = bodies.get(this);
            if (body.bytes instanceof ReadableStream || body.bytes === null) return body.bytes;
            const bytes = body.bytes;
            return body.bytes = new ReadableStream({start(c) { c.enqueue(bytes.slice()); c.close(); }});
        }
        clone() { return new Request(this, {}, copying); }
    }
    function responseData(owner, url, status, statusText, headers) {
        headers.delete("set-cookie");
        headers.delete("set-cookie2");
        responseHeaders.add(headers);
        Object.defineProperties(owner, {
            url: {value: url}, status: {value: status}, statusText: {value: statusText}, headers: {value: headers}
        });
    }
    class Response extends Body {
        constructor(body = null, init = {}) {
            super();
            const status = Number(init.status ?? 200), statusText = String(init.statusText ?? "");
            if (!Number.isInteger(status) || status < 200 || status > 599) throw RangeError("Invalid status");
            if (/[^\t\x20-\x7e\x80-\xff]/.test(statusText)) throw TypeError("Invalid status text");
            if (body != null && [204,205,304].includes(status)) throw TypeError("Unexpected body");
            const headers = new Headers(init.headers);
            initBody(this, body, headers);
            responseData(this, "", status, statusText, headers);
        }
        static json(value, init = {}) {
            const text = JSON.stringify(value);
            if (text === undefined) throw TypeError("Not JSON serializable");
            const headers = new Headers(init.headers);
            if (!headers.has("content-type")) headers.set("content-type", "application/json");
            return new Response(text, {headers, status:init.status, statusText:init.statusText});
        }
        get type() { return immutable.has(this.headers) ? "basic" : "default"; }
        get ok() { return this.status >= 200 && this.status < 300; }
        clone() {
            const bytes = unread(this), copy = Object.create(Response.prototype);
            const headers = new Headers(this.headers);
            responseData(copy, this.url, this.status, this.statusText, headers);
            if (immutable.has(this.headers)) immutable.add(headers);
            bodies.set(copy, {bytes, used: false});
            return copy;
        }
    }
    Object.assign(window, {Headers, Request, Response});
    const blobs = window.objectURLs;
    delete window.objectURLs;
    Object.assign(URL, {
        createObjectURL(blob) {
            if (!(blob instanceof Blob)) throw TypeError("Expected a blob");
            const url = `blob:${window.location.origin}/${crypto.randomUUID()}`;
            blobs.set(url, blob);
            return url;
        },
        revokeObjectURL(url) { blobs.delete(String(url)); },
    });

    function localResponse(url, bytes, headers, status = 200) {
        const response = Object.create(Response.prototype);
        responseData(response,url,status,status === 206 ? "Partial Content" : "OK",new Headers(headers));
        immutable.add(response.headers);
        bodies.set(response,{bytes,used:false});
        return response;
    }
    function readBlob(url, range) {
        const blob = blobs.get(url.split("#")[0]);
        if (!blob) throw TypeError("Unknown blob URL");
        let [bytes] = extract(blob);
        const headers = {"content-type":blob.type};
        if (range !== null) {
            const match = /^bytes[ \t]*=[ \t]*(\d*)[ \t]*-[ \t]*(\d*)$/.exec(range);
            if (!match || (!match[1] && !match[2])) throw TypeError("Invalid byte range");
            const size = bytes.length;
            const start = match[1] ? Number(match[1]) : Math.max(0,size-Number(match[2]));
            const end = match[1] && match[2] ? Math.min(size-1,Number(match[2])) : size-1;
            if (start > end) throw TypeError("Unsatisfiable byte range");
            headers["content-range"] = "bytes " + start + "-" + end + "/" + size;
            bytes = bytes.subarray(start,end+1);
        }
        headers["content-length"] = String(bytes.length);
        return localResponse(url,bytes,headers,range === null ? 200 : 206);
    }
    function readData(url) {
        const comma = url.indexOf(",");
        if (comma < 0) throw TypeError("Invalid data URL");
        let type = url.slice(5,comma).trim();
        const encoded = /;base64$/i.test(type);
        if (encoded) type = type.slice(0,-7);
        const raw = new TextEncoder().encode(url.slice(comma+1).split("#")[0]);
        let length = 0, text = "";
        for (let i=0;i<raw.length;i++) {
            let byte = raw[i];
            if (byte === 37 && i+2 < raw.length) {
                const hex = String.fromCharCode(raw[i+1],raw[i+2]);
                if (/^[0-9a-f]{2}$/i.test(hex)) { byte=parseInt(hex,16); i+=2; }
            }
            if (encoded) text += String.fromCharCode(byte);
            else raw[length++] = byte;
        }
        const bytes = encoded ? Uint8Array.from(atob(text),c=>c.charCodeAt(0)) : raw.subarray(0,length);
        return localResponse(url,bytes,{"content-type":type || "text/plain;charset=US-ASCII"});
    }
    window.workerHelpers = {extract, readLocal: url => bodies.get(url.startsWith("blob:") ? readBlob(url, null) : readData(url)).bytes};
    if (!request) return;
    window.fetch = function fetch(input, options = {}) {
        if (!arguments.length) return Promise.reject(TypeError("Missing URL"));
        return send(input, options, 0);
    };
    if (window.bindXHR) {
        window.bindXHR(extract, send);
        delete window.bindXHR;
    }
    async function send(input, options, timeout) {
        const source = input instanceof Request ? input : null;
        const credentials = credentialsMode(options.credentials === undefined ? source?.credentials : options.credentials);
        const method = String(options.method ?? source?.method ?? "GET").toUpperCase();
        const headers = options.headers ?? source?.headers;
        const signal = options.signal === undefined ? source?.signal : options.signal;
        if (!["GET", "HEAD", "POST", "PUT", "PATCH", "DELETE"].includes(method) ||
            (options.redirect ?? source?.redirect ?? "follow") !== "follow" ||
            (options.integrity ?? source?.integrity) || (signal != null && !(signal instanceof AbortSignal))) {
            throw TypeError("Unsupported fetch options");
        }
        const url = source ? source.url : worker ? new URL(input, location.href).href : String(input);
        signal?.throwIfAborted();
        const sent = new Headers(headers ?? {});
        let bytes = null;
        if (options.body instanceof ReadableStream) {
            if (options.duplex !== "half" || options.keepalive || options.mode === "no-cors" || options.body.locked || disturbed.has(options.body)) throw TypeError("Invalid stream request");
            bytes = options.body;
        } else if (options.body != null) {
            let type;
            [bytes, type] = extract(options.body);
            if (type && !sent.has("content-type")) sent.set("content-type", type);
        } else if (source && unread(source) !== null) bytes = consume(source);
        if (bytes !== null && (method === "GET" || method === "HEAD")) throw TypeError("Unexpected body");
        if (method === "GET" && url.startsWith("blob:")) return readBlob(url,sent.get("range"));
        if (url.startsWith("data:")) return readData(url);
        const streaming = bytes instanceof ReadableStream;
        if (streaming) bytes = await drain(bytes, signal);
        signal?.throwIfAborted();
        const pending = request(url, method, JSON.stringify([...sent]), bytes, bytes?.byteLength ?? 0, credentials, timeout, false);
        const stop = () => cancel(pending);
        signal?.addEventListener("abort", stop);
        let result;
        try {
            result = await pending;
            signal?.throwIfAborted();
        } finally {
            signal?.removeEventListener("abort", stop);
        }
        if (!result || streaming && result.status === 401) throw new TypeError("Failed to fetch");
        const response = Object.create(Response.prototype);
        const fields = new Headers(result.headers);
        responseData(response, result.url, result.status, result.statusText, fields);
        immutable.add(fields);
        bodies.set(response, {bytes: result.body === null ? null : new Uint8Array(result.body), used:false});
        return response;
    };
    // Frames are read with this even if the page puts its own in place of fetch.
    if (!worker) host.frameFetch = window.fetch;
    // The bytes of a font, which the host loads as it does those of the page's rules.
    host.fetchFont = async url => {
        if (url.startsWith("blob:")) return bodies.get(readBlob(url, null)).bytes;
        const pending = request(url, "GET", "[]", null, 0, "omit", 0, true);
        if (!pending) return; // It was not sent.
        const result = await pending;
        return result?.status === 200 && result.body ? new Uint8Array(result.body) : null;
    };
})(globalThis.queueFetch, globalThis.cancelFetch);
