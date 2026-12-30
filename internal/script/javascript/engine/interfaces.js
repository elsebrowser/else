// Install Web IDL interface tags on prototypes in each realm. Leave existing
// tags and interfaces that aren't exposed in this realm alone.
for (const name of [
    "Navigator", "WorkerNavigator", "Crypto", "DOMException", "Event", "EventTarget",
    "MessageEvent", "ProgressEvent", "Worker", "SharedWorker", "WorkerLocation",
    "BroadcastChannel", "MessageChannel", "MessagePort", "AbortSignal", "AbortController",
    "Performance", "PerformanceEntry", "PerformanceMark", "PerformanceMeasure",
    "PerformanceResourceTiming", "PerformanceNavigationTiming", "PerformanceObserver",
    "PerformanceObserverEntryList", "TextEncoder", "TextDecoder", "URL", "URLSearchParams",
    "Blob", "File", "FormData", "Headers", "Request", "Response", "ReadableStream",
    "ReadableStreamDefaultReader", "WritableStream", "WritableStreamDefaultWriter",
    "TransformStream", "TransformStreamDefaultController", "TextEncoderStream",
    "XMLHttpRequest", "XMLHttpRequestUpload", "XMLHttpRequestEventTarget",
    "RTCPeerConnection", "RTCDataChannel"
]) {
    const proto = Object.getOwnPropertyDescriptor(globalThis, name)?.value?.prototype;
    if (proto && !Object.hasOwn(proto, Symbol.toStringTag))
        Object.defineProperty(proto, Symbol.toStringTag, {value: name, configurable: true});
}

// The members of an interface are enumerable, and named for what they are. The
// interfaces themselves are not enumerable. None of these can be made by a
// page, or read from a prototype.
{
    const below = Object.prototype.isPrototypeOf;
    const globals = Object.getOwnPropertyNames(globalThis).filter(name => /^[A-Z]/.test(name));
    for (const name of globals) if (Object.prototype.propertyIsEnumerable.call(globalThis, name)) Object.defineProperty(globalThis, name, {enumerable: false});
    const guarded = ["StyleSheet", "CSSStyleSheet", "StyleSheetList", "CSSRuleList", "CSSRule", "CSSGroupingRule", "MediaList", "MouseEvent", "Screen"];
    const unmade = ["MediaQueryList", "CaretPosition", "CSSStyleDeclaration", "CSSStyleProperties", "CSSPageDescriptors", "CSSFontFaceDescriptors", "CSSPositionTryDescriptors"];
    const box = ["getBoundingClientRect", "getClientRects", "scroll", "scrollBy", "scrollTo", "elementFromPoint", "elementsFromPoint", "sheet", "style"];
    const some = {Element: ["checkVisibility", "currentCSSZoom", "part", "scrollIntoView", "scrollLeft", "scrollTop", ...box], HTMLElement: ["offsetParent", ...box],
        HTMLImageElement: ["x", "y"], HTMLLinkElement: box, HTMLStyleElement: box, MathMLElement: box, Range: box, ShadowRoot: ["adoptedStyleSheets", "styleSheets", ...box],
        Document: ["adoptedStyleSheets", "caretPositionFromPoint", "scrollingElement", "styleSheets", ...box]};
    const named = (run, name) => { if (run.name !== name) Object.defineProperty(run, "name", {value: name}); };
    const guard = (proto, run) => {
        const checked = function() {
            if (!below.call(proto, this)) throw TypeError("Illegal invocation");
            return run.apply(this, arguments);
        };
        if (run.length) Object.defineProperty(checked, "length", {value: run.length});
        return checked;
    };
    for (const name of [...guarded, ...unmade, ...Object.keys(some), "MediaQueryListEvent", "VisualViewport",
        "CSSFontFeatureValuesMap", "CSSNestedDeclarations", ...globals.filter(name => /^CSS.+Rule$/.test(name) && !guarded.includes(name))]) {
        const type = Object.getOwnPropertyDescriptor(globalThis, name)?.value, proto = type?.prototype;
        if (!proto) continue;
        const check = guarded.includes(name);
        if (unmade.includes(name)) Object.defineProperty(type, "length", {value: 0});
        if (!Object.hasOwn(proto, Symbol.toStringTag)) Object.defineProperty(proto, Symbol.toStringTag, {value: name, configurable: true});
        for (const key of some[name] ?? Object.getOwnPropertyNames(proto)) {
            const member = Object.getOwnPropertyDescriptor(proto, key);
            if (key === "constructor" || !member?.configurable) continue;
            if (check && key !== "replace") { // an async method rejects by itself
                if (member.get) member.get = guard(proto, member.get);
                if (member.set) member.set = guard(proto, member.set);
                if (typeof member.value === "function") member.value = guard(proto, member.value);
            }
            if (member.get) named(member.get, "get " + key);
            if (member.set) named(member.set, "set " + key);
            if (typeof member.value === "function") named(member.value, key);
            member.enumerable = true;
            Object.defineProperty(proto, key, member);
        }
    }
}
