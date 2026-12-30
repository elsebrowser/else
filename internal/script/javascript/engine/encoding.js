((encode, decode, binary) => {
    delete globalThis.encodeUTF8;
    delete globalThis.decodeUTF8;
    const Bytes = Uint8Array;
    const typed = Object.getPrototypeOf(Bytes.prototype);
    // Capture the native getters before page scripts can override them.
    const getter = (proto, key) => Function.call.bind(Object.getOwnPropertyDescriptor(proto, key).get);
    const length = getter(typed, "byteLength");
    const backing = getter(typed, "buffer");
    const immutable = getter(ArrayBuffer.prototype, "immutable");
    const tag = getter(typed, Symbol.toStringTag);
    const view = ArrayBuffer.isView;
    const detached = getter(ArrayBuffer.prototype, "detached");
    const offset = getter(typed, "byteOffset");
    const dataBuffer = getter(DataView.prototype, "buffer");
    const dataOffset = getter(DataView.prototype, "byteOffset");
    const dataLength = getter(DataView.prototype, "byteLength");
    function bytesOf(input) {
        if (!view(input)) return detached(input) ? new Bytes() : new Bytes(input);
        if (tag(input)) {
            const buffer = backing(input);
            return detached(buffer) ? new Bytes() : new Bytes(buffer, offset(input), length(input));
        }
        const buffer = dataBuffer(input);
        return detached(buffer) ? new Bytes() : new Bytes(buffer, dataOffset(input), dataLength(input));
    }
    const string = value => `${value}`;

    delete globalThis.binaryString;
    function convert(args, encode) {
        if (!args.length) throw TypeError("Missing input");
        const value = binary(string(args[0]), encode);
        if (value === null) throw new DOMException("Invalid binary string", "InvalidCharacterError");
        return value;
    }
    window.btoa = function btoa(input) { return convert(arguments, true); };
    window.atob = function atob(input) { return convert(arguments, false); };

    window.TextEncoder = class TextEncoder {
        get encoding() { return "utf-8"; }
        encode(input = "") { return new Bytes(encode(string(input))); }
        encodeInto(input, destination) {
            const text = string(input);
            if (tag(destination) !== "Uint8Array") throw TypeError("Expected Uint8Array");
            if (immutable(backing(destination))) throw TypeError("Immutable destination");
            return encode(text, destination, length(destination));
        }
    };

    window.TextDecoder = class TextDecoder {
        #fatal;
        #ignoreBOM;
        #bomSeen = false;
        #pending = new Bytes();
        constructor(label = "utf-8", options = {}) {
            const name = string(label).replace(/^[\t\n\f\r ]+|[\t\n\f\r ]+$/g, "").toLowerCase();
            if (!["utf-8", "utf8", "unicode-1-1-utf-8", "unicode11utf8", "unicode20utf8", "x-unicode20utf8"].includes(name))
                throw RangeError("Unsupported encoding");
            this.#fatal = !!options?.fatal;
            this.#ignoreBOM = !!options?.ignoreBOM;
        }
        get encoding() { return "utf-8"; }
        get fatal() { return this.#fatal; }
        get ignoreBOM() { return this.#ignoreBOM; }
        decode(input = new Bytes(), options = {}) {
            const stream = !!options?.stream;
            let bytes = bytesOf(input);
            if (this.#pending.length) {
                const joined = new Bytes(this.#pending.length + bytes.length);
                joined.set(this.#pending);
                joined.set(bytes, this.#pending.length);
                bytes = joined;
            }
            const result = decode(bytes, length(bytes), stream, this.#fatal);
            this.#pending = result?.pending ? bytes.slice(-result.pending) : new Bytes();
            if (!result) {
                this.#bomSeen = false;
                throw TypeError("Malformed UTF-8");
            }
            const text = result.text;
            const strip = !this.#ignoreBOM && !this.#bomSeen && text[0] === "\uFEFF";
            this.#bomSeen = stream && (this.#bomSeen || text.length > 0);
            return strip ? text.slice(1) : text;
        }
    };
})(encodeUTF8, decodeUTF8, binaryString);
