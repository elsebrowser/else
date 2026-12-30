// A page that asks for more memory than there is gets an error it can catch,
// as a browser gives, and its other scripts go on.
(() => {
    const most = 1 << 28;
    // A resizable buffer can have both fixed and length-tracking views
    // with the same current length. Preserve the constructor choice for cloning.
    const tracking = new WeakMap();
    globalThis.trackingViews = tracking;
    const guard = (base, size) => {
        const guarded = new Proxy(base, {construct(target, args, fresh) {
            const n = args[0];
            if (typeof n === "number" && n * size > most) throw new RangeError("Array buffer allocation failed");
            const result = Reflect.construct(target,args,fresh);
            if (typeof n==="object" && n!==null && ArrayBuffer.isView(result) && result.buffer.resizable) {
                const auto = args[2]===undefined;
                tracking.set(result,{auto, minimum:result.byteOffset + (auto ? 0 : result.byteLength)});
            }
            return result;
        }});
        Object.defineProperty(base.prototype, "constructor", {value: guarded, writable: true, configurable: true});
        Object.defineProperty(globalThis, base.name, {value: guarded, writable: true, configurable: true});
    };
    guard(ArrayBuffer, 1);
    guard(DataView, 1);
    if (typeof SharedArrayBuffer === "function") guard(SharedArrayBuffer, 1);
    for (const name of ["Int8Array", "Uint8Array", "Uint8ClampedArray", "Int16Array", "Uint16Array", "Int32Array", "Uint32Array", "Float16Array", "Float32Array", "Float64Array", "BigInt64Array", "BigUint64Array"]) {
        if (typeof globalThis[name] === "function") guard(globalThis[name], globalThis[name].BYTES_PER_ELEMENT);
    }
})();
