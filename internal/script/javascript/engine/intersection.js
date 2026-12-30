// Sample the viewport after rendering, including observers registered by
// scripts that wait for later frames.
(() => {
    const observers = new Set();
    let started = false, scheduled = false;
    function margins(value) {
        const parts = String(value).trim().split(/\s+/);
        if (parts.length > 4 || parts.some(v => !/^[+-]?(?:\d+\.?\d*|\.\d+)(px|%)$/.test(v)))
            throw new DOMException("Expected px or % margins", "SyntaxError");
        const [top, right = top, bottom = top, left = right] = parts;
        return [top, right, bottom, left];
    }
    class IntersectionObserverEntry {
        constructor(init) { Object.assign(this, init); }
    }
    class IntersectionObserver {
        #targets = new Map();
        #callback;
        #margins;
        constructor(callback, options = {}) {
            if (typeof callback !== "function") throw TypeError("Expected a callback");
            this.#callback = callback;
            this.root = options.root ?? null;
            if (this.root && !(this.root instanceof Element || this.root instanceof Document))
                throw TypeError("Expected an element or document root");
            this.#margins = margins(options.rootMargin ?? "0px");
            this.rootMargin = this.#margins.join(" ");
            const t = options.threshold ?? 0;
            const values = Array.isArray(t) ? t.map(Number) : [Number(t)];
            if (values.some(v => !Number.isFinite(v) || v < 0 || v > 1)) throw RangeError("Invalid threshold");
            this.thresholds = Object.freeze(values.length ? values.sort((a,b) => a-b) : [0]);
        }
        observe(target) {
            if (!(target instanceof Element)) throw TypeError("Expected an element");
            if (this.#targets.has(target)) return;
            this.#targets.set(target, null);
            if (started && !scheduled) {
                scheduled = true;
                requestAnimationFrame(() => { scheduled = false; });
            }
            observers.add(this);
        }
        unobserve(target) { this.#targets.delete(target); }
        disconnect() { this.#targets.clear(); observers.delete(this); }
        // Entries are calculated as a single batch at delivery.
        takeRecords() { return []; }
        static deliver() {
            started = true;
            const batches = [];
            for (const observer of observers) {
                const root = observer.root;
                const entries = [];
                for (const [target, previous] of observer.#targets) {
                    const view = (root ?? target.ownerDocument)?.defaultView ?? window;
                    const rect = root instanceof Element ? root.getBoundingClientRect() :
                        new DOMRect(0, 0, view.innerWidth, view.innerHeight);
                    const [top,right,bottom,left] = observer.#margins.map(v =>
                        parseFloat(v) * (v.endsWith("%") ? rect.width / 100 : 1));
                    const bounds = new DOMRect(rect.left-left, rect.top-top,
                        Math.max(0, rect.width+left+right), Math.max(0, rect.height+top+bottom));
                    const box = target.getBoundingClientRect();
                    const x = Math.max(bounds.left, box.left), y = Math.max(bounds.top, box.top);
                    const w = Math.min(bounds.right, box.right)-x, h = Math.min(bounds.bottom, box.bottom)-y;
                    const visible = target.isConnected && target.checkVisibility({contentVisibilityAuto:true}) && (!root || root.contains(target)) &&
                        w >= 0 && h >= 0 && target.getClientRects().length > 0;
                    const area = box.width * box.height;
                    const ratio = visible ? (area ? w*h/area : 1) : 0;
                    const threshold = observer.thresholds.findIndex(t => t > ratio);
                    if (previous && previous.visible === visible && previous.threshold === threshold) continue;
                    observer.#targets.set(target, {visible, threshold});
                    entries.push(new IntersectionObserverEntry({
                        target, time:0, rootBounds:bounds, boundingClientRect:box,
                        intersectionRect:visible ? new DOMRect(x,y,w,h) : new DOMRect(),
                        isIntersecting:visible, intersectionRatio:ratio
                    }));
                }
                if (entries.length) batches.push([observer, entries]);
            }
            for (const [observer, entries] of batches) observer.#callback(entries, observer);
        }
    }
    window.IntersectionObserverEntry = IntersectionObserverEntry;
    window.IntersectionObserver = IntersectionObserver;
    host.deliverIntersections = IntersectionObserver.deliver;
})();
