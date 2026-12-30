// Scripts run while the page loads and never again, so what they animate has
// to play on without them. Animations therefore become style rules in the
// document that the browser gets. Time stands still for the page's scripts,
// apart from the animations that end soon: they end in turn once the page has
// loaded, for the sake of what a script does afterwards. What an event sets off
// later is sent as having begun with the page, so it is mostly shown as it ends.
(() => {
    const states = new WeakMap(), effects = new WeakMap(), byStyle = new WeakMap(), token = {};
    const played = new Set(), soon = 5000;
    const timelineBounds = window.timelineBounds;
    delete window.timelineBounds;
    const transitionImage = window.transitionImage;
    delete window.transitionImage;
    const timelineTargets = window.timelineTargets;
    delete window.timelineTargets;
    const timelineVisible = window.timelineVisible;
    delete window.timelineVisible;
    const styleOf = window.animationStyle;
    delete window.animationStyle;
    const {animatedParts, animationRows, hearAnimations, transitionParts} = window;
    delete window.transitionParts;
    delete window.hearAnimations;
    delete window.animatedParts;
    delete window.animationRows;
    // Only the copy of the document that is sent has these rules.
    const {sendRules, sendMotion, whenLeaving, watchAnimationStyles} = window;
    delete window.watchAnimationStyles;
    delete window.whenLeaving;
    delete window.sendRules;
    delete window.sendMotion;
    const skipped = window.animationSkipped;
    delete window.animationSkipped;
    function blocked(animation) {
        const owner = effects.get(animation.effect)?.owner;
        return owner && !states.get(animation).orphan && (transitionImage.blocked(owner.ownerDocument) || skipped(owner));
    }
    let now = 0, limit = soon, shown = false;

    const fail = text => { throw TypeError(text); };
    const items = list => (list.match(/(?:\((?:[^()]|\([^()]*\))*\)|"[^"]*"|[^,("])+/g) || []).map(s => s.trim());
    const kebab = name => name.startsWith("--") ? name : name === "cssFloat" ? "float" : name === "cssOffset" ? "offset" :
        name.replace(/^webkit(?=[A-Z])/, "Webkit").replace(/[A-Z]/g, c => "-" + c.toLowerCase());
    // The value as the style rules write it, or nothing for one that isn't valid.
    let probe;
    function valid(property, value) {
        const {style} = probe ??= document.createElement("i");
        style.cssText = "";
        style.setProperty(property, value);
        return style.getPropertyValue(property);
    }
    function easingOf(value) {
        const text = valid("animation-timing-function", String(value ?? "linear"));
        if (items(text).length !== 1) fail(`Invalid easing "${value}"`);
        return text;
    }

    const special = new Set(["offset", "easing", "composite", "computedOffset"]);
    function keyOffset(value) {
        if (value == null) return null;
        if (typeof value === "object" || typeof value === "string" && /^[a-z-]+\s+/i.test(value.trim())) {
            const result = readBoundary(value,false);
            if (!result?.rangeName || result.offset.unit !== "percent") fail("Expected a timeline range and percentage");
            return result;
        }
        let n = Number(value);
        if (!Number.isFinite(n)) {
            try { n = CSSNumericValue.parse(value).to("percent").value / 100; }
            catch { fail("Expected a keyframe offset"); }
        }
        if (!(n >= 0 && n <= 1)) fail("Offsets are from 0 to 1");
        return n;
    }
    function namedOffset(f) { return f.offset != null && typeof f.offset === "object"; }
    function resolvedFrames(e, report = false) {
        const css = report && !e.detached && e.style && e.animation instanceof CSSAnimation && e.animation.effect && effects.get(e.animation.effect) === e && e.target?.isConnected;
        if (!e.frames.some(namedOffset) && !css) return e.frames;
        const a = states.get(e.animation), line = a?.line;
        const active = line instanceof ScrollTimeline && line.currentTime !== null;
        const [start,end] = active ? attachment(a) : [0,0];
        const frames = e.frames.map(f => {
            if (!namedOffset(f)) return f;
            if (start === end) return {...f,at:null};
            const pos = attachment({...a,rangeStart:f.offset,rangeEnd:null})[0];
            return {...f,at:(pos-start)/(end-start)};
        });
        if (!report) return frames.filter(f => f.at !== null).sort((a,b) => a.at-b.at);
        if (!css || (e.target.parentElement?.shadowRoot && !e.target.assignedSlot) || styleOf(e.target,e.pseudo ?? "","display") === "none") return frames;
        // CSS fills missing endpoints with the underlying property value.
        const regular = frames.filter(f => !namedOffset(f));
        // Losing the subject makes named offsets unreachable, but leaves
        // the previously synthesized endpoint properties in place.
        if (active) e.resolved = frames;
        const endpoints = e.resolved ?? frames;
        for (const at of [0,1]) {
            const missing = new Set(endpoints.filter(f => f.at !== null).flatMap(f => Object.keys(f.values)));
            for (const f of endpoints) if (f.at !== null && (at ? f.at >= 1 : f.at <= 0))
                for (const key in f.values) missing.delete(key);
            if (!missing.size) continue;
            const values = Object.fromEntries([...missing].map(k => [k,e.base?.[k] ?? getComputedStyle(e.target,e.pseudo).getPropertyValue(k)]));
            regular.push({offset:at, at, values, easing:e.style["timing-function"], composite:"replace"});
        }
        const ordered = regular.sort((a,b) => a.at-b.at).concat(frames.filter(namedOffset));
        return ordered.map(frame => ({...frame,values:Object.fromEntries(Object.entries(frame.values).map(([key,value]) =>
            [key, /^currentcolor$/i.test(value) ? getComputedStyle(e.target,e.pseudo).color : value]))}));
    }
    function readFrames(source) {
        if (source == null) return [];
        if (typeof source !== "object") fail("Expected keyframes");
        const asList = value => Array.isArray(value) ? value : [value];
        const frame = (from, offset) => ({offset, easing: easingOf(from.easing), composite: from.composite ?? "auto", values: {}});
        const number = keyOffset;
        const space = all => {
            const frames = all.filter(f => !namedOffset(f));
            if (!frames.length) return all;
            frames.forEach(f => { f.at = f.offset; });
            frames.at(-1).at ??= 1;
            frames[0].at ??= 0;
            for (let i = 1, last = 0; i < frames.length; i++) {
                if (frames[i].at === null) continue;
                for (let j = last + 1; j < i; j++) frames[j].at = frames[last].at + (frames[i].at - frames[last].at) * (j - last) / (i - last);
                if (frames[i].at < frames[last].at) fail("Offsets are out of order");
                last = i;
            }
            return all;
        };
        if (typeof source[Symbol.iterator] === "function") {
            return space(Array.from(source, from => {
                if (from != null && typeof from !== "object") fail("Expected a keyframe");
                const f = frame(from ?? {}, number(from?.offset));
                for (const name of Object.keys(from ?? {})) if (!special.has(name)) f.values[kebab(name)] = String(from[name]);
                return f;
            }));
        }
        // One list of values for each property, spaced evenly.
        const byOffset = new Map();
        for (const name of Object.keys(source)) {
            if (special.has(name) || name === "writingMode" || name === "textCombineUpright" || name === "direction" || name === "unicodeBidi") continue;
            const list = asList(source[name]);
            list.forEach((value, i) => {
                const at = list.length === 1 ? 1 : i / (list.length - 1);
                if (!byOffset.has(at)) byOffset.set(at, {...frame({}, null), at});
                byOffset.get(at).values[kebab(name)] = String(value);
            });
        }
        const frames = [...byOffset.values()].sort((a, b) => a.at - b.at);
        const offsets = source.offset == null ? [] : asList(source.offset).map(number);
        const easings = source.easing == null ? [] : asList(source.easing).map(easingOf);
        const composites = source.composite == null ? [] : asList(source.composite);
        frames.forEach((f, i) => {
            if (i < offsets.length) f.offset = offsets[i];
            if (easings.length) f.easing = easings[i % easings.length];
            if (composites.length) f.composite = composites[i % composites.length];
        });
        return offsets.length ? space(frames) : frames;
    }

    const timingDefaults = {delay: 0, endDelay: 0, fill: "auto", iterationStart: 0, iterations: 1, duration: "auto", direction: "normal", easing: "linear"};
    const choices = {fill: ["none", "forwards", "backwards", "both", "auto"], direction: ["normal", "reverse", "alternate", "alternate-reverse"]};
    function readTiming(options, base = timingDefaults) {
        const timing = {...base};
        if (options == null) return timing;
        if (typeof options !== "object") options = {duration: options};
        for (const name of Object.keys(timingDefaults)) {
            let value = options[name];
            if (value === undefined) continue;
            if (name === "easing") value = easingOf(value);
            else if (choices[name]) {
                if (!choices[name].includes(value = String(value))) fail(`Invalid ${name} "${value}"`);
            } else if (name !== "duration" || value !== "auto") {
                value = Number(value);
                const least = name === "delay" || name === "endDelay" ? -Infinity : 0;
                if (!(value >= least) || name !== "duration" && name !== "iterations" && !Number.isFinite(value)) fail(`Invalid ${name}`);
            }
            timing[name] = value;
        }
        return timing;
    }

    class AnimationEffect {
        constructor(key) { if (key !== token) fail("Illegal constructor"); }
        getTiming() { return {...effects.get(this).timing}; }
        getComputedTiming() {
            const {timing} = effects.get(this), span = spanOf(this), a = states.get(effects.get(this).animation);
            const t = a ? timeOf(a) : null;
            const endpoint = a?.line instanceof ScrollTimeline && t === span.end && lineTime(a) === 100;
            const {progress, currentIteration} = progressAt(endpoint ? {...timing,fill:"both"} : timing, span, t);
            if (a?.line instanceof ScrollTimeline)
                return {...timing, duration:asTime(a,span.duration), activeDuration:asTime(a,span.active),
                    endTime:asTime(a,span.end), localTime:asTime(a,t), progress, currentIteration};
            return {...timing, duration: span.duration, fill: timing.fill === "auto" ? "none" : timing.fill,
                activeDuration: span.active, endTime: span.end, localTime: t, progress, currentIteration};
        }
        updateTiming(options) {
            const e = effects.get(this);
            e.timing = readTiming(options, e.timing);
            touch(e.animation);
        }
    }
    class KeyframeEffect extends AnimationEffect {
        constructor(target, keyframes, options) {
            super(token);
            if (target instanceof KeyframeEffect && arguments.length === 1) {
                effects.set(this, {...effects.get(target), animation: null});
                return;
            }
            if (target !== null && !(target instanceof Element)) fail("Expected an element");
            const pseudo = options?.pseudoElement ?? null;
            const group = typeof pseudo === "string" && /^(::view-transition-(?:group|image-pair|old|new))\(\s*([\w\u0080-\uffff-]+)\s*\)?$/.exec(pseudo);
            if (pseudo !== null && !group && !/^::?[a-z-]+$/i.test(pseudo)) throw new DOMException("Invalid pseudo-element", "SyntaxError");
            effects.set(this, {target, pseudo: group ? group[1]+"("+group[2]+")" : pseudo && pseudo.replace(/^:?:/, "::").toLowerCase(), composite: options?.composite ?? "replace",
                iterationComposite: options?.iterationComposite ?? "replace",
                frames: readFrames(keyframes), timing: readTiming(options), animation: null});
        }
        get target() { return effects.get(this).target; }
        set target(el) {
            const e = effects.get(this), old = e.target;
            e.target = el;
            if (e.animation && e.owner && el !== e.owner) {
                retargeted.add(e.animation);
                e.base = null;
            } else retargeted.delete(e.animation);
            show(old);
            touch(e.animation);
        }
        get pseudoElement() {
            const e = effects.get(this);
            return e.snapshot ? transitionImage.publicName(e.target,e.pseudo) : e.pseudo;
        }
        get composite() { return effects.get(this).composite; }
        set composite(value) {
            effects.get(this).composite = String(value);
            touch(effects.get(this).animation);
        }
        get iterationComposite() { return effects.get(this).iterationComposite; }
        set iterationComposite(value) {
            effects.get(this).iterationComposite = String(value);
            touch(effects.get(this).animation);
        }
        getKeyframes() {
            return resolvedFrames(effects.get(this),true).map(f => ({offset: f.offset, computedOffset: f.at, easing: f.easing, composite: f.composite,
                ...Object.fromEntries(Object.entries(f.values).map(([name, value]) =>
                    [name.startsWith("--") ? name : name === "float" ? "cssFloat" : name === "offset" ? "cssOffset" : name.replace(/-([a-z])/g, (_, c) => c.toUpperCase()), value]))}));
        }
        setKeyframes(keyframes) {
            const e = effects.get(this);
            e.frames = readFrames(keyframes);
            e.replaced = true;
            e.style = null;
            touch(e.animation);
        }
    }

    function spanOf(effect) {
        if (!effect) return {duration: 0, active: 0, end: 0};
        const {timing,animation} = effects.get(effect);
        const a = states.get(animation);
        if (a?.line instanceof ScrollTimeline) {
            const [start,end] = attachment(a), active = Math.max(0,end-start);
            return {duration:timing.iterations ? active / timing.iterations : 0, active, end:active};
        }
        const duration = timing.duration === "auto" ? 0 : timing.duration;
        const active = duration && timing.iterations ? duration * timing.iterations : 0;
        return {duration, active, end: Math.max(0, timing.delay + active + timing.endDelay)};
    }
    function progressAt(timing, span, t) {
        const none = {progress: null, currentIteration: null};
        if (t === null) return none;
        const before = t < timing.delay, after = t >= timing.delay + span.active;
        if (before && !/backwards|both/.test(timing.fill) || after && !before && !/forwards|both/.test(timing.fill)) return none;
        const run = Math.min(Math.max(t - timing.delay, 0), span.active);
        const turns = (span.duration ? run / span.duration : before ? 0 : timing.iterations) + timing.iterationStart;
        const whole = turns === Infinity || after && turns && turns % 1 === 0;
        const currentIteration = turns === Infinity ? Infinity : whole ? turns - 1 : Math.floor(turns);
        const at = whole ? 1 : turns % 1, odd = currentIteration % 2 === 1;
        const back = timing.direction === "reverse" || timing.direction === "alternate" && odd || timing.direction === "alternate-reverse" && !odd;
        return {progress: back ? 1 - at : at, currentIteration};
    }

    // An animation either runs, from its start on the page's timeline, or is
    // held at a time of its own.
    const timeOf = a => {
        if (a.line === null) return null;
        if (a.hold !== null || a.start === null) return a.hold;
        const current = lineTime(a);
        if (current === null) return null;
        const t = (current - alignedStart(a)) * a.rate;
        if (a.line instanceof ScrollTimeline) {
            if (a.limit != null && (a.rate < 0 ? t <= 0 : t >= spanOf(a.effect).end)) return a.limit;
            return t;
        }
        return a.rate < 0 ? Math.max(t, 0) : Math.min(t, spanOf(a.effect).end);
    };
    function alignedStart(a) {
        if (!a.aligned || a.start === null || !(a.line instanceof ScrollTimeline)) return a.start;
        return attachment(a)[a.rate < 0 ? 1 : 0];
    }
    function stateOf(a) {
        if (a.pending && a.done) return "finished";
        if (a.pending) return a.pending === "pause" ? "paused" : "running";
        if (a.line instanceof ScrollTimeline && a.start !== null) {
            const t = timeOf(a);
            if (t === null) return "running";
            return (a.rate < 0 ? t <= 0 : t >= spanOf(a.effect).end) ? "finished" : "running";
        }
        if (a.cssLine && !a.line && a.start !== null) return "running";
        if (a.start === null) return a.hold === null ? "idle" : "paused";
        return lineTime(a) >= endOf(a) ? "finished" : "running";
    }
    // When it ends on the timeline.
    const endOf = a => a.rate > 0 ? a.start + spanOf(a.effect).end / a.rate : a.rate < 0 ? a.start : Infinity;
    const startAt = (a, t) => {
        a.hold = null;
        const current = lineTime(a) ?? 0;
        a.aligned = false;
        a.limit = null;
        a.start = a.rate ? current - t / a.rate : current;
        a.late = shown;
        if (!a.rate) { a.hold = t; a.start = null; }
    };
    function touch(animation) {
        const a = animation && states.get(animation);
        if (!a) return;
        a.touched = true;
        if (animation instanceof CSSTransition && !retargeted.has(animation)) turn(animation);
        else show(effects.get(a.effect)?.target);
        if (a.done && stateOf(a) !== "finished") renew(a);
    }
    // What scripts then read of custom properties, and of what refers to them,
    // is as their animations have it. Nothing else shows them before the page
    // is sent.
    const shownIn = new WeakSet();
    function show(el) {
        if (!el) return;
        const playing = [];
        for (const animation of played) {
            const a = states.get(animation), e = effects.get(a.effect);
            // A style's own animation plays by the clock until a script takes it over.
            const own = animation instanceof CSSAnimation && !e?.snapshot;
            if (e?.target !== el || own && !a.cssLine && !a.touched && !a.natural || animation instanceof CSSTransition && !retargeted.has(animation)) continue;
            const frames = resolvedFrames(e).map(f => ({at: f.at, easing: f.easing, composition: f.composite === "auto" ? e.composite : f.composite,
                values: Object.fromEntries(Object.entries(f.values).filter(([name, value]) => name.startsWith("--") || valid(name, value)))}));
            const timing = a.cssLine && e.lastSample && blocked(animation) ? e.lastSample : a.effect.getComputedTiming();
            if (a.cssLine) e.lastSample = timing;
            const {progress,currentIteration} = timing;
            if (own && progress === null) playing.push({pseudo: e.pseudo ?? "", name: animation.animationName, off: true, frames: []});
            if (progress === null || !frames.some(f => Object.keys(f.values).length)) continue;
            playing.push({pseudo: e.pseudo ?? "", name: own ? animation.animationName : "", frames, at: progress, easing: e.timing.easing, composition: e.composite,
                turns: e.iterationComposite === "accumulate" && Number.isFinite(currentIteration) ? currentIteration : 0});
        }
        if (!playing.length && !shownIn.has(el)) return;
        shownIn.add(el);
        sendMotion("played", el, JSON.stringify(playing));
    }
    function turn(animation) {
        const a = states.get(animation), e = effects.get(a.effect);
        sendMotion("turn", e.target, JSON.stringify({pseudo: e.pseudo ?? "", id: a.id, at: timeOf(a)}));
    }
    function renew(a) {
        a.done = false;
        a.finished = new Promise((resolve, reject) => { a.resolve = resolve; a.reject = reject; });
        a.finished.catch(() => {}); // It is no fault when a script cancels an animation.
    }
    function fire(animation, type, init) {
        const event = new AnimationPlaybackEvent(type, init);
        queueMicrotask(() => {
            animation.dispatchEvent(event);
            if (typeof animation["on" + type] === "function") animation["on" + type](event);
        });
    }
    function complete(animation, synchronous = false) {
        const a = states.get(animation);
        if (a.done) return;
        a.done = true;
        a.resolve(animation);
        const event = {currentTime:asTime(a,timeOf(a)), timelineTime:asTime(a,lineTime(a))};
        if (synchronous && a.line instanceof ScrollTimeline) queueMicrotask(() => fire(animation,"finish",event));
        else fire(animation,"finish",event);
    }
    // Tells the page of what has come to its end.
    function ended(animation) {
        const e = effects.get(states.get(animation).effect);
        if (animation instanceof CSSTransition) {
            if (!e.begun) tell(animation, "transitionstart");
            e.begun = true;
            tell(animation, "transitionend");
        } else if (animation instanceof CSSAnimation) {
            begin(animation, true);
            announce(animation, "animationend");
        }
        complete(animation,true);
    }
    class AnimationPlaybackEvent extends Event {
        constructor(type, init = {}) {
            super(type, init);
            Object.defineProperties(this, {currentTime: {value: init.currentTime ?? null, enumerable: true},
                timelineTime: {value: init.timelineTime ?? null, enumerable: true}});
        }
    }
    class AnimationTimeline { constructor(key) { if (key !== token) fail("Illegal constructor"); } get currentTime() { return now; } }
    class DocumentTimeline extends AnimationTimeline { constructor() { super(token); } }
    const horizontal = line => line.axis === "x" || line.axis === "inline";
    function viewport(source,x) {
        const doc = source.ownerDocument;
        if (source === doc.scrollingElement && doc.defaultView) return x ? doc.defaultView.innerWidth : doc.defaultView.innerHeight;
        return x ? source.clientWidth : source.clientHeight;
    }
    function distance(source,x) { return Math.abs(x ? source.scrollLeft : source.scrollTop); }
    let sampleFrame = 0;
    class ScrollTimeline extends AnimationTimeline {
        #source;
        #axis;
        constructor({source = document.scrollingElement, axis = "block"} = {}) {
            super(token);
            if (source !== null && !(source instanceof Element)) fail("Expected a scroll source");
            if (!["x","y","block","inline"].includes(axis)) fail("Invalid scroll axis");
            this.#source = source;
            this.#axis = axis;
        }
        get source() { return this.#source; }
        get axis() { return this.#axis; }
        get duration() { return CSS.percent(100); }
        #frame;
        #sample;
        get currentTime() {
            const source = this.source, x = horizontal(this);
            if (!source?.isConnected) return null;
            const doc = source.ownerDocument, view = doc.defaultView;
            if (!view || view.frameElement && (!view.frameElement.isConnected || view.frameElement.contentDocument !== doc)) return null;
            if (source !== doc.scrollingElement && !scrollable(source,x)) return null;
            const size = viewport(source,x), max = (x ? source.scrollWidth : source.scrollHeight) - size;
            if (!size || max <= 0 && !(this instanceof ViewTimeline)) return null;
            // Changes to a still-active timeline take effect on the next frame.
            if (this.#frame !== sampleFrame) {
                const [start,end] = this instanceof ViewTimeline ? offsetsOf(this) : [0,max];
                this.#sample = start === end ? null : 100 * (distance(source,x) - start) / (end - start);
                this.#frame = sampleFrame;
            }
            return this.#sample == null ? null : CSS.percent(this.#sample);
        }
    }
    function scrollable(el,x) {
        const style = getComputedStyle(el);
        return /^(auto|scroll|hidden|overlay)$/.test(x ? style.overflowX : style.overflowY);
    }
    const measured = new WeakMap();
    function offsetsOf(line) {
        const saved = measured.get(line);
        if (saved?.frame === sampleFrame) return saved.offsets;
        const source = line.source, x = horizontal(line), size = viewport(source,x);
        const axis = x ? 0 : 1, dimension = axis + 2;
        const subject = timelineBounds(line.subject), box = timelineBounds(source);
        let origin = source === source.ownerDocument.scrollingElement ? 0 : box[axis] + (x ? source.clientLeft : source.clientTop);
        let edge = size;
        if (!x && source.localName === "fieldset") {
            const legend = source.querySelector(":scope > legend");
            if (legend) {
                const bounds = timelineBounds(legend);
                origin = bounds[1] + bounds[3];
                edge = box[1] + box[3] - parseFloat(getComputedStyle(source).borderBottomWidth) - origin;
            }
        }
        const start = subject[axis] - origin + distance(source,x);
        const inset = (i,side) => {
            let raw = line.insets[i] ?? line.insets[0];
            const zoom = raw === "auto" ? 1 : line.subject.currentCSSZoom / source.currentCSSZoom;
            if (raw === "auto") raw = getComputedStyle(source)["scrollPadding" + side];
            if (raw instanceof CSSNumericValue) {
                const [pct,px] = raw.toSum("percent","px").values;
                return pct.value * size / 100 + px.value * zoom;
            }
            if (String(raw).endsWith("%")) return parseFloat(raw) * size / 100;
            return parseFloat(raw) * zoom || 0;
        };
        // Each crossing is the scroll distance at which a subject edge meets
        // a scrollport edge. Sticky constraints can extend any of the four.
        const leading = inset(0,x ? "Left" : "Top"), trailing = edge - inset(1,x ? "Right" : "Bottom");
        const length = subject[dimension];
        const offsets = [start - trailing, start + length - leading, start + length - trailing, start - leading];
        for (let node = line.subject; node && node !== source; node = parentBox(node)) {
            const style = getComputedStyle(node);
            if (style.position !== "sticky") continue;
            const parent = parentBox(node);
            if (!parent) break;
            const bounds = timelineBounds(node), container = timelineBounds(parent);
            const before = bounds[axis] - container[axis];
            const after = container[dimension] - bounds[dimension] - before;
            const low = parseFloat(x ? style.left : style.top);
            const high = size - bounds[dimension] - parseFloat(x ? style.right : style.bottom);
            for (let i = 0; i < offsets.length; i++) {
                const at = start + bounds[axis] - subject[axis] - offsets[i];
                if (at < low || at === low && (i === 1 || i === 3)) offsets[i] += Math.max(0,after);
                else if (at > high || at === high && (i === 0 || i === 2)) offsets[i] -= Math.max(0,before);
            }
        }
        measured.set(line,{frame:sampleFrame,offsets});
        return offsets;
    }
    class ViewTimeline extends ScrollTimeline {
        #subject;
        constructor({subject = null, axis, inset = "auto"} = {}) {
            super({axis,source:null});
            if (subject !== null && !(subject instanceof Element)) fail("Expected an element");
            this.#subject = subject;
            const parts = Array.isArray(inset) ? inset : typeof inset === "string" ?
                inset.trim().match(/(?:[^\s(]+\([^()]*\)|\S+)/g) ?? [] : [inset];
            if (!parts.length || parts.length > 2) fail("Expected one or two insets");
            this.insets = parts.map(value => {
                if (value === "auto") return value;
                return readBoundary({offset:typeof value === "string" && value === "0" ? CSS.px(0) : value},false).offset;
            });
        }
        get subject() { return this.#subject; }
        get source() {
            if (!this.subject?.isConnected || getComputedStyle(this.subject).display === "none") return null;
            for (let el = parentBox(this.subject); el; el = parentBox(el))
                if (scrollable(el,horizontal(this))) return el;
            return this.subject.ownerDocument.scrollingElement;
        }
        get startOffset() { return this.source ? CSS.px(offsetsOf(this)[0]) : null; }
        get endOffset() { return this.source ? CSS.px(offsetsOf(this)[1]) : null; }
    }
    function asTime(a,value) {
        return value != null && a.line instanceof ScrollTimeline ? CSS.percent(value) : value;
    }
    function readBoundary(raw,end) {
        if (raw == null || raw === "normal") return null;
        let rangeName = raw.rangeName, offset = raw.offset;
        if (typeof raw === "string") {
            const parts = raw.trim().match(/^([a-z-]+)(?:\s+(.+))?$/);
            rangeName = parts?.[1];
            offset = parts ? parts[2] : raw;
        } else if (raw instanceof CSSNumericValue) offset = raw;
        if (rangeName && !["cover","contain","entry","exit","entry-crossing","exit-crossing","scroll"].includes(rangeName))
            fail("Invalid animation range");
        try {
            offset ??= CSS.percent(end ? 100 : 0);
            if (typeof offset === "string") offset = CSSNumericValue.parse(offset);
            const [pct,px] = offset.toSum("percent","px").values;
            offset = !px.value && (pct.value || !String(offset).includes("px")) ? pct : !pct.value ? px : new CSSMathSum(pct,px);
            return {rangeName,offset};
        } catch { fail("Expected percentages or absolute lengths"); }
    }
    // Express each attachment boundary in the timeline's coordinate space.
    function boundary(a, raw, end, extent, crossings) {
        if (!raw) return end ? 100 : 0;
        const {rangeName:name,offset} = raw;
        const [enter,exit] = crossings;
        const near = Math.min(enter,exit), far = Math.max(enter,exit);
        let start = 0, finish = extent;
        switch (name) {
        case "contain": start = near; finish = far; break;
        case "entry": finish = near; break;
        case "exit": start = far; break;
        case "entry-crossing": finish = enter; break;
        case "exit-crossing": start = exit; break;
        }
        if (name === "scroll" && a.line instanceof ViewTimeline) {
            const source = a.line.source, x = horizontal(a.line);
            start = -a.line.startOffset.value;
            finish = start + (x ? source.scrollWidth : source.scrollHeight) - viewport(source,x);
        }
        const [pct,px] = offset.toSum("percent","px").values;
        const target = effects.get(a.effect)?.target;
        const zoom = px.value && target && a.line.source ? target.currentCSSZoom / a.line.source.currentCSSZoom : 1;
        return (100 * (start + px.value * zoom) + pct.value * (finish-start)) / extent;
    }
    function lineTime(a) {
        if (a.line === null) return null;
        return a.line instanceof ScrollTimeline ? a.line.currentTime?.value ?? null : now;
    }
    function attachment(a) {
        const line = a.line;
        if (!a.rangeStart && !a.rangeEnd || !line.source) return [0,100];
        const x = horizontal(line), source = line.source;
        let extent, crossings;
        if (line instanceof ViewTimeline) {
            const [from,to,enter,exit] = offsetsOf(line);
            extent = to - from;
            crossings = [enter-from,exit-from];
        } else {
            extent = (x ? source.scrollWidth : source.scrollHeight) - viewport(source,x);
            crossings = [0,extent];
        }
        if (!extent) return [0,100];
        const start = boundary(a,a.rangeStart,false,extent,crossings), end = boundary(a,a.rangeEnd,true,extent,crossings);
        return [start,end];
    }
    function timeValue(a, value) {
        if (!(a.line instanceof ScrollTimeline)) return Number(value);
        if (value?.unit !== "percent") fail("Expected a percentage");
        return value.value;
    }
    const timeline = new DocumentTimeline();

    // A play or pause task waits for a frame with a resolved timeline time.
    function schedule(animation, task) {
        const a = states.get(animation);
        if (a.done) renew(a);
        if (!a.pending) {
            a.ready = new Promise((resolve,reject) => { a.readyResolve = resolve; a.readyReject = reject; });
            a.ready.catch(() => {});
        }
        a.pending = task;
        played.add(animation);
        requestAnimationFrame(() => { if (a.pending) sampleProgress(animation); });
    }
    function resolveTask(animation, cancel = false) {
        const a = states.get(animation);
        if (!a.pending) return;
        a.pending = null;
        if (cancel) {
            a.readyReject(new DOMException("Animation canceled","AbortError"));
            a.ready = Promise.resolve(animation);
        } else {
            a.rate = a.nextRate ?? a.rate;
            a.readyResolve(animation);
        }
        a.nextRate = undefined;
    }
    function sampleProgress(animation) {
        const a = states.get(animation);
        if (!(a.line instanceof ScrollTimeline) || lineTime(a) === null) return;
        if (a.pending) {
            const task = a.pending, t = timeOf(a);
            resolveTask(animation);
            if (task === "pause") {
                a.hold = t ?? (lineTime(a) - (a.rate < 0 ? 100 : 0)) * a.rate;
                a.start = null;
            } else if (task === "rate" || a.seekPending) {
                startAt(a,t ?? 0);
            } else {
                a.start = 0;
                a.hold = null;
                a.aligned = true;
            }
            a.seekPending = false;
        }
        const t = timeOf(a);
        if (t === null) return;
        const end = spanOf(a.effect).end;
        if (animation instanceof CSSAnimation) {
            const phase = t < 0 ? -1 : t >= end ? 1 : 0;
            const old = a.phase ?? -1;
            if (phase !== old) {
                if (old !== 0) announce(animation,"animationstart",old < 0 ? 0 : end);
                if (phase !== 0) announce(animation,"animationend",phase < 0 ? 0 : end);
                a.phase = phase;
                effects.get(a.effect).begun = phase === 0;
            }
        }
        if (stateOf(a) === "finished") {
            if (a.limit == null || a.aligned) a.limit = a.rate < 0 ? 0 : end;
            complete(animation);
        } else {
            a.limit = null;
            if (a.done) renew(a);
        }
    }
    class Animation extends EventTarget {
        constructor(effect = null, line = timeline) {
            super();
            if (effect !== null && !effects.has(effect)) fail("Expected an effect");
            const a = {effect, line, start: null, hold: null, rate: 1, left: null, touched: false};
            states.set(this, a);
            if (effect) effects.get(effect).animation = this;
            renew(a);
            this.id = "";
            this.onfinish = this.oncancel = this.onremove = null;
        }
        get effect() { return states.get(this).effect; }
        set effect(effect) {
            const old = effects.get(this.effect);
            if (old && effect !== this.effect) {
                old.detached = true;
                old.animation = null;
                retargeted.delete(this);
            }
            states.get(this).effect = effect;
            if (effect) effects.get(effect).animation = this;
            touch(this);
        }
        get timeline() { return states.get(this).line; }
        set timeline(line) {
            if (line !== null && !(line instanceof AnimationTimeline)) fail("Expected an animation timeline");
            const a = states.get(this);
            if (line === a.line) return;
            const running = stateOf(a) === "running" || stateOf(a) === "finished";
            a.line = line;
            a.limit = null;
            a.aligned = false;
            if (running) {
                a.start = a.hold = null;
                if (line instanceof ScrollTimeline) schedule(this,"play");
                else { resolveTask(this); a.start = now; }
            }
            touch(this);
        }
        get rangeStart() { return states.get(this).rangeStart ?? "normal"; }
        set rangeStart(value) { const a = states.get(this); a.rangeStart = readBoundary(value,false); a.rangeStartOverride = true; touch(this); }
        get rangeEnd() { return states.get(this).rangeEnd ?? "normal"; }
        set rangeEnd(value) { const a = states.get(this); a.rangeEnd = readBoundary(value,true); a.rangeEndOverride = true; touch(this); }
        get playState() { return stateOf(states.get(this)); }
        get replaceState() { return "active"; }
        get pending() { return !!states.get(this).pending; }
        get ready() { return states.get(this).ready ??= Promise.resolve(this); }
        get finished() { return states.get(this).finished; }
        get startTime() { const a = states.get(this); return asTime(a,alignedStart(a)); }
        set startTime(value) {
            const a = states.get(this);
            if (value == null) a.hold = timeOf(a);
            else a.hold = null;
            a.start = value == null ? null : timeValue(a,value);
            a.aligned = false;
            a.limit = null;
            resolveTask(this);
            if (a.line instanceof ScrollTimeline && stateOf(a) === "finished") a.limit = timeOf(a);
            a.late = shown;
            // Many take this from the clock that doesn't stand still.
            if (!(a.line instanceof ScrollTimeline) && a.start > now && a.start <= performance.now()) a.start = now;
            played.add(this);
            touch(this);
        }
        get currentTime() { const a = states.get(this); return asTime(a,timeOf(a)); }
        set currentTime(value) {
            const a = states.get(this);
            if (value == null) {
                if (timeOf(a) !== null) fail("An animation's time cannot be unset");
                return;
            }
            if (!Number.isFinite(value = timeValue(a,value))) fail("Expected a time");
            if (a.pending === "pause") { a.start = null; resolveTask(this); }
            if (a.pending) a.seekPending = true;
            if (a.start === null || lineTime(a) === null) { a.hold = value; a.start = null; }
            else {
                startAt(a, value);
                if (a.line instanceof ScrollTimeline && stateOf(a) === "finished") a.limit = value;
            }
            played.add(this);
            touch(this);
        }
        get playbackRate() { return states.get(this).rate; }
        set playbackRate(value) {
            const a = states.get(this), t = timeOf(a), running = a.start !== null;
            if (!Number.isFinite(value = Number(value))) fail("Expected a rate");
            if (a.line instanceof ScrollTimeline && running && !a.aligned && (value < 0) !== (a.rate < 0))
                a.start = 100 - a.start;
            a.nextRate = undefined;
            a.rate = value;
            if (running && !(a.line instanceof ScrollTimeline)) startAt(a, t);
            touch(this);
        }
        updatePlaybackRate(value) {
            const a = states.get(this);
            if (!(a.line instanceof ScrollTimeline) || !a.pending && a.start === null) { this.playbackRate = value; return; }
            if (!Number.isFinite(value = Number(value))) fail("Expected a rate");
            if (stateOf(a) === "finished") {
                const t = timeOf(a);
                a.rate = value;
                startAt(a,t);
                return;
            }
            a.nextRate = value;
            if (!a.pending) schedule(this,"rate");
        }
        play() {
            const a = states.get(this), t = timeOf(a), {end} = spanOf(a.effect);
            const over = t === null || (a.rate < 0 ? t <= 0 : t >= end || t < 0);
            if (over && a.rate < 0 && end === Infinity) throw new DOMException("An endless animation has no end to play from", "InvalidStateError");
            if (a.line instanceof ScrollTimeline) {
                a.limit = null;
                if (a.pending === "play" && !a.seekPending) return;
                if (a.start !== null) { a.hold = t; a.start = null; }
                a.seekPending = false;
                schedule(this,"play");
                return;
            }
            else if (over || a.start === null) startAt(a, over ? a.rate < 0 ? end : 0 : t);
            a.left = null;
            played.add(this);
            touch(this);
        }
        pause() {
            const a = states.get(this);
            if (a.line instanceof ScrollTimeline) {
                if (stateOf(a) !== "paused") schedule(this,"pause");
                return;
            }
            a.hold = timeOf(a) ?? (a.rate < 0 ? spanOf(a.effect).end : 0);
            a.start = null;
            played.add(this);
            touch(this);
        }
        reverse() {
            const a = states.get(this);
            if (a.line instanceof ScrollTimeline) {
                if (lineTime(a) === null) throw new DOMException("Inactive timeline","InvalidStateError");
                a.nextRate = -(a.nextRate ?? a.rate) || 0;
            } else this.playbackRate = -a.rate;
            this.play();
        }
        finish() {
            const a = states.get(this), {end} = spanOf(a.effect);
            const inactive = a.line instanceof ScrollTimeline && lineTime(a) === null;
            if (!inactive) resolveTask(this);
            if (!a.rate || a.rate > 0 && end === Infinity) throw new DOMException("The animation has no end", "InvalidStateError");
            const value = a.rate > 0 ? end : 0;
            if (inactive) { a.start = null; a.hold = value; }
            else startAt(a,value);
            if (a.line instanceof ScrollTimeline) a.limit = value;
            played.add(this);
            touch(this);
            if (!a.done) ended(this);
        }
        cancel() {
            const a = states.get(this);
            if (stateOf(a) === "idle") return;
            resolveTask(this,true);
            if (this instanceof CSSAnimation && effects.get(a.effect).begun && !a.done) announce(this, "animationcancel", ranFor(this));
            // What has ended by itself is yet to be seen by the reader.
            if (a.natural && stateOf(a) === "finished") a.left = {start: a.start, rate: a.rate};
            a.start = a.hold = a.limit = null;
            touch(this);
            if (!a.done) a.reject(new DOMException("The animation was cancelled", "AbortError"));
            renew(a);
            fire(this, "cancel", {timelineTime: asTime(a,lineTime(a))});
        }
        persist() {}
        commitStyles() {
            const a = states.get(this), e = effects.get(a.effect);
            if (!e?.target || e.pseudo) throw new DOMException("The animation has no element", "NoModificationAllowedError");
            const {progress} = a.effect.getComputedTiming();
            if (progress === null) return;
            if (progress !== 0 && progress !== 1) {
                getComputedStyle(e.target); // brings the animations up to date
                const names = new Set(e.frames.flatMap(f => Object.keys(f.values)));
                for (const [name, value] of [...names].map(name => [name, styleOf(e.target, "", name, true)])) e.target.style.setProperty(name, name === "transform" ? brief(value) : value);
                return;
            }
            for (const f of e.frames) if (f.at === progress) for (const [name, value] of Object.entries(f.values)) e.target.style.setProperty(name, value);
        }
    }
    // Leaves out the arguments that a transform function can do without.
    const brief = text => text.replace(/translate\(([^,()]+), 0(px|%)?\)/g, "translate($1)").replace(/scale\(([^,()]+), \1\)/g, "scale($1)");
    class CSSAnimation extends Animation {
        get playState() {
            const e = effects.get(this.effect);
            if (e && states.get(this).cssLine && styleOf(e.target,e.pseudo ?? "","animation-play-state") !== e.style["play-state"])
                styled(e.target,e.pseudo);
            return super.playState;
        }
        get animationName() { return states.get(this).name; }
    }

    const transitionKey = Symbol();
    class CSSTransition extends Animation {
        constructor(key = null, effect) {
            if (key !== transitionKey) throw TypeError("Illegal constructor");
            super(effect);
        }
        get transitionProperty() { return effects.get(this.effect).name; }
    }
    Object.defineProperty(CSSTransition.prototype, "transitionProperty", {enumerable:true});
    // What the events of transitions and animations tell of.
    const about = new WeakMap();
    function motionOf(elapsed, pseudoElement, animation) {
        const elapsedTime = Number(elapsed);
        if (!Number.isFinite(elapsedTime)) throw TypeError("Invalid elapsed time");
        if (animation !== null && !(animation instanceof Animation)) throw TypeError("Invalid animation");
        return {elapsedTime, pseudoElement: String(pseudoElement), animation};
    }
    class TransitionEvent extends Event {
        constructor(type, init = {}) {
            if (!arguments.length) throw TypeError("Missing event type");
            super(type, init);
            const {propertyName = "", elapsedTime = 0, pseudoElement = "", animation = null} = init ?? {};
            about.set(this, {propertyName: String(propertyName), ...motionOf(elapsedTime, pseudoElement, animation)});
        }
    }
    class AnimationEvent extends Event {
        constructor(type, init = {}) {
            if (!arguments.length) throw TypeError("Missing event type");
            super(type, init);
            const {animationName = "", elapsedTime = 0, pseudoElement = "", animation = null} = init ?? {};
            about.set(this, {animationName: String(animationName), ...motionOf(elapsedTime, pseudoElement, animation)});
        }
    }
    for (const [type, first] of [[TransitionEvent, "propertyName"], [AnimationEvent, "animationName"]]) {
        for (const name of [first, "elapsedTime", "pseudoElement", "animation"]) {
            Object.defineProperty(type.prototype, name, {configurable: true, enumerable: true, get: Object.getOwnPropertyDescriptor({get [name]() {
                const held = about.get(this);
                if (!held || !(name in held)) throw TypeError("Illegal invocation");
                return held[name];
            }},name).get});
        }
    }
    // Tells the page that an animation of its style rules has started or ended.
    // The time an animation has run for, without its delay.
    function ranFor(animation) {
        const a = states.get(animation), {timing} = effects.get(a.effect);
        return Math.min(Math.max((timeOf(a) ?? 0) - timing.delay, 0), spanOf(a.effect).active);
    }
    // What a listener was waiting for goes on before the next event is told of.
    let told = Promise.resolve();
    function send(target, event) {
        sendMotion("told", document);
        told = told.then(() => target.dispatchEvent(event)).then(() => {}).then(() => {});
    }
    function announce(animation, type, ran) {
        if (states.get(animation).orphan && type !== "animationcancel") return;
        const {target, pseudo, timing} = effects.get(animation.effect), {active} = spanOf(animation.effect);
        const elapsedTime = (ran ?? (type === "animationend" ? active : Math.min(Math.max(-timing.delay, 0), active))) / 1000;
        send(target, new AnimationEvent(type, {bubbles: true, animation, animationName: animation.animationName, elapsedTime, pseudoElement: pseudo ?? ""}));
    }
    // An animation starts once its delay is over.
    function begin(animation, ended) {
        const a = states.get(animation), e = effects.get(a.effect);
        // One that is paused has begun too, unless it is held in its delay.
        if (e.begun || stateOf(a) === "idle" || !ended && (a.start === null ? a.hold < e.timing.delay : now < a.start + e.timing.delay / (a.rate || 1))) return;
        e.begun = true;
        // A delay before now starts it part of the way through.
        const {duration} = spanOf(a.effect);
        e.turn = duration && !ended ? Math.floor(ranFor(animation) / duration) : 0;
        announce(animation, "animationstart");
    }
    // An animation that repeats tells of each time it starts over.
    function repeat(animation) {
        const a = states.get(animation), e = effects.get(a.effect), {duration, active} = spanOf(a.effect), ran = ranFor(animation);
        if (!e.begun || a.done || !duration || ran >= active) return;
        const turn = Math.floor(ran / duration);
        if (turn > (e.turn ?? 0)) announce(animation, "animationiteration", turn * duration);
        e.turn = turn;
    }
    // When a running animation next starts, or starts over, if a page listens for that.
    function nextTurn(animation) {
        const a = states.get(animation), {duration} = spanOf(a.effect);
        if (starts && animation instanceof CSSAnimation && a.rate > 0 && !effects.get(a.effect).begun)
            return a.start + effects.get(a.effect).timing.delay / a.rate;
        if (!repeats || !(animation instanceof CSSAnimation) || !duration || !(a.rate > 0)) return Infinity;
        const {delay} = effects.get(a.effect).timing;
        return a.start + (delay + (Math.floor(ranFor(animation) / duration) + 1) * duration) / a.rate;
    }
    let repeats = false, starts = false;
    // What listens for animations or transitions. Only there are they looked
    // for without a script asking, as finding them takes styling each element.
    const heard = new Set(), listen = EventTarget.prototype.addEventListener;
    EventTarget.prototype.addEventListener = function addEventListener(type, callback) {
        if (/^(animation|transition)(start|end|run|iteration|cancel)$/.test(type)) {
            // What is changed next moves from how the element is now.
            if (!heard.has(this ?? window) && this instanceof Element && this.isConnected) sendMotion("turning", this, "");
            if (!heard.has(this ?? window)) {
                heard.add(this ?? window);
                if ((this ?? window) === window || this === document || this instanceof Element) hearAnimations(this instanceof Element ? this : document);
            }
        }
        repeats ||= type === "animationiteration";
        starts ||= type === "animationstart";
        return listen.apply(this ?? window, arguments);
    };
    window.addEventListener = EventTarget.prototype.addEventListener.bind(window);
    // Ends what is no longer under way, or is no longer shown.
    function reap() {
        const under = new Map(), seen = new Set();
        for (const animation of [...played]) {
            const a = states.get(animation), e = effects.get(a.effect), el = e?.owner ?? e?.target;
            if (!el) continue;
            const key = e.pseudo ?? "";
            if (animation instanceof CSSTransition) {
                if (a.done || stateOf(a) === "idle") continue;
                if (!under.has(el)) under.set(el, new Map());
                const parts = under.get(el);
                if (!parts.has(key)) parts.set(key, new Set(el.isConnected ? sendMotion("turning", el, key).map(row => row[1]) : []));
                if (!parts.get(key).has(a.id) && !(endOf(a) <= now + .01)) drop(animation);
            } else if (animation instanceof CSSAnimation && !seen.has(e) && byStyle.has(el)) {
                seen.add(e);
                if (e.snapshot) {
                    styled(el,e.pseudo);
                    continue;
                }
                const [boxed, names] = animationRows(el, key);
                if (a.gone || !boxed || !el.isConnected || names !== e.names) styled(el, e.pseudo ?? undefined);
            }
        }
    }
    // What leaves the page starts over if it is put back.
    whenLeaving((node, contents) => {
        for (const animation of played) {
            const el = targetOf(animation);
            if (animation instanceof CSSAnimation && node.contains(el) && !(contents && el === node)) states.get(animation).gone = true;
        }
    });
    const rendered = (el, pseudo) => el.isConnected && sendMotion("rendered", el, pseudo ?? "");
    function drop(animation) {
        const a = states.get(animation), ran = ranFor(animation);
        a.start = a.hold = null;
        played.delete(animation);
        retargeted.delete(animation);
        tell(animation, "transitioncancel", ran);
        a.reject(new DOMException("The transition was cancelled", "AbortError"));
        renew(a);
        fire(animation, "cancel", {timelineTime: now});
    }
    function discover() {
        reap();
        // An animation on an ancestor can change an observed box even
        // when there is no animation event listener on the ancestor.
        const roots = new Set(host.observedRoots?.());
        if (heard.size) roots.add(null);
        for (const root of roots) for (const [el, pseudo] of animatedParts(root, knownParts())) {
            if (el.isConnected) turning(el, pseudo);
            styled(el, pseudo);
        }
        for (const animation of [...played]) {
            const a = states.get(animation), e = effects.get(a.effect);
            if (!(animation instanceof CSSTransition) || a.done || a.start === null || blocked(animation)) continue;
            if (endOf(a) <= now) ended(animation);
            else if (!e.begun && now >= a.start + e.timing.delay / (a.rate || 1)) {
                e.begun = true;
                tell(animation, "transitionstart");
            }
        }
        const ruling = [...played].filter(animation => animation instanceof CSSAnimation && !states.get(animation).cssLine && targetOf(animation)?.isConnected && !blocked(animation));
        // One that ends is told of before another starts over at the same time.
        for (const animation of ruling) {
            const a = states.get(animation);
            if (a.done || a.start === null || endOf(a) > now) continue;
            a.natural = true;
            ended(animation);
            // What is drawn has ended too, however its own clock stands.
            show(targetOf(animation));
        }
        for (const animation of ruling) {
            begin(animation);
            repeat(animation);
        }
    }
    function tell(animation, type, ran) {
        const {target, name, pseudo, timing} = effects.get(animation.effect);
        const elapsedTime = (ran ?? (type === "transitionend" ? timing.duration : Math.min(Math.max(-timing.delay, 0), timing.duration))) / 1000;
        send(target, new TransitionEvent(type, {bubbles: true, animation,
            propertyName: name === "vertical-align" ? "baseline-shift" : name, elapsedTime, pseudoElement: pseudo ?? ""}));
    }
    // The transitions of an element's custom properties, which are the only ones
    // that take any time here.
    const transitionsByDocument = new WeakMap();
    function turning(el, pseudo) {
        const doc = el.ownerDocument;
        if (!transitionsByDocument.has(doc)) transitionsByDocument.set(doc,new Map());
        const turned = transitionsByDocument.get(doc);
        return sendMotion("turning", el, pseudo ?? "").map(([name, id, from, to, began, delay, duration, easing]) => {
            if (!turned.has(id)) {
                const effect = new KeyframeEffect(el, null, {pseudoElement: pseudo, delay, duration, fill: "backwards", easing});
                Object.assign(effects.get(effect), {name, owner:el, frames: [from, to].map((value, at) => ({offset: at, at, easing: "linear", composite: "auto", values: {[name]: value}}))});
                const animation = new CSSTransition(transitionKey, effect);
                Object.assign(states.get(animation), {id, start: began});
                turned.set(id, animation);
                played.add(animation);
                tell(animation, "transitionrun");
                if (effects.get(effect).begun = delay <= now - began + .01) tell(animation, "transitionstart");
            }
            return turned.get(id);
        });
    }

    // The animations that style rules give an element, as one row for each.
    const fields = ["name", "duration", "timing-function", "delay", "iteration-count", "direction", "fill-mode", "play-state", "composition", "timeline", "range-start", "range-end"];
    const initial = {timeline:"auto", "range-start":"normal", "range-end":"normal",duration: "0s", "timing-function": "ease", delay: "0s", "iteration-count": "1", direction: "normal", "fill-mode": "none", "play-state": "running", composition: "replace"};
    const ms = text => text === "auto" ? 0 : parseFloat(text) * (text.endsWith("ms") ? 1 : 1000) || 0;
    function rowsOf(values) {
        const names = items(values[0]);
        if (values.length === 1 || !names.some(name => name !== "none")) return [];
        const lists = values.map(items);
        return names.map((_, i) => Object.fromEntries(fields.map((field, j) => [field, lists[j].length ? lists[j][i % lists[j].length] : initial[field]])));
    }
    // Steps without an easing of their own have that of the animation.
    function keyframesOf(el, name, easing) {
        let found;
        const search = rules => {
            for (const rule of rules) {
                if (rule instanceof CSSKeyframesRule) { if (rule.name === name) found = rule; }
                else if (rule.cssRules && !(rule instanceof CSSStyleRule) && !(rule instanceof CSSMediaRule && !matchMedia(rule.media.mediaText).matches)) search(rule.cssRules);
            }
        };
        // Those in the element's own tree come before any in the trees around it.
        for (let root = el.getRootNode(); !found && root; root = root.host?.getRootNode()) {
            for (const sheet of [...root.styleSheets ?? [], ...root.adoptedStyleSheets ?? []]) {
                try { search(sheet.cssRules); } catch {} // A sheet from elsewhere can be closed to scripts.
            }
        }
        const frames = [];
        for (const rule of found?.cssRules ?? []) for (const key of rule.keyText.split(",")) {
            const values = {};
            for (const property of rule.style) if (!property.startsWith("animation-")) values[property] = rule.style.getPropertyValue(property);
            let offset;
            try { offset = keyOffset(key.trim()); } catch { continue; }
            const plain = !rule.style.getPropertyValue("animation-timing-function");
            const how = plain ? easing : rule.style.getPropertyValue("animation-timing-function");
            const composite = rule.style.getPropertyValue("animation-composition") || "auto";
            const earlier = frames.findIndex(f => f.key === key.trim() && f.easing === how && f.composite === composite);
            const prior = earlier < 0 ? null : frames.splice(earlier,1)[0];
            frames.push({key:key.trim(),offset,at:typeof offset === "number" ? offset : Infinity,composite,
                values:{...prior?.values,...values},easing:how,plain});
        }
        return frames.sort((a, b) => a.at - b.at);
    }
    const timingOf = row => ({delay: ms(row.delay), duration: ms(row.duration), fill: row["fill-mode"],
        iterations: row["iteration-count"] === "infinite" ? Infinity : Number(row["iteration-count"]), direction: row.direction});
    function parentBox(el) {
        return el.assignedSlot || el.parentElement || el.getRootNode().host;
    }
    function nearest(el,x,doc) {
        for (; el; el = parentBox(el)) if (scrollable(el,x)) return el;
        return doc.scrollingElement;
    }
    function timelineAt(el,name,target) {
        for (const kind of ["scroll","view"]) {
            const values = field => items(styleOf(el,"",kind+"-timeline-"+field));
            const index = values("name").lastIndexOf(name);
            if (index < 0 || !timelineVisible(el,kind,target)) continue;
            const pick = field => {
                const list = values(field);
                return list[index % list.length];
            };
            const axis = pick("axis") || "block";
            if (kind === "scroll") return new ScrollTimeline({source:el,axis});
            return new ViewTimeline({subject:el,axis,inset:pick("inset") || "auto"});
        }
    }
    function scopeIncludes(el,name) {
        const scope = styleOf(el,"","timeline-scope");
        return scope === "all" || items(scope).includes(name);
    }
    function namedTimeline(el,name) {
        for (let node = el; node; node = parentBox(node)) {
            const own = timelineAt(node,name,el);
            if (own) return own;
            if (node !== el.ownerDocument.documentElement && !scopeIncludes(node,name)) continue;
            let result;
            const pending = [...(node.shadowRoot ?? node).children].reverse();
            while (pending.length) {
                const child = pending.pop();
                if (scopeIncludes(child,name)) continue;
                result = timelineAt(child,name,el) ?? result;
                const children = (child.shadowRoot ?? child).children;
                for (let i = children.length - 1; i >= 0; i--) pending.push(children[i]);
            }
            return result;
        }
    }
    function cssTimeline(el,pseudo,name) {
        if (name.startsWith("--")) return namedTimeline(el,name);
        const args = name.slice(name.indexOf("(")+1,-1).trim().split(/\s+/).filter(Boolean);
        const axis = args.find(v => /^(inline|block|x|y)$/.test(v)) || "block";
        if (name.startsWith("view(")) return new ViewTimeline({subject:el,axis,inset:args.filter(v => v !== axis).join(" ") || "auto"});
        let container = pseudo ? el : parentBox(el);
        if (!pseudo && !args.includes("self") && !args.includes("root") && getComputedStyle(el).position === "absolute") container = el.offsetParent;
        const source = args.includes("root") ? el.ownerDocument.scrollingElement : args.includes("self") ? el :
            nearest(container,axis === "inline" || axis === "x",el.ownerDocument);
        return new ScrollTimeline({source,axis});
    }
    function attachTimeline(animation,el,pseudo,row) {
        const a = states.get(animation);
        if (row.timeline === "auto") {
            if (a.cssLine) { a.line = timeline; a.cssLine = false; a.start = now; }
            return;
        }
        const line = row.timeline === "none" ? null : cssTimeline(el,pseudo,row.timeline);
        if (!a.cssLine && a.start !== null) { a.aligned = true; a.start = 0; }
        a.cssLine = true;
        if (!line || a.line?.source !== line.source || a.line?.axis !== line.axis ||
            a.line?.subject !== line.subject || String(a.line?.insets) !== String(line.insets))
            a.line = line ?? null;
        for (const end of [false,true]) {
            const field = end ? "rangeEnd" : "rangeStart", text = row[end ? "range-end" : "range-start"];
            if (a[field+"Override"] || a[field+"Text"] === text) continue;
            a[field+"Text"] = text;
            try { a[field] = readBoundary(text,end); } catch { a[field] = null; }
        }
    }
    // The elements that have any in byStyle.
    const bearing = new Set(), retargeted = new Set();
    // Revisit the exact parts previously animated, even if their rules
    // have gone away. The first field of each style key is its pseudo.
    function knownParts() {
        const parts = [];
        for (const el of bearing) {
            for (const key of byStyle.get(el).keys()) parts.push([el, key.slice(0, key.indexOf(" "))]);
        }
        return parts;
    }
    let refreshing = false;
    // The element that owns the CSS rule still controls the effect after
    // its target changes. Flush that owner before exposing the target style.
    watchAnimationStyles((target,pseudo) => {
        if (refreshing) return;
        // A stylesheet mutation can change the timing of a paused group
        // between frames. Only resample effects installed during capture.
        if (typeof pseudo === "string" && pseudo.startsWith("::view-transition-group(") &&
            Array.from(byStyle.get(target)?.values() ?? []).some(animation => {
                const e = effects.get(animation.effect);
                return e?.snapshot && e.pseudo === pseudo;
            })) {
            refreshing = true;
            try {
                if (styled(target,pseudo).some(({animation})=>effects.get(animation?.effect)?.snapshot)) show(target);
            } finally { refreshing = false; }
        }
        if (!retargeted.size) return;
        refreshing = true;
        try {
            for (const animation of retargeted) {
                const e = effects.get(animation.effect);
                if (!e || !played.has(animation)) { retargeted.delete(animation); continue; }
                if (e.target !== target) continue;
                if (animation instanceof CSSAnimation) {
                    styled(e.owner,e.pseudo);
                    if (!e.replaced && played.has(animation))
                        e.frames = keyframesOf(e.owner,e.name,e.style["timing-function"]);
                } else if (!sendMotion("turning",e.owner,e.pseudo ?? "").some(row => row[1] === states.get(animation).id)) {
                    drop(animation);
                }
                show(target);
            }
        } finally { refreshing = false; }
    });
    function styled(el, pseudo) {
        if (!byStyle.has(el)) byStyle.set(el, new Map());
        const [boxed, ...values] = animationRows(el, pseudo ?? ""), names = values[0];
        const known = byStyle.get(el), rows = boxed && el.isConnected ? rowsOf(values) : [], prefix = `${pseudo ?? ""} `;
        // One that the rules no longer give stops where it is.
        for (const [key, animation] of known) {
            if (!key.startsWith(prefix) || !states.get(animation).gone && rows.some((row, i) => key === `${prefix}${i} ${row.name}`)) continue;
            known.delete(key);
            if (states.get(animation).done) {
                states.get(animation).orphan = true;
                if (!states.get(animation).touched) played.delete(animation);
                continue;
            }
            // One that has come to its end is finished, even if what it is on goes away.
            if (states.get(animation).start !== null && endOf(states.get(animation)) <= now) {
                // Dispatch the final CSS events while the animation still
                // has its owning element, even on an on-demand style flush.
                ended(animation);
                states.get(animation).orphan = true;
                played.delete(animation);
                continue;
            }
            states.get(animation).orphan = true;
            animation.cancel();
            played.delete(animation); // until a script plays it again
        }
        if (!known.size) bearing.delete(el);
        return rows.map((row, i) => {
            const key = `${pseudo ?? ""} ${i} ${row.name}`;
            if (row.name === "none") return {row};
            if (!known.has(key)) {
                const effect = new KeyframeEffect(el, null, {pseudoElement: pseudo, ...timingOf(row)});
                const name = row.name.replace(/^(["'])(.*)\1$/s, "$2");
                Object.assign(effects.get(effect), {owner:el, composite: row.composition, frames: keyframesOf(el, name, row["timing-function"]), name, style: row});
                const data = effects.get(effect);
                if (data.frames.some(namedOffset)) {
                    const names = new Set(data.frames.flatMap(f => Object.keys(f.values)));
                    data.base = Object.fromEntries([...names].map(k => [k,styleOf(el,pseudo ?? "",k)]));
                }
                const animation = new CSSAnimation(effect), a = states.get(animation);
                a.name = name;
                if (row["play-state"] === "paused") a.hold = 0;
                else a.start = now;
                a.late = shown;
                known.set(key, animation);
                bearing.add(el);
                played.add(animation);
            }
            // A style rule can pause it or set it going again later.
            const animation = known.get(key), e = effects.get(animation.effect);
            if (!e) return {row, animation}; // a script has taken its effect away
            e.names = names;
            e.style ??= row; // or given it another
            attachTimeline(animation,el,pseudo,row);
            if (states.get(animation).cssLine && !e.sampled) {
                e.sampled = true;
                show(el);
            }
            if ((!states.get(animation).touched || retargeted.has(animation)) && fields.some(field => field !== "play-state" && e.style[field] !== row[field])) {
                e.style = {...row, "play-state": e.style["play-state"]};
                for (const f of e.frames) if (f.plain) f.easing = row["timing-function"];
                Object.assign(e.timing, timingOf(row));
                e.composite = row.composition;
                const a = states.get(animation);
                // One that had ended and now has not starts over.
                if (a.done && stateOf(a) !== "finished") {
                    renew(a);
                    a.natural = e.begun = false;
                }
            }
            if (e.style["play-state"] !== row["play-state"]) {
                e.style = {...e.style, "play-state": row["play-state"]};
                if (row["play-state"] === "paused") animation.pause();
                else if (states.get(animation).cssLine) {
                    Object.assign(states.get(animation),{start:0,hold:null,aligned:true});
                } else animation.play();
            }
            return {row, animation};
        });
    }

    // Snapshot pseudos have CSS animation rows but no DOM boxes to discover.
    // Supply the browser keyframes while retaining author timing and overrides.
    transitionImage.start = (root,pseudo,groupFrames) => {
        const animations = [];
        for (const {animation} of styled(root,pseudo)) {
            if (!animation) continue;
            const e = effects.get(animation.effect);
            e.snapshot = true;
            let frames;
            switch (animation.animationName) {
            case "-ua-view-transition-fade-in": frames = {opacity:[0,1]}; break;
            case "-ua-view-transition-fade-out": frames = {opacity:[1,0]}; break;
            case "-ua-mix-blend-mode-plus-lighter": frames = {mixBlendMode:["plus-lighter","plus-lighter"]}; break;
            default:
                if (animation.animationName.startsWith("-ua-view-transition-group-anim-")) frames = groupFrames;
            }
            if (frames) {
                e.frames = readFrames(frames);
                for (const f of e.frames) {
                    f.plain = true;
                    f.easing = e.style["timing-function"];
                }
            }
            animations.push(animation);
        }
        return animations;
    };
    transitionImage.sample = show;
    transitionImage.clear = root => {
        const known = byStyle.get(root);
        if (!known) return;
        for (const [key,animation] of known) {
            if (!key.startsWith("::view-transition")) continue;
            known.delete(key);
            played.delete(animation);
        }
        if (!known.size) bearing.delete(root);
    };

    const targetOf = animation => effects.get(states.get(animation).effect)?.target;
    function relevant(animation) {
        const a = states.get(animation);
        if (!a.effect) return false;
        const state = stateOf(a);
        return a.cssLine && state !== "idle" || state === "running" || state === "paused" || state === "finished" && a.effect.getComputedTiming().progress !== null;
    }
    function list(root, subtree) {
        const found = [];
        const look = (el, pseudo) => {
            if (el.isConnected) found.push(...turning(el, pseudo));
            for (const {animation} of styled(el, pseudo)) if (animation) found.push(animation);
        };
        // Transition parts are virtual children, absent from the DOM walk.
        if (subtree) for (const [scope,parts] of transitionImage.parts()) {
            if (root !== scope && !root.contains(scope)) continue;
            for (const part of parts) styled(scope,part);
        }
        if (!subtree) look(root);
        else for (const [el, pseudo] of animatedParts(root, knownParts())) look(el, pseudo);
        for (const animation of played) {
            const el = targetOf(animation);
            if (animation instanceof CSSAnimation && !states.get(animation).orphan && !effects.get(animation.effect)?.snapshot || animation instanceof CSSTransition || !el?.isConnected) continue;
            if (el === root && (subtree || !effects.get(animation.effect).pseudo) || subtree && el !== root && root.contains(el)) found.push(animation);
        }
        return found.filter(relevant);
    }

    Element.prototype.animate = function animate(keyframes, options) {
        const animation = new Animation(new KeyframeEffect(this, keyframes, options), options?.timeline);
        if (options?.id !== undefined) animation.id = String(options.id);
        if (options?.rangeStart != null || options?.rangeEnd != null) {
            const a = states.get(animation);
            a.rangeStart = readBoundary(options.rangeStart,false);
            a.rangeEnd = readBoundary(options.rangeEnd,true);
        }
        if (animation.timeline !== null) animation.play();
        return animation;
    };
    Element.prototype.getAnimations = function getAnimations(options) { return list(this, !!options?.subtree); };
    for (const root of [Document, ShadowRoot]) root.prototype.getAnimations = function getAnimations() { return list(this, true); };
    Object.defineProperty(document, "timeline", {configurable: true, enumerable: true, get: () => timeline});
    for (const c of [Animation, CSSAnimation, CSSTransition, TransitionEvent, AnimationEvent, AnimationEffect, KeyframeEffect, AnimationTimeline, DocumentTimeline, ScrollTimeline, ViewTimeline, AnimationPlaybackEvent]) {
        Object.defineProperty(window, c.name, {value: c, configurable: true, writable: true});
        Object.defineProperty(c.prototype, Symbol.toStringTag, {value: c.name, configurable: true});
    }

    // The next animations to end do so, unless that is a while away: what
    // follows a message that stays for a minute shouldn't happen at once.
    host.allowAnimations = () => { limit = now + soon; };
    // A page that waits through frames sees time pass with each of them.
    host.tickTimeline = (time = 1000 / 60) => {
        sampleFrame++;
        const targets = timelineTargets();
        for (const [el,pseudo] of targets) styled(el,pseudo);
        discover();
        now += time;
        sendMotion("clock", document, now / 1000);
        discover();
        // Only what is still moving is drawn again.
        for (const animation of played) {
            const a = states.get(animation);
            if (a.line instanceof ScrollTimeline) {
                if (!blocked(animation)) sampleProgress(animation);
            } else if (!a.done && !effects.get(a.effect)?.owner && a.start !== null && stateOf(a) === "finished") {
                complete(animation);
            }
        }
        const moving = [...played].filter(animation => (!states.get(animation).done || states.get(animation).line instanceof ScrollTimeline) && targetOf(animation)?.isConnected);
        if (!moving.length) return;
        for (const animation of moving) {
            if (states.get(animation).start === null && animation instanceof CSSTransition) turn(animation);
        }
        for (const el of new Set(moving.map(targetOf))) show(el);
    };
    // What has just begun is told of before any time passes.
    host.findAnimations = discover;
    // A resize callback can observe intermediate layout even when no
    // script explicitly scheduled another animation frame.
    host.hasMovingLayout = () => [...played].some(animation => {
        const a = states.get(animation);
        if (a.cssLine || a.line instanceof ScrollTimeline || a.done || a.start === null || !targetOf(animation)?.isConnected || blocked(animation)) return false;
        return endOf(a) > now && endOf(a) <= limit;
    });
    // Given how long it is until something else happens, only what ends before
    // that does.
    host.deliverAnimations = (within = null) => {
        discover();
        let next = Infinity;
        const running = [...played].filter(animation => {
            const a = states.get(animation);
            if (a.cssLine || a.line instanceof ScrollTimeline || a.done || a.start === null || !targetOf(animation)?.isConnected || blocked(animation)) return false;
            next = Math.min(next, Math.max(now, Math.min(endOf(a), nextTurn(animation))));
            return true;
        });
        if (next > (within === null ? limit : now + within)) return;
        if (next > now) {
            now = next;
            sendMotion("clock", document, now / 1000);
            for (const animation of played) {
                if (states.get(animation).start === null && animation instanceof CSSTransition) turn(animation);
            }
            for (const el of new Set([...played].map(targetOf))) show(el);
        }
        for (const animation of running) {
            const a = states.get(animation);
            if (endOf(a) > now) continue;
            a.natural = true;
            ended(animation);
        }
    };

    // An animation as a row of a style rule.
    const flipped = {normal: "reverse", reverse: "normal"}, swapped = {forwards: "backwards", backwards: "forwards"};
    // Keep generated CSS time values within the numeric range of a
    // dimension token, even for multi-month animations.
    const cssTime = ms => Math.abs(ms)>2147483647 ? (ms/1000)+"s" : ms+"ms";
    function rowFor(animation, name) {
        const a = states.get(animation), e = effects.get(a.effect), {duration, active} = spanOf(a.effect);
        if (a.line instanceof ScrollTimeline || a.cssLine) {
            const t = timeOf(a);
            if (t === null) return {...initial,name:"none"};
            return {...initial,name, duration:cssTime(duration), delay:cssTime(-t), "play-state":"paused",
                "timing-function":e.style?.["timing-function"] ?? "linear", "iteration-count": String(e.timing.iterations),
                "fill-mode":t === active && lineTime(a) === 100 ? "both" : e.timing.fill === "auto" ? "none" : e.timing.fill, direction:e.timing.direction};
        }
        const {rate} = a.left ?? a, start = (a.left ?? a).start - (a.late ? now : 0), held = !a.left && a.start === null, q = Math.abs(rate) || 1;
        let {delay, direction, iterations, iterationStart} = e.timing, fill = e.timing.fill === "auto" ? "none" : e.timing.fill;
        if (a.left) fill = {both: "backwards", forwards: "none"}[fill] ?? fill;
        let from;
        if (rate < 0) {
            from = held ? (a.hold - delay - active) / q : start - (delay + active) / q;
            direction = flipped[direction] ?? (iterations % 2 ? {alternate: "alternate-reverse", "alternate-reverse": "alternate"}[direction] : direction);
            fill = swapped[fill] ?? fill;
        } else {
            from = held ? (delay - a.hold) / q : start + delay / q;
            from -= iterationStart * duration / q;
            iterations += iterationStart;
        }
        // One that never ends stays where it starts.
        return {name, duration: cssTime(Math.min(duration/q,1e12)), "timing-function": e.style?.["timing-function"] ?? "linear", delay: cssTime(from),
            "iteration-count": iterations === Infinity ? "infinite" : String(iterations), direction, "fill-mode": fill,
            "play-state": held ? "paused" : "running", composition: "replace"};
    }
    // Whether a script gave a style's own animation other steps than its rules do.
    const rewritten = e => e.replaced || !e.owner;
    // With two frames the easing of the whole is that of the one step.
    const oneStep = frames => frames.every(f => f.easing === "linear" && (f.at === 0 || f.at === 1));
    // An animation as a row and the rule that its steps are in.
    function ruleFor(animation, name, rules) {
        const e = effects.get(states.get(animation).effect), row = rowFor(animation, name);
        rules.push(framesText(name, e));
        if (rewritten(e)) row["timing-function"] = "linear";
        if (e.timing.easing !== "linear" && !oneStep(resolvedFrames(e))) row.easing = e.timing.easing;
        return row;
    }
    const joined = (f, e) => {
        const how = f.composite === "auto" ? e.composite : f.composite;
        return how === "add" || how === "accumulate" ? ` animation-composition: ${how};` : "";
    };
    function framesText(name, e) {
        const frames = resolvedFrames(e), whole = oneStep(frames) ? e.timing.easing : null;
        return `@keyframes ${name} { ${frames.map(f => `${f.at * 100}% { ${Object.entries(f.values)
            .map(([property, value]) => {
                // Serialize the parsed value so implied closing brackets don't
                // consume later declarations in the generated stylesheet.
                const text = valid(property, value);
                return text ? `${property}: ${text};` : "";
            }).join(" ")
            } animation-timing-function: ${whole ?? f.easing};${joined(f, e)} }`).join(" ")} }`;
    }
    // A page whose scripts go on has this undone once it has been copied.
    const marked = new Set(), ruled = new Set();
    // Stops what is moving where it is, for a picture of this moment.
    host.holdAnimations = () => {
        discover();
        // By the time a page is first seen its animations have just begun.
        now ||= .01;
        for (const el of document.querySelectorAll("svg animate, svg set")) {
            el.setAttribute("data-else-animation", now + "ms");
            marked.add(el);
        }
        // Pick up rule changes from the last frame before holding the
        // clock. Once held, the effect is treated as script-controlled.
        for (const el of [...bearing]) if (el.isConnected) styled(el);
        for (const animation of played) {
            const a = states.get(animation);
            if (stateOf(a) !== "running" || a.pending) continue;
            a.hold = timeOf(a);
            a.start = null;
            a.touched = true;
        }
    };
    host.resumeAnimations = () => {
        shown = true;
        for (const el of marked) el.removeAttribute("data-else-animation");
        for (const root of ruled) sendRules(root, "");
        marked.clear();
        ruled.clear();
    };
    host.deliverAnimations.finish = () => {
        for (const [el,pseudo] of transitionParts()) turning(el,pseudo);
        const targets = new Map(), groups = new Set();
        for (const animation of played) {
            const a = states.get(animation), e = effects.get(a.effect), el = e?.target;
            if (e?.snapshot && !e.pseudo.startsWith("::view-transition-group(")) continue;
            if (!el?.isConnected || animation instanceof CSSAnimation && !e.snapshot && !a.touched && !a.cssLine || animation instanceof CSSTransition && !["running", "paused"].includes(stateOf(a))) continue;
            const image = e.pseudo && e.frames.some(f=>"transform" in f.values) && transitionImage(el,e.pseudo,animation);
            const target = image?.isConnected ? image : el;
            if (target !== el && el === el.ownerDocument.documentElement) groups.add(target);
            if (!targets.has(target)) targets.set(target, new Map());
            const parts = targets.get(target), pseudo = target !== el ? "" : e.pseudo ?? "";
            if (!parts.has(pseudo)) parts.set(pseudo, []);
            if ((e.snapshot || !(animation instanceof CSSAnimation)) && (a.left || stateOf(a) !== "idle")) parts.get(pseudo).push(animation);
        }
        const placement = new Map(transitionImage.placements());
        for (const el of placement.keys()) if (!targets.has(el)) targets.set(el,new Map());
        const texts = new Map();
        let count = 0, marks = 0;
        for (const [el, parts] of targets) {
            const root = el.getRootNode(), rules = [], mark = String(++marks);
            if (placement.has(el)) rules.push(`[data-else-animation="${mark}"] { ${placement.get(el)} }`);
            // Group transforms are relative to the snapshot viewport.
            if (groups.has(el)) rules.push(`[data-else-animation="${mark}"] { position:fixed !important; inset:0 auto auto 0 !important; margin:0 !important; box-sizing:border-box !important; }`);
            for (const [pseudo, animations] of parts) {
                const rows = styled(el, pseudo || undefined).flatMap(({row, animation}) => {
                    const a = animation && states.get(animation);
                    if (!a?.touched && !a?.cssLine) return [row];
                    if (!a.left && stateOf(a) === "idle") return [];
                    return [rewritten(effects.get(a.effect)) ? ruleFor(animation, `else-animation-${++count}`, rules) : rowFor(animation, row.name)];
                });
                for (const animation of animations) {
                    rows.push(ruleFor(animation, `else-animation-${++count}`, rules));
                }
                rules.push(`[data-else-animation="${mark}"]${pseudo} { ${fields.map(field =>
                    `animation-${field}: ${rows.map(row => row[field] ?? initial[field]).join(", ") || initial[field] || "none"} !important;`).join(" ")}${
                    rows.some(row => row.easing) ? ` -else-animation-easing: ${rows.map(row => row.easing ?? "linear").join(", ")} !important;` : ""} }`);
            }
            el.setAttribute("data-else-animation", mark);
            marked.add(el);
            if (!texts.has(root)) texts.set(root, []);
            texts.get(root).push(...rules);
        }
        for (const [root, rules] of texts) {
            sendRules(root, rules.join("\n"));
            ruled.add(root);
        }
    };
})();
