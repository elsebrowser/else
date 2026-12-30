// XMLHttpRequest uses the same broker and page limits
// as fetch. A controller identifies a particular send across open/abort.
window.installXHR = () => {
    window.ProgressEvent = class ProgressEvent extends Event {
        constructor(type, init = {}) {
            super(type, init);
            this.lengthComputable = !!init.lengthComputable;
            this.loaded = Number(init.loaded ?? 0);
            this.total = Number(init.total ?? 0);
        }
    };
    // FileReader reads a blob, which is all in memory, and says how it went.
    const readers = new WeakMap();
    window.FileReader = class FileReader extends EventTarget {
        constructor() {
            super();
            readers.set(this,{state:0,result:null,error:null,turn:0,handlers:{}});
        }
        get readyState() { return readers.get(this).state; }
        get result() { return readers.get(this).result; }
        get error() { return readers.get(this).error; }
        #read(blob, convert) {
            const reader = readers.get(this);
            if (!(blob instanceof Blob)) throw TypeError("Expected a blob");
            if (reader.state === 1) throw new DOMException("Already reading","InvalidStateError");
            const turn = ++reader.turn;
            Object.assign(reader,{state:1,result:null,error:null});
            const current = () => reader.turn === turn;
            const tell = (type,loaded) => {
                if (current()) this.dispatchEvent(new ProgressEvent(type,{lengthComputable:true,loaded,total:blob.size}));
            };
            blob.bytes().then(bytes => setTimeout(() => {
                if (!current()) return;
                tell("loadstart",0);
                if (!current()) return;
                try { reader.result = convert(bytes); }
                catch (error) { reader.error = new DOMException(String(error),"NotReadableError"); }
                if (!reader.error && bytes.length) tell("progress",bytes.length);
                if (!current()) return;
                reader.state = 2;
                tell(reader.error ? "error" : "load",bytes.length);
                if (reader.state !== 1) tell("loadend",bytes.length);
            },0));
        }
        readAsArrayBuffer(blob) { this.#read(blob, bytes => bytes.buffer); }
        readAsBinaryString(blob) { this.#read(blob, binary); }
        readAsText(blob) { this.#read(blob, bytes => new TextDecoder().decode(bytes)); }
        readAsDataURL(blob) {
            this.#read(blob, bytes => "data:" + (blob.type || "application/octet-stream") + ";base64," + btoa(binary(bytes)));
        }
        abort() {
            const reader = readers.get(this);
            if (reader.state !== 1) { reader.result = null; return; }
            const turn = ++reader.turn;
            Object.assign(reader,{state:2,result:null,error:new DOMException("Stopped","AbortError")});
            this.dispatchEvent(new ProgressEvent("abort"));
            if (reader.turn === turn) this.dispatchEvent(new ProgressEvent("loadend"));
        }
    };
    function binary(bytes) {
        let text = "";
        for (let i=0; i<bytes.length; i+=8192) text += String.fromCharCode(...bytes.subarray(i,i+8192));
        return text;
    }
    ["EMPTY","LOADING","DONE"].forEach((name,value) => {
        for (const on of [FileReader,FileReader.prototype]) Object.defineProperty(on,name,{value,enumerable:true});
    });
    for (const type of ["loadstart","progress","load","abort","error","loadend"]) Object.defineProperty(FileReader.prototype,"on"+type,{
        configurable:true, enumerable:true,
        get() { return readers.get(this).handlers[type]?.handler ?? null; },
        set(handler) {
            const {handlers} = readers.get(this);
            if (typeof handler !== "function") handler = null;
            if (handlers[type]) { handlers[type].handler = handler; return; }
            const held = handlers[type] = {handler};
            this.addEventListener(type,event => held.handler?.call(this,event));
        }
    });
    let extract, request;
    window.bindXHR = (encode, send) => { extract = encode; request = send; };
    class XMLHttpRequestEventTarget extends EventTarget {
        constructor() {
            super();
            if (new.target === XMLHttpRequestEventTarget) throw TypeError("Illegal constructor");
        }
    }
    const token = {};
    class XMLHttpRequestUpload extends XMLHttpRequestEventTarget {
        constructor(key) {
            super();
            if (key !== token) throw TypeError("Illegal constructor");
        }
    }
    class XMLHttpRequest extends XMLHttpRequestEventTarget {
        #upload = new XMLHttpRequestUpload(token);
        #uploadSize = null;
        #timeout = 0;
        #started;
        #timer;
        get upload() { return this.#upload; }
        get timeout() { return this.#timeout; }
        set timeout(ms) {
            this.#timeout = ms >>> 0;
            if (this.#active) this.#schedule(this.#active);
        }
        #schedule(controller) {
            clearTimeout(this.#timer);
            if (!this.#timeout) return;
            const left = this.#timeout - (Date.now() - this.#started);
            this.#timer = setTimeout(() => {
                if (this.#active === controller && !this.#expired()) this.#schedule(controller);
            }, left);
        }
        #expired() {
            if (!this.#timeout || Date.now() - this.#started < this.#timeout) return false;
            this.#active.abort();
            this.#clear();
            this.#finish("timeout");
            return true;
        }
        #state = 0;
        #method;
        #url;
        #headers;
        #credentials = false;
        #active;
        #reply;
        #body = null;
        #type = "";
        get readyState() { return this.#state; }
        get status() { return this.#reply?.status ?? 0; }
        get statusText() { return this.#reply?.statusText ?? ""; }
        get responseURL() { return this.#reply?.url ?? ""; }
        get responseType() { return this.#type; }
        set responseType(value) {
            if (this.#state >= 3) throw new DOMException("Already receiving data", "InvalidStateError");
            if (["", "text", "json", "blob", "arraybuffer"].includes(value)) this.#type = value;
        }
        get responseText() {
            if (this.#type && this.#type !== "text") throw new DOMException("Not a text response", "InvalidStateError");
            return this.#body ?? "";
        }
        get response() {
            return !this.#type || this.#type === "text" ? this.responseText : this.#body;
        }
        get withCredentials() { return this.#credentials; }
        set withCredentials(value) { this.#credentials = !!value; }
        getResponseHeader(name) { return this.#reply?.headers.get(name) ?? null; }
        getAllResponseHeaders() {
            let text = "";
            for (const [name, value] of this.#reply?.headers ?? []) text += name + ": " + value + "\r\n";
            return text;
        }
        #change(state) {
            this.#state = state;
            this.dispatchEvent(new Event("readystatechange"));
        }
        #clear() {
            this.#reply = undefined;
            this.#body = null;
        }
        open(method, url, async = true, user = null, password = null) {
            if (arguments.length < 2) throw TypeError("Missing URL");
            method = String(method).toUpperCase();
            if (!async || !["GET","HEAD","POST"].includes(method) || user != null || password != null)
                throw new DOMException("Only anonymous asynchronous GET, HEAD and POST are available", "NotSupportedError");
            clearTimeout(this.#timer);
            this.#active?.abort();
            this.#active = null;
            this.#clear();
            this.#method = method;
            this.#url = String(url);
            this.#headers = new Headers();
            if (this.#state !== 1) this.#change(1);
        }
        setRequestHeader(name, value) {
            if (this.#state !== 1 || this.#active) throw new DOMException("Not open", "InvalidStateError");
            this.#headers.append(name, value);
        }
        send(body = null) {
            if (this.#state !== 1 || this.#active) throw new DOMException("Not open", "InvalidStateError");
            if (this.#method !== "POST") body = null;
            const [bytes, type] = extract(body);
            if (type && !this.#headers.has("content-type")) this.#headers.set("content-type", type);
            const controller = this.#active = new AbortController();
            this.#started = Date.now();
            this.#schedule(controller);
            this.#uploadSize = bytes?.byteLength ?? null;
            this.dispatchEvent(new ProgressEvent("loadstart"));
            if (bytes && this.#active === controller)
                this.#upload.dispatchEvent(new ProgressEvent("loadstart", {total:bytes.byteLength, lengthComputable:bytes.byteLength > 0}));
            if (this.#active === controller) this.#receive(controller, bytes);
        }
        #completeUpload(type) {
            const size = this.#uploadSize;
            if (size === null) return;
            this.#uploadSize = null;
            const progress = type === "load" ? {loaded:size, total:size, lengthComputable:size > 0} : {};
            if (type === "load") this.#upload.dispatchEvent(new ProgressEvent("progress", progress));
            this.#upload.dispatchEvent(new ProgressEvent(type, progress));
            this.#upload.dispatchEvent(new ProgressEvent("loadend", progress));
        }
        #finish(type, progress) {
            clearTimeout(this.#timer);
            this.#active = null;
            this.#change(4);
            this.#completeUpload(type);
            this.dispatchEvent(new ProgressEvent(type, progress));
            this.dispatchEvent(new ProgressEvent("loadend", progress));
        }
        abort() {
            this.#clear();
            if (this.#active) {
                this.#active.abort();
                this.#finish("abort");
            }
            if (this.#state === 4) this.#state = 0;
        }
        async #receive(controller, body) {
            try {
                const reply = await request(this.#url, {method:this.#method, headers:this.#headers, body, credentials:this.#credentials ? "include" : "same-origin", signal:controller.signal}, this.#timeout);
                if (this.#active !== controller || this.#expired()) return;
                // The broker returns a buffered response, so it confirms
                // completion of the whole upload in one progress event.
                this.#completeUpload("load");
                if (this.#active !== controller) return;
                this.#reply = reply;
                this.#change(2);
                if (this.#active !== controller) return;
                const bytes = await reply.bytes();
                if (this.#active !== controller) return;
                const progress = {loaded:bytes.length, total:bytes.length, lengthComputable:bytes.length > 0};
                if (bytes.length) this.#change(3);
                if (this.#active !== controller) return;
                switch (this.#type) {
                case "arraybuffer": this.#body = bytes.buffer; break;
                case "blob": this.#body = new Blob([bytes], {type:reply.headers.get("content-type") ?? ""}); break;
                case "json":
                    try { this.#body = JSON.parse(new TextDecoder().decode(bytes)); }
                    catch { this.#body = null; }
                    break;
                default: this.#body = new TextDecoder().decode(bytes);
                }
                if (bytes.length) this.dispatchEvent(new ProgressEvent("progress", progress));
                if (this.#active === controller) this.#finish("load", progress);
            } catch {
                if (this.#active !== controller || this.#expired()) return;
                this.#clear();
                this.#finish("error");
            }
        }
    }
    for (const target of [XMLHttpRequest, XMLHttpRequest.prototype]) {
        for (const [value,key] of ["UNSENT","OPENED","HEADERS_RECEIVED","LOADING","DONE"].entries())
            Object.defineProperty(target, key, {value, enumerable:true});
    }
    Object.assign(window, {XMLHttpRequest, XMLHttpRequestEventTarget, XMLHttpRequestUpload});
};
