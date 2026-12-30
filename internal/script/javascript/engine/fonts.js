// The page's font faces as document.fonts: those of its @font-face rules, and
// those that scripts make. The browser loads the fonts of the page's own rules
// itself once scripts have run, so their faces count as loaded when the page
// has. A font is only fetched here for a face that a script made or added, or
// that it asks for, and text is measured with it from then on.
(() => {
    let loaded = false, observed = false;
    const doc = document, faces = new WeakMap(), states = new WeakMap(), token = {};
    const {Document, CSSStyleSheet, CSSFontFaceRule, CSSImportRule, CSSGroupingRule, CSSStyleRule, CSSMediaRule, CSSSupportsRule, matchMedia, CSS, DOMException, Event, dispatchTrusted} = window;
    const plain = name => name.replace(/^(["'])(.*)\1$/s, "$2").replace(/\\([0-9a-f]{1,6})\s?|\\(.)/gis, (_, hex, c) => c ?? String.fromCodePoint(parseInt(hex, 16)));
    const quoted = name => '"' + plain(name).replace(/["\\]/g, "\\$&").replace(/[\n\r\f]/g, c => "\\" + c.charCodeAt(0).toString(16) + " ") + '"';
    // Split a family list at the commas outside quotes.
    const families = list => (list.match(/(?:"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|[^,"'])+/gs) || []).map(name => plain(name.trim()).toLowerCase());
    const familyOf = face => plain(states.get(face).rule.style.getPropertyValue("font-family"));
    const word = "-?[a-z_\\u0080-\\uffff][-\\w\\u0080-\\uffff]*", unquoted = new RegExp(`^(?!(?:inherit|initial|unset|revert|revert-layer|default|serif|sans-serif|monospace|cursive|fantasy|system-ui|math|ui-[a-z-]+)$)${word}(?: ${word})*$`, "i");
    const descriptors = {
        family: ["font-family", ""], style: ["font-style", "normal"], weight: ["font-weight", "normal"],
        stretch: ["font-width", "normal"], width: ["font-width", "normal"], unicodeRange: ["unicode-range", "U+0-10FFFF"], variant: ["font-variant", "normal"],
        featureSettings: ["font-feature-settings", "normal"], variationSettings: ["font-variation-settings", "normal"],
        display: ["font-display", "auto"], ascentOverride: ["ascent-override", "normal"],
        descentOverride: ["descent-override", "normal"], lineGapOverride: ["line-gap-override", "normal"], sizeAdjust: ["size-adjust", "100%"]
    };
    // A value that isn't valid leaves the one that was there.
    function describe(rule, property, value) {
        const {style} = rule, old = style.getPropertyValue(property);
        style.removeProperty(property);
        style.setProperty(property, value);
        if (style.getPropertyValue(property)) return true;
        if (old) style.setProperty(property, old);
        return false;
    }
    const syntaxError = text => new DOMException(text, "SyntaxError");
    // What is called on the wrong kind of object.
    const illegal = () => TypeError("Illegal invocation");
    class FontFace {
        constructor(family, source, options = {}) {
            const connected = family === token;
            if (!connected && arguments.length < 2) throw TypeError("A FontFace needs a family and a source");
            const state = {status: "unloaded", connected};
            state.loaded = new Promise((resolve, reject) => Object.assign(state, {resolve, reject}));
            state.loaded.catch(() => {}); // A page need not ask how it went.
            states.set(this, state);
            if (connected) {
                state.rule = source;
                return;
            }
            // The face is a rule in a sheet of its own.
            state.base = doc.baseURI;
            state.sheet = new CSSStyleSheet();
            state.sheet.replaceSync("@font-face { font-family: a }");
            state.rule = state.sheet.cssRules[0];
            describe(state.rule, "font-family", quoted(String(family)));
            for (const [name, [property]] of Object.entries(descriptors)) {
                const value = name === "family" ? undefined : options?.[name];
                if (value !== undefined && !describe(state.rule, property, String(value)))
                    return settle(this, syntaxError("Invalid " + name));
            }
            if (source instanceof ArrayBuffer || ArrayBuffer.isView(source)) {
                const bytes = ArrayBuffer.isView(source) ? new Uint8Array(source.buffer, source.byteOffset, source.byteLength) : new Uint8Array(source);
                const address = host.fontCall("fontData", "", bytes);
                if (!address) return settle(this, syntaxError("The data is not a font"));
                describe(state.rule, "src", `url("${address}")`);
                settle(this);
            } else if (!describe(state.rule, "src", String(source))) settle(this, syntaxError("Invalid source"));
        }
        get status() { return states.get(this).status; }
        get loaded() { return states.get(this)?.loaded ?? Promise.reject(illegal()); }
        load() {
            if (!states.has(this)) return Promise.reject(illegal());
            start(this);
            return this.loaded;
        }
    }
    for (const [name, [property, initial]] of Object.entries(descriptors)) {
        Object.defineProperty(FontFace.prototype, name, {configurable: true, enumerable: true, get() {
            // A name that a style rule would have to quote is given in quotes.
            if (name === "family") return (family => unquoted.test(family) ? family : quoted(family))(familyOf(this));
            return states.get(this).rule.style.getPropertyValue(property) || initial;
        }, set(value) {
            if (!describe(states.get(this).rule, property, name === "family" ? quoted(String(value)) : String(value))) throw syntaxError("Invalid " + name);
        }});
    }

    const added = new Set(), loading = new Set();
    let done = [], failed = [], completing = false, ready;
    function renew() {
        ready = {resolved: false};
        ready.promise = new Promise(resolve => { ready.resolve = resolve; });
    }
    renew();
    const fire = (type, fontfaces) => dispatchTrusted(fonts, new FontFaceSetLoadEvent(type, {fontfaces}));
    // The set is loading from when the first of its faces is until a task after
    // the last one ends.
    function begin(face) {
        if (!loading.size && !completing) {
            if (ready.resolved) renew();
            setTimeout(() => fire("loading", []), 0);
        }
        loading.add(face);
    }
    function complete() {
        if (loading.size || completing) return;
        completing = true;
        setTimeout(() => {
            completing = false;
            if (loading.size) return;
            const [loadedFaces, failedFaces] = [done, failed];
            done = [];
            failed = [];
            fire("loadingdone", loadedFaces);
            if (failedFaces.length) fire("loadingerror", failedFaces);
            isReady();
        }, 0);
    }
    function isReady() {
        if (!loaded || loading.size || completing || ready.resolved) return;
        ready.resolved = true;
        ready.resolve(fonts);
    }
    function settle(face, error) {
        const state = states.get(face);
        state.status = error ? "error" : "loaded";
        if (error) state.reject(error);
        else state.resolve(face);
        if (!loading.delete(face)) return;
        (error ? failed : done).push(face);
        complete();
    }
    function start(face) {
        const state = states.get(face);
        if (state.status !== "unloaded") return;
        state.status = "loading";
        if (state.connected || added.has(face)) begin(face);
        fetchFace(state).then(ok => settle(face, ok ? undefined : new DOMException("The font could not be loaded", "NetworkError")));
    }
    // Try each address in turn. The browser may have a font of the page's own
    // rules that scripts can't get, as from another origin, and what those rules
    // name on the system is not looked for here. Those faces count as loaded.
    async function fetchFace({rule, connected, base}) {
        const sources = host.fontCall("fontSources", rule.style.getPropertyValue("src"), base ?? rule.parentStyleSheet?.href ?? doc.baseURI) ?? [];
        if (connected && (!sources.length || !host.fetchFont)) return true;
        for (const url of sources) {
            if (host.fontCall("holdsFont", url)) return true;
            if (connected && !/^(blob|data):/.test(url) && new URL(url).origin !== location.origin) return true;
            let bytes = null;
            const from = performance.now();
            try { bytes = await host.fetchFont?.(url); } catch {}
            if (bytes) host.resourceTiming(url, "css", from);
            if (bytes === undefined && connected) return true;
            if (bytes && host.fontCall("addFont", url, bytes)) return true;
        }
        return false;
    }
    // Tell the page's timeline which address of a face the browser loaded.
    function timed(face) {
        const {rule} = states.get(face);
        if (!covers(face.unicodeRange, shown ??= [...new Set(doc.body?.textContent)].join(""))) return;
        const sources = host.fontCall("fontSources", rule.style.getPropertyValue("src"), rule.parentStyleSheet?.href ?? doc.baseURI) ?? [];
        const url = sources.find(url => host.fontCall("holdsFont", url));
        if (url && !url.startsWith("data:")) host.resourceTiming(url, "css", 0);
    }
    const used = face => host.fontCall("fontUsed", familyOf(face));
    // A face that a script added is loaded once an element is shown in it.
    function startUsed() {
        for (const face of added) if (face.status === "unloaded" && used(face)) start(face);
    }

    function collect(rules, out) {
        for (const rule of rules) {
            if (rule instanceof CSSFontFaceRule) {
                // A face needs a name and a source.
                if (!rule.style.getPropertyValue("font-family") || !rule.style.getPropertyValue("src")) continue;
                if (!faces.has(rule)) faces.set(rule, new FontFace(token, rule));
                out.push(faces.get(rule));
            } else if (rule instanceof CSSImportRule) {
                if (rule.styleSheet) fromSheet(rule.styleSheet, out);
            } else if (rule instanceof CSSGroupingRule && !(rule instanceof CSSStyleRule)) {
                // A font face cannot be nested inside a style rule. Avoid
                // materializing empty child lists for every selector.
                if (rule instanceof CSSMediaRule && !matchMedia(rule.media.mediaText).matches) continue;
                if (rule instanceof CSSSupportsRule && !CSS.supports(rule.conditionText)) continue;
                collect(rule.cssRules, out);
            }
        }
    }
    function fromSheet(sheet, out) {
        if (sheet.disabled || sheet.media.mediaText && !matchMedia(sheet.media.mediaText).matches) return;
        let rules;
        try { rules = sheet.cssRules; } catch { return; } // From another origin.
        collect(rules, out);
    }
    // The sheets that the page loaded with, whose fonts the browser loads.
    const first = new WeakSet();
    function connected() {
        observed = true;
        const out = [];
        for (const sheet of [...doc.styleSheets, ...doc.adoptedStyleSheets]) {
            const found = [];
            fromSheet(sheet, found);
            if (loaded) for (const face of found) {
                if (face.status !== "unloaded") continue;
                if (first.has(sheet.ownerNode ?? sheet)) {
                    if (used(face)) { // the browser loaded it for the page
                        begin(face);
                        timed(face);
                    }
                    settle(face);
                }
                else if (used(face)) start(face);
            }
            out.push(...found);
        }
        return out;
    }
    // Reading the timeline of a page with no fonts leaves its sheets alone.
    let asked = false, shown;
    host.timeFonts = () => {
        if (!loaded || asked) return;
        asked = true;
        if (host.fontCall("loadedFonts", "")) connected();
    };
    const current = () => [...connected(), ...added];

    const weights = value => {
        const list = value.split(/\s+/).map(w => w === "normal" ? 400 : w === "bold" || w === "bolder" ? 700 : w === "lighter" ? 100 : Number(w));
        return list.some(Number.isNaN) ? [1, 1000] : [list[0], list[1] ?? list[0]];
    };
    // How far a face is from a weight, in the order that CSS tries them.
    function weightRank(want, [low, high]) {
        const weight = Math.max(low, Math.min(want, high)), distance = Math.abs(weight - want);
        if (want < 400 && weight > want || want > 500 && weight < want) return 1000 + distance;
        if (want >= 400 && want <= 500) {
            if (weight > 500) return 2000 + distance;
            if (weight < want) return 1000 + distance;
        }
        return distance;
    }
    const covers = (ranges, text) => ranges.split(",").some(range => {
        const [low, high] = range.trim().slice(2).split("-");
        const from = parseInt(low.replace(/\?/g, "0"), 16), to = parseInt((high ?? low).replace(/\?/g, "F"), 16);
        return Array.from(text).some(c => c.codePointAt(0) >= from && c.codePointAt(0) <= to);
    });
    let probe;
    function blank() {
        const sheet = new CSSStyleSheet();
        sheet.replaceSync("a {}");
        return sheet.cssRules[0];
    }
    // The faces that text in a font shorthand would be drawn with.
    function matching(font, text = " ") {
        const {style} = probe ??= blank();
        style.font = "";
        style.font = String(font);
        const list = style.fontFamily;
        if (!list || /^(inherit|initial|unset|revert|revert-layer|default)$/i.test(list.trim()) || /\bvar\(/i.test(String(font)))
            throw syntaxError("Invalid font");
        const all = current(), slanted = style.fontStyle !== "normal", [weight] = weights(style.fontWeight), out = [];
        for (const family of new Set(families(list))) {
            let found = all.filter(face => familyOf(face).toLowerCase() === family);
            const styled = found.filter(face => (face.style !== "normal") === slanted);
            if (styled.length) found = styled;
            const ranks = found.map(face => weightRank(weight, host.fontCall("fontWeights", face.weight))), best = Math.min(...ranks);
            out.push(...found.filter((face, i) => ranks[i] === best && covers(face.unicodeRange, String(text))));
        }
        return out;
    }

    class FontFaceSetLoadEvent extends Event {
        #faces;
        constructor(type, init = {}) {
            super(type, init);
            this.#faces = Object.freeze([...init?.fontfaces ?? []]);
        }
        get fontfaces() { return this.#faces; }
    }
    // Web IDL members are enumerable, and their accessors are named for them.
    function listed(object, key) {
        const {get, set} = Object.getOwnPropertyDescriptor(object, key);
        if (get) Object.defineProperty(get, "name", {value: "get " + key});
        if (set) Object.defineProperty(set, "name", {value: "set " + key});
        Object.defineProperty(object, key, {enumerable: true});
    }
    const show = () => host.showFonts([...added].map(face => states.get(face).sheet));
    const handlers = {};
    // There is one set for each page.
    const own = set => { if (set !== fonts) throw illegal(); };
    const faceState = face => {
        const state = states.get(face);
        if (!state) throw TypeError("Expected a FontFace");
        return state;
    };
    const needsFont = count => { if (!count) throw TypeError("Expected a font"); };
    class FontFaceSet extends EventTarget {
        constructor() {
            if (arguments[0] !== token) throw TypeError("Illegal constructor");
            super();
        }
        get ready() {
            if (this !== fonts) return Promise.reject(illegal());
            if (loaded) connected();
            return ready.promise;
        }
        get status() { own(this); return loading.size || completing ? "loading" : "loaded"; }
        get size() { own(this); return current().length; }
        has(face) { own(this); faceState(face); return current().includes(face); }
        // Faces that belong to style sheets cannot be added or taken out.
        add(face) {
            own(this);
            const state = faceState(face);
            if (state.connected) throw new DOMException("The font belongs to a style sheet", "InvalidModificationError");
            if (added.has(face)) return this;
            added.add(face);
            show();
            if (state.status === "loading") begin(face);
            if (loaded && state.status === "unloaded") setTimeout(startUsed, 0);
            return this;
        }
        delete(face) {
            own(this);
            faceState(face);
            if (!added.delete(face)) return false;
            show();
            if (loading.delete(face)) complete();
            return true;
        }
        clear() { own(this); for (const face of [...added]) this.delete(face); }
        check(font, text = " ") { own(this); needsFont(arguments.length); return matching(font, text).every(face => face.status === "loaded"); }
        async load(font, text = " ") {
            own(this);
            needsFont(arguments.length);
            const found = matching(font, text);
            await Promise.all(found.map(face => face.load()));
            return found;
        }
        forEach(callback, self = undefined) {
            own(this);
            if (typeof callback !== "function") throw TypeError("Expected a function");
            for (const face of current()) callback.call(self, face, face, this);
        }
        values() { own(this); return current().values(); }
        keys() { return this.values(); }
        entries() { own(this); return current().map(face => [face, face]).values(); }
    }
    for (const type of ["loading", "loadingdone", "loadingerror"]) {
        Object.defineProperty(FontFaceSet.prototype, "on" + type, {configurable: true, get() { own(this); return handlers[type] ?? null; },
            set(value) {
                own(this);
                if (!(type in handlers)) this.addEventListener(type, event => handlers[type]?.call(this, event));
                handlers[type] = typeof value === "function" ? value : null;
                if (loaded) connected();
                else observed = true;
            }});
    }
    Object.defineProperty(FontFaceSet.prototype, Symbol.iterator, {value: FontFaceSet.prototype.values, configurable: true, writable: true});
    for (const type of [FontFace, FontFaceSet, FontFaceSetLoadEvent]) {
        for (const key of Object.getOwnPropertyNames(type.prototype)) if (key !== "constructor") listed(type.prototype, key);
        Object.defineProperty(type.prototype, Symbol.toStringTag, {value: type.name, configurable: true});
        Object.defineProperty(window, type.name, {value: type, configurable: true, writable: true});
    }
    const fonts = new FontFaceSet(token);
    Object.defineProperty(Document.prototype, "fonts", {configurable: true, get() {
        if (!(this instanceof Document)) throw illegal();
        return this === doc ? fonts : undefined;
    }});
    listed(Document.prototype, "fonts");
    host.startFonts = worker => {
        // A worker is about to lose what it takes to make a style.
        if (worker) probe = blank();
        // Most pages never enumerate faces. Avoid materializing the entire
        // CSSOM for load or ready alone. Faces first seen later start loaded.
        for (const node of doc.querySelectorAll("style, link")) first.add(node);
        for (const sheet of doc.adoptedStyleSheets) first.add(sheet);
        loaded = true;
        if (observed) connected();
        startUsed();
        isReady();
    };
    addEventListener("load", () => host.startFonts());
})();
