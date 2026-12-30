    const fragmentMoves=new WeakMap();
    // The top document and accessible child windows share traversal steps.
    // Each window still exposes only its own entries.
    let historyStep = 0;
    const histories = new WeakMap();
    // Entries in one document share a group. A discarded history group
    // need not keep the saved document or its script wrappers alive.
    const savedFrames = new WeakMap();
    function otherHistories(owner, visit) {
        if (owner !== window) visit(histories.get(window));
        for (const frame of framesOpen) {
            if (!frame.isConnected) continue;
            const view = loadedFrame(frame)?.view;
            if (view && view !== owner && histories.has(view)) visit(histories.get(view));
        }
    }
    // Each same-origin window owns its history, navigation events and URL.
    function installNavigation(window,document,location,session) {
        Object.defineProperty(window,"location",{enumerable:true,get:()=>location,set:value=>{location.href=value;}});
        let state = null, position = 0, hash = location.hash, pointedAt = null;
        // History and navigation expose the same entries, with independent state.
        const entryData = new WeakMap();
        class NavigationHistoryEntry extends EventTarget {
            constructor(record) {
                super();
                entryData.set(this, record);
            }
            get url() { return entryData.get(this).href; }
            get key() { return entryData.get(this).key; }
            get id() { return entryData.get(this).id; }
            get index() { return active() ? historyEntries.indexOf(entryData.get(this)) : -1; }
            get sameDocument() { return entryData.get(this).group === group; }
            getState() { return structuredClone(entryData.get(this).navState); }
        }
        function historyRecord(data, navState, key = crypto.randomUUID()) {
            const record = {href:location.href, data, navState, key, id:crypto.randomUUID(), group, step:historyStep};
            record.entry = new NavigationHistoryEntry(record);
            return record;
        }
        position = session?.index ?? 0;
        const group = session?.records[position].group ?? {};
        const historyEntries = session ? session.records.map(saved=>{
            const record={...saved};
            record.entry=new NavigationHistoryEntry(record);
            return record;
        }) : [historyRecord(null)];
        if (session && historyEntries[position].data != null) state=structuredClone(historyEntries[position].data);
        const frame = window.frameElement;
        const auxiliary = !frame && popup;
        const savedViews = auxiliary ? popup.saved : savedFrames;
        const initialBlank = /^about:blank(?:#|$)/.test(location.href);
        const active = () => !initialBlank && (!auxiliary || !popup.closed && popup.view === window) && (!frame || frame.isConnected && loadedFrame(frame)?.view === window);
        class NavigationActivation {
            constructor() { illegal(); }
        }
        function activationFor(entry, from, navigationType) {
            return Object.freeze(Object.assign(Object.create(NavigationActivation.prototype), {entry,from,navigationType}));
        }
        // Same-document history edits do not change the activation. Resolve
        // the previous entry in this window, even if replace removed it.
        function documentActivation(load) {
            const prior = load?.prior;
            const from = prior ? historyEntries.find(r=>r.id === prior.id)?.entry ?? new NavigationHistoryEntry(prior) : null;
            return activationFor(historyEntries[position].entry, from, load?.type ?? (frame ? "replace" : "push"));
        }
        let activation = initialBlank ? null : documentActivation(session);
        class NavigationCurrentEntryChangeEvent extends Event {
            constructor(type, init) {
                super(type, init);
                if (!(init?.from instanceof NavigationHistoryEntry)) throw TypeError("Expected an entry");
                this.from = init.from;
                this.navigationType = init.navigationType ?? null;
            }
        }
        class NavigationDestination {
            constructor(url, state, entry) {
                this.url = url;
                this.key = entry?.key ?? "";
                this.id = entry?.id ?? "";
                this.index = entry?.index ?? -1;
                this.sameDocument = url.split("#")[0] === location.href.split("#")[0] || !!entry;
                this.getState = () => structuredClone(state);
            }
        }
        let transition=null;
        const interceptors = new WeakMap();
        class NavigateEvent extends Event {
            constructor(type, init) {
                super(type, init);
                if (!init?.destination || !init.signal) throw TypeError("Missing navigation data");
                for (const key of ["destination","signal","info","navigationType","canIntercept","hashChange","userInitiated"])
                    this[key] = init[key];
                this.downloadRequest = this.formData = null;
                this.hasUAVisualTransition = false;
            }
            intercept(options = {}) {
                if (!this.isTrusted || !this.canIntercept) throw new DOMException("Cannot intercept", "SecurityError");
                const handlers = interceptors.get(this);
                if (!handlers || this.defaultPrevented) throw new DOMException("Inactive navigation", "InvalidStateError");
                handlers.push(options.handler);
            }
        }
        function entryChanged(from, navigationType) {
            dispatch(navigation, new NavigationCurrentEntryChangeEvent("currententrychange", {from, navigationType}), true);
        }
        function failedNavigation(error) {
            const committed = Promise.reject(error), finished = Promise.reject(error);
            finished.catch(()=>{});
            return {committed, finished};
        }
        function destinationEvent(type, url, data, info, entry) {
            const controller = new AbortController(), handlers = [];
            const destination = new NavigationDestination(url, data, entry);
            const event = new NavigateEvent("navigate", {cancelable:true, navigationType:type, destination,
                canIntercept:true, signal:controller.signal, info, userInitiated:false,
                hashChange:destination.sameDocument && url !== location.href});
            interceptors.set(event, handlers);
            const accepted = dispatch(navigation, event, true);
            interceptors.delete(event);
            if (!accepted) {
                controller.abort();
                throw controller.signal.reason;
            }
            if (handlers.length) {
                let resolve,reject;
                const promise=new Promise((yes,no)=>{resolve=yes;reject=no;});
                promise.catch(()=>{});
                handlers.transition=transition={navigationType:type,from:navigation.currentEntry,finished:promise};
                handlers.resolve=resolve;
                handlers.reject=reject;
            }
            return handlers;
        }
        function completeNavigation(entry, handlers) {
            const committed = Promise.resolve(entry);
            const finished = Promise.all(handlers.map(handler => {
                try { return handler?.(); } catch(error) { return Promise.reject(error); }
            })).then(() => {
                if (transition===handlers.transition) transition=null;
                handlers.resolve?.();
                dispatch(navigation, new Event("navigatesuccess"), true);
                return entry;
            }, error => {
                if (transition===handlers.transition) transition=null;
                handlers.reject?.(error);
                dispatch(navigation, new ErrorEvent("navigateerror",{error,message:String(error)}),true);
                throw error;
            });
            finished.catch(()=>{});
            return {committed, finished};
        }
        // Cross-document loads get fresh wrappers over the saved
        // history. Only URLs checked by historyURL reach this path.
        function loadEntry(url,type,navState,index=position) {
            if (!frame && !auxiliary || !active()) throw new DOMException("Document load unavailable","NotSupportedError");
            leaveEntry();
            const records=historyEntries.map(({entry,...saved})=>saved);
            const prior = records[position];
            if (type==="push" || type==="replace") {
                if (type==="push") records.length=++index;
                const key=type==="push" ? crypto.randomUUID() : records[index].key;
                records[index]={href:url,navState,key,id:crypto.randomUUID(),data:null,group:{}};
            } else if (type==="reload") {
                records[index].navState=navState;
                records[index].group={};
            }
            if (type==="push") records[index].step=historyStep+1;
            else if (type==="replace") records[index].step=historyEntries[position].step;
            const next={records,index,type,prior,swap(){
                const persist = type !== "reload" && records.some(r=>r.group===group);
                next.persist=persist;
                if (persist) savedViews.set(group,{view:window,restore,release:popup?.release});
                else savedViews.delete(group);
                const activation=activationFor(new NavigationHistoryEntry(records[index]),navigation.currentEntry,type);
                const types = auxiliary && unrevealed.has(window) ? null : navigationTypes(document);
                const outbound = types && type !== "reload" ? new ViewTransition(transitionToken, document, undefined, types, {outbound:true}) : null;
                dispatch(window,new PageSwapEvent("pageswap",{activation,viewTransition:outbound}),true);
                if (outbound && activeTransitions.get(document) === outbound) {
                    next.snapshot = transitionBoxes(document);
                    next.width=window.innerWidth;
                    next.height=window.innerHeight;
                }
                dispatch(window,new PageTransitionEvent("pagehide",{persisted:persist}),true);
                outbound?.skipTransition();
            }};
            if (auxiliary) {
                const committed=popup.navigate(url,next);
                committed.catch(()=>{});
                return {committed,finished:committed};
            }
            asked.set(frame,next);
            const committed=Promise.resolve(loadFrame(frame,false,next)).then(()=>{
                const view=loadedFrame(frame)?.view;
                if (!view || view===window || asked.get(frame)!==next || !frame.isConnected)
                    throw new DOMException("Frame navigation interrupted","AbortError");
                dispatch(frame,new Event("load"),true);
                return view.navigation.currentEntry;
            });
            committed.catch(()=>{});
            return {committed,finished:committed};
        }
        class Navigation extends EventTarget {
            get activation() { return active() ? activation : null; }
            get currentEntry() { return active() ? historyEntries[position].entry : null; }
            entries() { return active() ? historyEntries.map(r => r.entry) : []; }
            get canGoBack() { return position > 0; }
            get canGoForward() { return position + 1 < historyEntries.length; }
            get transition() { return transition; }
            updateCurrentEntry(options) {
                if (!options || !("state" in options)) throw TypeError("Missing state");
                if (!active()) throw new DOMException("No active entry","InvalidStateError");
                const data = structuredClone(options.state);
                historyEntries[position].navState = data;
                entryChanged(this.currentEntry, null);
            }
            navigate(url, options = {}) {
                if (!arguments.length) throw TypeError("Missing URL");
                try {
                    const next = invoke(document,"historyURL",String(url),location.href);
                    if (!next) throw new DOMException("Unavailable destination","NotSupportedError");
                    const data = structuredClone(options.state);
                    const push = options.history !== "replace";
                    const handlers = destinationEvent(push ? "push" : "replace",next.href,data,options.info);
                    if (!handlers.length && next.href.split("#")[0] !== location.href.split("#")[0])
                        return loadEntry(next.href,push ? "push" : "replace",data);
                    const oldURL = location.href;
                    leaveEntry();
                    place(next);
                    markTarget();
                    const entry = saveEntry(null,push,data);
                    if (oldURL !== entry.url && oldURL.split("#")[0] === entry.url.split("#")[0]) {
                        const newURL = entry.url;
                        setTimeout(()=>dispatch(window,new HashChangeEvent("hashchange",{oldURL,newURL})),0);
                    }
                    return completeNavigation(entry,handlers);
                } catch(error) { return failedNavigation(error); }
            }
            reload(options = {}) {
                try {
                    const entry=this.currentEntry;
                    if (!entry) throw new DOMException("No active entry","InvalidStateError");
                    const data = "state" in options ? structuredClone(options.state) : entry.getState();
                    const handlers=destinationEvent("reload",entry.url,data,options.info);
                    if (!handlers.length) return loadEntry(entry.url,"reload",data);
                    entryData.get(entry).navState=data;
                    entryChanged(entry,"reload");
                    return completeNavigation(entry,handlers);
                } catch(error) {return failedNavigation(error);}
            }
            traverseTo(key, options = {}) {
                const i = historyEntries.findIndex(r => r.key === key);
                if (i < 0) return failedNavigation(new DOMException("Unknown entry","InvalidStateError"));
                if (!historyEntries[i].entry.sameDocument) return loadEntry(historyEntries[i].href,"traverse",null,i);
                if (i === position) {
                    const committed = Promise.resolve(this.currentEntry);
                    return {committed,finished:committed};
                }
                let finish;
                const committed = new Promise((resolve,reject) => traverse(i-position, (entry,handlers,error) => {
                    if (error) return reject(error);
                    finish = completeNavigation(entry,handlers).finished;
                    resolve(entry);
                },options.info));
                const finished = committed.then(()=>finish);
                finished.catch(()=>{});
                return {committed,finished};
            }
            back(options) { return this.traverseTo(historyEntries[position-1]?.key, options); }
            forward(options) { return this.traverseTo(historyEntries[position+1]?.key, options); }
        }
        for (const type of ["currententrychange","navigate","navigatesuccess","navigateerror"]) installHandler(Navigation.prototype,type);
        installHandler(NavigationHistoryEntry.prototype,"dispose");
        const navigation = new Navigation();
        const peers = {
            prune() {
                if (!active()) return;
                const removed = historyEntries.splice(position+1);
                for (const r of removed) dispatch(r.entry,new Event("dispose"),true);
            },
            follow(step) {
                if (!active()) return;
                // A frame created after the destination keeps its first entry.
                const index = Math.max(0,historyEntries.findLastIndex(r=>r.step<=step));
                if (index===position || !historyEntries[index].entry.sameDocument) return;
                const entry=historyEntries[index], next=invoke(document,"historyURL",entry.href,location.href);
                if (!next) return;
                const from=navigation.currentEntry;
                leaveEntry();
                position=index;
                place(next);
                markTarget();
                state=structuredClone(entry.data);
                if (entry.at && restoring==="auto") window.scrollTo(entry.at);
                entryChanged(from,"traverse");
                dispatch(window,new PopStateEvent("popstate",{state}));
            }
        };
        histories.set(window,peers);
        function joinStep(type,record) {
            if (type!=="push" && type!=="traverse") return;
            historyStep=record.step;
            otherHistories(window,peer=>{
                if (type==="push") peer.prune();
                else peer.follow(historyStep);
            });
        }
        Object.assign(window,{navigation,Navigation,NavigationActivation,NavigationHistoryEntry,NavigationCurrentEntryChangeEvent,NavigateEvent,NavigationDestination});
        // An entry that is left remembers where the page was, to go back to there.
        let restoring = "auto";
        function leaveEntry() { historyEntries[position].at = {left:window.scrollX, top:window.scrollY}; }
        function restore(next) {
            savedViews.delete(group);
            const old = new Map(historyEntries.map(record=>[record.id,record]));
            const restored = next.records.map(saved=>{
                const record = old.get(saved.id);
                if (record) {
                    old.delete(saved.id);
                    return Object.assign(record,saved);
                }
                const fresh = {...saved};
                fresh.entry = new NavigationHistoryEntry(fresh);
                return fresh;
            });
            historyEntries.splice(0,historyEntries.length,...restored);
            position = next.index;
            activation = documentActivation(next);
            const current = restored[position];
            state = structuredClone(current.data);
            place(new URL(current.href));
            joinStep("traverse",current);
            if (current.at && restoring === "auto") window.scrollTo(current.at);
            if (auxiliary) {
                releaseDocument("resume");
                showDocument(next);
            }
            dispatch(window,new PageTransitionEvent("pageshow",{persisted:true}),true);
            for (const {entry} of old.values()) dispatch(entry,new Event("dispose"),true);
        }
        function saveEntry(data, push, navState) {
            const from = navigation.currentEntry;
            const removed = push ? historyEntries.splice(++position) : [historyEntries[position]];
            const record = historyRecord(data,navState,push ? undefined : from.key);
            record.step=push ? historyStep+1 : historyEntries[position].step;
            historyEntries[position] = record;
            state = structuredClone(data);
            if (push) joinStep("push",record);
            entryChanged(from,push ? "push" : "replace");
            for (const r of removed) dispatch(r.entry,new Event("dispose"),true);
            return record.entry;
        }
        let href = location.href;
        let query=location.search;
        if (frame || auxiliary) Object.defineProperty(location,"search",{enumerable:true,get:()=>query,set(value) {
            const next=new URL(href);
            next.search=value;
            location.href=next.href;
        }});
        function place({hash: fragment, href: url, search, ...rest}) {
            if (frame || auxiliary) query=search;
            else location.search=search;
            hash = fragment;
            href = url;
            Object.assign(location, rest);
        }
        Object.defineProperty(location,"href",{enumerable:true,get:()=>href,set(value) {
            if (initialBlank) {
                if (initialNavigations.has(window) && !/^(?:about:blank|#)/i.test(value)) return initialNavigations.get(window)(value);
                const url = new URL(String(value),href);
                if (url.href.split("#")[0] === "about:blank") moveToFragment(url.hash);
                return;
            }
            const next = invoke(document,"historyURL",String(value),href);
            if (next && next.href.split("#")[0] === href.split("#")[0] && next.href.includes("#"))
                moveToFragment(next.hash);
            else if (next && (frame || auxiliary) && active()) navigation.navigate(next.href);
        }});
        if (!initialBlank && (frame || auxiliary)) {
            location.reload = () => {if (active()) navigation.reload();};
            location.assign = value => {location.href=value;};
            location.replace = value => {if (active()) navigation.navigate(value,{history:"replace"});};
        }
        // A fragment names the element that :target matches, or quotes text that
        // the element holds.
        let quoted = null;
        function markTarget() {
            let [id, directive] = hash.slice(1).split(":~:");
            try { id = decodeURIComponent(id); } catch {}
            if (pointedAt) flag(pointedAt, "target", false);
            quoted = directive && textDirectives(document, directive)[0];
            if (quoted) {
                pointedAt = quoted.first.parentElement;
                while (!pointedAt.contains(quoted.last)) pointedAt = pointedAt.parentElement;
            } else pointedAt = id ? document.getElementById(id) ?? [...document.getElementsByName(id)].find(el => el.localName === "a") ?? null : null;
            if (pointedAt) flag(pointedAt, "target", true);
        }
        function showTarget() {
            for (const node of quoted ? new Set([quoted.first, quoted.last]) : [pointedAt]) uncover(node);
            if (quoted) reveal(quoted.first.parentElement, "center", "nearest", undefined, true);
            else reveal(pointedAt, "start", "nearest", undefined, true);
        }
        function moveToFragment(fragment,push = !!frame || document.readyState === "complete") {
            const oldURL = location.href;
            if (initialBlank) {
                const url = new URL(oldURL);
                url.hash = fragment;
                href = url.href;
                hash = url.hash;
                markTarget();
                if (href !== oldURL) {
                    const newURL = href;
                    setTimeout(()=>dispatch(window,new HashChangeEvent("hashchange",{oldURL,newURL})),0);
                }
                return;
            }
            const next = invoke(document, "historyURL", "#" + String(fragment).replace(/^#/, ""), oldURL.replace(/#.*/, ""));
            if (!next || !active()) return;
            leaveEntry();
            place(next);
            markTarget();
            if (pointedAt) showTarget();
            else if (/^(#(top)?)?$/i.test(hash)) window.scrollTo(0, 0);
            if (location.href === oldURL) return;
            saveEntry(null,push,historyEntries[position].navState);
            const newURL = location.href;
            setTimeout(() => dispatch(window, new HashChangeEvent("hashchange", {oldURL, newURL})), 0);
        }
        Object.defineProperty(location, "hash", {enumerable: true, get: () => hash, set: moveToFragment});
        function updateHistory(data, url, push) {
            const copy = structuredClone(data);
            leaveEntry();
            if (url != null && url !== "") {
                const next = invoke(document, "historyURL", String(url), location.href);
                if (!next) throw new DOMException("Invalid history URL", "SecurityError");
                place(next);
                markTarget();
            }
            saveEntry(copy, push);
        }
        function traverse(delta, done, info) {
            delta = Number(delta) | 0;
            if (!delta) return;
            setTimeout(() => {
                const entry = historyEntries[position + delta];
                if (!entry) return done?.(null,null,new DOMException("Entry lost","AbortError"));
                if (!entry.entry.sameDocument) {
                    loadEntry(entry.href,"traverse",null,position+delta);
                    return;
                }
                const from = navigation.currentEntry;
                let handlers;
                try { handlers = destinationEvent("traverse", entry.href, entry.navState, info, entry.entry); }
                catch(error) { done?.(null,null,error); return; }
                const oldURL = location.href, oldHash = hash;
                const next = invoke(document, "historyURL", entry.href, oldURL);
                if (!next) return;
                leaveEntry();
                position += delta;
                place(next);
                markTarget();
                if (entry.at && restoring === "auto") window.scrollTo(entry.at);
                state = structuredClone(entry.data);
                joinStep("traverse",entry);
                entryChanged(from,"traverse");
                if (done) done(entry.entry, handlers); else completeNavigation(entry.entry,handlers);
                const change = oldHash !== hash && new HashChangeEvent("hashchange", {oldURL, newURL:location.href});
                dispatch(window, new PopStateEvent("popstate", {state}));
                if (change) dispatch(window, change);
            }, 0);
        }
        window.history = {
            get state() { return state; },
            get length() { return historyEntries.length; },
            get scrollRestoration() { return restoring; },
            set scrollRestoration(value) { if (["auto", "manual"].includes(String(value))) restoring = String(value); },
            pushState(data, title, url) { updateHistory(data,url,true); },
            replaceState(data, title, url) { updateHistory(data,url,false); },
            back() { traverse(-1); },
            forward() { traverse(1); },
            go(delta) { traverse(delta); }
        };
        if (session) joinStep(session.type,historyEntries[position]);
        fragmentMoves.set(document,moveToFragment);
        return (show = !!frame) => {
            if (!hash) return;
            markTarget();
            if (show && pointedAt) showTarget();
        };
    }
