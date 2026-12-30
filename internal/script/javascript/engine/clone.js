// Keep object identities inside the realm. Only the final buffer detachment
// needs the host, including buffers that originated in Go.
((detach) => {
    delete globalThis.detachBuffer;
    const canvas = globalThis.canvasTransfer;
    const {trackingViews,cloneFiles,ImageData,FileList} = globalThis;
    delete globalThis.trackingViews;
    delete globalThis.cloneFiles;
    delete globalThis.canvasTransfer;
    const invalid = () => { throw new DOMException("Value cannot be cloned", "DataCloneError"); };
    const get = (proto, key) => Function.call.bind(Object.getOwnPropertyDescriptor(proto, key).get);
    const length = get(ArrayBuffer.prototype, "byteLength");
    const immutable = get(ArrayBuffer.prototype, "immutable");
    const typedName = get(Object.getPrototypeOf(Uint8Array.prototype), Symbol.toStringTag);
    const views = new Map([Uint8Array, Int8Array, Uint8ClampedArray, Uint16Array, Int16Array,
        Uint32Array, Int32Array, BigUint64Array, BigInt64Array, Float32Array, Float64Array]
        .map(type => [type.name, type]));
    if (typeof Float16Array === "function") views.set("Float16Array", Float16Array);
    const errors = new Map([Error, TypeError, RangeError, EvalError, SyntaxError, URIError, ReferenceError]
        .map(type => [type.name, type]));
    const Bytes = Uint8Array;
    const PageMap = globalThis.Map, PageSet = globalThis.Set; // the kinds a page has and is given
    const def = Object.defineProperty;
    function checkBuffer(buffer) {
        try {
            if (immutable(buffer)) invalid();
            new Bytes(buffer, 0, 0); // Reject detached buffers, even empty ones.
        } catch { invalid(); }
    }

    // The writable kind of each comes before the one it extends.
    const geometry = [DOMPoint, DOMPointReadOnly, DOMRect, DOMRectReadOnly, DOMQuad, DOMMatrix, DOMMatrixReadOnly];
    const geometryFields = type => type === DOMQuad ? ["p1", "p2", "p3", "p4"] : "m11" in type.prototype ?
        ["is2D", ...Object.keys(type.prototype).filter(key => /^m\d\d$/.test(key))] : "x" in type.prototype && "z" in type.prototype ?
        ["x", "y", "z", "w"] : ["x", "y", "width", "height"];

    // Ports are made by workers.js, which passes them on.
    const hooks = window.cloneHooks = {clone, geometry, isPort: () => false,
        build: (at, fields) => built(geometry[at], fields),
        fieldsOf(source) {
            const type = geometry.find(type => source instanceof type), fields = {};
            for (const key of geometryFields(type)) fields[key] = get(Object.hasOwn(type.prototype, key) ? type.prototype : Object.getPrototypeOf(type.prototype), key)(source);
            return fields;
        }};
    const built = (type, fields) => (type.fromPoint || type.fromQuad || type.fromRect || type.fromMatrix).call(type, fields);
    window.structuredClone = function structuredClone(value, options = {}) {
        if (!arguments.length) throw TypeError("Missing value");
        return clone(value, options?.transfer).result;
    };
    function clone(value, transfer) {
        const buffers = new Set(), ports = new Map(), canvases = new Map(), streams = new Map();
        if (transfer !== undefined) {
            for (const buffer of transfer) {
                if (buffers.has(buffer) || ports.has(buffer)) invalid();
                if (hooks.streams?.has(buffer)) {
                    if (streams.has(buffer) || hooks.streams.locked(buffer)) invalid();
                    streams.set(buffer,hooks.streams.prepare(buffer));
                    continue;
                }
                if (canvas?.has(buffer)) {
                    if (canvases.has(buffer) || !canvas.ready(buffer)) invalid();
                    canvases.set(buffer,canvas.blank(buffer));
                    continue;
                }
                if (hooks.isPort(buffer)) {
                    if (!hooks.isLive(buffer)) invalid();
                    ports.set(buffer, hooks.blank());
                    continue;
                }
                checkBuffer(buffer);
                buffers.add(buffer);
            }
        }
        const seen = new Map();
        function copy(source) {
            if (typeof source === "function" || typeof source === "symbol") invalid();
            if (source === null || typeof source !== "object") return source;
            if (seen.has(source)) return seen.get(source);
            if (streams.has(source)) return streams.get(source).stream;
            if (canvases.has(source)) return canvases.get(source);
            if (ports.has(source)) return ports.get(source);
            if (source === window || source instanceof EventTarget || source instanceof Event ||
                source instanceof URL || source instanceof URLSearchParams ||
                source instanceof FormData || source instanceof AbortController || window.Storage && source instanceof window.Storage ||
                source instanceof Headers || source instanceof Request ||
                (typeof ReadableStream === "function" && source instanceof ReadableStream) ||
                (typeof WritableStream === "function" && source instanceof WritableStream) ||
                (typeof TextEncoderStream === "function" && source instanceof TextEncoderStream) ||
                (typeof TransformStream === "function" && source instanceof TransformStream) ||
                (typeof Response === "function" && source instanceof Response)) invalid();

            let result, properties = false;
            const {File,Blob} = hooks;
            if (canvas?.isBitmap(source)) {
                result = canvas.copyBitmap(source);
            } else if (FileList && source instanceof FileList) {
                result = cloneFiles(source,copy);
            } else if (ImageData && source instanceof ImageData) {
                result = new ImageData(copy(source.data),source.width,source.height);
            } else if (source instanceof File) {
                result = new File([source], source.name, {type:source.type, lastModified:source.lastModified});
            } else if (source instanceof Blob) {
                result = new Blob([source], {type:source.type});
            } else if (Array.isArray(source)) {
                result = new Array(source.length);
                properties = true;
            } else if (source instanceof PageMap) {
                result = new PageMap();
                seen.set(source, result);
                for (const [key,item] of [...source]) result.set(copy(key),copy(item));
                return result;
            } else if (source instanceof PageSet) {
                result = new PageSet();
                seen.set(source, result);
                for (const item of [...source]) result.add(copy(item));
                return result;
            } else if (source instanceof ArrayBuffer) {
                checkBuffer(source);
                result = new ArrayBuffer(length(source), source.resizable ? {maxByteLength:source.maxByteLength} : {});
                new Bytes(result).set(new Bytes(source));
            } else if (ArrayBuffer.isView(source)) {
                const original = trackingViews?.get(source);
                if (original && original.minimum > length(source.buffer)) invalid();
                const data = source instanceof DataView;
                let offset, size;
                try {
                    // Iterators validate typed arrays even when their apparent length is zero.
                    if (!data) Bytes.prototype.values.call(source);
                    offset = source.byteOffset;
                    size = data ? source.byteLength : source.length;
                } catch { invalid(); }
                const buffer = copy(source.buffer);
                const Type = data ? DataView : views.get(typedName(source));
                result = original?.auto ? new Type(buffer,offset) : new Type(buffer,offset,size);
            } else if (source instanceof Date) {
                result = new Date(Date.prototype.getTime.call(source));
            } else if (source instanceof RegExp) {
                result = new RegExp(source.source,source.flags);
            } else if (source instanceof DOMException) {
                result = new DOMException(source.message,source.name);
            } else if (source instanceof Error) {
                const Type = errors.get(source.name) || Error;
                result = Object.hasOwn(source,"message") ? new Type(source.message) : new Type();
                seen.set(source,result);
                if (Object.hasOwn(source,"cause"))
                    def(result,"cause",{value:copy(source.cause),writable:true,configurable:true});
                return result;
            } else if (source instanceof Boolean || source instanceof String ||
                       source instanceof Number || source instanceof BigInt) {
                result = Object(source.valueOf());
            } else if (geometry.some(type => source instanceof type)) {
                result = built(geometry.find(type => source instanceof type), hooks.fieldsOf(source));
            } else {
                if (Object.prototype.toString.call(source) !== "[object Object]") invalid();
                result = {};
                properties = true;
            }
            seen.set(source,result);
            if (properties) {
                for (const key of Object.keys(source)) {
                    if (!Object.hasOwn(source,key)) continue;
                    def(result,key,{value:copy(source[key]),enumerable:true,writable:true,configurable:true});
                }
            }
            return result;
        }
        const result = copy(value);
        // A getter during serialization can detach a buffer. Recheck the
        // complete transfer list before changing any source buffer.
        for (const from of canvases.keys()) if (!canvas.ready(from)) invalid();
        for (const from of streams.keys()) if (hooks.streams.locked(from)) invalid();
        const pending = [...buffers];
        for (let i=0; i<pending.length; i++) checkBuffer(pending[i]);
        for (let i=0; i<pending.length; i++) detach(pending[i]);
        for (const pending of streams.values()) pending.start();
        for (const [from, to] of canvases) canvas.move(from,to);
        for (const [from, to] of ports) hooks.move(from, to);
        return {result, ports: [...ports.values()]};
    }
})(detachBuffer);
