    // Keep media state tied to a bounded same-origin metadata read. The
    // document worker models the playback clock without audio or video output.
    const volumes = new WeakMap(), startPositions = new WeakMap(), playbackRates = new WeakMap();
    const deferredMedia = new Map();
    function skippedContent(el) {
        const why = invoke(el,"measure","visibility")[0];
        return why === "skipped" || why === "idle";
    }
    function mediaHidden(el) {
        if (!el.isConnected) return false;
        // Audio without controls has no box, so inspect its ancestors too.
        if (skippedContent(el)) return true;
        for (let p = el.parentElement; p; p = p.parentElement) {
            if (getComputedStyle(p).contentVisibility === "hidden") return true;
        }
        for (let frame = el.ownerDocument?.defaultView?.frameElement; frame; frame = frame.ownerDocument?.defaultView?.frameElement) {
            if (skippedContent(frame) || getComputedStyle(frame).contentVisibility === "hidden") return true;
        }
        return false;
    }
    function queueMedia(el,type) {
        setTimeout(() => {
            if (!deferredMedia.has(el) && !mediaHidden(el)) return dispatch(el,new Event(type));
            if (!deferredMedia.has(el)) deferredMedia.set(el,[]);
            deferredMedia.get(el).push(type);
        },0);
    }
    const mediaLoads = new WeakMap();
    // A paused element can receive a stalled event without matching the
    // playback pseudo-classes. Update selectors before notifying listeners.
    function mediaState(el, load) {
        const buffering = !!load && !el.paused && el.readyState < 3;
        flag(el,"buffering",buffering);
        flag(el,"stalled",buffering && load.stalled);
    }
    function mediaTask(el, action) {
        const load = mediaLoads.get(el);
        setTimeout(() => action(load === mediaLoads.get(el)), 0);
    }
    window.HTMLMediaElement = class HTMLMediaElement extends SourceElement {
        get playbackRate() { return playbackRates.get(this) ?? 1; }
        set playbackRate(rate) {
            rate = +rate;
            if (!Number.isFinite(rate)) throw TypeError("Expected a finite playback rate");
            if (rate === this.playbackRate) return;
            const load = mediaLoads.get(this);
            if (load?.since != null) {
                startPositions.set(this,this.currentTime);
                load.since = performance.now();
            }
            playbackRates.set(this,rate);
            queueMedia(this,"ratechange");
        }
        get volume() { return volumes.get(this) ?? 1; }
        set volume(value) {
            value = +value;
            if (!Number.isFinite(value)) throw TypeError("Expected a finite volume");
            if (value < 0 || value > 1) throw new DOMException("Invalid volume", "IndexSizeError");
            if (value === this.volume) return;
            volumes.set(this, value);
            queueMedia(this,"volumechange");
        }
        get muted() { return this.matches(":muted"); }
        set muted(on) {
            on = Boolean(on);
            const changed = this.muted !== on;
            flag(this, "muted", on);
            flag(this, "unmuted", !on);
            if (changed) queueMedia(this,"volumechange");
        }
        get defaultMuted() { return this.hasAttribute("muted"); }
        set defaultMuted(on) { this.toggleAttribute("muted", Boolean(on)); }
        get paused() { return !call("flagged", handles.get(this), "playing", ""); }
        get seeking() { return !!mediaLoads.get(this)?.seeking; }
        get ended() { return false; }
        get readyState() { return mediaLoads.get(this)?.ready ?? 0; }
        get currentSrc() { return mediaLoads.get(this)?.url ?? ""; }
        get controls() { return this.hasAttribute("controls"); }
        set controls(on) { this.toggleAttribute("controls", !!on); }
        get loop() { return this.hasAttribute("loop"); }
        set loop(on) { this.toggleAttribute("loop", !!on); }
        get autoplay() { return this.hasAttribute("autoplay"); }
        set autoplay(value) { this.toggleAttribute("autoplay",!!value); }
        // Before metadata arrives a seek only sets the default playback position.
        get currentTime() {
            const since = mediaLoads.get(this)?.since;
            return (startPositions.get(this) ?? 0) + (since == null ? 0 : (performance.now()-since)*this.playbackRate/1000);
        }
        set currentTime(value) {
            value = +value;
            if (!Number.isFinite(value)) throw TypeError("Expected a finite time");
            startPositions.set(this, Math.max(0,value));
            const load = mediaLoads.get(this);
            if (!load?.ready) return;
            if (load.since != null) load.since = performance.now();
            if (load.seeking) return;
            load.seeking = true;
            flag(this,"seeking",true);
            mediaTask(this,current=>{
                if (!current) return;
                dispatch(this,new Event("seeking"));
                mediaTask(this,stillCurrent=>{
                    if (!stillCurrent || mediaLoads.get(this)!==load) return;
                    load.seeking = false;
                    flag(this,"seeking",false);
                    dispatch(this,new Event("seeked"));
                });
            });
        }
        get duration() { return NaN; }
        canPlayType() { return ""; }
        play() {
            const changed = this.paused;
            if (changed) {
                flag(this, "playing", true);
                mediaState(this,mediaLoads.get(this));
            }
            return new Promise((resolve, reject) => mediaTask(this, async current => {
                if (current && changed) dispatch(this, new Event("play"));
                if (!current || this.paused) reject(new DOMException("Playback interrupted", "AbortError"));
                else {
                    const load = mediaLoads.get(this);
                    if (load?.pending && this.readyState < 3) {
                        if (changed) dispatch(this,new Event("waiting"));
                        if (!load.interrupted) load.interrupted = new Promise(resolve => { load.interrupt = resolve; });
                        const interrupted = load.interrupted;
                        await Promise.race([load.pending,interrupted]);
                        if (load.interrupted !== interrupted) return reject(new DOMException("Playback interrupted","AbortError"));
                    }
                    if (this.paused || load !== mediaLoads.get(this)) return reject(new DOMException("Playback interrupted","AbortError"));
                    if (!load || load.ready !== 3) return reject(new DOMException("Unsupported media","NotSupportedError"));
                    if (load.since == null) {
                        load.since = performance.now();
                        dispatch(this,new Event("playing"));
                        if (load.recovered && load === mediaLoads.get(this)) {
                            load.recovered = false;
                            dispatch(this,new Event("timeupdate"));
                        }
                    }
                    resolve();
                }
            }));
        }
        pause() {
            if (this.paused) return;
            const load = mediaLoads.get(this);
            if (load?.since != null) {
                startPositions.set(this,this.currentTime);
                load.since = null;
            }
            if (load?.interrupt) {
                load.interrupt();
                load.interrupt = load.interrupted = null;
            }
            flag(this, "playing", false);
            mediaState(this,load);
            mediaTask(this, current => { if (current) dispatch(this, new Event("pause")); });
        }
        load() {
            mediaLoads.get(this)?.interrupt?.();
            const load = {};
            mediaLoads.set(this, load);
            mediaState(this,null);
            flag(this, "playing", false);
            flag(this, "seeking", false);
            startPositions.delete(this);
            const source = this.hasAttribute("src") ? this : Array.from(this.children).find(el => el.localName === "source" && el.getAttribute("src"));
            const src = source?.getAttribute("src");
            if (!src || !URL.canParse(src,this.baseURI)) return;
            const url = new URL(src,this.baseURI).href;
            if (!url || typeof host.frameFetch !== "function" || !invoke(this,"mediaSource",url)) return;
            load.url = url;
            let timer;
            const progress = () => {
                clearTimeout(timer);
                if (load.stalled) {
                    load.recovered = true;
                    load.stalled = false;
                    mediaState(this,load);
                }
                dispatch(this,new Event("progress"));
            };
            const watch = () => {
                clearTimeout(timer);
                timer = setTimeout(() => {
                    if (mediaLoads.get(this) !== load) return;
                    load.stalled = true;
                    mediaState(this,load);
                    dispatch(this,new Event("stalled"));
                },3000);
            };
            load.pending = Promise.resolve().then(async () => {
                if (load !== mediaLoads.get(this)) return;
                watch();
                const response = await host.frameFetch(url,{headers:{Range:"bytes=0-524287"}});
                if (!response.ok || response.url && !invoke(this,"mediaSource",response.url)) return;
                const bytes = await response.bytes();
                if (load !== mediaLoads.get(this)) return;
                const size = invoke(this,"mediaSize",String(bytes.length),bytes);
                if (!size) return;
                load.size = size;
                load.ready = 1;
                progress();
                if (load !== mediaLoads.get(this)) return;
                dispatch(this,new Event("loadedmetadata"));
                if (load !== mediaLoads.get(this)) return;
                // A server may return less than the requested metadata range.
                const range = response.headers.get("content-range")?.match(/^bytes 0-(\d+)\/(\d+)$/i);
                if (response.status === 206 && range && +range[1]+1 === bytes.length && bytes.length < Math.min(+range[2],524288)) {
                    watch();
                    const more = await host.frameFetch(url,{headers:{Range:"bytes="+bytes.length+"-524287"}});
                    if (!more.ok || more.url && !invoke(this,"mediaSource",more.url) || !(await more.bytes()).length || load !== mediaLoads.get(this)) return;
                    progress();
                }
                for (const type of ["loadeddata","canplay"]) {
                    if (load !== mediaLoads.get(this)) return;
                    if (type === "loadeddata") load.ready = 2;
                    if (type === "canplay") { load.ready = 3; mediaState(this,load); }
                    dispatch(this,new Event(type));
                }
                if (load === mediaLoads.get(this) && this.autoplay && this.muted && this.paused) this.play().catch(()=>{});
            }).catch(()=>{}).finally(()=>{
                clearTimeout(timer);
                if (load === mediaLoads.get(this) && load.ready !== 3) mediaState(this,null);
            });
        }
    };
    for (const type of ["play","pause","playing","waiting","stalled","timeupdate","volumechange","ratechange","canplay","progress","loadedmetadata","loadeddata","seeking","seeked"]) installHandler(HTMLMediaElement.prototype, type);
    window.HTMLVideoElement = class HTMLVideoElement extends HTMLMediaElement {
        get videoWidth() { return mediaLoads.get(this)?.size?.[0] ?? 0; }
        get videoHeight() { return mediaLoads.get(this)?.size?.[1] ?? 0; }
    };
    window.HTMLAudioElement = class HTMLAudioElement extends HTMLMediaElement {};
    let fullscreen = null;
    function setFullscreen(el) {
        const target = el || fullscreen;
        if (fullscreen) flag(fullscreen, "fullscreen", false);
        fullscreen = el;
        if (el) flag(el, "fullscreen", true);
        Promise.resolve().then(() => dispatch(target.isConnected ? target : document, new Event("fullscreenchange", {bubbles: true})));
    }
    // Only a page the user has clicked on may fill the screen, and only the
    // input driver clicks.
    HTMLElement.prototype.requestFullscreen = async function() {
        if (!activated || !this.isConnected || popoverOpen(this)) throw TypeError("Fullscreen request denied");
        dismissPopovers(popoverAt(flatParent(this)));
        if (fullscreen !== this) setFullscreen(this);
    };
    const menuOptions = new WeakMap(), chosenOptions = new WeakMap();
    const optionSelected = option => invoke(option, "attr", "selected") != null;
    // A closed menu shows its first enabled option if none is selected, and
    // the last of those that are.
    function chosenIn(el) {
        const chosen = [...el.options].filter(optionSelected);
        if (el.multiple) return chosen;
        if (!chosen.length && !(parseInt(el.getAttribute("size"), 10) > 1)) {
            const first = [...el.options].find(option => !option.matches(":disabled"));
            return first ? [first] : [];
        }
        return chosen.slice(-1);
    }
    window.HTMLSelectElement = class HTMLSelectElement extends HTMLElement {
        get form() { return formOwner(this); }
        get size() { return controlCount(this, "size", 0); }
        set size(value) { setControlCount(this, "size", value, 0); }
        get type() { return this.multiple ? "select-multiple" : "select-one"; }
        get options() {
            if (!menuOptions.has(this)) menuOptions.set(this, live(() => queryAll(this, "option"), true));
            return menuOptions.get(this);
        }
        get length() { return this.options.length; }
        get selectedOptions() {
            if (!chosenOptions.has(this)) chosenOptions.set(this, live(() => chosenIn(this), true));
            return chosenOptions.get(this);
        }
        get selectedIndex() { return [...this.options].indexOf(this.selectedOptions[0]); }
        set selectedIndex(index) {
            [...this.options].forEach((option, i) => setChecked(option, "selected", i === Number(index)));
        }
        get value() { return this.selectedOptions[0]?.value ?? ""; }
        set value(value) { this.selectedIndex = [...this.options].findIndex(option => option.value === String(value)); }
        add(option, before = null) {
            if (typeof before === "number") before = this.options[before] ?? null;
            (before?.parentNode ?? this).insertBefore(option, before);
        }
        remove(index) {
            if (arguments.length) this.options[index]?.remove();
            else super.remove();
        }
        showPicker() {
            if (!activated) throw new DOMException("Expected a user gesture", "NotAllowedError");
            flag(this, "open", true);
        }
    };
    window.HTMLOptionElement = class HTMLOptionElement extends HTMLElement {
        get form() { return this.closest("select")?.form ?? null; }
        get text() { return this.textContent.replace(/[\t\n\f\r ]+/g, " ").replace(/^ | $/g, ""); }
        set text(value) { this.textContent = value; }
        get value() { return this.getAttribute("value") ?? this.text; }
        set value(value) { this.setAttribute("value", value); }
        get label() { return this.getAttribute("label") || this.text; }
        set label(value) { this.setAttribute("label", value); }
        get index() { return Math.max(0, [...this.closest("select")?.options ?? []].indexOf(this)); }
        get defaultSelected() { return this.hasAttribute("selected"); }
        set defaultSelected(on) { this.toggleAttribute("selected", Boolean(on)); }
        get selected() {
            const menu = this.closest("select");
            return menu && !menu.multiple ? menu.selectedOptions[0] === this : optionSelected(this);
        }
        set selected(on) {
            const menu = this.closest("select");
            if (on && menu && !menu.multiple) for (const other of menu.options) if (other !== this && optionSelected(other)) setChecked(other, "selected", false);
            setChecked(this, "selected", on);
        }
    };
    window.Option = function Option(text = "", value, defaultSelected = false, selected = false) {
        const el = document.createElement("option");
        if (text !== "") el.textContent = text;
        if (value !== undefined) el.setAttribute("value", String(value));
        if (defaultSelected) el.setAttribute("selected", "");
        if (Boolean(selected) !== Boolean(defaultSelected)) setChecked(el, "selected", selected);
        return el;
    };
    window.Option.prototype = HTMLOptionElement.prototype;
