// State and messages belong to this one startup window. No cross-document
// storage, browsing context or host navigation is available in the worker.
(() => {
    const stores = new WeakMap();
    class Storage {
        constructor() { throw TypeError("Illegal constructor"); }
        get length() { return stores.get(this).size; }
        key(index) {
            if (arguments.length < 1) throw TypeError("Missing storage argument");
            return Array.from(stores.get(this).keys())[index >>> 0] ?? null;
        }
        getItem(key) {
            if (arguments.length < 1) throw TypeError("Missing storage argument");
            return stores.get(this).get(String(key)) ?? null;
        }
        setItem(key, value) {
            if (arguments.length < 2) throw TypeError("Missing storage argument");
            stores.get(this).set(String(key), String(value));
        }
        removeItem(key) {
            if (arguments.length < 1) throw TypeError("Missing storage argument");
            stores.get(this).delete(String(key));
        }
        clear() { stores.get(this).clear(); }
    }
    function storage() {
        const values = new Map();
        const proxy = new Proxy(Object.create(Storage.prototype), {
            get(target, key, receiver) {
                return key in target ? Reflect.get(target, key, receiver) : values.get(key);
            },
            has: (target, key) => key in target || values.has(key),
            set(target, key, value) {
                if (typeof key !== "string") return Reflect.set(target, key, value);
                values.set(key, String(value));
                return true;
            },
            deleteProperty(target, key) { values.delete(key); return Reflect.deleteProperty(target, key); },
            ownKeys(target) { return [...Reflect.ownKeys(target), ...Array.from(values.keys()).filter(k => !(k in target))]; },
            getOwnPropertyDescriptor(target, key) {
                if (key in target) return Reflect.getOwnPropertyDescriptor(target, key);
                if (values.has(key)) return {value:values.get(key), enumerable:true, writable:true, configurable:true};
            }
        });
        stores.set(proxy, values);
        return proxy;
    }
    Object.assign(window, {Storage, localStorage:storage(), sessionStorage:storage()});

    class MessageEvent extends Event {
        constructor(type, init = {}) {
            super(type, init);
            this.data = init.data === undefined ? null : init.data;
            this.origin = String(init.origin ?? "");
            this.lastEventId = String(init.lastEventId ?? "");
            this.source = init.source ?? null;
            this.ports = Object.freeze(Array.from(init.ports ?? []));
        }
    }
    window.MessageEvent = MessageEvent;

    // A test page's clock is ahead by the waits for timers that it has skipped.
    const skipped = window.timeSkipped, real = Date.now;
    delete window.timeSkipped;
    const clock = skipped ? () => real() + skipped() : real;
    if (skipped) Date.now = clock;
    const nav = window.navigationInfo;
    delete window.navigationInfo;
    const timeOrigin = nav.Start || clock();
    let elapsed = nav.ResponseEnd;
    const now = () => elapsed = Math.max(elapsed, clock() - timeOrigin);
    const timeline = [], observers = new Set();
    class PerformanceEntry {
        constructor(name, entryType, startTime, duration, detail) {
            Object.assign(this, {name, entryType, startTime, duration, detail});
        }
        toJSON() { return {...this}; }
    }
    class PerformanceMark extends PerformanceEntry {
        constructor(name, options = {}) {
            name = String(name);
            if (name === "navigationStart") throw new DOMException("Reserved navigation timing name", "SyntaxError");
            const start = Number(options.startTime ?? now());
            if (!Number.isFinite(start) || start < 0) throw TypeError("Invalid start time");
            super(name, "mark", start, 0, structuredClone(options.detail ?? null));
        }
    }
    class PerformanceMeasure extends PerformanceEntry {}
    class PerformanceResourceTiming extends PerformanceEntry {}
    class PerformanceNavigationTiming extends PerformanceResourceTiming {}
    // The entry is visible during parsing. Its duration is final only after
    // load handlers finish. Workers have no document navigation.
    const navigation = !window.workerInfo && new PerformanceNavigationTiming(location.href, "navigation", 0, 0);
    const stamps = ["redirectStart","redirectEnd","unloadEventStart","unloadEventEnd","fetchStart",
        "domainLookupStart","domainLookupEnd","connectStart","connectEnd","secureConnectionStart",
        "requestStart","responseStart","responseEnd","domInteractive","domContentLoadedEventStart",
        "domContentLoadedEventEnd","domComplete","loadEventStart","loadEventEnd"];
    let loaded = false;
    if (navigation) {
        for (const key of stamps) navigation[key] = nav[key[0].toUpperCase() + key.slice(1)] ?? 0;
        if (!nav.Secure) navigation.secureConnectionStart = 0;
        Object.assign(navigation, {type:nav.Type || "navigate", initiatorType:"navigation",
            responseStatus:nav.Status, encodedBodySize:nav.EncodedSize, decodedBodySize:nav.BodySize,
            transferSize:nav.TransferSize, nextHopProtocol:nav.Protocol, workerStart:0, redirectCount:nav.RedirectCount, activationStart:0, serverTiming:[]});
        timeline.push(navigation);
        window.PerformanceNavigationTiming = PerformanceNavigationTiming;
    }
    window.installNavigationTiming(key => {
        if (!navigation || loaded) return;
        navigation[key] = now();
        if (key === "loadEventEnd") {
            loaded = true;
            navigation.duration = navigation.loadEventEnd;
            for (const observer of observers) observer.enqueue(navigation);
        }
    });
    delete window.installNavigationTiming;
    // Adds the fonts that the browser loaded for the page, once they are asked for.
    let pageResources = () => {};
    if (window.installResourceTiming) {
        pageResources = window.installResourceTiming((url,initiatorType,start) => {
            const entry = new PerformanceResourceTiming(url,"resource",start,now()-start);
            entry.initiatorType = initiatorType;
            record(entry);
        });
        delete window.installResourceTiming;
    }
    class PerformanceObserverEntryList {
        constructor(entries) { this.entries = entries; }
        getEntries() { return this.entries.slice().sort((a,b) => a.startTime - b.startTime); }
        getEntriesByType(type) { return this.getEntries().filter(e => e.entryType === type); }
        getEntriesByName(name, type) { return this.getEntries().filter(e => e.name === name && (type === undefined || e.entryType === type)); }
    }
    class PerformanceObserver {
        static supportedEntryTypes = Object.freeze(navigation ?
            ["mark", "measure", "navigation", "resource"] : ["mark", "measure", "resource"]);
        #callback;
        #types = new Set();
        #pending = [];
        #scheduled = false;
        constructor(callback) {
            if (typeof callback !== "function") throw TypeError("Expected callback");
            this.#callback = callback;
        }
        observe(options) {
            if ((options.type === undefined) === (options.entryTypes === undefined))
                throw TypeError("Specify type or entryTypes");
            if (options.entryTypes) this.#types = new Set(options.entryTypes);
            else this.#types.add(options.type);
            observers.add(this);
            if (options.buffered) for (const entry of timeline) if (entry.entryType === options.type && (entry !== navigation || loaded)) this.enqueue(entry);
        }
        takeRecords() { return this.#pending.splice(0); }
        disconnect() { observers.delete(this); this.#types.clear(); this.#pending.length = 0; }
        enqueue(entry) {
            if (!this.#types.has(entry.entryType)) return;
            this.#pending.push(entry);
            if (this.#scheduled) return;
            this.#scheduled = true;
            setTimeout(() => {
                this.#scheduled = false;
                const batch = this.takeRecords();
                if (batch.length) this.#callback(new PerformanceObserverEntryList(batch), this);
            }, 0);
        }
    }
    function record(entry) {
        timeline.push(entry);
        for (const observer of observers) observer.enqueue(entry);
        return entry;
    }
    function clear(type, name) {
        for (let i = timeline.length - 1; i >= 0; i--)
            if (timeline[i].entryType === type && (name === undefined || timeline[i].name === name)) timeline.splice(i,1);
    }
    function timestamp(value) {
        if (typeof value === "number") {
            if (value < 0 || !Number.isFinite(value)) throw TypeError("Invalid time");
            return value;
        }
        // Navigation starts at the origin of this document's timeline.
        const name = String(value);
        if (name === "navigationStart") return 0;
        if (navigation && stamps.includes(name)) return navigation[name];
        const mark = timeline.findLast(e => e.entryType === "mark" && e.name === name);
        if (!mark) throw new DOMException("Unknown mark", "SyntaxError");
        return mark.startTime;
    }
    const entries = new PerformanceObserverEntryList(timeline);
    class Performance extends EventTarget {
        get timeOrigin() { return timeOrigin; }
        now() { return now(); }
        get timing() {
            if (!navigation) return undefined;
            const timing = {navigationStart:timeOrigin, domLoading:timeOrigin + nav.ResponseEnd};
            for (const key of stamps) {
                const offset = navigation[key];
                // Those of the request are known, even when they are of its start.
                const known = /^(fetch|domainLookup|connect|request|response)/.test(key) || nav.Secure && key === "secureConnectionStart" ||
                    nav.RedirectCount && key.startsWith("redirect") || loaded && key.startsWith("loadEvent");
                timing[key] = offset || known ? timeOrigin + offset : 0;
            }
            return timing;
        }
        getEntries() { pageResources(); return entries.getEntries(); }
        getEntriesByType(type) {
            if (type === "resource") pageResources();
            return entries.getEntriesByType(type);
        }
        getEntriesByName(name,type) {
            if (type === undefined || type === "resource") pageResources();
            return entries.getEntriesByName(name,type);
        }
        mark(name, options) { return record(new PerformanceMark(name,options)); }
        clearMarks(name) { clear("mark", name); }
        clearMeasures(name) { clear("measure", name); }
        measure(name, startOrOptions = {}, endMark) {
            const options = typeof startOrOptions === "object" ? startOrOptions : {start:startOrOptions};
            const {start, end = endMark, duration, detail} = options;
            if (duration !== undefined && (start === undefined) === (end === undefined)) throw TypeError("Invalid duration");
            let from = start === undefined ? 0 : timestamp(start);
            let to = end === undefined ? now() : timestamp(end);
            if (duration !== undefined) {
                if (start === undefined) from = to - timestamp(duration);
                else to = from + timestamp(duration);
            }
            return record(new PerformanceMeasure(String(name), "measure", from, to - from, structuredClone(detail ?? null)));
        }
    }
    Object.assign(window, {Performance, PerformanceEntry, PerformanceMark, PerformanceMeasure, PerformanceResourceTiming,
        PerformanceObserver, PerformanceObserverEntryList, performance:new Performance()});
    window.requestIdleCallback = callback => setTimeout(() => {
        const end = now() + 50;
        callback({didTimeout: false, timeRemaining: () => Math.max(0, end - now())});
    }, 1);
    window.cancelIdleCallback = id => clearTimeout(id);
    window.reportError = error => { setTimeout(() => { throw error; }, 0); };
})();
