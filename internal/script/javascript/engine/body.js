((parseMultipart) => {
    delete globalThis.parseMultipart;
    const encoder = new TextEncoder(), decoder = new TextDecoder();
    const Bytes = Uint8Array;
    const byteLength = Function.call.bind(Object.getOwnPropertyDescriptor(
        Object.getPrototypeOf(Bytes.prototype), "byteLength").get);
    const usv = value => String(value).toWellFormed();
    const data = new WeakMap();
    function partBytes(part, native = false) {
        if (data.has(part)) return data.get(part);
        if (part instanceof ArrayBuffer) return new Bytes(part);
        if (ArrayBuffer.isView(part)) return new Bytes(part.buffer, part.byteOffset, part.byteLength);
        const text = usv(part);
        return encoder.encode(native ? text.replace(/\r\n?/g, "\n") : text);
    }
    class Blob {
        #type;
        constructor(parts = [], options = {}) {
            if (Object(parts) !== parts || !parts[Symbol.iterator]) throw TypeError("Expected blob parts");
            const endings = options?.endings ?? "transparent";
            if (endings !== "transparent" && endings !== "native") throw TypeError("Invalid endings");
            const type = String(options?.type ?? "");
            this.#type = /[^\x20-\x7e]/.test(type) ? "" : type.toLowerCase();
            const chunks = Array.from(parts, part => partBytes(part, endings === "native"));
            const bytes = new Bytes(chunks.reduce((size, chunk) => size + chunk.length, 0));
            let offset = 0;
            for (const chunk of chunks) {
                bytes.set(chunk, offset);
                offset += chunk.length;
            }
            data.set(this, bytes);
        }
        get type() { return this.#type; }
        get size() { return data.get(this).length; }
        slice(start = 0, end = this.size, type = "") {
            return new Blob([data.get(this).subarray(start, end)], {type});
        }
        stream() {
            const bytes = data.get(this);
            if (!bytes) throw TypeError("Expected a Blob");
            let offset = 0;
            return new ReadableStream({
                pull(controller) {
                    const end = Math.min(bytes.length, offset + 65536);
                    if (end > offset) controller.enqueue(bytes.slice(offset, end));
                    offset = end;
                    if (offset === bytes.length) controller.close();
                }
            });
        }
        async text() { return decoder.decode(data.get(this)); }
        async bytes() { return data.get(this).slice(); }
        async arrayBuffer() { return data.get(this).slice().buffer; }
    }
    class File extends Blob {
        constructor(parts, name, options = {}) {
            if (arguments.length < 2) throw TypeError("Missing file name");
            super(parts, options);
            Object.defineProperties(this, {
                name: {value:usv(name)}, lastModified: {value:options?.lastModified === undefined ? Date.now() : Math.trunc(options.lastModified)}
            });
        }
    }
    function entry(args) {
        const [name, value, filename] = args;
        if (args.length < 2 || (args.length > 2 && !(value instanceof Blob))) throw TypeError("Invalid form entry");
        if (!(value instanceof Blob)) return [usv(name), usv(value)];
        if (value instanceof File && filename === undefined) return [usv(name), value];
        return [usv(name), new File([value], filename === undefined ? "blob" : filename,
            {type:value.type, lastModified:value.lastModified})];
    }
    class FormData {
        #entries = [];
        constructor(form, submitter = null) {
            if (form === undefined) return;
            if (!(form instanceof Element) || form.localName !== "form") throw TypeError("Expected form");
            if (submitter !== null) {
                if (!submitter.matches?.('button:not([type]),button[type=submit],input[type=submit],input[type=image]'))
                    throw TypeError("Expected submit button");
                if (submitter.closest("form") !== form) throw new DOMException("Wrong form", "NotFoundError");
            }
            for (const field of form.querySelectorAll("input,textarea,select,button")) {
                const name = field.getAttribute("name"), type = field.type.toLowerCase();
                if (!name || field.disabled || field.closest("fieldset[disabled],datalist")) continue;
                if (field !== submitter && (field.localName === "button" || ["submit","reset","image","button"].includes(type))) continue;
                if (type === "checkbox" || type === "radio") {
                    if (field.checked) this.append(name, field.getAttribute("value") ?? "on");
                } else if (field.localName === "select") {
                    for (const o of field.selectedOptions) if (!o.disabled && !o.closest("optgroup[disabled]"))
                        this.append(name, o.value);
                } else if (type === "file") {
                    if (field.files.length) for (const file of field.files) this.append(name,file);
                    else this.append(name, new File([], "", {type:"application/octet-stream"}));
                }
                else this.append(name, field.value);
            }
            form.dispatchEvent(new FormDataEvent("formdata", {formData:this, bubbles:true}));
        }
        append(name, value) { this.#entries.push(entry(arguments)); }
        set(name, value) {
            const pair = entry(arguments);
            const index = this.#entries.findIndex(([key]) => key === pair[0]);
            this.delete(pair[0]);
            this.#entries.splice(index < 0 ? this.#entries.length : index, 0, pair);
        }
        delete(name) {
            name = usv(name);
            this.#entries = this.#entries.filter(([key]) => key !== name);
        }
        get(name) {
            name = usv(name);
            return this.#entries.find(([key]) => key === name)?.[1] ?? null;
        }
        getAll(name) {
            name = usv(name);
            return this.#entries.filter(([key]) => key === name).map(pair => pair[1]);
        }
        has(name) { return this.get(name) !== null; }
        *entries() { for (let i = 0; i < this.#entries.length; i++) yield this.#entries[i].slice(); }
        *keys() { for (const [key] of this) yield key; }
        *values() { for (const [, value] of this) yield value; }
        forEach(callback, receiver) {
            if (typeof callback !== "function") throw TypeError("Expected function");
            for (const [key, value] of this) callback.call(receiver, value, key, this);
        }
    }
    FormData.prototype[Symbol.iterator] = FormData.prototype.entries;
    class FormDataEvent extends Event {
        constructor(type, init) {
            super(type, init);
            if (!(init?.formData instanceof FormData)) throw TypeError("Expected FormData");
            this.formData = init.formData;
        }
    }
    function multipart(form) {
        const boundary = "----" + crypto.randomUUID();
        const parts = [];
        const lines = text => text.replace(/\r\n|\r|\n/g, "\r\n");
        const quote = text => text.replace(/"/g, "%22").replace(/\r/g, "%0D").replace(/\n/g, "%0A");
        for (const [key, value] of form) {
            parts.push("--" + boundary + '\r\nContent-Disposition: form-data; name="' + quote(lines(key)) + '"');
            if (value instanceof File) {
                parts.push('; filename="' + quote(value.name) + '"\r\nContent-Type: ' + (value.type || "application/octet-stream"));
            }
            parts.push("\r\n\r\n", typeof value === "string" ? lines(value) : value, "\r\n");
        }
        parts.push("--" + boundary + "--\r\n");
        return [data.get(new Blob(parts)), "multipart/form-data; boundary=" + boundary];
    }
    function extract(body) {
        if (body == null) return [null, ""];
        if (body instanceof FormData) return multipart(body);
        if (body instanceof Blob) return [data.get(body), body.type];
        if (body instanceof ArrayBuffer || ArrayBuffer.isView(body)) return [partBytes(body).slice(), ""];
        return [partBytes(body), body instanceof URLSearchParams ?
            "application/x-www-form-urlencoded;charset=UTF-8" : "text/plain;charset=UTF-8"];
    }
    function decodeForm(bytes, type) {
        const form = new FormData();
        const mime = type.split(";")[0].trim().toLowerCase();
        if (mime === "application/x-www-form-urlencoded") {
            for (const [name, value] of new URLSearchParams(decoder.decode(bytes))) form.append(name, value);
        } else if (mime === "multipart/form-data") {
            const parts = parseMultipart(type, bytes, byteLength(bytes));
            if (!parts) throw TypeError("Invalid multipart data");
            for (const [name, filename, contentType, buffer] of parts)
                form.append(name, filename === null ? decoder.decode(buffer) :
                    new File([buffer], filename, {type:contentType || "text/plain"}));
        } else throw TypeError("Expected form data");
        return form;
    }
    if (window.cloneHooks) Object.assign(window.cloneHooks,{Blob,File});
    Object.assign(window, {Blob, File, FormData, FormDataEvent, bodyHelpers:{extract, decodeForm}});
})(parseMultipart);
