    // What each frame loaded: where from, its document and the HTML it had.
    const frameDocuments = new WeakMap(), framesOpen = new Set();
    const framed = {
        contentDocument: {configurable: true, enumerable: true, get() { return this.isConnected && openedFrame(this)?.view.document || null; }},
        contentWindow: {configurable: true, enumerable: true, get() { return this.isConnected && (challengeWindow(this) || openedFrame(this)?.view) || null; }}
    };
    window.HTMLIFrameElement = class HTMLIFrameElement extends SourceElement {
        get srcdoc() { return this.getAttribute("srcdoc") ?? ""; }
        set srcdoc(value) { this.setAttribute("srcdoc", value); }
    };
    window.HTMLObjectElement = class HTMLObjectElement extends HTMLElement {
        get data() { return this.hasAttribute("data") ? invoke(this, "url", this.getAttribute("data"), "href") : ""; }
        set data(value) { this.setAttribute("data", value); }
    };
    window.HTMLFrameElement = class HTMLFrameElement extends SourceElement {};
    for (const type of [HTMLIFrameElement, HTMLFrameElement, HTMLObjectElement]) Object.defineProperties(type.prototype, framed);
    // The size of a frame is whatever text its attributes have.
    for (const type of [HTMLIFrameElement, HTMLObjectElement]) for (const name of ["width", "height"]) {
        Object.defineProperty(type.prototype, name, {configurable: true, enumerable: true,
            get() { return this.getAttribute(name) ?? ""; },
            set(value) { this.setAttribute(name, String(value)); }});
    }
    // A frame that has since been sent elsewhere has no document yet.
    function loadedFrame(el) {
        const frame = frameDocuments.get(el);
        return frame && frame.source === String(invoke(el, "frame")) ? frame : null;
    }
    // One that is sent nowhere has an empty document from the start, which is
    // made once a script reaches for it.
    function openedFrame(el) {
        const frame = loadedFrame(el);
        if (frame || !el.isConnected || invoke(el, "frame")?.[0] !== "about:blank") return frame;
        loadFrame(el, true);
        return loadedFrame(el);
    }
    // The window of a frame has the classes that its nodes are made from.
    let classesOfFrames;
    function frameClasses() {
        if (!classesOfFrames) {
            classesOfFrames = Object.create(Window.prototype);
            for (const name of Object.getOwnPropertyNames(window)) {
                const {value} = Object.getOwnPropertyDescriptor(window, name);
                if (typeof value === "function" && /^[A-Z]/.test(name)) Object.defineProperty(classesOfFrames, name, {value, configurable: true, writable: true});
            }
        }
        return classesOfFrames;
    }
    // What scripts scroll and measure in the window of a frame.
    const watchedSizes = new WeakMap();
    function resizeFrames() {
        for (const el of framesOpen) {
            const view = el.isConnected && loadedFrame(el)?.view;
            const size = watchedSizes.get(view);
            if (!size || size[0] === view.innerWidth && size[1] === view.innerHeight && size[2] === view.devicePixelRatio) continue;
            watchedSizes.set(view,[view.innerWidth,view.innerHeight,view.devicePixelRatio]);
            dispatch(view,new Event("resize"));
        }
    }
    function openWindow(view, doc, session) {
        const page = () => doc.documentElement, size = key => page() ? invoke(page(), "measure", key) : 0;
        // A reference obtained on about:blank still reads the current
        // same-origin viewport after its frame navigates.
        const at = key => {
            const frame = view.frameElement;
            const root = frame ? loadedFrame(frame)?.view.document.documentElement : page();
            return root ? scrolledTo(root)[key] : 0;
        };
        for (const [names, read] of [[["devicePixelRatio"], () => {
                const frame = view.frameElement;
                return frame ? (frame.ownerDocument.defaultView?.devicePixelRatio ?? 1) * frame.currentCSSZoom : window.devicePixelRatio;
            }], [["innerWidth"], () => size("clientWidth")], [["innerHeight"], () => size("clientHeight")],
            [["scrollX", "pageXOffset"], () => at("left")], [["scrollY", "pageYOffset"], () => at("top")]])
            for (const name of names) Object.defineProperty(view, name, {configurable: true, enumerable: true, get: read});
        // The default scroll source belongs to the constructor's window.
        if (window.ScrollTimeline) view.ScrollTimeline = class ScrollTimeline extends window.ScrollTimeline {
            constructor({source = doc.scrollingElement, axis} = {}) { super({source,axis}); }
        };
        view.scrollTo = view.scroll = (...args) => scrollPage(doc, args);
        view.scrollBy = (...args) => scrollPage(doc, args, true);
        view.matchMedia = query => new MediaQueryList(mediaKey, query, () => [view.innerWidth, view.innerHeight], doc);
        for (const method of ["removeEventListener","dispatchEvent"]) view[method]=EventTarget.prototype[method].bind(view);
        view.addEventListener = (type,...args) => {
            if (type === "resize" && !watchedSizes.has(view)) watchedSizes.set(view,[view.innerWidth,view.innerHeight,view.devicePixelRatio]);
            EventTarget.prototype.addEventListener.call(view,type,...args);
        };
        if (!view.frameElement) for (const type of ["pageswap","pagereveal","pageshow","pagehide"]) installHandler(view,type);
        view.requestAnimationFrame = callback => {
            if (typeof callback !== "function") throw TypeError("Expected a callback");
            return window.requestAnimationFrame(time => {
                const frame = view.frameElement;
                if (frame ? frame.isConnected && loadedFrame(frame)?.view === view : !view.closed && view.top.document === doc) callback.call(view,time);
            });
        };
        view.cancelAnimationFrame = window.cancelAnimationFrame;
        return installNavigation(view,doc,doc.location,session);
    }
    // Capture the sender before page code can edit its Location. A message
    // is cloned now and delivered in a later task only to the original window.
    const originHostname = window.location.hostname;
    let messageOrigin = window.location.origin;
    // The holder keeps the name of a popup while its documents change. Every
    // window of this realm is of the one origin.
    function identify(view, holder) {
        Object.defineProperties(view, {
            name: {configurable: true, enumerable: true, get: () => holder.name, set(value) { holder.name = String(value); }},
            origin: {configurable: true, enumerable: true, get: () => messageOrigin, set(value) {
                Object.defineProperty(view, "origin", {configurable: true, enumerable: true, writable: true, value});
            }}
        });
    }
    identify(window, popup ?? {name: ""});
    let cloneMessage;
    function sender(deliver) {
        return function postMessage(message, targetOrigin = "/", transfer = []) {
            if (!arguments.length) throw TypeError("Missing message");
            if (targetOrigin && typeof targetOrigin === "object") {
                transfer = targetOrigin.transfer ?? [];
                targetOrigin = targetOrigin.targetOrigin ?? "/";
            }
            targetOrigin = String(targetOrigin);
            if (targetOrigin !== "*" && targetOrigin !== "/") {
                try { targetOrigin = new URL(targetOrigin).origin; }
                catch { throw new DOMException("Invalid target origin", "SyntaxError"); }
            }
            const {result: data, ports} = cloneMessage(message, transfer);
            deliver(data, ports, targetOrigin === "/" ? messageOrigin : targetOrigin);
        };
    }
    function windowSender(destination, source, current) {
        return sender((data, ports, targetOrigin) => {
            if (targetOrigin !== "*" && targetOrigin !== messageOrigin) return;
            setTimeout(() => {
                if (current()) dispatch(destination, new MessageEvent("message", {data, ports, origin:messageOrigin, source}), true);
            }, 0);
        });
    }
    // Only serialized data crosses between independent VMs. Neither side
    // receives the other window's globals, document or callable JS objects.
    const foreignWindows = new WeakMap(), {parse:parseMessage,stringify:writeMessage} = JSON;
    // A frame can receive its WindowProxy before the destination loads.
    const sandboxPeers = new WeakMap();
    function sandboxPeer(el) {
        if (!el.isConnected || !el.hasAttribute("sandbox") || !el.sandbox.contains("allow-scripts") || el.sandbox.contains("allow-same-origin")) return null;
        if (!sandboxPeers.has(el)) {
            const peer = Object.create(null);
            peer.self = peer.window = peer;
            peer.postMessage = (...args) => foreignWindows.get(el)?.send?.(...args);
            sandboxPeers.set(el,Object.freeze(peer));
        }
        return sandboxPeers.get(el);
    }
    function foreignWindow(connect, active, entry, proxy) {
        const peer = proxy ?? Object.create(null);
        const link = connect(text => {
            if (active()) dispatch(window, new MessageEvent("message", {data:parseMessage(text), origin:link[0], source:peer}), true);
        });
        if (!link) return null;
        if (link[2]) messageOrigin = "null";
        if (link[3]) window.name = link[3];
        const send = sender((data,ports,target) => {
            if (!active() || target !== "*" && target !== link[0]) return;
            if (ports.length) throw new DOMException("Frame ports unsupported", "DataCloneError");
            let text;
            try { text = writeMessage(data); } catch {}
            if (text === undefined) throw new DOMException("Unsupported frame message","DataCloneError");
            link[1](text);
        });
        if (proxy) {
            entry.send = send;
            return proxy;
        }
        peer.window = peer.self = peer;
        peer.postMessage = send;
        return Object.freeze(peer);
    }
    function challengeWindow(el) {
        const entry = foreignWindows.get(el);
        return entry?.active() ? entry.peer : sandboxPeer(el);
    }
    window.installWindowMessaging = clone => {
        cloneMessage = clone;
        window.postMessage = windowSender(window, window, () => true);
        if (connectParent) window.parent = window.top = foreignWindow(connectParent, () => true);
    };
    // Documents of the page's origin share what isn't of one document, unless
    // their own realm has it.
    const sharedAPIs = ["atob", "btoa", "cancelIdleCallback", "console", "crypto", "fetch", "indexedDB", "isSecureContext", "localStorage",
        "moveBy", "moveTo", "navigator", "NodeFilter", "open", "outerHeight", "outerWidth", "performance", "queueMicrotask", "reportError", "requestIdleCallback",
        "resizeBy", "resizeTo", "screen", "screenLeft", "screenTop", "screenX", "screenY", "sessionStorage", "structuredClone"];
    function shareAPIs(view) {
        for (const name of sharedAPIs) {
            if (!(name in window) || Object.hasOwn(view, name)) continue;
            Object.defineProperty(view, name, {configurable: true, enumerable: true, get: () => window[name],
                set(value) { Object.defineProperty(view, name, {configurable: true, enumerable: true, writable: true, value}); }});
        }
        view.frames = view;
        view.length = 0;
    }
    // The part of a window's document that is on show, which nothing zooms.
    const viewports = new WeakMap();
    function viewportOf(viewport) {
        const of = viewports.get(viewport);
        if (!of) throw TypeError("Illegal invocation");
        return of;
    }
    class VisualViewport extends EventTarget {
        constructor() { throw TypeError("Illegal constructor"); }
        get offsetLeft() { viewportOf(this); return 0; }
        get offsetTop() { viewportOf(this); return 0; }
        get pageLeft() { return viewportOf(this).view.scrollX; }
        get pageTop() { return viewportOf(this).view.scrollY; }
        get width() { return viewportOf(this).doc.documentElement?.clientWidth ?? 0; }
        get height() { return viewportOf(this).view.innerHeight; }
        get scale() { viewportOf(this); return 1; }
    }
    window.VisualViewport = VisualViewport;
    function visualViewport(view, doc) {
        const viewport = Object.create(VisualViewport.prototype);
        viewports.set(viewport, {view, doc});
        return viewport;
    }
    // What a window says of itself, which a page can put its own value over.
    const windowSize = {};
    function ofWindow(self) { if (self != null && self !== window && !(self instanceof Window)) throw TypeError("Illegal invocation"); }
    function replaceable(name, read) {
        Object.defineProperty(window, name, {...Object.getOwnPropertyDescriptor({
            get [name]() {
                ofWindow(this);
                return read();
            },
            set [name](value) { ofWindow(this); Object.defineProperty(window, name, {configurable: true, enumerable: true, writable: true, value}); }
        }, name), configurable: true, enumerable: true});
    }
    const elementEvents = ["click","input","change","submit","reset","keydown","keyup","focus","blur",
        "load","error","pointerdown","pointerup","mousedown","mouseup","wheel","scroll","scrollend","scrollsnapchange","scrollsnapchanging",
        "animationstart","animationend","animationiteration","animationcancel","transitionrun","transitionstart","transitionend","transitioncancel"];
    const windowEvents = ["message","popstate","hashchange","pageswap","pagereveal","pagehide","pageshow"];
    function childView(el,url,text,global,type = "text/html") {
        const doc = newDocument(text, type === "text/html" ? "inert" : "xml", type, document.URL);
        const address = new URL(url);
        doc.location = {toString(){return this.href;}};
        for (const key of ["href","hash","host","hostname","origin","protocol","pathname","port","search"]) doc.location[key]=address[key];
        documentInfo.get(doc).url = url;
        if (!("readyState" in doc)) Object.defineProperty(doc, "readyState", {configurable: true, get: () => "complete"});
        if (url === "about:blank" || doc.contentType === "text/html" && !doc.doctype) documentInfo.get(doc).quirks = true;
        const named = new Proxy(Object.create(frameClasses()), {
            has: (target,key) => Reflect.has(target,key) || typeof key === "string" && !!doc.getElementById(key),
            get(target, key, receiver) {
                if (typeof key !== "string" || Reflect.has(target,key)) return Reflect.get(target,key,receiver);
                return doc.getElementById(key) ?? undefined;
            }
        });
        const view = Object.assign(global ? Object.setPrototypeOf(global,named) : Object.create(named), {document: doc, location: doc.location, frameElement: el, parent: window, top: window, getComputedStyle: window.getComputedStyle});
        shareAPIs(view);
        if (el) {
            identify(view, {name: el.getAttribute("name") ?? ""});
            const current = () => el.isConnected && loadedFrame(el)?.view === view;
            const send = windowSender(window, view, current);
            const parent = new Proxy(window, {
                get(target,key) {
                    if (key === "postMessage") return send;
                    if (["parent","top","self","window"].includes(key)) return parent;
                    return target[key];
                }
            });
            view.parent = view.top = parent;
            view.postMessage = windowSender(view, parent, current);
            for (const type of [...elementEvents, ...windowEvents]) installHandler(view, type);
        }
        view.window = view.self = view;
        view.getSelection = () => doc.getSelection();
        view.visualViewport = visualViewport(view, doc);
        view.CSSStyleSheet = class CSSStyleSheet extends window.CSSStyleSheet {
            constructor(options) {
                super(options);
                sheetOptions.get(this).document = doc;
            }
        };
        view.customElements = new CustomElementRegistry();
        registryData.get(view.customElements).global=true;
        associate(view.customElements,doc);
        registries.set(doc,view.customElements);
        declaredRoots(invoke(doc,"attachDeclared"));
        parsedRegistry(doc,view.customElements);
        view.CSS = Object.create(window.CSS);
        if (frameRegistry) Object.defineProperty(view.CSS,"highlights",{value:frameRegistry(doc), enumerable:true});
        Object.defineProperty(doc, "defaultView", {get() {
            if (el) return view;
            return view.closed || view.top.document !== doc ? null : view.top;
        }});
        return view;
    }
    // Same-origin auxiliary windows share a channel directory. Delivery is
    // a task of the recipient, so closing it also cancels queued messages.
    const channels = popup?.channels ?? new Map();
    const localChannels = new Set();
    class BroadcastChannel extends EventTarget {
        #name;
        #send;
        constructor(name) {
            super();
            if (!arguments.length) throw TypeError("Missing name");
            this.#name = String(name);
            if (!channels.has(this.#name)) channels.set(this.#name,new Set());
            this.#send = data => setTimeout(() => {
                if (localChannels.has(this)) dispatch(this,new MessageEvent("message",{data,origin:location.origin}),true);
            },0);
            channels.get(this.#name).add(this.#send);
            localChannels.add(this);
        }
        get name() {return this.#name;}
        postMessage(data) {
            if (!localChannels.has(this)) throw new DOMException("Channel closed","InvalidStateError");
            const copy = structuredClone(data);
            for (const send of channels.get(this.#name)) if (send !== this.#send) send(structuredClone(copy));
        }
        close() {
            if (!localChannels.delete(this)) return;
            const peers = channels.get(this.#name);
            peers.delete(this.#send);
            if (!peers.size) channels.delete(this.#name);
        }
    }
    installHandler(BroadcastChannel.prototype,"message");
    window.BroadcastChannel = BroadcastChannel;
    // The opener holds one reference across commits. Only the active
    // document supplies its properties. A superseded load cannot commit.
    const initialNavigations = new WeakMap();
    window.open = function open(url = "", target = "_blank", features = "") {
        const dest = new URL(String(url) || "about:blank",document.baseURI);
        const blank = /^about:blank(?:#.*)?$/i.test(dest.href);
        if (/^_(?!blank$)/i.test(target)) {
            call("unsupportedTarget", 1, "", "");
            return null;
        }
        if (!blank && dest.origin !== location.origin) {
            // A native tab has no opener or shared JavaScript objects.
            call("openTab", 1, dest.href, "");
            return null;
        }
        const [global, discard] = blankPopup();
        const initial = childView(null,blank ? dest.href : "about:blank","<!doctype html><body>",global);
        const detached = /(?:^|[ ,])(?:noopener|noreferrer)(?:=(?:1|yes|true))?(?:$|[ ,])/i.test(features);
        const dimension = (name,fallback) => Number(new RegExp("(?:^|[ ,])"+name+"=(\\d+)","i").exec(features)?.[1]) || fallback;
        const saved = new Map();
        let pending, closed = false;
        const context = {
            name:/^_blank$/i.test(target) ? "" : String(target), view:initial, release:discard, channels, opener:detached ? null : popup?.proxy ?? window, saved,
            width:dimension("width",innerWidth), height:dimension("height",innerHeight),
            get closed(){return closed;},
            close(){
                if (closed) return;
                closed = true;
                watchedSizes.delete(initial);
                context.release(false);
                for (const page of saved.values()) page.release(false);
                saved.clear();
            },
            async navigate(url,next) {
                const token = pending = {};
                const current = () => !closed && token === pending;
                const commit = final => {
                    if (!current()) return null;
                    if (next) {
                        next.records[next.index].href = final;
                        next.swap();
                        delete next.swap;
                        if (!current()) return null;
                        context.release(next.persist);
                        for (const [group,page] of saved) {
                            if (next.records.some(r=>r.group===group)) continue;
                            page.release(false);
                            saved.delete(group);
                        }
                    } else {
                        watchedSizes.delete(initial);
                        discard();
                    }
                    return context;
                };
                const cached = next?.type === "traverse" && saved.get(next.records[next.index].group);
                if (cached) {
                    await new Promise(resolve => setTimeout(resolve,0));
                    if (!commit(url)) throw new DOMException("Traversal interrupted","AbortError");
                    context.view = cached.view;
                    context.release = cached.release;
                    cached.restore(next);
                } else if (!await loadPopup(url,context,next,commit,current)) {
                    throw new DOMException("Navigation interrupted","AbortError");
                }
                return context.view.navigation.currentEntry;
            }
        };
        const proxy = context.proxy = new Proxy({}, {
            get(_,key) {
                if (["window","self","parent","top","globalThis"].includes(key)) return proxy;
                return context.view[key];
            },
            set(_,key,value) { return Reflect.set(context.view,key,value); },
            has(_,key) { return key in context.view; },
            ownKeys() { return Reflect.ownKeys(context.view); },
            getOwnPropertyDescriptor(_,key) {
                const d = Reflect.getOwnPropertyDescriptor(context.view,key);
                return d && {...d,configurable:true};
            },
            deleteProperty(_,key) { return Reflect.deleteProperty(context.view,key); },
            defineProperty(_,key,descriptor) {
                return Reflect.defineProperty(context.view,key,descriptor);
            }
        });
        initial.window = initial.self = initial.parent = initial.top = initial.globalThis = proxy;
        initial.opener = context.opener;
        identify(initial, context);
        Object.defineProperty(initial,"closed",{get:()=>closed});
        initial.close = context.close;
        openWindow(initial,initial.document)();
        const start = value => {
            const url = new URL(value,document.baseURI);
            if (context.view !== initial || closed) return;
            if (url.origin === location.origin) context.navigate(url.href).catch(()=>{});
            else call("openTab", 1, url.href, "");
        };
        initial.location.assign = initial.location.replace = value => {initial.location.href=value;};
        initialNavigations.set(initial,start);
        if (!blank) start(dest.href);
        return detached ? null : proxy;
    };
    // loadFrame reads the document of a frame of the page's own origin, and
    // returns a promise if that has to be fetched.
    function loadFrame(el, blank = false, session) {
        const source = invoke(el, "frame");
        if (!source || source[0] === "about:blank" && !blank) return;
        const [url, html] = session ? [session.records[session.index].href] : source;
        if (source[2]) {
            if (!openChallenge || el.hasAttribute("sandbox") && !el.sandbox?.contains("allow-scripts")) return;
            const entry = {active: () => el.isConnected && foreignWindows.get(el) === entry && invoke(el, "frame")?.[0] === url};
            foreignWindows.set(el, entry);
            entry.peer = foreignWindow(receive => openChallenge(handles.get(el), receive), entry.active, entry, sandboxPeer(el));
            return;
        }
        const saved = session?.type === "traverse" && savedFrames.get(session.records[session.index].group);
        const read = (text, global, discard, execute, address = url, type, runScripts) => {
            if (session && (asked.get(el)!==session || !el.isConnected || String(invoke(el,"frame"))!==String(source))) return;
            if (session) {
                session.swap();
                if (asked.get(el)!==session || !el.isConnected || String(invoke(el,"frame"))!==String(source)) return;
            }
            if (saved) {
                frameDocuments.set(el,{source:String(source),view:saved.view,html:null});
                saved.restore(session);
                return;
            }
            if (!session) frameDocuments.get(el)?.discard?.();
            // A frame with no scripts of its own can still be used by the page's.
            if (!global && blankPopup) [global, discard, , , , runScripts] = blankPopup();
            // A drawing is only for the page's scripts to use, and runs none.
            if (source[3]) runScripts = null;
            const view = childView(el,address,text,global,type), doc = view.document;
            unrevealed.add(view);
            frameDocuments.set(el, {source: String(source), view, discard, html: session ? null : doc.documentElement.outerHTML});
            framesOpen.add(el);
            call("frameSheet", handles.get(doc), address, handles.get(el));
            if (!el.hasAttribute("sandbox") || el.sandbox?.contains("allow-scripts")) {
                const startInline = runScripts?.(handles.get(doc));
                execute ??= startInline;
            }
            const initialize = openWindow(view, doc, session);
            const start = () => {
                initialize();
                execute?.();
                if (!session?.snapshot) return;
                const types = navigationTypes(doc);
                if (types) reveals.set(view,new ViewTransition(transitionToken, doc, undefined, types, {snapshot:session.snapshot}));
            };
            const links = [...doc.querySelectorAll('link[rel~="stylesheet"][href]')];
            if (!links.length) return start();
            return Promise.all(links.map(async link => {
                try {
                    const href = new URL(link.getAttribute("href"), doc.baseURI);
                    if (href.origin !== location.origin || link.disabled) return;
                    const reply = await host.frameFetch(href.href);
                    if (reply.ok && (!reply.url || new URL(reply.url).origin === location.origin))
                        invoke(link, "frameSheet", href.href, await reply.text());
                } catch {}
            })).then(start);
        };
        if (source[3]) return host.frameFetch(url).then(async reply => {
            if (reply.ok && (!reply.url || new URL(reply.url).origin === location.origin) &&
                reply.headers.get("content-type")?.split(";")[0].trim().toLowerCase() === source[3])
                read(await reply.text(),undefined,undefined,undefined,url,source[3]);
        }).catch(() => {});
        if (saved || html !== undefined) return read(html);
        if (url.startsWith("blob:")) {
            const blob = blobs.get(url.split("#")[0]);
            if (!blob) return;
            const type = blob.type.split(";")[0].trim();
            const xml = ["text/xml","application/xml","application/xhtml+xml","image/svg+xml"].includes(type);
            return blob.text().then(text => read(text, undefined, undefined, undefined, url, xml ? type : "text/html"));
        }
        if (blankPopup && url.startsWith("https:") && (!el.hasAttribute("sandbox") || el.sandbox?.contains("allow-scripts"))) {
            return Promise.resolve().then(() => {
                const frame = blankPopup(url);
                if (!frame) return;
                const [global, discard, text, execute, address, runScripts] = frame;
                return read(text, global, discard, execute, address, undefined, runScripts);
            });
        }
        return host.frameFetch(url).then(async reply => {
            if (reply.ok && (!reply.url || new URL(reply.url).origin === location.origin)) return read(await reply.text());
        }).catch(() => {});
    }
    // The page is shown with the documents that its scripts have changed.
    host.keepFrames = () => {
        // A final event handler can shrink the document without another
        // rendering opportunity to clamp the saved viewport offset.
        const page = document.documentElement, at = offsets.get(page);
        if (at && (at.left || at.top) && !call("viewportOffsetValid", handles.get(page), "", "")) {
            const left = scrollOffset(page,at.left,true), top = scrollOffset(page,at.top,false);
            if (left !== at.left || top !== at.top) {
                Object.assign(at,{left,top});
                call("scroll",handles.get(page),String(left),String(top));
            }
        }
        for (const el of document.querySelectorAll("iframe, object")) {
            const frame = loadedFrame(el), html = frame?.view.document.documentElement?.outerHTML;
            if (html !== undefined && html !== frame.html) invoke(el, "frame", "keep", (invoke(el, "frame")[3] ? "" : "<!DOCTYPE html>") + html);
        }
    };
    host.finishScript = (id, type) => {
        const node = wrappers.get(id);
        if (!(node instanceof HTMLScriptElement)) return;
        const event = new Event(type);
        dispatch(node,event);
    };
    window.HTMLScriptElement = class HTMLScriptElement extends SourceElement {
        static supports(type) { return ["classic","module","importmap"].includes(String(type)); }
        get text() { return this.textContent; }
        set text(value) { this.textContent = value; }
    };
    window.HTMLLinkElement = class HTMLLinkElement extends HTMLElement {};
    for(const proto of [HTMLScriptElement.prototype, HTMLLinkElement.prototype]) {
        for(const key of ["rel","type","integrity","media"]) Object.defineProperty(proto,key,{
            get(){return this.getAttribute(key) || "";},
            set(value){this.setAttribute(key,value);}
        });
    }
