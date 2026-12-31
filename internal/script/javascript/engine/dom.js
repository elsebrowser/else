// A static document realm. Only the closure holds the native bridge.
((call, matchesMedia) => {
    const {blankPopup, loadPopup, popupContext: popup, popupEntry, releaseDocument} = globalThis;
    const {openChallenge, connectParent} = globalThis;
    delete globalThis.openChallenge;
    delete globalThis.connectParent;
    delete globalThis.blankPopup;
    delete globalThis.loadPopup;
    delete globalThis.popupContext;
    delete globalThis.popupEntry;
    delete globalThis.releaseDocument;
    delete globalThis.domCall;
    delete globalThis.mediaMatches;
    window.CSS = {
        escape(value) {
            if (!arguments.length) throw TypeError("Expected an identifier");
            const s = String(value);
            let result = "";
            for (let i = 0; i < s.length; i++) {
                const c = s[i], code = s.charCodeAt(i);
                if (!code) result += "\uFFFD";
                else if (code < 32 || code === 127 ||
                    ((i === 0 || (i === 1 && s[0] === "-")) && code >= 48 && code <= 57))
                    result += "\\" + code.toString(16) + " ";
                else if (s === "-") result += "\\-";
                else if (code >= 128 || /[a-zA-Z0-9_-]/.test(c)) result += c;
                else result += "\\" + c;
            }
            return result;
        },
        supports(property, value = undefined) {
            if (!arguments.length) throw TypeError("Expected a condition");
            if (arguments.length > 1 && /^\s|\s$/.test(property)) return false;
            if (arguments.length > 1) return call("supportsValue", 1, String(property), String(value));
            return call("supports", 1, String(property), "");
        }
    };
    const registeredNames = new Set();
    CSS.registerProperty = function registerProperty(definition) {
        if (definition === null || typeof definition !== "object") throw TypeError("Expected a property definition");
        const inherits = definition.inherits === undefined || Boolean(definition.inherits);
        const initial = definition.initialValue === undefined ? null : String(definition.initialValue);
        if (definition.name === undefined) throw TypeError("Expected the name of a property");
        const name = String(definition.name), syntax = definition.syntax === undefined ? "*" : String(definition.syntax);
        if (!name.startsWith("--") || name.length < 3) throw new DOMException("The name does not start with two dashes", "SyntaxError");
        if (registeredNames.has(name)) throw new DOMException(`${name} is already registered`, "InvalidModificationError");
        const wrong = call("register", 1, name, JSON.stringify([syntax, initial, inherits]));
        if (wrong) throw new DOMException(`The ${wrong} is not valid`, "SyntaxError");
        registeredNames.add(name);
        revision++;
    };
    Object.defineProperty(CSS, Symbol.toStringTag, {value: "CSS", configurable: true});
    const {DOMRect, rectList} = window;
    delete window.rectList;
    const handles = new WeakMap();
    const htmlSpace = "http://www.w3.org/1999/xhtml", svgSpace = "http://www.w3.org/2000/svg";
    // Selector libraries repeatedly scan the same class attributes.
    const classValues = new WeakMap();
    // DOM IDs are UTF-16. CSS replaces NUL and lone surrogates with U+FFFD,
    // so neither is representable in a selector. Keep such IDs distinct
    // through the UTF-8 bridge, including when querying by exact ID.
    function domID(value) {
        const id = String(value);
        return /[\0\uD800-\uDFFF]/u.test(id) ? "\0" + JSON.stringify(id) : id;
    }
    function originalID(value) {
        return value?.startsWith("\0") ? JSON.parse(value.slice(1)) : value;
    }
    const owners = new WeakMap();
    function owned(node, doc) {
        owners.set(node, doc);
        return node;
    }
    const registries = new WeakMap(), registryData = new WeakMap(), templateContents = new WeakSet();
    const wrappers = new Map();
    let revision = 0;
    const edits = new Set(["set", "removeAttr", "insert", "remove", "setText", "setHTML"]);
    // The promise has no constructor of its own to look up, as a page can put
    // another in place of the built-in one, which may itself queue microtasks.
    const enqueueJob = Promise.prototype.then.bind(Object.defineProperty(Promise.resolve(), "constructor", {value: undefined}));
    window.queueMicrotask = callback => {
        if (typeof callback !== "function") throw TypeError("Expected a callback");
        enqueueJob(() => { callback(); });
    };
    const observers = new Set();
    window.MutationRecord = class MutationRecord {
        constructor() { throw TypeError("Illegal constructor"); }
    };
    window.MutationObserver = class MutationObserver {
        constructor(callback) {
            if (typeof callback !== "function") throw TypeError("Expected a callback");
            this.callback = callback;
            this.targets = new Map();
            this.records = [];
        }
        observe(target, options = {}) {
            if (!handles.has(target)) throw TypeError("Expected a node");
            const opts = {...options};
            opts.attributes ??= "attributeFilter" in opts || "attributeOldValue" in opts;
            opts.characterData ??= "characterDataOldValue" in opts;
            if (!opts.attributes && !opts.characterData && !opts.childList) throw TypeError("Missing observation type");
            if ((!opts.attributes && (opts.attributeOldValue || opts.attributeFilter !== undefined)) ||
                (!opts.characterData && opts.characterDataOldValue)) throw TypeError("Inconsistent observation options");
            if (opts.attributeFilter) opts.attributeFilter = Array.from(opts.attributeFilter, String);
            this.targets.set(target, opts);
            observers.add(this);
        }
        disconnect() {
            observers.delete(this);
            this.targets.clear();
            this.records.length = 0;
        }
        takeRecords() { return this.records.splice(0); }
        enqueue(record) {
            this.records.push(Object.assign(Object.create(MutationRecord.prototype), record));
            if (this.scheduled) return;
            this.scheduled = true;
            enqueueJob(() => {
                this.scheduled = false;
                const batch = this.takeRecords();
                if (batch.length) this.callback(batch, this);
            });
        }
    };
    // Collect interested ancestors before detaching a node. A shadow
    // root has no parent, so document observers cannot see its changes.
    function mutation(node, op, a, b, replaced) {
        const target = op === "remove" ? node.parentNode : node;
        if (!target) return;
        const type = op === "set" || op === "removeAttr" ? "attributes" :
            op === "setText" && [3,4,7,8].includes(node.nodeType) ? "characterData" : "childList";
        const [attributeName, attributeNamespace] = type === "attributes" ? attributeKey(node, a) : [null, null];
        const interested = new Map();
        for (let n = target; n; n = n.parentNode) {
            for (const observer of observers) {
                const opts = observer.targets.get(n);
                if (!opts?.[type] || (n !== target && !opts.subtree)) continue;
                if (attributeName && opts.attributeFilter && !opts.attributeFilter.includes(attributeName)) continue;
                const old = attributeName ? opts.attributeOldValue : opts.characterDataOldValue;
                interested.set(observer, old || interested.get(observer));
            }
        }
        if (!interested.size) return;
        const old = attributeName ? invoke(node, "attr", a) ?? null : type === "characterData" ? node.nodeValue : null;
        if (op === "removeAttr" && old === null) return;
        let addedNodes = [], removedNodes = [], previousSibling = null, nextSibling = null;
        if (op === "insert") {
            if (replaced) removedNodes = replaced;
            const child = wrap(a);
            addedNodes = child.nodeType === 11 ? Array.from(child.childNodes) : [child];
            nextSibling = wrap(b);
            previousSibling = nextSibling ? nextSibling.previousSibling : target.lastChild;
        } else if (op === "remove") {
            removedNodes = [node];
            previousSibling = node.previousSibling;
            nextSibling = node.nextSibling;
        } else if (type === "childList") removedNodes = Array.from(node.childNodes);
        return () => {
            if (type === "childList" && op !== "insert" && op !== "remove") addedNodes = Array.from(node.childNodes);
            if (type === "childList" && !(addedNodes.length || removedNodes.length)) return;
            for (const [observer, includeOld] of interested) observer.enqueue({
                type, target, attributeName, attributeNamespace, oldValue:includeOld ? old : null,
                addedNodes: staticList(addedNodes), removedNodes: staticList(removedNodes), previousSibling, nextSibling
            });
        };
    }
    // What each scrolled box holds still while what is above it changes size:
    // an element, and how far below the top of the box it was last seen.
    const anchors = new Map();
    // Whether an anchor is being looked at, and whether the page has changed since they all were.
    let settling = false, edited = true, pageChecked = false;
    // The latest load that each frame was asked for, once the page has asked
    // for those it came with, and whether scripts may have added more.
    let asked = null, framesDue = false;
    function askFrame(el) {
        const load = {};
        asked.set(el, load);
        Promise.resolve(loadFrame(el)).then(() => {
            if (el.isConnected && asked.get(el) === load) frameLoaded(el);
        });
    }
    // The window in a frame hears of the load before the frame does.
    function frameLoaded(el) {
        const view = loadedFrame(el)?.view;
        if (view && view.location.href !== "about:blank") dispatch(view, new Event("load"), true);
        dispatch(el, new Event("load"));
    }
    const frameElements = (doc = document) => call("frame", handles.get(doc), "all", "").map(wrap);
    function askFrames() {
        framesDue = false;
        const scan = doc => {
            for (const el of frameElements(doc)) if (el.localName === "iframe" && !asked.has(el)) askFrame(el);
        };
        scan(document);
        for (const el of [...framesOpen]) {
            const doc = el.isConnected && loadedFrame(el)?.view.document;
            if (doc) scan(doc);
        }
    }
    function keepAnchors(box) {
        if (!edited || settling) return;
        const page = box && !anchors.size && box === document.documentElement ? box : null;
        if (page && pageChecked) return;
        edited = false;
        if (resnapIn(document, page) === false) {
            // Only the page offset is current. Nested boxes still need a turn.
            edited = pageChecked = true;
            return;
        }
        for (const el of framesOpen) {
            const doc = el.isConnected && loadedFrame(el)?.view.document;
            if (doc) resnapIn(doc);
            else framesOpen.delete(el);
        }
        for (const scroller of [...anchors.keys()]) keepAnchor(scroller);
    }
    function invoke(node, op, a = "", b = "", replaced) {
        // Boxes are measured once each scrolled box has caught up with its contents.
        if (op === "measure") keepAnchors();
        if (!handles.has(node)) throw TypeError("Illegal invocation");
        if (!edits.has(op)) return call(op, handles.get(node), a, b);
        edited = true;
        pageChecked = false;
        const attribute = op === "set" || op === "removeAttr" ? a.toLowerCase() : "";
        const previousPopover = attribute === "popover" ? node.popover : null;
        const [name, space] = attribute && upgraded.has(node) ? attributeKey(node, a) : [];
        const observed = name && node.attributeChangedCallback && node.constructor.observedAttributes?.includes(name);
        const previous = observed ? invoke(node, "attr", a) ?? null : null;
        // A replacement reports one record on the parent. Moving a
        // fragment also reports its children leaving the fragment itself.
        const fragment = observers.size && op === "insert" && wrap(a).nodeType === 11 ? wrap(a) : null;
        const emptied = fragment && mutation(fragment, "empty");
        const notify = observers.size && replaced !== false && mutation(node, op, a, b, replaced);
        if (op === "removeAttr" && attributeNodes.has(node)) {
            const [key, space] = attributeKey(node, a);
            const row = attributeRows(node).find(row => a[0] === "{" ? row[1] === key && row[2] === space : row[0] === key);
            const attr = row && attributeNodes.get(node).get(attributeID(row[2], row[1]));
            if (attr) partAttribute(attr);
        }
        const result = call(op, handles.get(node), a, b);
        if (op === "insert" && result) throw new DOMException("The node cannot be put there", result);
        if ((op === "set" || op === "removeAttr") && (node.localName === "img" && ["src", "srcset", "sizes"].includes(a) ||
            node.localName === "input" && node.type === "image" && a === "src" ||
            node.localName === "object" && a === "data" || node.localName === "embed" && a === "src")) awaitPicture(node);
        if (attribute && (a === "width" || a === "height") && contexts.has(node))
            resetCanvas.get(contexts.get(node))?.();
        if (attribute==="type" && selectedFiles.has(node) && node.type!=="file") {
            selectedFiles.delete(node);
            flag(node,"has-files",false);
        }
        if (attribute) classValues.delete(node);
        if (attribute && node instanceof HTMLLinkElement && ["href","rel","type"].includes(attribute)) {
            loadingLinks.delete(node);
            ownedSheets.delete(node);
            if (node.isConnected) sheetLoaded(node);
        }
        if (attribute === "src" && node instanceof HTMLMediaElement) node.load();
        if (attribute === "open" && node instanceof HTMLDialogElement) {
            if (op === "set") {
                if (node.isConnected) closeWatchers.add(node);
            } else {
                closeWatchers.delete(node);
                if (isModal(node)) flag(node, "modal", false);
            }
        }
        if (attribute === "popover" && popoverOpen(node) &&
            (!node.hasAttribute("popover") || node.popover !== previousPopover)) hidePopover(node);
        if (attribute === "popovertarget") popoverTargets.delete(node);
        if (asked && (op === "insert" || op === "setHTML") && !framesDue) {
            framesDue = true;
            Promise.resolve().then(askFrames);
        }
        if (op === "set" && (a === "src" || a === "srcdoc") && node.localName === "iframe" && asked?.has(node) && node.isConnected) askFrame(node);
        revision++;
        if (emptied) emptied();
        if (notify) notify();
        if (observed && (op === "set" || previous !== null))
            node.attributeChangedCallback(name, previous, invoke(node, "attr", a) ?? null, space);
        return result;
    }
    // The local name and namespace of an attribute as it is given to the bridge.
    function attributeKey(node, key) {
        if (key[0] !== "{") return [invoke(node, "namespace") === htmlSpace ? key.toLowerCase() : key, null];
        const end = key.indexOf("}");
        return [key.slice(key.indexOf(":", end) + 1), key.slice(1, end) || null];
    }
    function wrap(id) {
        if (!id) return null;
        if (!wrappers.has(id)) {
            const type = call("type", id, "", "");
            // Elements of a namespace that has no elements of its own are plain ones.
            const proto = (type === 1 ? elementTypes.get(call("tag", id, "", "")) ||
                ({[htmlSpace]: HTMLElement, [svgSpace]: SVGGraphicsElement, "http://www.w3.org/1998/Math/MathML": MathMLElement,unknown: HTMLUnknownElement}[call("elementClass", id, "", "")] ?? Element) :
                {3: Text, 4: CDATASection, 7: ProcessingInstruction, 8: Comment, 10: DocumentType}[type] ||
                (type === 9 ? Document : DocumentFragment)).prototype;
            const node = Object.create(proto);
            wrappers.set(id, node);
            handles.set(node, id);
        }
        return wrappers.get(id);
    }
    // The worker ends after document startup, before any user interactions.
    // Nodes and text to be put in at one place, as one node.
    function oneNode(at, nodes) {
        const doc = at.nodeType === 9 ? at : at.ownerDocument;
        nodes = nodes.map(node => node instanceof Node ? node : doc.createTextNode(node));
        if (nodes.length === 1) return nodes[0];
        const all = doc.createDocumentFragment();
        for (const node of nodes) all.appendChild(node);
        return all;
    }
    function select(node, op, selector) {
        const ids = invoke(node, op, String(selector));
        if (ids == null) throw new DOMException("Invalid or unsupported selector", "SyntaxError");
        if (op !== "query") return wrap(ids[0]);
        return staticList(ids.map(id => wrap(id)));
    }
    // The same elements as an array, for use in here.
    const queryAll = (node, selector) => invoke(node, "query", selector).map(id => wrap(id));
    // include dom/events.js
    // include dom/trusted.js
    // What each list, collection and attribute map has now.
    const listItems = new WeakMap(), listNames = new WeakMap();
    class NodeList {
        constructor() { throw TypeError("Illegal constructor"); }
        get length() { return listItems.get(this)().length; }
        item(index) {
            if (!arguments.length) throw TypeError("Expected an index");
            return listItems.get(this)()[index >>> 0] ?? null;
        }
    }
    class HTMLCollection {
        constructor() { throw TypeError("Illegal constructor"); }
        get length() { return listItems.get(this)().length; }
        item(index) {
            if (!arguments.length) throw TypeError("Expected an index");
            return listItems.get(this)()[index >>> 0] ?? null;
        }
        namedItem(name) {
            if (!arguments.length) throw TypeError("Expected a name");
            return listNames.get(this)().get(String(name)) ?? null;
        }
    }
    class NamedNodeMap {
        constructor() { throw TypeError("Illegal constructor"); }
        get length() { return listItems.get(this)().length; }
        item(index) { return listItems.get(this)()[index >>> 0] ?? null; }
        getNamedItem(name) { return mapOwners.get(this).getAttributeNode(name); }
        getNamedItemNS(space, name) { return mapOwners.get(this).getAttributeNodeNS(space, name); }
        setNamedItem(attr) { return mapOwners.get(this).setAttributeNode(attr); }
        setNamedItemNS(attr) { return mapOwners.get(this).setAttributeNode(attr); }
        removeNamedItem(name) {
            const attr = this.getNamedItem(name);
            if (!attr) throw new DOMException("There is no such attribute", "NotFoundError");
            return attr.ownerElement.removeAttributeNode(attr);
        }
        removeNamedItemNS(space, name) {
            const attr = this.getNamedItemNS(space, name);
            if (!attr) throw new DOMException("There is no such attribute", "NotFoundError");
            return attr.ownerElement.removeAttributeNode(attr);
        }
    }
    // Generic Array methods read length and indices through the list on each
    // step, including when an iterator predates the first insertion.
    for (const type of [NodeList, HTMLCollection, NamedNodeMap]) {
        window[type.name] = type;
        const members = type === NodeList ? ["entries", "keys", "values", "forEach"] : [];
        for (const key of [...members, Symbol.iterator])
            Object.defineProperty(type.prototype, key, {value: Array.prototype[key], configurable: true, writable: true, enumerable: typeof key === "string"});
        Object.defineProperty(type.prototype, Symbol.toStringTag, {value: type.name, configurable: true});
    }
    function isIndex(key) {
        if (typeof key !== "string") return false;
        const first = key.charCodeAt(0);
        return first >= 48 && first <= 57 && (key === "0" || first !== 48 && /^\d+$/.test(key) && Number(key) < 4294967295);
    }
    // An object with a member for each item, and for each name if it has them.
    function indexedObject(type, items, names) {
        const target = Object.create(type.prototype);
        const object = new Proxy(target, {
            get(_, key, receiver) {
                if (isIndex(key)) return items()[key];
                if (key in target) return Reflect.get(target, key, receiver);
                if (names && typeof key === "string") return names().get(key);
            },
            has(_, key) { return isIndex(key) ? key in items() : key in target || !!names && names().has(key); },
            set(_, key, value, receiver) {
                if (receiver !== object) return Reflect.defineProperty(receiver, key, {value, writable: true, enumerable: true, configurable: true});
                if (isIndex(key) || names && !(key in target) && names().has(key)) return false;
                return Reflect.set(target, key, value);
            },
            defineProperty(_, key, descriptor) {
                return !isIndex(key) && !(names && !(key in target) && names().has(key)) && Reflect.defineProperty(target, key, descriptor);
            },
            deleteProperty(_, key) {
                if (isIndex(key)) return !(key in items());
                if (Object.hasOwn(target, key)) return Reflect.deleteProperty(target, key);
                return key in target || !names || !names().has(key);
            },
            ownKeys() {
                const keys = Object.keys(items());
                if (names) for (const name of names().keys()) if (!isIndex(name) && !(name in target)) keys.push(name);
                return [...keys, ...Reflect.ownKeys(target)];
            },
            getOwnPropertyDescriptor(_, key) {
                if (isIndex(key)) return key in items() ? {value: items()[key], enumerable: true, configurable: true} : undefined;
                if (key in target) return Reflect.getOwnPropertyDescriptor(target, key);
                if (names?.().has(key)) return {value: names().get(key), enumerable: false, configurable: true};
            },
        });
        listItems.set(object, items);
        if (names) listNames.set(object, names);
        return object;
    }
    function staticList(nodes) {
        const list = Object.create(NodeList.prototype);
        for (let i = 0; i < nodes.length; i++) list[i] = nodes[i];
        listItems.set(list, () => nodes);
        return list;
    }
    // Refresh a retained collection only after a tree or attribute edit.
    function live(read, elements = false) {
        let seen = -1, nodes, names;
        function current() {
            if (seen !== revision) {
                nodes = read();
                names = null;
                seen = revision;
            }
            return nodes;
        }
        function named() {
            const list = current();
            if (!names) {
                names = new Map();
                for (const n of list) {
                    for (const name of [n.id, n.namespaceURI === htmlSpace && n.getAttribute("name")])
                        if (name && !names.has(name)) names.set(name, n);
                }
            }
            return names;
        }
        return indexedObject(elements ? HTMLCollection : NodeList, current, elements ? named : null);
    }
    const elements = new WeakMap(), allNodes = new WeakMap(), datasets = new WeakMap();
    function collection(node, cache, op) {
        if (!cache.has(node)) cache.set(node, live(() => invoke(node, op).map(id => wrap(id)), op === "children"));
        return cache.get(node);
    }
    function dataMap(node) {
        const attr = key => "data-" + key.replace(/[A-Z]/g, c => "-" + c.toLowerCase());
        return new Proxy(Object.create(null), {
            get(_, key) {
                if (typeof key === "string") return node.getAttribute(attr(key)) ?? undefined;
            },
            set(_, key, value) {
                if (typeof key !== "string" || /-[a-z]/.test(key)) throw new SyntaxError("Invalid dataset key");
                node.setAttribute(attr(key), String(value));
                return true;
            },
            has(_, key) { return typeof key === "string" && node.hasAttribute(attr(key)); },
            deleteProperty(_, key) {
                if (typeof key === "string") node.removeAttribute(attr(key));
                return true;
            },
            ownKeys() {
                return attributeRows(node).filter(([name]) => name.startsWith("data-"))
                    .map(([name]) => name.slice(5).replace(/-([a-z])/g, (_, c) => c.toUpperCase()));
            },
            getOwnPropertyDescriptor(target, key) {
                if (this.has(target, key)) return {value:this.get(target,key), enumerable:true, configurable:true, writable:true};
            }
        });
    }
    const inlineText = el => el.getAttribute("style") || "", setInlineText = (text, el) => el.setAttribute("style", text);
    const inlineStyles = new WeakMap(), styleObjects = new WeakMap();
    // Pages make a style object for each element that they touch, so what
    // those share is on their classes, whose methods are called on the proxy.
    const own = style => styleObjects.get(style) ?? style;
    function indexed(target, key, names) {
        if (typeof key !== "string" || !/^\d+$/.test(key)) return Reflect.getOwnPropertyDescriptor(target, key);
        const value = names(target)[key];
        return value === undefined ? undefined : {value, enumerable: true, configurable: true};
    }
    function styleProxy(target, handler) {
        const object = new Proxy(target, handler);
        styleObjects.set(object, target);
        return object;
    }
    // A style object has a member for each property the engine acts on.
    const knownProperties = new Map();
    function hasProperty(name) {
        if (!/^-?[a-z][a-z-]*$/.test(name)) return false;
        if (!knownProperties.has(name)) knownProperties.set(name, call("supports", 1, `(${name}: inherit)`, ""));
        return knownProperties.get(name);
    }
    function propertyName(key) {
        if (key === "cssFloat") return "float";
        return key.replace(/^[wW]ebkit(?=[A-Z])/, "-webkit").replace(/[A-Z]/g, c => "-" + c.toLowerCase());
    }
    // The styles of a few rules have members for their descriptors alone.
    const descriptorTypes = new Map();
    function descriptorType(rule) {
        if (!descriptorTypes.has(rule)) {
            const name = {"@position-try": "CSSPositionTryDescriptors", "@page": "CSSPageDescriptors", "@font-face": "CSSFontFaceDescriptors"}[rule] || "CSSStyleDeclaration";
            const type = {[name]: class extends StoredStyle {}}[name];
            Object.defineProperty(type.prototype, Symbol.toStringTag, {value: name, configurable: true});
            for (const property of call("descriptors", 1, rule, ""))
                for (const key of new Set([property, property.replace(/-(.)/g, (_, c) => c.toUpperCase())]))
                    Object.defineProperty(type.prototype, key, Object.getOwnPropertyDescriptor({
                        get [key]() { return this.getPropertyValue(property); },
                        set [key](value) { this.setProperty(property, value); }
                    }, key));
            descriptorTypes.set(rule, type);
        }
        return descriptorTypes.get(rule);
    }
    // A style that scripts can change. Source gives its text, and write replaces
    // it. The kind names an at-rule with declarations of its own.
    let storedNames, storedStyles;
    const styleToken = Symbol();
    const StoredStyle = class CSSStyleDeclaration {
        static [Symbol.hasInstance](value) {
            return this === StoredStyle && styleObjects.has(value) || super[Symbol.hasInstance](value);
        }
        #source; #write; #kind; #rule; #owner; #seen; #parsed;
        constructor(token, source, write, kind, rule, owner) {
            if (token !== styleToken) illegal();
            this.#source = source;
            this.#write = write;
            this.#kind = kind;
            this.#rule = rule;
            this.#owner = owner;
        }
        #read() {
            const text = this.#source(this.#owner);
            if (this.#seen !== text) {
                this.#parsed = call("style", 1, text, this.#kind);
                this.#seen = text;
            }
            return this.#parsed;
        }
        #find(name) {
            name = String(name);
            // A shorthand that is not known yet may have been changed since.
            const row = this.#read().rows.find(r => r[0] === name && name !== "all" && !r[1].includes("("));
            if (row && name !== "scroll-snap-type" && !((name.endsWith("opacity") || name === "shape-image-threshold") && row[1].endsWith("%")) &&
                !(name.endsWith("-timing-function") && row[1].startsWith("step-"))) return row.slice(1);
            return call("property", 1, this.#seen, `${this.#kind}/${name}`);
        }
        static {
            storedNames = style => style.#read().rows.map(r => r[0]);
            storedStyles = {get: style => styleObjects.has(style) && #source in styleObjects.get(style) ? () => own(style).#read() : undefined};
        }
        getPropertyValue(name) { needs(arguments, 1); return own(this).#find(name)[0]; }
        getPropertyPriority(name) { needs(arguments, 1); return own(this).#find(name)[1] ? "important" : ""; }
        get cssText() { const style = own(this); return call("cssText", 1, style.#source(style.#owner), style.#kind); }
        set cssText(text) { const style = own(this); style.#write(call("style", 1, String(text ?? ""), style.#kind).text, style.#owner); }
        get length() { return own(this).#read().rows.length; }
        get parentRule() { return own(this).#rule; }
        item(index) { needs(arguments, 1); return own(this).#read().rows[index >>> 0]?.[0] ?? ""; }
        setProperty(name, value, priority = "") {
            needs(arguments, 2);
            const style = own(this);
            name = String(name);
            value = value === null ? "" : `${value}`; // a symbol throws
            priority = String(priority ?? "").toLowerCase();
            const custom = name.startsWith("--");
            if (custom && /[\t\n\f\r ]/.test(name)) return;
            if (custom) name = CSS.escape(name);
            // Space alone is a value of a custom property.
            value = value.trim() || (custom && value ? " " : "");
            if (!(custom || /^[-a-zA-Z_][-a-zA-Z0-9_]*$/.test(name)) || (priority && priority !== "important")) return;
            const text = call("declare", 1, style.#source(style.#owner), JSON.stringify({Rule: style.#kind, Name: name, Value: value, Important: !!priority}));
            if (text !== null && text !== style.#read().text) style.#write(text, style.#owner);
        }
        removeProperty(name) {
            needs(arguments, 1);
            const style = own(this), old = style.getPropertyValue(name);
            style.setProperty(name, "");
            return old;
        }
        [Symbol.iterator]() { return storedNames(own(this))[Symbol.iterator](); }
    };
    // The style of an element or a rule, which has the CSS properties.
    class CSSStyleProperties extends StoredStyle {
        get cssFloat() { return this.getPropertyValue("float"); }
        set cssFloat(value) { this.setProperty("float", value); }
    }
    const storedHandler = {
        ownKeys(target) { return [...storedNames(target).map((_, i) => String(i)), ...Reflect.ownKeys(target)]; },
        getOwnPropertyDescriptor: (target, key) => indexed(target, key, storedNames),
        get(target, key) {
            if (typeof key !== "string" || key in target) return target[key];
            if (/^\d+$/.test(key)) return storedNames(target)[key];
            return target.getPropertyValue(propertyName(key));
        },
        has(target, key) {
            return key in target || typeof key === "string" && (/^\d+$/.test(key) ? key < target.length : hasProperty(propertyName(key)));
        },
        set(target, key, value) {
            if (key === "cssText") target.cssText = value;
            else if (key !== "length" && key !== "parentRule") target.setProperty(propertyName(key), value);
            return true;
        },
    };
    // An at-rule with descriptors has members for those alone.
    const descriptorHandler = {
        ...storedHandler,
        get(target, key) { return typeof key !== "string" || key in target || !/^\d+$/.test(key) ? target[key] : storedNames(target)[key]; },
        has(target, key) { return key in target || typeof key === "string" && /^\d+$/.test(key) && key < target.length; },
    };
    // Source and write are given the owner, so that elements can share them.
    function styleObject(source, write, kind = "", rule = null, owner = null) {
        if (kind !== "@position-try" && kind !== "@page" && kind !== "@font-face") return styleProxy(new CSSStyleProperties(styleToken, source, write, kind, rule, owner), storedHandler);
        return styleProxy(new (descriptorType(kind))(styleToken, source, write, kind, rule, owner), descriptorHandler);
    }
    let computedNames;
    const shorthandParts = new Map();
    function longhands(name) {
        if (!shorthandParts.has(name)) shorthandParts.set(name, hasProperty(name) ? call("longhands", 1, name, "") : []);
        return shorthandParts.get(name);
    }
    // Resolve logical dimensions and edges on every read of a live style.
    function physicalName(name, style) {
        if (name.includes("inline") || name.includes("block") || /^border-(start|end)-/.test(name)) {
            const mode = style.getPropertyValue("writing-mode") || "horizontal-tb";
            const vertical = /^(vertical|sideways)-/.test(mode);
            const reverse = (style.getPropertyValue("direction") === "rtl") !== (mode === "sideways-lr");
            const sides = (start, end, flip) => flip ? {start:end, end:start} : {start, end};
            const block = vertical ? sides("left", "right", mode.endsWith("-rl")) : sides("top", "bottom");
            const inline = vertical ? sides("top", "bottom", reverse) : sides("left", "right", reverse);
            name = name.replace(/^(min-|max-)?(block|inline)-size$/, (_, limit = "", axis) =>
                limit + ((axis === "inline") === vertical ? "height" : "width"))
                .replace(/^(margin|padding|border|inset)-(block|inline)-(start|end)/, (_, property, axis, edge) =>
                    property + "-" + (axis === "block" ? block : inline)[edge])
                .replace(/^border-(start|end)-(start|end)-radius$/, (_, b, i) =>
                    vertical ? `border-${inline[i]}-${block[b]}-radius` : `border-${block[b]}-${inline[i]}-radius`);
        }
        return name.replace(/^inset-(?=top|bottom|left|right)/, "").replace(/^grid-(?=(row-|column-)?gap$)/, "").replace("word-wrap", "overflow-wrap").replace("font-stretch", "font-width").replace(/^(-webkit-print-)?color-adjust$/, "print-color-adjust")
            .replace(/^-webkit-(?=(appearance|perspective|perspective-origin|backface-visibility|transform|transform-origin|transform-style|border-radius|box-shadow|filter|background-(clip|origin|size)|mask(-image|-position|-size|-repeat|-origin|-clip)?|transition|animation)$)/, "");
    }
    // One value as scripts see it, made so only when it is asked for.
    function scripted(name, value) {
        if (value === undefined) return value;
        // Computed colours serialize as rgb() or rgba().
        const hex = value[0] === "#" && /^#([0-9a-f]{6})([0-9a-f]{2})?$/i.exec(value);
        if (hex) {
            const [r, g, b] = [0, 2, 4].map(i => parseInt(hex[1].slice(i, i + 2), 16));
            const byte = parseInt(hex[2] ?? "ff", 16);
            // Two places when they are enough to tell steps apart.
            const short = Math.round(byte / 255 * 100) / 100;
            const alpha = Math.round(short * 255) === byte ? short : Math.round(byte / 255 * 1000) / 1000;
            value = alpha === 1 ? `rgb(${r}, ${g}, ${b})` : `rgba(${r}, ${g}, ${b}, ${alpha})`;
        }
        if (value === "transparent" && name.endsWith("color")) value = "rgba(0, 0, 0, 0)";
        return value;
    }
    function readOnly() { throw new DOMException("Computed style is read-only", "NoModificationAllowedError"); }
    let namesOf;
    class ComputedStyle {
        #node; #pseudo; #unlaid; #seen = -1; #values; #listed = -1; #list;
        constructor(node, pseudo, unlaid) {
            this.#node = node;
            this.#pseudo = pseudo;
            this.#unlaid = unlaid;
        }
        #read() {
            if (this.#seen !== revision) {
                this.#values = new Map(invoke(this.#node, "computed", this.#pseudo));
                this.#seen = revision;
            }
            return this.#values;
        }
        // There are none for an element that is not in the page.
        static {
            namesOf = style => {
                if (!style.#read().size) return [];
                if (style.#listed !== revision) {
                    style.#list = [...computedNames ??= call("computedNames", 1, "", ""), ...invoke(style.#node, "variables", style.#pseudo)];
                    style.#listed = revision;
                }
                return style.#list;
            };
        }
        getPropertyValue(name) {
            needs(arguments, 1);
            const style = own(this), node = style.#node, pseudo = style.#pseudo, unlaid = style.#unlaid;
            name = String(name);
            if (name.startsWith("--")) return invoke(node, "variable", name, pseudo);
            const logicalRadius = /^border-(start|end)-(start|end)-radius$/i.test(name);
            if (unlaid && name.toLowerCase() === "font-stretch") return invoke(node, "unlaid", "font-stretch", pseudo);
            name = physicalName(name.toLowerCase(), style);
            const parts = longhands(name);
            if (parts.length) {
                // Grid shorthands describe the explicit template. Used tracks
                // include implicit rows and replace auto with layout sizes.
                const template = (name === "grid-template" || name === "grid") &&
                    ["grid-template-rows", "grid-template-columns"].some(key => (style.#read().get(key) ?? "none") !== "none");
                const values = parts.map(part => template && (part === "grid-template-rows" || part === "grid-template-columns")
                    ? style.#read().get(part) ?? "none" : style.getPropertyValue(part));
                // A line in the text's own colour has none in the shorthand.
                const ink = parts.indexOf("text-decoration-color");
                if (ink >= 0 && values[ink] === style.getPropertyValue("color")) values[ink] = "currentcolor";
                const value = values.some(Boolean) && call("shorthand", 1, name, values.join("\n"));
                if (value) return value;
            }
            if ((!pseudo || pseudo === "::before" || pseudo === "::after" || pseudo === "::marker" || pseudo==="::backdrop") && !unlaid && (name==="line-height" && node.localName==="input" || /^(width|height|transform|transform-origin|perspective-origin|grid-template-(columns|rows)|top|right|bottom|left|(margin|padding)-(top|right|bottom|left))$/.test(name))) {
                const used = invoke(node, "used", name, pseudo);
                if (used) return used;
            }
            if (unlaid && !logicalRadius && /^border-.*-radius$/.test(name)) return style.#read().get(name)?.replace(/^\S+$/, "$& $&") ?? "";
            return scripted(name, invoke(node, unlaid ? "unlaid" : "resolved", name, pseudo)) || (scripted(name, style.#read().get(name)) ?? "");
        }
        getPropertyPriority(name) { needs(arguments, 1); return ""; }
        get cssText() { return ""; }
        set cssText(_) { readOnly(); }
        get length() { return namesOf(own(this)).length; }
        get parentRule() { return null; }
        item(index) { needs(arguments, 1); return namesOf(own(this))[index >>> 0] ?? ""; }
        [Symbol.iterator]() { return namesOf(own(this))[Symbol.iterator](); }
        setProperty(name, value) { needs(arguments, 2); readOnly(); }
        removeProperty(name) { needs(arguments, 1); readOnly(); }
    }
    // CSS property attributes are discoverable through the prototype as well as item().
    for (const name of computedNames ??= call("computedNames", 1, "", "")) {
        const key = name.replace(/-([a-z])/g, (_, c) => c.toUpperCase());
        if (!(key in CSSStyleProperties.prototype)) Object.defineProperty(CSSStyleProperties.prototype, key, {
            enumerable:true, configurable:true, get() { return this.getPropertyValue(name); },
            set(value) { this.setProperty(name, value); }
        });
    }
    Object.defineProperty(ComputedStyle.prototype, Symbol.toStringTag, {value: "CSSStyleProperties", configurable: true});
    const computedHandler = {
        getPrototypeOf: () => CSSStyleProperties.prototype,
        ownKeys(target) { return [...namesOf(target).map((_, i) => String(i)), ...Reflect.ownKeys(target)]; },
        getOwnPropertyDescriptor: (target, key) => indexed(target, key, namesOf),
        get(target, key) {
            if (typeof key !== "string" || key in target) return target[key];
            if (/^\d+$/.test(key)) return namesOf(target)[key];
            return target.getPropertyValue(propertyName(key));
        },
        has(target, key) {
            return key in target || typeof key === "string" && (/^\d+$/.test(key) ? key < target.length : hasProperty(propertyName(key)));
        },
        set: readOnly,
    };
    // Unlaid leaves out what layout makes of a value.
    function computedStyle(node, pseudo, unlaid = false) { return styleProxy(new ComputedStyle(node, pseudo, unlaid), computedHandler); }
    let leaving, keeping = false;
    window.whenLeaving = f => { leaving = f; };
    // For typed.js and animate.js, which take them away.
    window.typedStyles = {call, invoke, computedStyle, hasProperty, longhands, storedStyles, isElement: value => isNode(value, 1)};
    window.timelineBounds = el => invoke(el,"measure","timelineBounds");
    window.timelineVisible = (source,kind,target) => invoke(source,"timelineVisible",kind,handles.get(target));
    window.timelineTargets = () => invoke(document, "timelineTargets").map(([id,pseudo]) => [wrap(id),pseudo || undefined]);
    window.hearAnimations = root => invoke(root, "hear");
    // Those of one tree, or of all that have been heard.
    window.transitionParts = () => invoke(document,"transitionParts").map(([id,pseudo])=>[wrap(id),pseudo || undefined]);
    window.animatedParts = (root, known) => invoke(root ?? document, root ? "animated" : "heard",
        known.map(([el, pseudo]) => handles.get(el) + "," + pseudo).join(" ")).map(([id,pseudo]) => [wrap(id),pseudo || undefined]);
    window.animationRows = (node, pseudo) => invoke(node, "animationRows", pseudo);
    window.animationStyle = (node, pseudo, name, unlaid) => invoke(node, unlaid ? "unlaid" : "resolved", name, pseudo);
    let refreshAnimations;
    window.watchAnimationStyles = fn => { refreshAnimations = fn; };
    window.getComputedStyle = function getComputedStyle(node, pseudo = undefined) {
        refreshAnimations?.(node,pseudo);
        if (!handles.has(node) || node.nodeType !== 1) throw TypeError("Expected an element");
        pseudo = String(pseudo ?? "");
        if (!pseudo.startsWith(":")) pseudo = "";
        if (pseudo.includes("\\")) pseudo = call("pseudoName", 1, pseudo, "");
        return computedStyle(node, pseudo.replace(/^:?:(before|after)$/i, (_, name) => "::" + name.toLowerCase()));
    };
    let upgrading, constructing;
    const xmlSpace = "http://www.w3.org/XML/1998/namespace", xmlnsSpace = "http://www.w3.org/2000/xmlns/";
    const nameError = name => new DOMException(`"${name}" is not a valid name`, "InvalidCharacterError");
    const elementName = name => /^([a-z][^\0\t\n\f\r />]*|[:_\u0080-\uffff][a-z0-9.:_\u0080-\uffff-]*)$/i.test(name);
    const attributeName = name => /^[^\0\t\n\f\r /=>]+$/.test(name);
    // The namespace, prefix and local name in a qualified name.
    function splitName(space, name, valid) {
        space = space == null ? null : String(space) || null;
        name = String(name);
        const colon = name.indexOf(":");
        const prefix = colon < 0 ? null : name.slice(0, colon), local = name.slice(colon + 1);
        if (prefix !== null && !/^[^\0\t\n\f\r />]+$/.test(prefix) || !valid(local)) throw nameError(name);
        if (prefix !== null && space === null || prefix === "xml" && space !== xmlSpace ||
            (prefix === "xmlns" || name === "xmlns") !== (space === xmlnsSpace)) throw new DOMException("The prefix does not suit the namespace", "NamespaceError");
        return [space, prefix, local];
    }
    // Once a box or an option has been set, its attribute is only the default.
    const defaultChecked = (el, name) => {
        const key = String(name).toLowerCase();
        return (key === "checked" && el.localName === "input" || key === "selected" && el.localName === "option") &&
            call("flagged", handles.get(el), "dirty-checked", "");
    };
    // The attribute holds the live state, which the browser reads, and
    // flags hold what the page gave as the default.
    function setChecked(el, name, on) {
        if (!call("flagged", handles.get(el), "dirty-checked", "")) {
            flag(el, "default-checked", el.hasAttribute(name));
            flag(el, "dirty-checked", true);
        }
        on ? invoke(el, "set", name, "") : invoke(el, "removeAttr", name);
    }
    function resetChecked(el, name) {
        if (!call("flagged", handles.get(el), "dirty-checked", "")) return;
        setChecked(el, name, call("flagged", handles.get(el), "default-checked", ""));
        flag(el, "dirty-checked", false);
        flag(el, "default-checked", false);
    }
    const exactName = (space, local, prefix) => `{${space ?? ""}}${prefix ?? ""}:${local}`;
    function insertNode(parent, child, ref, replaced) {
        if (!handles.has(child)) throw child instanceof Node ? new DOMException("The node cannot be put there", "HierarchyRequestError") : TypeError("Expected a node");
        if (ref != null && !handles.has(ref)) throw TypeError("Expected a child");
        // The retained tree already contains the body that the parser
        // will insert after a blocking script in the head finishes.
        if (ref == null && parent.localName === "html" && parent === document.documentElement && document.readyState === "loading") {
            const script = document.currentScript;
            if (script && script.parentNode === document.head &&
                !(script.hasAttribute("src") && (script.hasAttribute("async") || script.hasAttribute("defer")))) {
                ref = rootPart(document, "body") || rootPart(document, "frameset");
            }
        }
        // A node that is moved leaves its old place first, for whatever
        // is watching there.
        if (child !== ref && (liveRanges.size || observers.size)) {
            const problem = insertable(parent, child, ref);
            if (problem) throw new DOMException("The node cannot be put there", problem);
            beforeRemove(child, child.nodeType === 11);
            if (child.nodeType !== 11 && child.parentNode) invoke(child, "remove");
        } else if (child !== ref) beforeRemove(child, child.nodeType === 11);
        if (liveRanges.size && ref != null && child !== ref) {
            const at = invoke(ref, "index"), count = child.nodeType === 11 ? invoke(child, "length") : 1;
            moveBoundaries(b => { if (b.node === parent && b.offset > at) b.offset += count; });
        }
        const destination = parent.nodeType===9 ? parent : parent.ownerDocument;
        if ((child.nodeType===1 || child.nodeType===11) && child.ownerDocument !== destination) {
            adoptRegistry(child,destination);
        }
        const pending = hasDefinitions && (child.nodeType === 11 || child.nodeType === 1) ? candidates(child) : [];
        // Inserting a fragment empties it. Retain its sheets until connected.
        const sheets = child.nodeType === 11 || child.nodeType === 1 && child.firstElementChild
            ? child.querySelectorAll("style,link[rel~=stylesheet]") : [];
        invoke(parent, "insert", handles.get(child), ref == null ? 0 : handles.get(ref), replaced);
        if (pending.length && parent.isConnected) for (const node of pending) connect(upgrade(node));
        if (child instanceof HTMLStyleElement || child instanceof HTMLLinkElement) sheetLoaded(child);
        for (const sheet of sheets) sheetLoaded(sheet);
        return child;
    }
    function removeNode(node, report = true) {
        if (!node.parentNode) return;
        if (focused && activated && node.contains(focused)) {
            const order = tabbable();
            resume = order.slice(order.indexOf(focused) + 1);
        }
        beforeRemove(node, false);
        owned(node, node.ownerDocument);
        invoke(node, "remove", "", "", report);
        if (fullscreen && !fullscreen.isConnected) setFullscreen(null);
    }
    class Node extends EventTarget {
        constructor() {
            if (upgrading && Object.getPrototypeOf(upgrading) === new.target.prototype) {
                const node = upgrading;
                upgrading = null;
                return node;
            }
            if (constructing===new.target) throw TypeError("Custom element already constructed");
            const name = window.customElements?.getName(new.target);
            if (!name) throw TypeError("Illegal constructor");
            const node = wrap(invoke(document, "element", name, htmlSpace));
            upgraded.add(node);
            flag(node, "defined", true);
            Object.setPrototypeOf(node, new.target.prototype);
            return node;
        }
        get dataset() {
            if (!datasets.has(this)) datasets.set(this, dataMap(this));
            return datasets.get(this);
        }
        getElementsByClassName(name) {
            const classes = String(name);
            return live(() => invoke(this, "byClass", classes).map(wrap), true);
        }
        get childElementCount() { return invoke(this, "elementCount"); }
        get lastElementChild() { return wrap(invoke(this, "lastElement")); }
        get nextElementSibling() {
            let n = this.nextSibling;
            while (n && n.nodeType !== 1) n = n.nextSibling;
            return n;
        }
        get previousElementSibling() {
            let n = this.previousSibling;
            while (n && n.nodeType !== 1) n = n.previousSibling;
            return n;
        }
        get ownerDocument() {
            if (this.nodeType === 9) return null;
            const root = this.getRootNode();
            return root.nodeType === 9 ? root : root.host?.ownerDocument || owners.get(root) || document;
        }
        get localName() { return this.nodeType === 1 ? invoke(this, "local") : undefined; }
        get prefix() { return this.nodeType === 1 ? invoke(this, "prefix") || null : undefined; }
        get namespaceURI() { return this.nodeType === 1 ? invoke(this, "namespace") ?? null : undefined; }
        getAttributeNS(space, name) {
            const value = invoke(this, "attr", exactName(space, name)) ?? null;
            return !space && name === "id" ? originalID(value) : value;
        }
        hasAttributeNS(space, name) { return this.getAttributeNS(space, name) !== null; }
        setAttributeNS(space, name, value) {
            if (arguments.length < 3) throw TypeError("Expected a namespace, name and value");
            const [uri, prefix, local] = splitName(space, name, attributeName);
            invoke(this, "set", exactName(uri, local, prefix), !uri && local === "id" ? domID(value) : trustedAttribute(this, local, value, uri));
        }
        removeAttributeNS(space, name) { invoke(this, "removeAttr", exactName(space, name)); }
        // The namespace of a prefix, or of no prefix, at a node.
        lookupNamespaceURI(prefix) {
            prefix = prefix == null ? "" : String(prefix);
            if (this.nodeType !== 1) return (this.nodeType === 9 ? this.documentElement : this.parentElement)?.lookupNamespaceURI(prefix) ?? null;
            if (prefix === "xml") return xmlSpace;
            if (prefix === "xmlns") return xmlnsSpace;
            if (this.namespaceURI !== null && (this.prefix ?? "") === prefix) return this.namespaceURI;
            for (const [name, local, space, before, value] of attributeRows(this))
                if (space === xmlnsSpace && (before === "xmlns" ? local : "") === prefix) return value || null;
            return this.parentElement?.lookupNamespaceURI(prefix) ?? null;
        }
        lookupPrefix(space) {
            if (!space) return null;
            if (this.nodeType !== 1) return (this.nodeType === 9 ? this.documentElement : this.parentElement)?.lookupPrefix(space) ?? null;
            if (this.namespaceURI === space && this.prefix) return this.prefix;
            for (const [name, local, uri, before, value] of attributeRows(this))
                if (uri === xmlnsSpace && before === "xmlns" && value === space) return local;
            return this.parentElement?.lookupPrefix(space) ?? null;
        }
        isDefaultNamespace(space) { return this.lookupNamespaceURI(null) === (space || null); }
        getRootNode(options) {
            return wrap(invoke(this, options?.composed ? "composedRoot" : "root"));
        }
        get isConnected() { return invoke(this, "connected"); }
        get assignedSlot() {
            const slot = assigned(this);
            return slot?.getRootNode().mode === "open" ? slot : null;
        }
        isSameNode(node) { return this === node; }
        get baseURI() { return (this.ownerDocument || document).baseURI; }
        isEqualNode(node) {
            if (node == null) return false;
            if (!handles.has(node)) throw TypeError("Expected a Node");
            return this === node || invoke(this, "equal", handles.get(node));
        }
        contains(node) {
            return handles.has(node) && invoke(this, "contains", handles.get(node));
        }
        // Without the collection of its children, which would stay with each node.
        get firstElementChild() { return wrap(invoke(this, "firstElement")); }
        get nodeName() { return this.tagName; }
        get nextSibling() { return wrap(invoke(this, "next")); }
        get previousSibling() { return wrap(invoke(this, "previous")); }
        get attributes() {
            if (this.nodeType !== 1) return undefined;
            if (!attributeMaps.has(this)) {
                let seen = -1, attrs, names;
                const items = () => {
                    if (seen !== revision) {
                        attrs = attributeRows(this).map(row => attributeNode(this, row));
                        names = null;
                        seen = revision;
                    }
                    return attrs;
                };
                const named = () => {
                    const list = items();
                    if (!names) {
                        names = new Map();
                        const folded = this.namespaceURI === htmlSpace && !isXML(this.ownerDocument);
                        for (const a of list) if (!names.has(a.name) && !(folded && /[A-Z]/.test(a.name))) names.set(a.name, a);
                    }
                    return names;
                };
                const map = indexedObject(NamedNodeMap, items, named);
                mapOwners.set(map, this);
                attributeMaps.set(this, map);
            }
            return attributeMaps.get(this);
        }
        getAttributeNode(name) {
            name = String(name);
            if (this.namespaceURI === htmlSpace && !isXML(this.ownerDocument)) name = name.toLowerCase();
            const row = attributeRows(this).find(row => row[0] === name);
            return row ? attributeNode(this, row) : null;
        }
        getAttributeNodeNS(space, name) {
            const row = attributeRows(this).find(row => row[1] === String(name) && row[2] === (space || null));
            return row ? attributeNode(this, row) : null;
        }
        setAttributeNode(attr) {
            const state = attributeState.get(attr);
            if (!state) throw TypeError("Expected an attribute");
            if (state.el && state.el !== this) throw new DOMException("The attribute is on another element", "InUseAttributeError");
            const old = this.getAttributeNodeNS(state.space, state.local);
            if (old === attr) return attr;
            if (old) partAttribute(old);
            const value = state.value;
            state.el = this;
            attributeNodes.get(this)?.set(attributeID(state.space, state.local), attr) ??
                attributeNodes.set(this, new Map([[attributeID(state.space, state.local), attr]]));
            attr.value = value;
            return old;
        }
        setAttributeNodeNS(attr) { return this.setAttributeNode(attr); }
        removeAttributeNode(attr) {
            const state = attributeState.get(attr);
            if (!state) throw TypeError("Expected an attribute");
            if (state.el !== this) throw new DOMException("The attribute is not on this element", "NotFoundError");
            invoke(this, "removeAttr", exactName(state.space, state.local));
            return attr;
        }
        get nodeValue() { return null; }
        set nodeValue(v) {}
        get nodeType() { return invoke(this, "type"); }
        get lastChild() { return wrap(invoke(this, "lastChild")); }
        cloneNode(deep = false) { return upgradeTree(owned(cloneTree(this,deep), this.ownerDocument)); }
        normalize() {
            for (const n of [...this.childNodes]) {
                const before = n.previousSibling;
                if (n.nodeType !== 3) n.normalize();
                else if (!n.data) n.remove();
                else if (before?.nodeType === 3) {
                    const length = before.length;
                    before.appendData(n.data);
                    if (liveRanges.size) {
                        const parent = n.parentNode, at = invoke(n, "index");
                        moveBoundaries(b => {
                            if (b.node === n) Object.assign(b, {node: before, offset: b.offset + length});
                            else if (b.node === parent && b.offset === at) Object.assign(b, {node: before, offset: length});
                        });
                    }
                    n.remove();
                }
            }
        }
        after(...nodes) {
            const parent = this.parentNode;
            if (!parent) return;
            let next = this.nextSibling;
            while (next && nodes.includes(next)) next = next.nextSibling;
            parent.insertBefore(oneNode(this, nodes), next);
        }
        before(...nodes) {
            const parent = this.parentNode;
            if (!parent) return;
            let last = this.previousSibling;
            while (last && nodes.includes(last)) last = last.previousSibling;
            const node = oneNode(this, nodes);
            parent.insertBefore(node, last ? last.nextSibling : parent.firstChild);
        }
        replaceWith(...nodes) {
            const parent = this.parentNode;
            if (!parent) return;
            let next = this.nextSibling;
            while (next && nodes.includes(next)) next = next.nextSibling;
            const node = oneNode(this, nodes);
            if (this.parentNode === parent) parent.replaceChild(node, this);
            else parent.insertBefore(node, next);
        }

        get tagName() { return invoke(this, foreignDocuments && isXML(this.ownerDocument) ? "name" : "tag"); }
        get parentNode() { return wrap(invoke(this, "parent")); }
        get parentElement() {
            const parent = this.parentNode;
            return parent?.nodeType === 1 ? parent : null;
        }
        get children() { return collection(this, elements, "children"); }
        get childNodes() { return collection(this, allNodes, "nodes"); }
        hasChildNodes() { return this.firstChild !== null; }
        get firstChild() { return wrap(invoke(this, "firstChild")); }
        get textContent() { return invoke(this, "content"); }
        set textContent(v) {
            const text = requireTrusted && invoke(this, "local") === "script" ?
                trusted(v ?? "", "Script", "HTMLScriptElement textContent") : String(v ?? "");
            beforeRemove(this, true);
            invoke(this, "setText", text);
            if (this.localName === "textarea" && !inputValues.has(this)) fieldSelections.delete(this);
        }
        get outerHTML() { return invoke(this, "outerHTML"); }
        set outerHTML(value) {
            const parent = this.parentNode;
            if (!parent) return;
            if (parent.nodeType === 9) throw new DOMException("Cannot replace the document element", "NoModificationAllowedError");
            const range = this.ownerDocument.createRange();
            range.selectNode(this);
            parent.replaceChild(range.createContextualFragment(value ?? ""), this);
        }
        get innerHTML() { return invoke(this, "html"); }
        set innerHTML(v) {
            const html = trusted(v ?? "", "HTML", "Element innerHTML");
            beforeRemove(this.tagName === "TEMPLATE" ? this.content : this, true);
            invoke(this, "setHTML", html);
            if (this instanceof HTMLTemplateElement) return;
            parsedRegistry(this,this.customElementRegistry);
            if (hasDefinitions) for (const el of candidates(this)) if (el !== this) {
                upgrade(el);
                if (el.isConnected) connect(el);
            }
        }
        setHTMLUnsafe(html) { setUnsafe(this, html); }
        getAttribute(k) {
            const key = String(k);
            if (key === "class") {
                if (!classValues.has(this)) classValues.set(this, invoke(this, "attr", key) ?? null);
                return classValues.get(this);
            }
            if (defaultChecked(this, key)) return call("flagged", handles.get(this), "default-checked", "") ? "" : null;
            const value = invoke(this, "attr", key) ?? null;
            return key.toLowerCase() === "id" ? originalID(value) : value;
        }
        getAttributeNames() { return attributeRows(this).map(([name]) => name); }
        hasAttribute(k) { return this.getAttribute(k) !== null; }
        setAttribute(k, v) {
            if (arguments.length < 2) throw TypeError("Expected a name and a value");
            const key = String(k), name = key.toLowerCase();
            if (!attributeName(key)) throw nameError(key);
            if (defaultChecked(this, key)) return flag(this, "default-checked", true);
            invoke(this, "set", key, name === "id" ? domID(v) : trustedAttribute(this, name, v));
            if (name === "type" && this.localName === "input" && !selectable(this)) fieldSelections.delete(this);
        }
        toggleAttribute(key, force) {
            const name = String(key);
            if (!attributeName(name)) throw nameError(name);
            const present = this.hasAttribute(name);
            const wanted = force === undefined ? !present : Boolean(force);
            if (wanted && !present) this.setAttribute(name, "");
            if (!wanted && present) this.removeAttribute(name);
            return wanted;
        }
        removeAttribute(k) {
            if (defaultChecked(this, k)) return flag(this, "default-checked", false);
            invoke(this, "removeAttr", String(k));
        }
        get id() { return this.getAttribute("id") || ""; }
        set id(v) { this.setAttribute("id", v); }
        get href() { return reflectedURL(this,"href"); }
        set href(v) { this.setAttribute("href", v); }
        get disabled() { return this.hasAttribute("disabled"); }
        set disabled(v) { if (v) this.setAttribute("disabled", ""); else this.removeAttribute("disabled"); }
        get hidden() { return this.hasAttribute("hidden"); }
        set hidden(v) { if (v) this.setAttribute("hidden", ""); else this.removeAttribute("hidden"); }
        get content() {
            return this.getAttribute("content") || "";
        }
        set content(v) { this.setAttribute("content", v); }
        get title() { return this.getAttribute("title") || ""; }
        set title(v) { this.setAttribute("title", v); }
        get checked() { return invoke(this, "attr", "checked") != null; }
        set checked(v) {
            setChecked(this, "checked", v);
            if (v && this.type === "radio") for (const el of radioGroup(this)) if (el !== this && el.checked) el.checked = false;
        }
        get className() { return this.getAttribute("class") || ""; }
        set className(v) { this.setAttribute("class", v); }
        set classList(v) { this.className = v; }
        get classList() { return tokenList(this, "class"); }
        querySelectorAll(s) { return select(this, "query", s); }
        querySelector(s) { return select(this, "first", s); }
        getElementsByTagName(tag) {
            const name = String(tag);
            return live(() => invoke(this, "byTag", name).map(wrap), true);
        }
        getElementsByTagNameNS(space, name) {
            if (arguments.length < 2) throw TypeError("Expected a namespace and a name");
            const key = `${space || "none"}\0${name}`;
            return live(() => invoke(this, "byTagNS", key).map(wrap), true);
        }
        insertBefore(child, ref) {
            if (arguments.length < 2) throw TypeError("Expected a node and a child");
            return insertNode(this, child, ref);
        }
        appendChild(child) { return this.insertBefore(child, null); }
        append(...nodes) {
            this.appendChild(oneNode(this, nodes));
        }
        prepend(...nodes) {
            const node = oneNode(this, nodes);
            this.insertBefore(node, this.firstChild);
        }
        replaceChildren(...nodes) {
            const node = oneNode(this, nodes);
            const problem = invoke(this, "replaceable", handles.get(node), 0);
            if (problem) throw new DOMException("The nodes cannot be put there", problem);
            const removed = observers.size ? Array.from(this.childNodes) : null;
            while (this.lastChild) removeNode(this.lastChild, false);
            insertNode(this, node, null, removed);
        }
        remove() {
            removeNode(this);
        }
        replaceChild(node, child) {
            if (arguments.length < 2 || !(node instanceof Node) || !handles.has(child)) throw TypeError("Expected two nodes");
            const problem = handles.has(node) ? invoke(this, "replaceable", handles.get(node), handles.get(child)) : "HierarchyRequestError";
            if (problem) throw new DOMException("The node cannot be put there", problem);
            // Adoption precedes replacement, even when the new node was
            // already a sibling. Its removal has a record of its own.
            const next = child.nextSibling === node ? node.nextSibling : child.nextSibling;
            if (node.parentNode) removeNode(node);
            const removed = child.parentNode === this ? [child] : [];
            if (removed.length) removeNode(child, false);
            insertNode(this, node, next, removed);
            return child;
        }
        removeChild(child) {
            if (!handles.has(child)) throw TypeError("Expected a node");
            if (child.parentNode !== this) throw new DOMException("The node is not a child of this one", "NotFoundError");
            child.remove();
            return child;
        }
    }
    const attributeRows = el => invoke(el, "attributes").map(row => {
        if (row[0] === "id") row[4] = originalID(row[4]);
        row[3] ||= null;
        return row;
    });
    // Attributes as nodes, made when a script asks for them. The element holds
    // the value of one until they part.
    const attributeState = new WeakMap(), attributeNodes = new WeakMap(), attributeMaps = new WeakMap(), mapOwners = new WeakMap();
    const attributeID = (space, local) => `${space ?? ""}|${local}`;
    function newAttribute(state, doc) {
        const attr = Object.create(Attr.prototype);
        attributeState.set(attr, {...state, doc});
        return attr;
    }
    function attributeNode(el, [name, local, space, prefix]) {
        if (!attributeNodes.has(el)) attributeNodes.set(el, new Map());
        const known = attributeNodes.get(el), id = attributeID(space, local);
        if (!known.has(id)) known.set(id, newAttribute({el, name, local, space, prefix, value: ""}, null));
        return known.get(id);
    }
    function partAttribute(attr) {
        const state = attributeState.get(attr);
        attributeNodes.get(state.el).delete(attributeID(state.space, state.local));
        Object.assign(state, {value: attr.value, doc: state.el.ownerDocument, el: null});
    }
    class Attr extends Node {
        constructor() { throw TypeError("Illegal constructor"); }
        get name() { return attributeState.get(this).name; }
        get localName() { return attributeState.get(this).local; }
        get namespaceURI() { return attributeState.get(this).space; }
        get prefix() { return attributeState.get(this).prefix; }
        get ownerElement() { return attributeState.get(this).el; }
        get specified() { return true; }
        get value() {
            const {el, space, local, value} = attributeState.get(this);
            return el ? el.getAttributeNS(space, local) ?? "" : value;
        }
        set value(value) {
            const state = attributeState.get(this);
            value = String(value);
            if (!state.el) state.value = value;
            else invoke(state.el, "set", exactName(state.space, state.local, state.prefix), !state.space && state.local === "id" ? domID(value) : trustedAttribute(state.el, state.local, value, state.space));
        }
        get nodeType() { return 2; }
        get nodeName() { return this.name; }
        get nodeValue() { return this.value; }
        set nodeValue(value) { this.value = value ?? ""; }
        get textContent() { return this.value; }
        set textContent(value) { this.value = value ?? ""; }
        get ownerDocument() { const {el, doc} = attributeState.get(this); return el ? el.ownerDocument : doc; }
        get childNodes() { return staticList([]); }
        get parentNode() { return null; }
        get firstChild() { return null; }
        get lastChild() { return null; }
        get nextSibling() { return null; }
        get previousSibling() { return null; }
        get isConnected() { return false; }
        getRootNode() { return this; }
        contains(node) { return node === this; }
        normalize() {}
        insertBefore() { throw new DOMException("An attribute has no children", "HierarchyRequestError"); }
        lookupNamespaceURI(prefix) { return this.ownerElement?.lookupNamespaceURI(prefix) ?? null; }
        lookupPrefix(space) { return this.ownerElement?.lookupPrefix(space) ?? null; }
        isEqualNode(node) {
            return node instanceof Attr && node.namespaceURI === this.namespaceURI && node.localName === this.localName && node.value === this.value;
        }
        cloneNode() { return newAttribute({...attributeState.get(this), el: null, value: this.value}, this.ownerDocument); }
    }
    const tokenLists = new WeakMap(), tokenState = new WeakMap();
    function tokenList(el, name, supported) {
        if (!tokenLists.has(el)) tokenLists.set(el, new Map());
        const known = tokenLists.get(el);
        if (!known.has(name)) {
            const list = Object.create(DOMTokenList.prototype);
            tokenState.set(list, {el, name, supported, text: null, tokens: []});
            known.set(name, list);
        }
        return known.get(name);
    }
    function tokensOf(list) {
        const state = tokenState.get(list), text = state.el.getAttribute(state.name) ?? "";
        if (state.text !== text) {
            state.text = text;
            state.tokens = [...new Set(text.split(/[\t\n\f\r ]+/))].filter(Boolean);
        }
        return state.tokens;
    }
    function checkTokens(tokens) {
        for (const token of tokens) {
            if (token === "") throw new DOMException("Expected a token", "SyntaxError");
            if (/[\t\n\f\r ]/.test(token)) throw new DOMException("A token has no spaces", "InvalidCharacterError");
        }
    }
    function setTokens(list, tokens) {
        const {el, name} = tokenState.get(list);
        if (tokens.length || el.hasAttribute(name)) el.setAttribute(name, tokens.join(" "));
    }
    class DOMTokenList {
        constructor() { throw TypeError("Illegal constructor"); }
        get length() { return tokensOf(this).length; }
        get value() { const {el, name} = tokenState.get(this); return el.getAttribute(name) ?? ""; }
        set value(text) { const {el, name} = tokenState.get(this); el.setAttribute(name, text); }
        item(index) { return tokensOf(this)[index >>> 0] ?? null; }
        contains(token) { return tokensOf(this).includes(String(token)); }
        add(...tokens) {
            tokens = tokens.map(String);
            checkTokens(tokens);
            setTokens(this, [...new Set([...tokensOf(this), ...tokens])]);
        }
        remove(...tokens) {
            tokens = tokens.map(String);
            checkTokens(tokens);
            setTokens(this, tokensOf(this).filter(token => !tokens.includes(token)));
        }
        toggle(token, force) {
            token = String(token);
            checkTokens([token]);
            const present = this.contains(token);
            const wanted = force === undefined ? !present : Boolean(force);
            if (wanted && !present) this.add(token);
            if (!wanted && present) this.remove(token);
            return wanted;
        }
        replace(old, token) {
            if (arguments.length < 2) throw TypeError("Expected two tokens");
            old = String(old);
            token = String(token);
            if (old === "" || token === "") throw new DOMException("Expected a token", "SyntaxError");
            checkTokens([old, token]);
            const tokens = tokensOf(this), at = tokens.indexOf(old);
            if (at < 0) return false;
            setTokens(this, [...new Set(tokens.with(at, token))]);
            return true;
        }
        supports(token) {
            const {supported} = tokenState.get(this);
            if (!supported) throw TypeError("The attribute has no list of tokens that work");
            return supported.includes(String(token).toLowerCase());
        }
        toString() { return this.value; }
    }
    for (const key of ["entries", "keys", "values", "forEach", Symbol.iterator])
        Object.defineProperty(DOMTokenList.prototype, key, {value: Array.prototype[key], configurable: true, writable: true, enumerable: typeof key === "string"});
    Object.defineProperty(DOMTokenList.prototype, Symbol.toStringTag, {value: "DOMTokenList", configurable: true});
    // Only an index gets this far, so that the methods, which pages use a lot,
    // do not go through a proxy.
    Object.setPrototypeOf(DOMTokenList.prototype, new Proxy(Object.prototype, {
        // What has the list is not known here, and forEach stops at its length.
        has: (target, key) => isIndex(key) || key in target,
        get: (target, key, receiver) => isIndex(key) && tokenState.has(receiver) ? tokensOf(receiver)[key] : Reflect.get(target, key, receiver),
    }));
    window.DOMTokenList = DOMTokenList;
    class CharacterData extends Node {
        get data() { return invoke(this, "content"); }
        set data(value) { this.replaceData(0, this.length, value === null ? "" : String(value)); }
        get nodeValue() { return this.data; }
        set nodeValue(value) { this.data = value ?? ""; }
        get textContent() { return this.data; }
        set textContent(value) { this.data = value ?? ""; }
        get length() { return this.data.length; }
        substringData(at, count) {
            if (arguments.length < 2) throw TypeError("Expected an offset and a count");
            const data = this.data;
            at >>>= 0;
            if (at > data.length) throw new DOMException("The offset is past the end of the text", "IndexSizeError");
            return data.slice(at, at + (count >>> 0));
        }
        appendData(text) {
            if (!arguments.length) throw TypeError("Expected text");
            this.replaceData(this.length, 0, text);
        }
        insertData(at, text) {
            if (arguments.length < 2) throw TypeError("Expected an offset and text");
            this.replaceData(at, 0, text);
        }
        deleteData(at, count) {
            if (arguments.length < 2) throw TypeError("Expected an offset and a count");
            this.replaceData(at, count, "");
        }
        replaceData(at, count, text) {
            if (arguments.length < 3) throw TypeError("Expected an offset, a count and text");
            const data = this.data;
            at >>>= 0;
            if (at > data.length) throw new DOMException("The offset is past the end of the text", "IndexSizeError");
            text = String(text);
            const end = Math.min(data.length, at + (count >>> 0));
            invoke(this, "setText", data.slice(0, at) + text + data.slice(end));
            if (liveRanges.size) moveBoundaries(b => {
                if (b.node === this && b.offset > at) b.offset = b.offset > end ? b.offset + text.length - (end - at) : at;
            });
        }
    }
    // A node that a page makes with new, of a class that may be its own.
    const made = (node, type) => Object.setPrototypeOf(owned(node, document), type.prototype);
    class Text extends CharacterData {
        constructor(data = "") { return made(wrap(invoke(document, "text", String(data))), new.target); }
        get nodeName() { return "#text"; }
        get wholeText() {
            let first = this, text = "";
            while (first.previousSibling instanceof Text) first = first.previousSibling;
            for (let n = first; n instanceof Text; n = n.nextSibling) text += n.data;
            return text;
        }
        splitText(at) {
            if (!arguments.length) throw TypeError("Expected an offset");
            const data = this.data;
            at >>>= 0;
            if (at > data.length) throw new DOMException("The offset is past the end of the text", "IndexSizeError");
            const rest = this.ownerDocument.createTextNode(data.slice(at));
            const parent = this.parentNode;
            if (parent) {
                parent.insertBefore(rest, this.nextSibling);
                if (liveRanges.size) {
                    const after = invoke(this, "index") + 1;
                    moveBoundaries(b => {
                        if (b.node === this && b.offset > at) Object.assign(b, {node: rest, offset: b.offset - at});
                        else if (b.node === parent && b.offset === after) b.offset++;
                    });
                }
            }
            this.replaceData(at, data.length - at, "");
            return rest;
        }
    }
    class CDATASection extends Text {
        constructor() { throw TypeError("Illegal constructor"); }
        get nodeName() { return "#cdata-section"; }
    }
    class Comment extends CharacterData {
        constructor(data = "") { return made(wrap(invoke(document, "comment", String(data))), new.target); }
        get nodeName() { return "#comment"; }
    }
    class ProcessingInstruction extends CharacterData {
        constructor() { throw TypeError("Illegal constructor"); }
        get target() { return invoke(this, "target"); }
        get nodeName() { return this.target; }
    }
    class DocumentType extends Node {
        constructor() { throw TypeError("Illegal constructor"); }
        get name() { return invoke(this, "doctypeParts")[0]; }
        get publicId() { return invoke(this, "doctypeParts")[1]; }
        get systemId() { return invoke(this, "doctypeParts")[2]; }
        get nodeName() { return this.name; }
        get textContent() { return null; }
        set textContent(value) {}
    }
    for (const type of [Attr, CharacterData, Text, CDATASection, Comment, ProcessingInstruction, DocumentType]) {
        window[type.name] = type;
        Object.defineProperty(type.prototype, Symbol.toStringTag, {value: type.name, configurable: true});
    }
    // The page is painted once scripts are done, with boxes where they were left.
    const offsets = new WeakMap();
    // What scripts have scrolled since the last frame, to be told at the next:
    // a box, or the document for its page.
    const scrolledBoxes = new Map();
    // Where the page was when its document was last told that it scrolled.
    let heard = "";
    const pageAt = () => { const at = offsets.get(document.documentElement); return at ? at.left + " " + at.top : ""; };
    // Scrolls the page, and each box around an element that scrolls, to show
    // it: at the start, centre or end, at the nearest of those, or in the
    // middle if any of it is out of view.
    // How far to scroll along an axis to bring what is from low to high into
    // the view, which is size long, and to where in it.
    function bringing(low, high, size, align) {
        const start = low, end = high - size, middle = (low + high - size) / 2;
        switch (align) {
        case "start": return start;
        case "end": return end;
        case "center": return middle;
        case "nearest": return start < 0 && end < 0 ? Math.max(start, end) : start > 0 && end > 0 ? Math.min(start, end) : 0;
        }
        // If needed: to the middle from out of view, or else as little as it can be.
        if (high <= 0 || low >= size) return middle;
        return bringing(low, high, size, "nearest");
    }
    // The alignment across and down that one along the block and inline axes is.
    function physical(style, block, inline) {
        const vertical = /^(vertical|sideways)/.test(style.writingMode), other = {start: "end", end: "start"};
        if (/-rl$/.test(style.writingMode)) block = other[block] ?? block;
        if ((style.direction === "rtl") !== (style.writingMode === "sideways-lr")) inline = other[inline] ?? inline;
        return vertical ? [block, inline] : [inline, block];
    }
    // One that nothing asks for an alignment goes where it says that it snaps,
    // even in a box that doesn't.
    function reveal(el, block, inline = "nearest", behavior, unasked = false) {
        // A skipped auto subtree may be brought into view. A hidden
        // subtree or a target without a box has no scroll destination.
        if (!invoke(el, "measure", "reveal")) return;
        // Fixed boxes can still move with their anchor on either axis.
        const pinnedAxes = box => getComputedStyle(box).position === "fixed" ? 3 & ~invoke(box, "measure", "anchorScrollAxes") : 0;
        let page = el.ownerDocument.documentElement, pinned = pinnedAxes(el);
        const own = getComputedStyle(el), number = v => parseFloat(v) || 0, zoomed = v => number(v) * el.currentCSSZoom;
        const asked = physical(own, block, inline), snaps = own.scrollSnapAlign.split(" ");
        const margin = {top:zoomed(own.scrollMarginTop), right:zoomed(own.scrollMarginRight), bottom:zoomed(own.scrollMarginBottom), left:zoomed(own.scrollMarginLeft)};
        // It only goes where it snaps in the nearest box that scrolls each way.
        const snapped = [block === "if-needed", block === "if-needed"], inside = [];
        const over = a => {
            if (a !== page) return a.assignedSlot ?? a.parentElement ?? (a.parentNode instanceof ShadowRoot ? a.parentNode.host : null);
            // A page in a frame is brought into view by the page around it.
            const frame = a.ownerDocument.defaultView?.frameElement;
            // One can hold itself, once a script has put it there.
            if (!frame || inside.some(({box}) => box === frame)) return null;
            inside.push({box:frame, by:{left:0, top:0}, frame:true});
            page = frame.ownerDocument.documentElement;
            pinned = pinnedAxes(frame);
            return over(frame);
        };
        for (let a = over(el); a; a = over(a)) {
            const style = getComputedStyle(a), fixed = a === page;
            // The page doesn't move what is fixed to the window.
            if (pinned === 3) continue;
            if (a === a.ownerDocument.body && !fixed && invoke(a, "measure", "bodyOverflowPropagates")) continue;
            const x = fixed || !["visible", "clip"].includes(style.overflowX);
            const y = fixed || !["visible", "clip"].includes(style.overflowY);
            if (!x && !y) {
                if (style.position === "fixed") pinned |= pinnedAxes(a);
                continue;
            }
            const r = new DOMRect(...invoke(el, "measure", "scrollTarget"));
            let {top, right, bottom, left} = r;
            // The boxes that scroll outside another bring in what shows in that,
            // as it is once its own scrolling is done.
            const place = box => { const r = box.getBoundingClientRect(), by = magnified(box); return new DOMRect(r.left + box.clientLeft * by, r.top + box.clientTop * by, box.clientWidth * by, box.clientHeight * by); };
            for (const {box, by, frame} of inside) {
                left -= by.left; right -= by.left; top -= by.top; bottom -= by.top;
                const p = box === box.ownerDocument.documentElement ? new DOMRect(0, 0, box.clientWidth, box.clientHeight) : frame && drawingPlace(box) || place(box);
                if (frame) { left += p.left; right += p.left; top += p.top; bottom += p.top; }
                const within = (v, from, to) => Math.max(from, Math.min(v, to));
                left = within(left, p.left, p.right); right = within(right, p.left, p.right);
                top = within(top, p.top, p.bottom); bottom = within(bottom, p.top, p.bottom);
            }
            const by = magnified(a), port = fixed ? new DOMRect(0, 0, a.clientWidth, a.clientHeight) : place(a);
            const pad = (side, size) => { const v = style["scrollPadding" + side]; return v.endsWith("%") ? number(v) * size / 100 : number(v) * by; };
            const x0 = port.left + pad("Left", port.width), x1 = port.right - pad("Right", port.width);
            const y0 = port.top + pad("Top", port.height), y1 = port.bottom - pad("Bottom", port.height);
            const to = style.scrollSnapType === "none" && !unasked ? [] : physical(style, snaps[0], snaps[1] ?? snaps[0]);
            const move = {left:0, top:0}, align = axis => !snapped[axis] && to[axis] && to[axis] !== "none" ? to[axis] : asked[axis];
            if (x && !(pinned & 1)) move.left = bringing(left - margin.left - x0, right + margin.right - x0, x1 - x0, align(0));
            if (y && !(pinned & 2)) move.top = bringing(top - margin.top - y0, bottom + margin.bottom - y0, y1 - y0, align(1));
            snapped[0] ||= x;
            snapped[1] ||= y;
            const was = scrolledTo(a);
            if (move.left || move.top) scrollBox(a, {left:was.left + move.left / by, top:was.top + move.top / by}, {behavior});
            // One that takes its time is still to move what is in it.
            const more = {left:((glides.get(a)?.to.left ?? scrolledTo(a).left) - scrolledTo(a).left) * by,
                top:((glides.get(a)?.to.top ?? scrolledTo(a).top) - scrolledTo(a).top) * by};
            inside.push({box:a, by:more});
            if (style.position === "fixed") pinned |= pinnedAxes(a);
        }
    }
    // What scrollTo and scrollBy are given: two numbers, or a dictionary.
    function scrollOptions(args) {
        const number = v => v === undefined ? undefined : Number.isFinite(Number(v)) ? Number(v) : 0;
        if (args.length > 1) return {left:number(args[0]), top:number(args[1])};
        const [to] = args;
        if (to !== undefined && to !== null && typeof to !== "object" && typeof to !== "function") throw TypeError("Expected scroll options");
        const {left, top, behavior} = to ?? {};
        if (behavior !== undefined && !["auto", "instant", "smooth"].includes(String(behavior))) throw TypeError("Unknown scroll behavior");
        return {left:number(left), top:number(top), behavior};
    }
    // The boxes that are on their way to somewhere, a little each frame.
    const glides = new Map(), glideTime = 250;
    function smooth(box, behavior) {
        if (behavior === undefined || behavior === "auto") return getComputedStyle(box).scrollBehavior === "smooth";
        return behavior === "smooth";
    }
    // One that nothing snaps is held by what it shows once it gets there.
    function glide(box, to, free = false) {
        glides.set(box, {free, from:{...scrolledTo(box)}, to, gone:0, last:performance.now()});
        call("frames", 1, "", "");
    }
    function stepGlides() {
        for (const [box, moving] of Array.from(glides)) {
            if (!box.isConnected) { glides.delete(box); continue; }
            // Each frame moves it on, even if frames come faster than a screen shows them.
            const now = performance.now();
            moving.gone += Math.max(1000 / 60, now - moving.last);
            moving.last = now;
            const {from, to} = moving, part = Math.min(1, moving.gone / glideTime), eased = part * part * (3 - 2 * part);
            if (part === 1) glides.delete(box);
            moveBox(box, {left:from.left + (to.left - from.left) * eased, top:from.top + (to.top - from.top) * eased}, part === 1);
            if (part === 1 && moving.free) hold(box);
            if (part < 1) call("frames", 1, "", "");
        }
    }
    // How many of the page's pixels each of those that a box scrolls by is.
    const magnified = box => invoke(box, "measure", "magnified");
    // Where an object shows the document of a drawing, in the window it is in.
    function drawingPlace(el) {
        const fitted = invoke(el, "measure", "fitted");
        if (!fitted) return null;
        const r = el.getBoundingClientRect(), by = magnified(el), [x, y, width, height] = fitted;
        return new DOMRect(r.left + (el.clientLeft + x) * by, r.top + (el.clientTop + y) * by, width * by, height * by);
    }
    // Where a box comes to rest when it is scrolled, or nothing if it doesn't snap.
    window.SnapEvent = class SnapEvent extends Event {
        constructor(type, init = {}) {
            if (!arguments.length) throw TypeError("Expected event type");
            super(type,init);
            for (const name of ["snapTargetBlock","snapTargetInline"]) {
                const value = init?.[name] ?? null;
                if (value !== null && !(value instanceof Node)) throw TypeError("Expected a snap target");
                Object.defineProperty(this,name,{value,enumerable:true});
            }
        }
    };
    const snapTargets = new WeakMap(), announcedSnaps = new WeakMap(), snapChanges = new Map();
    function queueSnap(box, x, y) {
        const prior = snapTargets.get(box);
        if ((prior?.x ?? 0) === x && (prior?.y ?? 0) === y) return;
        const target = box === box.ownerDocument.documentElement ? box.ownerDocument : box;
        snapTargets.set(box,{x,y});
        snapChanges.set(target,{x,y,box});
        call("frames",1,"","");
    }
    function reportSnaps() {
        const changes = [...snapChanges];
        snapChanges.clear();
        for (const [target,{x,y,box,changing}] of changes) {
            const root = target.getRootNode();
            const init = {bubbles:target instanceof Document, snapTargetBlock:retarget(wrap(y),root),snapTargetInline:retarget(wrap(x),root)};
            if (!changing) dispatch(target,new SnapEvent("scrollsnapchanging",init),true);
            if (snapChanges.has(target)) continue;
            if (glides.has(box)) snapChanges.set(target,{x,y,box,changing:true});
            else {
                const previous = announcedSnaps.get(box);
                if ((previous?.x ?? 0) === x && (previous?.y ?? 0) === y) continue;
                announcedSnaps.set(box,{x,y});
                dispatch(target,new SnapEvent("scrollsnapchange",init),true);
            }
        }
    }
    function snapped(box, how, from, at) {
        const by = magnified(box);
        const rest = call("snap", handles.get(box), how, [from.left, from.top, at.left, at.top].map(v => Math.round(v * by)).join(" ") + "," + targeted(box.ownerDocument));
        if (rest) queueSnap(box,rest[2],rest[3]);
        // What is already there keeps its fraction of a pixel.
        return rest && {left:rest[0] === Math.round(at.left * by) ? at.left : rest[0] / by, top:rest[1] === Math.round(at.top * by) ? at.top : rest[1] / by};
    }
    // Scrolls a box to somewhere, or from there to where it snaps. One that is
    // scrolled by an amount is directed, and doesn't snap back past where it was.
    function scrollBox(box, {left, top}, {directed = false, behavior, snaps = true, from = scrolledTo(box)} = {}) {
        const now = offsets.get(box) ?? {left:0, top:0}, gliding = glides.get(box)?.to;
        let at = {
            left:left === undefined ? gliding?.left ?? now.left : scrollOffset(box, left, true),
            top:top === undefined ? gliding?.top ?? now.top : scrollOffset(box, top, false)
        };
        const rest = settling || !snaps ? null : snapped(box, directed === true ? "directed" : directed || "", from, at);
        if (rest) at = rest;
        glides.delete(box);
        // A box left where it was needs no new layout.
        if (at.left === now.left && at.top === now.top) return;
        if (!settling && smooth(box, behavior)) return glide(box, at, !rest);
        moveBox(box, at);
        // One that snaps is held by what it snapped to.
        if (rest) anchors.delete(box);
        else if (!settling) hold(box);
    }
    // What moves when a script scrolls an element, if anything.
    function scrollerFor(el) {
        const doc = el.ownerDocument;
        if (doc !== document && !doc.defaultView) return null;
        if (el.localName === "body") {
            if (el === doc.scrollingElement) return doc.documentElement;
            if (el === doc.body && hasNoScrollBox(doc.documentElement)) return null;
        }
        if (el === doc.documentElement && doc.scrollingElement === doc.body && doc.body) return null;
        return el;
    }
    const scrolledFor = el => { const box = scrollerFor(el); return box ? scrolledTo(box) : {left:0, top:0}; };
    function hasNoScrollBox(box) {
        if (box.localName === "input" || box.localName === "textarea") return false; // the text of a field scrolls, whatever its style
        const style = getComputedStyle(box);
        return /visible|clip/.test(style.overflowX) && /visible|clip/.test(style.overflowY);
    }
    // Preserve the offset while overflow temporarily removes the scroll box.
    function scrolledTo(box) {
        keepAnchors(box);
        const at = offsets.get(box);
        if (!at) return {left:0, top:0};
        if ((at.left || at.top) && box !== box.ownerDocument.documentElement && !settling && hasNoScrollBox(box)) {
            anchors.delete(box);
            if (!at.suspended) call("scroll", handles.get(box), "0", "0");
            at.suspended = true;
            return {left:0, top:0};
        }
        if (at.suspended && !settling) {
            delete at.suspended;
            // It may have snapped to something else while it was at its start.
            Object.assign(at, snapped(box, "", at, at));
            call("scroll", handles.get(box), String(at.left), String(at.top));
        }
        return at;
    }
    // Scrolls the page of a document to somewhere, or by an amount.
    function scrollPage(doc, args, further = false) {
        const page = doc.documentElement, to = scrollOptions(args);
        if (!page) return;
        if (!further) return scrollBox(page, to, to);
        const was = glides.get(page)?.to ?? scrolledTo(page);
        scrollBox(page, {left:was.left + (to.left ?? 0), top:was.top + (to.top ?? 0)}, {directed:true, behavior:to.behavior});
    }
    // Where boxes were before only what they hold moved them in this frame.
    const adjusted = new Map();
    function moveBox(box, at, ended = true) {
        const doc = box.ownerDocument, target = doc?.documentElement === box ? doc : box;
        if (!settling) adjusted.delete(target);
        else if (!scrolledBoxes.has(target)) adjusted.set(target, {box, was:offsets.get(box) ?? {left:0, top:0}});
        offsets.set(box, at);
        scrolledBoxes.set(target, ended);
        // Auxiliary windows run their own rendering callbacks.
        if (popup) scheduleFrame();
        call("frames", 1, "", "");
        call("scroll", handles.get(box), String(at.left), String(at.top));
    }
    const targeted = doc => doc.location?.hash && handles.get(doc.querySelector(":target")) || 0;
    // Keeps each box that snaps where it is aligned, now that the page has changed.
    function resnapIn(doc, page) {
        const moved = call("resnap", handles.get(doc), targeted(doc), page ? handles.get(page) : 0);
        if (moved === false) return false;
        for (let i = 0; i < moved?.length; i += 7) {
            const box = wrap(moved[i]), to = {left:moved[i + 1], top:moved[i + 2]};
            queueSnap(box,moved[i+4],moved[i+5]);
            if (!moved[i+6]) continue;
            anchors.delete(box);
            if (glides.has(box)) glides.get(box).to = to;
            // One that follows what it was snapped to goes with it at once.
            else if (!moved[i + 3] && smooth(box)) glide(box, to);
            else moveBox(box, to);
        }
    }
    function scrollOffset(element, value, horizontal) {
        value = Number(value);
        if (!Number.isFinite(value) || value === 0) return 0;
        const range = invoke(element, "measure", "scrollRange") ?? [0, 0, 0, 0], [least, most] = horizontal ? range : range.slice(2);
        return Math.max(least, Math.min(value, most));
    }
    // How an element and the boxes around it, as far as the one that scrolls,
    // are placed by their own styles. A change here moves the element on
    // purpose, so the box is left where it is. Null if one of them may not be held.
    function placing(el, scroller) {
        let all = "";
        for (let a = el; a; a = a === scroller ? null : a.parentElement) {
            const style = getComputedStyle(a);
            all += [style.position, style.margin, style.padding, style.transform, style.translate, style.rotate, style.scale].join(";");
            if (style.position !== "static") all += [style.top, style.right, style.bottom, style.left].join(";");
            if (style.overflowAnchor === "none") return null;
        }
        return all;
    }
    function below(el, scroller) {
        const by = magnified(scroller), top = scroller === document.documentElement ? 0 : scroller.getBoundingClientRect().top + scroller.clientTop * by;
        return (el.getBoundingClientRect().top - top) / by;
    }
    // The first element in view that may be held: one wholly in view, or the
    // deepest such part of one that is partly in view.
    function anchorIn(parent, top, bottom) {
        for (const el of parent.children) {
            const style = getComputedStyle(el);
            if (style.display === "none" || style.overflowAnchor === "none" || style.position === "fixed" || style.position === "sticky") continue;
            const r = el.getBoundingClientRect();
            const boxless = style.display === "contents" || style.display === "inline";
            if (boxless || r.height === 0 || r.bottom <= top || r.top >= bottom) {
                // What has no box of its own, or none in view, may still hold something that is.
                const inner = boxless || r.height === 0 ? anchorIn(el, top, bottom) : null;
                if (inner) return inner;
                continue;
            }
            if (r.top >= top && r.bottom <= bottom) return el;
            return anchorIn(el, top, bottom) ?? el;
        }
        return null;
    }
    function hold(scroller) {
        anchors.delete(scroller);
        if (!(offsets.get(scroller)?.top) || getComputedStyle(scroller).overflowAnchor === "none") return;
        const page = scroller === document.documentElement, was = settling;
        settling = true;
        try {
            const top = page ? 0 : scroller.getBoundingClientRect().top + scroller.clientTop * magnified(scroller);
            const el = anchorIn(scroller, top, top + (page ? window.innerHeight : scroller.clientHeight * magnified(scroller)));
            if (el) anchors.set(scroller, {el, at:below(el, scroller), placing:placing(el, scroller)});
        } finally { settling = was; }
    }
    // Moves a box by as much as what it holds has moved since it was last seen.
    function keepAnchor(scroller) {
        const held = anchors.get(scroller);
        if (!held || settling) return;
        if (scroller !== scroller.ownerDocument.documentElement && hasNoScrollBox(scroller)) {
            anchors.delete(scroller);
            return;
        }
        if (!scroller.isConnected || !scroller.contains(held.el)) { anchors.delete(scroller); return; }
        settling = true;
        try {
            const placed = placing(held.el, scroller);
            // What may no longer be held, or was moved on purpose, is let go for whatever is in view now.
            if (placed !== held.placing) { hold(scroller); return; }
            const by = below(held.el, scroller) - held.at;
            // One that is zoomed is held to within a pixel of the page.
            if (Math.abs(by) * magnified(scroller) >= 1) scrollBox(scroller, {top:offsets.get(scroller).top + by});
            held.at = below(held.el, scroller);
        } finally { settling = false; }
    }
    const containerQueries = new WeakMap();
    class ContainerQueryList {
        constructor() { throw TypeError("Illegal constructor"); }
        get query() { return containerQueries.get(this).query; }
        get matches() {
            const {element, query} = containerQueries.get(this);
            return element.isConnected && invoke(element, "matchContainer", query);
        }
    }
    for (const key of ["query", "matches"]) Object.defineProperty(ContainerQueryList.prototype, key, {enumerable:true});
    Object.defineProperty(ContainerQueryList.prototype, Symbol.toStringTag, {value:"ContainerQueryList", configurable:true});
    Object.defineProperty(window, "ContainerQueryList", {value:ContainerQueryList, writable:true, configurable:true});
    class Element extends Node {
        get part() { if (!handles.has(this)) throw TypeError("Illegal invocation"); return tokenList(this,"part"); }
        set part(value) { this.setAttribute("part",String(value)); }
        scrollIntoView(arg = undefined) {
            const named = typeof arg === "object" ? arg ?? {} : {};
            for (const at of [named.block, named.inline]) {
                if (at !== undefined && !["start", "center", "end", "nearest"].includes(String(at))) throw TypeError("Unknown scroll position");
            }
            reveal(this, arg === false ? "end" : named.block ?? "start", named.inline ?? "nearest", named.behavior,
                arg !== false && named.block === undefined && named.inline === undefined);
        }
        checkVisibility(options = {}) {
            const [why, clear, hidden] = invoke(this, "measure", "visibility");
            if (why === "idle" ? options.contentVisibilityAuto : why) return false;
            if ((options.opacityProperty || options.checkOpacity) && clear) return false;
            return !((options.visibilityProperty || options.checkVisibilityCSS) && hidden);
        }
        getBoundingClientRect() {
            return new DOMRect(...invoke(this, "measure", "bounds"));
        }
        getClientRects() {
            return rectList(invoke(this, "measure", "rects").map(r => new DOMRect(...r)));
        }
        get currentCSSZoom() { return invoke(this, "measure", "zoom"); }
        get nonce() { return invoke(this, "nonce"); }
        set nonce(value) { invoke(this, "setNonce", String(value)); }
        get customElementRegistry() {
            if (registries.has(this)) return registries.get(this);
            if (templateContents.has(this.getRootNode())) return null;
            return this.ownerDocument?.customElementRegistry ?? null;
        }
        matchContainer(text) {
            if (!arguments.length || !isNode(this, 1)) throw TypeError("Expected a query and an Element");
            const query = invoke(this, "containerQuery", String(text));
            if (!query) throw new DOMException("Invalid container query", "SyntaxError");
            const result = Object.create(ContainerQueryList.prototype);
            containerQueries.set(result, {element:this, query});
            return result;
        }
        matches(s) { return select(this, "matches", s) !== null; }
        webkitMatchesSelector(s) { return this.matches(s); }
        closest(s) { return select(this, "closest", s); }
        hasAttributes() { return attributeRows(this).length > 0; }
        get scrollLeft() { return scrolledFor(this).left; }
        set scrollLeft(value) { this.scrollTo({left:value}); }
        get scrollTop() { return scrolledFor(this).top; }
        set scrollTop(value) { this.scrollTo({top:value}); }
        scrollTo() {
            const to = scrollOptions(arguments), box = scrollerFor(this);
            if (box) scrollBox(box, to, to);
        }
        scroll(...args) { this.scrollTo(...args); }
        scrollBy() {
            const {left = 0, top = 0, behavior} = scrollOptions(arguments), box = scrollerFor(this);
            if (!box) return;
            const was = glides.get(box)?.to ?? scrolledTo(box);
            scrollBox(box, {left:was.left + left, top:was.top + top}, {directed:true, behavior});
        }
        attachShadow(options) {
            const mode = options?.mode;
            if (mode !== "open" && mode !== "closed") throw TypeError("Expected a shadow mode");
            if (roots.has(this)) throw Error("Shadow root already attached");
            const registry = registryFor(this.ownerDocument, options);
            const clonable = Boolean(options.clonable);
            const root = attachRoot(this, wrap(invoke(this, "shadow", clonable ? mode : "")), mode, clonable);
            registries.set(root, registry);
            Object.defineProperty(root, "serializable", {value:Boolean(options.serializable)});
            Object.defineProperty(root, "delegatesFocus", {value: Boolean(options.delegatesFocus)});
            revision++;
            return root;
        }
        get shadowRoot() {
            const root = roots.get(this);
            return root?.mode === "open" ? root : null;
        }
        get name() { return this.getAttribute("name") || ""; }
        set name(value) { this.setAttribute("name", value); }
        get slot() { return this.getAttribute("slot") || ""; }
        set slot(value) { this.setAttribute("slot", value); }
        assignedNodes(options) {
            const root = this.getRootNode();
            if (this.localName !== "slot" || !(root instanceof ShadowRoot)) return [];
            const nodes = Array.from(root.host.childNodes).filter(n => assigned(n) === this);
            if (!options?.flatten) return nodes;
            const list = nodes.length ? nodes : Array.from(this.childNodes);
            return list.flatMap(n => n.localName === "slot" && n.getRootNode() instanceof ShadowRoot
                ? n.assignedNodes(options) : n.nodeType === 1 || n.nodeType === 3 ? [n] : []);
        }
        assignedElements(options) { return this.assignedNodes(options).filter(n => n.nodeType === 1); }
        insertAdjacentElement(where, element) {
            if (!handles.has(element) || element.nodeType !== 1) throw TypeError("Expected an element");
            switch (String(where).toLowerCase()) {
            case "beforebegin": if (!this.parentNode) return null; this.before(element); break;
            case "afterbegin": this.prepend(element); break;
            case "beforeend": this.append(element); break;
            case "afterend": if (!this.parentNode) return null; this.after(element); break;
            default: throw new DOMException("Invalid position", "SyntaxError");
            }
            return element;
        }
        insertAdjacentHTML(where, html) {
            // Parsed as this element's content, which is close enough for
            // the three positions that are not inside it.
            const context = /^(beforebegin|afterend)$/i.test(where) ? this.parentNode : this;
            const holder = this.ownerDocument.createElement(this.localName,{customElementRegistry:context?.customElementRegistry});
            holder.innerHTML = html;
            const nodes = Array.from(holder.childNodes);
            switch (String(where).toLowerCase()) {
            case "beforebegin": this.before(...nodes); break;
            case "afterbegin": this.prepend(...nodes); break;
            case "beforeend": this.append(...nodes); break;
            case "afterend": this.after(...nodes); break;
            default: throw new DOMException("Invalid position", "SyntaxError");
            }
        }
        insertAdjacentText(where, text) {
            const span = document.createElement("span");
            if (this.insertAdjacentElement(where, span)) span.replaceWith(document.createTextNode(String(text)));
        }
    }
    class HTMLElement extends Element {
        get style() {
            if (!handles.has(this)) throw TypeError("Illegal invocation");
            if (!inlineStyles.has(this)) inlineStyles.set(this, styleObject(inlineText, setInlineText, "", null, this));
            return inlineStyles.get(this);
        }
        set style(value) { this.style.cssText = value; }
        get offsetParent() { return wrap(invoke(this, "measure", "offsetParent")); }
        get control() { return this.localName === "label" ? labelControl(this) : undefined; }
        get labels() {
            if (!this.matches(labelable)) return this.localName === "input" ? null : undefined;
            if (!labelsFor.has(this)) labelsFor.set(this, live(() => {
                const root = this.getRootNode();
                const labels = queryAll(root, "label");
                if (root.localName === "label") labels.unshift(root);
                return labels.filter(label => labelControl(label) === this);
            }));
            return labelsFor.get(this);
        }
        click() {
            if (clicking.has(this) || this.matches(":disabled")) return;
            clicking.add(this);
            try { dispatch(this, new PointerEvent("click", {bubbles:true, cancelable:true, composed:true})); }
            finally { clicking.delete(this); }
        }
        // Focus moved by script is shown unless the user last moved it
        // with a pointer, which a page in the browser never sees.
        focus(options) {
            if (this.localName === "label" && !focusable(this)) return labelControl(this)?.focus(options);
            const before = focused;
            focusOn(this, !pointed || textEntry(this));
            if (focused === this && before !== this && !options?.preventScroll) reveal(this, "if-needed", "if-needed");
        }
        blur() {
            if (focused !== this) return;
            // A field the user typed in reports a change as it loses focus.
            if (typed.delete(this)) {
                flag(this, "user", true);
                dispatch(this, new Event("change", {bubbles: true}));
                if (focused !== this) return;
            }
            focused = null;
            if (this.localName === "input" && selectable(this) && offsets.has(this)) scrollBox(this, {left:0, top:0}, {behavior:"instant", snaps:false});
            segments.delete(this);
            if (this.localName === "select") flag(this, "open", false);
            call("focus", handles.get(this), "blur", "");
            revision++;
            if (!this.isConnected) return;
            dispatch(this, new FocusEvent("blur", {composed:true, view:this.ownerDocument.defaultView}));
            dispatch(this, new FocusEvent("focusout", {bubbles:true, composed:true, view:this.ownerDocument.defaultView}));
        }
        attachInternals() {
            if (internals.has(this)) throw new DOMException("Internals already attached", "NotSupportedError");
            if (!this.localName.includes("-")) throw new DOMException("Expected a custom element", "NotSupportedError");
            internals.add(this);
            const el = this, states = new Set();
            const change = (name, on) => flag(el, "state-" + name, on);
            const list = Object.assign(Object.create(states), {
                add(name) { states.add(String(name)); change(name, true); return this; },
                delete(name) { change(name, false); return states.delete(String(name)); },
                clear() { for (const name of states) change(name, false); states.clear(); },
                has: name => states.has(String(name)), forEach: (...args) => states.forEach(...args),
                keys: () => states.keys(), values: () => states.values(), entries: () => states.entries(),
                [Symbol.iterator]: () => states.values(),
            });
            Object.defineProperty(list, "size", {get: () => states.size});
            return {states: list, get shadowRoot() { return roots.get(el) || null; }, setFormValue() {}};
        }
        // Text as it is laid out. What has no box has all of its text, and what
        // content-visibility hides has none.
        get innerText() {
            const why = invoke(this, "measure", "rendered");
            return why === "none" ? this.textContent : why ? "" : invoke(this, "measure", "innerText");
        }
        get outerText() { return this.innerText; }
        set outerText(text) {
            const parent = this.parentNode, next = this.nextSibling, previous = this.previousSibling;
            if (!parent) throw new DOMException("An element with no parent can't be replaced", "NoModificationAllowedError");
            const lines = document.createDocumentFragment();
            String(text ?? "").split(/\r\n|\r|\n/).forEach((line, i) => {
                if (i) lines.append(document.createElement("br"));
                if (line) lines.append(line);
            });
            if (!lines.firstChild) lines.append("");
            this.replaceWith(lines);
            const merge = node => {
                const after = node?.nextSibling;
                if (node?.nodeType === 3 && after?.nodeType === 3) { node.appendData(after.data); after.remove(); }
            };
            merge(next ? next.previousSibling : parent.lastChild);
            merge(previous);
        }
        set innerText(text) {
            if (requireTrusted && invoke(this, "local") === "script") { this.textContent = text; return; }
            this.textContent = "";
            String(text ?? "").split(/\r\n|\r|\n/).forEach((line, i) => {
                if (i) this.append(document.createElement("br"));
                if (line) this.append(line);
            });
        }
        get tabIndex() {
            const index = parseInt(this.getAttribute("tabindex"), 10);
            return Number.isNaN(index) ? focusable(this) ? 0 : -1 : index || 0;
        }
        set tabIndex(value) { this.setAttribute("tabindex", String(value)); }
    }
    const internals = new WeakSet();
    let focused = null, pointed = false;
    const typed = new Set();
    // The parts of a date or time a user has typed, and which one is next.
    const segments = new WeakMap();
    // Where Tab goes on from once the focused element has been removed.
    let resume = [];
    function focusOn(el, ring) {
        const root = roots.get(el);
        if (root?.delegatesFocus) {
            if (retarget(focused, root)) return;
            el = queryAll(root, "*").find(focusable);
        }
        if (!el || focused === el || !focusable(el) && !(el.isConnected && scrolls(el))) return;
        const previous = focused;
        // The ring is decided by the focus being left, before it goes.
        ring = Boolean(ring);
        focused?.blur();
        // A listener may have moved the focus somewhere else.
        if (focused) return;
        if (!call("focus", handles.get(el), "", ring ? "visible" : "")) return;
        focused = el;
        revision++;
        const view = el.ownerDocument.defaultView;
        const oldView = previous?.ownerDocument.defaultView ?? window;
        if (oldView!==view) {
            if (oldView?.frameElement) dispatch(oldView,new FocusEvent("blur",{composed:true,view:oldView}),true);
            if (view?.frameElement) dispatch(view,new FocusEvent("focus",{composed:true,view}),true);
        }
        const relatedTarget = oldView===view ? previous : null;
        dispatch(el, new FocusEvent("focus", {composed:true,view,relatedTarget}),true);
        dispatch(el, new FocusEvent("focusin", {bubbles:true,composed:true,view,relatedTarget}),true);
    }
    // Elements a user types text into always show their focus.
    function textEntry(el) {
        if (el.localName === "textarea") return true;
        if (el.localName === "input") return !["button", "checkbox", "radio", "submit", "reset", "image", "file", "color", "range", "hidden"].includes(el.type);
        const editable = el.getAttribute("contenteditable");
        return editable !== null && editable.toLowerCase() !== "false";
    }
    // A click runs the page's listeners, then what the element does itself.
    let activated = false;
    const clicking = new WeakSet();
    function activates(el) {
        if (!(el instanceof Element)) return false;
        switch (el.localName) {
            case "input": return el.type !== "hidden";
            case "a": case "area": return el.hasAttribute("href");
            case "summary": return el.parentElement?.localName === "details";
            case "button": case "select": case "label": return true;
            default: return false;
        }
    }
    // A click listener sees the tentative checked state. Cancellation
    // restores both the previous radio choice and checkbox indeterminacy.
    function preClick(el) {
        const radio = el.type === "radio";
        if (!radio && el.type !== "checkbox") return;
        const checked = el.checked, mixed = el.indeterminate;
        const previous = radio && !checked && radioGroup(el).find(other => other.checked);
        if (!radio) el.indeterminate = false;
        if (!radio || !checked) el.checked = !checked;
        return accepted => {
            if (!accepted) {
                el.checked = checked;
                if (!radio) el.indeterminate = mixed;
                if (previous && radioGroup(el).includes(previous)) previous.checked = true;
            } else if (!radio || !checked) {
                flag(el, "user", true);
                if (!el.isConnected) return;
                dispatch(el, new Event("input", {bubbles:true, composed:true}), true);
                dispatch(el, new Event("change", {bubbles:true}), true);
            }
        };
    }
    const labelable = "button,input:not([type=hidden i]),meter,output,progress,select,textarea";
    function labelControl(label) {
        if (!label.hasAttribute("for")) return label.querySelector(labelable);
        const root = label.getRootNode();
        const el = root.getElementById ? root.getElementById(label.htmlFor) :
            queryAll(root, "[id]").find(item => item.id === label.htmlFor);
        return el?.matches(labelable) ? el : null;
    }
    const labelsFor = new WeakMap();
    function chooseOption(el, option, toggle) {
        if (option.disabled || option.parentElement.disabled || option.hidden) return;
        if (toggle && el.multiple) option.selected = !option.selected;
        else {
            if (option.selected && el.selectedOptions.length === 1) return;
            el.selectedIndex = [...el.options].indexOf(option);
        }
        flag(el, "user", true);
        dispatch(el, new Event("input", {bubbles:true, composed:true}));
        dispatch(el, new Event("change", {bubbles:true}));
    }
    function defaultClick(el, target, event) {
        const name = el.localName;
        if (name === "label") {
            for (let at = target; at && at !== el; at = at.parentNode) {
                if (at instanceof Element && at.namespaceURI === htmlSpace && at.matches("audio[controls],video[controls],details,embed,iframe,img[usemap],textarea")) return;
            }
            const control = labelControl(el);
            if (control && !control.contains(target)) control.click();
            return;
        }
        if (name === "a" || name === "area") {
            const link = el.getAttribute("href");
            if (link?.startsWith("#")) fragmentMoves.get(el.ownerDocument)?.(link,true);
            return;
        }
        if (name === "summary") {
            const details = el.parentElement;
            if (details?.localName === "details") details.open = !details.open;
            return;
        }
        if (el.matches(":disabled")) return;
        if (name === "select") {
            if (el.multiple || el.size > 1) {
                const option = target.closest("option");
                if (option && option.closest("select") === el) chooseOption(el, option, event.ctrlKey || event.metaKey);
            } else if (el.matches(":open") && target.closest("option")?.closest("select") === el) {
                const option = target.closest("option");
                if (option.matches(":disabled")) return;
                chooseOption(el, option, false);
                flag(el, "open", false);
                el.focus({preventScroll:true});
            } else if (event.detail) flag(el, "open", !call("flagged", handles.get(el), "open", ""));
            return;
        }
        const form = el.form;
        if (!form || el.type === "button") {
            if (name !== "button" && !["button", "reset", "submit", "image"].includes(el.type)) return;
            const popover = el.popoverTargetElement;
            if (!popover?.hasAttribute("popover") || popover.contains(target)) return;
            const action = el.popoverTargetAction;
            if (action === "hide" || action === "toggle" && popover.matches(":popover-open")) popover.hidePopover();
            else popover.showPopover({source: el});
            return;
        }
        if (el.type === "submit" || el.type === "image") {
            if (form.isConnected) form.requestSubmit(el);
        } else if (el.type === "reset") form.reset();
    }
    function formOwner(el) {
        if (!el.hasAttribute("form")) return el.closest("form");
        const owner = el.getRootNode().getElementById?.(el.getAttribute("form"));
        return owner?.localName === "form" ? owner : null;
    }
    function radioGroup(el) {
        const form = el.closest("form");
        return queryAll(form || el.getRootNode(), "input").filter(other =>
            other.type === "radio" && el.name && other.name === el.name && other.closest("form") === form);
    }
    const controlsOf = form => queryAll(form.id ? form.getRootNode() : form, "input, select, textarea, button")
        .filter(el => formOwner(el) === form);
    const submitting = new WeakSet();
    // Whether the page stopped the last submission, so that nothing is sent.
    let submitStopped = false;
    // Nothing is sent: a submission validates and tells the page.
    HTMLElement.prototype.requestSubmit = function(submitter = null) {
        if (this.localName !== "form") return;
        if (submitter !== null) {
            if (!(submitter instanceof HTMLButtonElement && submitter.type === "submit" ||
                  submitter instanceof HTMLInputElement && ["submit", "image"].includes(submitter.type)))
                throw TypeError("Expected a submit button");
            if (submitter.form !== this) throw new DOMException("Wrong form owner", "NotFoundError");
        }
        if (!this.isConnected || submitting.has(this)) return;
        submitting.add(this);
        try {
            if (!this.noValidate && !submitter?.formNoValidate) {
                for (const el of controlsOf(this)) flag(el, "user", true);
                if (!this.checkValidity() || !this.isConnected) return;
            }
            submitStopped = !dispatch(this, new SubmitEvent("submit", {bubbles: true, cancelable: true, submitter}), true);
        } finally {
            submitting.delete(this);
        }
    };
    // A search button can cancel its click and submit its own form instead.
    // Only let the host continue that same user action, with its usual checks.
    let searchClick = null;
    HTMLElement.prototype.submit = function() {
        if (searchClick && searchClick.form === this) searchClick.submitted = true;
    };
    HTMLElement.prototype.reset = function() {
        if (this.localName !== "form" || !dispatch(this, new Event("reset", {bubbles: true, cancelable: true}), true)) return;
        for (const el of controlsOf(this)) {
            flag(el, "user", false);
            if (el instanceof HTMLInputElement && el.type==="file") el.value = "";
            else if (inputValues.has(el)) setValue(el, el.defaultValue ?? "");
            if (el.localName === "select") for (const option of el.options) resetChecked(option, "selected");
            else resetChecked(el, "checked");
        }
    };
    // What the user does with the pointer and, in tests, the keyboard.
    {
        const pointer = {x: 0, y: 0, over: null, down: null, capture: null, pending: null, buttons: 0};
        // Mouse input has one active pointer per window. Changes requested
        // by listeners take effect before the next pointer event.
        const mouseID = 1;
        Element.prototype.setPointerCapture = function(id) {
            if (Number(id) !== mouseID) throw new DOMException("Unknown pointer", "NotFoundError");
            if (!this.isConnected) throw new DOMException("Disconnected element", "InvalidStateError");
            if (pointer.buttons) pointer.pending = this;
        };
        Element.prototype.releasePointerCapture = function(id) {
            if (Number(id) !== mouseID) throw new DOMException("Unknown pointer", "NotFoundError");
            if (pointer.pending === this) pointer.pending = null;
        };
        Element.prototype.hasPointerCapture = function(id) {
            return Number(id) === mouseID && pointer.pending === this;
        };
        function updateCapture() {
            if (!pointer.pending?.isConnected) pointer.pending = null;
            const old = pointer.capture, next = pointer.pending;
            if (old === next) return;
            pointer.capture = next;
            if (old) mouse("lostpointercapture", old.isConnected ? old : document);
            if (next) mouse("gotpointercapture", next);
        }
        const held = new Set();
        function physicalKey(key) {
            const keyCode = ({Backspace:8,Tab:9,Enter:13,Shift:16,Control:17,Alt:18,Escape:27," ":32,
                End:35,Home:36,ArrowLeft:37,ArrowUp:38,ArrowRight:39,ArrowDown:40,Delete:46,Meta:91})[key] ??
                (key.length===1 ? key.toUpperCase().charCodeAt(0) : 0);
            return {key, keyCode, which:keyCode};
        }
        // Aimed is what the driver sends keys to that can't have the focus.
        let driven = false, aimed = null;
        const keys = {"\uE003": "Backspace", "\uE004": "Tab", "\uE006": "Enter", "\uE007": "Enter", "\uE008": "Shift",
            "\uE009": "Control", "\uE00A": "Alt", "\uE00C": "Escape", "\uE00E": "PageUp", "\uE00F": "PageDown", "\uE010": "End", "\uE011": "Home", "\uE00D": " ", "\uE012": "ArrowLeft", "\uE013": "ArrowUp",
            "\uE014": "ArrowRight", "\uE015": "ArrowDown", "\uE03D": "Meta", "\uE050": "Shift", "\uE051": "Control", "\uE052": "Alt", "\uE053": "Meta"};
        const modifiers = () => ({ctrlKey: held.has("Control"), shiftKey: held.has("Shift"), altKey: held.has("Alt"), metaKey: held.has("Meta")});
        const mouse = (type, target, more = {}) => {
            const capture = type.endsWith("pointercapture");
            const Kind = capture || type.startsWith("pointer") ? PointerEvent : MouseEvent;
            const quiet = type.endsWith("enter") || type.endsWith("leave");
            return dispatch(target, new Kind(type, {bubbles: !quiet, cancelable: !quiet && !capture, composed: true, ...pointerIn(target),
                pointerId: mouseID, buttons: pointer.buttons,
                pointerType: "mouse", isPrimary: true, ...modifiers(), ...more}), true);
        };
        const hit = (x, y, doc = document) => {
            const [, ...ids] = call("hit", handles.get(doc), `${x},${y}`, "");
            if (!ids.length) return null;
            if (!activeTransitions.size) return wrap(ids[0]);
            return transitionHits(doc, ids.map(id=>wrap(id)), x, y)[0] ?? null;
        };
        // The part of a drawing that is at a point of the object that shows it.
        const drawn = (el, x, y) => {
            const doc = el?.localName === "object" && loadedFrame(el)?.view.document, at = doc && drawingPlace(el);
            if (!at || x < at.left || y < at.top || x >= at.right || y >= at.bottom) return el;
            const {innerWidth, innerHeight} = doc.defaultView;
            return hit((x - at.left) * innerWidth / at.width, (y - at.top) * innerHeight / at.height, doc) || doc.documentElement;
        };
        // Where the pointer is in the window that a node is in.
        const pointerIn = target => {
            const view = target.ownerDocument?.defaultView, at = view?.frameElement?.localName === "object" && drawingPlace(view.frameElement);
            return at ? {view, clientX:(pointer.x - at.left) * view.innerWidth / at.width, clientY:(pointer.y - at.top) * view.innerHeight / at.height} :
                {view:window, clientX:pointer.x, clientY:pointer.y};
        };
        const ancestors = el => {
            const list = [];
            for (; el; el = el.parentNode instanceof ShadowRoot ? el.parentNode.host : el.parentElement) list.push(el);
            return list;
        };
        function move(x, y, target = hit(x, y), inFrame = false) {
            pointer.x = x; pointer.y = y;
            updateCapture();
            target = pointer.capture || drawn(target, x, y);
            const old = pointer.over?.isConnected ? pointer.over : null;
            if (target !== old) {
                const leaving = ancestors(old), entering = ancestors(target);
                call("pointer", target ? handles.get(target) : 1, "hover", target ? "" : "clear");
                revision++;
                pointer.over = target;
                if (old) {
                    mouse("pointerout", old, {relatedTarget: target});
                    mouse("mouseout", old, {relatedTarget: target});
                    for (const el of leaving) if (!entering.includes(el)) { mouse("pointerleave", el); mouse("mouseleave", el); }
                }
                if (target) {
                    mouse("pointerover", target, {relatedTarget: old});
                    mouse("mouseover", target, {relatedTarget: old});
                    for (const el of entering.reverse()) if (!leaving.includes(el)) { mouse("pointerenter", el); mouse("mouseenter", el); }
                }
            }
            // A frame with a page of its own hears of moves in it instead.
            if (target && (!inFrame || pointer.capture)) {
                mouse("pointermove", target);
                if (mouse("mousemove", target) && pointer.drag) dragSelection(target, x, y);
            }
        }
        let lastClick;
        function canStartSelection(target) {
            for (let el = target; el; el = el.parentElement) {
                const value = getComputedStyle(el).userSelect;
                if (el.isContentEditable || value === "text" || value === "all") return true;
                if (value === "none" || /^(button|select|input|textarea)$/.test(el.localName)) return false;
            }
            return true;
        }
        function selectWord(target) {
            if (!canStartSelection(target)) return;
            const walker = document.createTreeWalker(target, 4);
            const range = document.createRange();
            for (let node; (node = walker.nextNode());) {
                for (const word of node.data.matchAll(/[\p{L}\p{N}\p{M}_]+/gu)) {
                    range.setStart(node, word.index);
                    range.setEnd(node, word.index + word[0].length);
                    for (const rect of range.getClientRects()) {
                        if (pointer.x < rect.left || pointer.x > rect.right || pointer.y < rect.top || pointer.y > rect.bottom) continue;
                        const selection = document.getSelection();
                        selection.removeAllRanges();
                        selection.addRange(range);
                        return;
                    }
                }
            }
        }
        function dragSelection(target, x, y) {
            const drag = pointer.drag;
            if (Math.hypot(x-drag.x, y-drag.y) < 3) return;
            if (!drag.node) {
                const start = document.caretPositionFromPoint(drag.x,drag.y,{shadowRoots:drag.shadowRoots});
                if (!(start?.offsetNode instanceof Text)) return;
                drag.node = start.offsetNode;
                drag.offset = start.offset;
            }
            if (!drag.node.isConnected) return;
            const end = document.caretPositionFromPoint(x,y,{shadowRoots:drag.shadowRoots});
            if (!end || drag.node.getRootNode() !== end.offsetNode.getRootNode()) return;
            let node = end.offsetNode, offset = end.offset;
            // A drag into empty space after an inline child includes its text.
            if (target.lastElementChild && target.lastChild === target.lastElementChild) {
                const rect = target.lastElementChild.getBoundingClientRect();
                if (x >= rect.right && y >= rect.top && y < rect.bottom) {
                    node = target;
                    offset = target.childNodes.length;
                }
            }
            document.getSelection().setBaseAndExtent(drag.node,drag.offset,node,offset);
        }
        function press(button = 0) {
            const target = pointer.over?.isConnected ? pointer.over : null;
            if (!target) return;
            pointer.drag = null;
            pointer.down = target;
            pointer.buttons = 1;
            pointer.dialog = nearestDialog(target, pointer.x, pointer.y);
            pointer.popover = popoverAt(target);
            activated = true;
            call("pointer", handles.get(target), "active", "");
            revision++;
            mouse("pointerdown", target, {button, buttons: 1});
            if (!mouse("mousedown", target, {button, buttons: 1, detail: 1})) return;
            // As a press does in a browser, except on what can't be selected.
            if (button === 0 && canStartSelection(target)) {
                const selection = document.getSelection();
                const shadowRoots = [];
                for (let root = target.getRootNode(); root instanceof ShadowRoot; root = root.host.getRootNode())
                    shadowRoots.push(root);
                const caret = document.caretPositionFromPoint(pointer.x,pointer.y,{shadowRoots});
                if (caret?.offsetNode instanceof Text) selection.collapse(caret.offsetNode,caret.offset);
                else selection.removeAllRanges();
                pointer.drag = {x:pointer.x, y:pointer.y, shadowRoots};
            }
            const dialog = topWatcher(true);
            if (dialog && isModal(dialog) && !dialog.contains(target)) return;
            const el = ancestors(target).find(focusable);
            pointed = Boolean(el);
            if (el) focusOn(el, textEntry(el));
            else focused?.blur();
        }
        // Whether the page let the click do what it does by default.
        function release(button = 0) {
            updateCapture();
            const target = pointer.capture || (pointer.over?.isConnected ? pointer.over : null);
            pointer.buttons = 0;
            let accepted = true;
            call("pointer", 1, "active", "clear");
            revision++;
            if (target) {
                const dialog = topWatcher(true);
                if (button === 0 && pointer.popover === popoverAt(target)) dismissPopovers(pointer.popover);
                if (button === 0 && dialog?.closedBy === "any" && pointer.dialog !== dialog &&
                    pointer.dialog === nearestDialog(target, pointer.x, pointer.y)) dialog.requestClose();
                mouse("pointerup", target, {button});
                mouse("mouseup", target, {button, detail: 1});
                pointer.pending = null;
                updateCapture();
                // A click goes to the innermost element that saw both halves.
                const pressed = ancestors(pointer.down);
                const clicked = ancestors(target).find(el => pressed.includes(el));
                if (clicked && button === 0) {
                    const now = performance.now();
                    const twice = lastClick?.clicked === clicked && now - lastClick.now < 500 &&
                        Math.hypot(pointer.x - lastClick.x, pointer.y - lastClick.y) < 5;
                    lastClick = twice ? null : {clicked, now, x:pointer.x, y:pointer.y};
                    const button = clicked.closest?.("button,input");
                    const form = button?.type === "submit" && !button.disabled && button.form;
                    if (form && form.getAttribute("role")?.toLowerCase() === "search" &&
                        (form.getAttribute("method") || "get").toLowerCase() === "get" &&
                        !button.hasAttribute("formmethod") && !button.hasAttribute("formaction"))
                        searchClick = {form, submitted: false};
                    try {
                        accepted = dispatch(clicked, new PointerEvent("click", {bubbles: true, cancelable: true, composed: true,
                            clientX: pointer.x, clientY: pointer.y, detail: twice ? 2 : 1, pointerId: mouseID, pointerType: "mouse", view: window, ...modifiers()}), true);
                        if (searchClick?.submitted && form.isConnected && button.form === form) accepted = true;
                    } finally {
                        searchClick = null;
                    }
                    if (twice && mouse("dblclick", clicked, {detail:2}) && accepted) selectWord(clicked);
                }
            }
            pointer.drag = pointer.down = null;
            return accepted;
        }
        // The host says where the user's pointer is. A quick click can come up
        // before the host has said that it went down.
        // A press in a foreign frame is for its own page, and only gives the
        // frame the focus in this one.
        host.deliverPointer = (id, x, y, down, clicked, inFrame, pressedFrame) => {
            move(x, y, id ? wrap(id) : null, inFrame);
            if (pressedFrame) {
                activated = true;
                if (pointer.over) focusOn(pointer.over, false);
            }
            if ((down || clicked) && !pointer.down) press();
            return !down && Boolean(pointer.down) && !release() && clicked;
        };
        // And how large a foreign frame shows this page.
        host.deliverSize = (width, height) => {
            windowSize.outerWidth = windowSize.innerWidth = width;
            windowSize.outerHeight = windowSize.innerHeight = height;
            dispatch(window, new Event("resize"));
            dispatch(window.visualViewport, new Event("resize"));
        };
        // The host says how far down the page its user has scrolled it.
        host.deliverScroll = top => {
            const page = document.documentElement;
            if (!page) return;
            offsets.set(page, {left: scrolledTo(page).left, top});
            call("viewportScroll", handles.get(page), String(Math.round(scrolledTo(page).left)), String(top));
            host.deliverScrolled();
        };
        // Scripts hear of their own scrolling of the page after it too.
        host.deliverScrolled = () => {
            const own = scrolledBoxes.delete(document);
            // A frame may have told it already.
            if (heard === pageAt()) return;
            heard = pageAt();
            dispatch(document, new Event("scroll", {bubbles: true}));
            if (own) dispatch(document, new Event("scrollend", {bubbles: true}));
        };
        // And which key was pressed and let go, with what was held.
        host.deliverKey = (key, shift, control, alt, meta) => {
            held.clear();
            for (const [name, on] of [["Shift", shift], ["Control", control], ["Alt", alt], ["Meta", meta]]) if (on) held.add(name);
            keyDown(key);
            keyUp(key);
            held.clear();
        };
        // And what was done with a form control that the host shows as its own:
        // it has a new value, or was clicked, which for a text field is Return,
        // or a menu has other options selected, given by their places in it.
        // This says whether the page stopped what the click does.
        // Keep this action in the document realm, with no user activation.
        // A disappearing dialog alone says nothing about saved preferences.
        const refuse = Function.prototype.call.bind(HTMLElement.prototype.click);
        let refusal;
        host.cookieRefusal = id => {
            if (!refusal && id) {
                const button = wrap(id), before = revision;
                if (activated || !button?.isConnected || button.disabled || button.form) return;
                let verify;
                if (button.id === "onetrust-reject-all-handler") {
                    const api = window.OneTrust;
                    if (api?.IsAlertBoxClosed?.() !== false || typeof api.GetDomainData !== "function" ||
                        /(?:^|;\s*)OptanonAlertBoxClosed=/.test(document.cookie)) return;
                    const groups = api.GetDomainData()?.Groups;
                    if (!Array.isArray(groups) || !groups.some(g => g.Status === "always active") ||
                        !groups.some(g => g.Status !== "always active")) return;
                    const necessary = groups.filter(g => g.Status === "always active").map(g => g.CustomGroupId);
                    verify = () => {
                        const active = window.OnetrustActiveGroups;
                        if (api.IsAlertBoxClosed() !== true || typeof active !== "string") return false;
                        const ids = active.split(",").filter(Boolean);
                        return ids.length > 0 && ids.every(id => necessary.includes(id)) &&
                            necessary.every(id => ids.includes(id));
                    };
                } else if (button.id === "CybotCookiebotDialogBodyButtonDecline") {
                    const bot = window.Cookiebot;
                    if (bot?.hasResponse !== false || !bot.consent) return;
                    verify = () => bot.hasResponse === true && bot.declined === true &&
                        bot.consent.necessary === true && bot.consent.preferences === false &&
                        bot.consent.statistics === false && bot.consent.marketing === false;
                }
                if (!verify || revision !== before || !button.isConnected) return;
                refusal = verify;
                refuse(button);
            }
            if (refusal) return refusal() ? "rejected" : "attempted";
        };
        host.deliverUse = (id, value, clicked, selected) => {
            const el = wrap(id);
            if (!el?.isConnected || el.disabled) return false;
            if (selected && el.localName === "select") {
                const options = [...el.options];
                if (options.every((option, i) => option.selected === selected.includes(i))) return false;
                focusOn(el, !pointed);
                options.forEach((option, i) => setChecked(option, "selected", selected.includes(i)));
                flag(el, "user", true);
                dispatch(el, new Event("input", {bubbles: true, composed: true}));
                dispatch(el, new Event("change", {bubbles: true}));
                return false;
            }
            const key = (name, type) => dispatch(el, new KeyboardEvent(type, {key: name, bubbles: true, cancelable: true, composed: true, view: window}));
            if (value !== null && "value" in el && el.value !== value) {
                focusOn(el, true);
                const was = el.value, more = value.length > was.length;
                const name = more ? value.slice(-1) : "Backspace";
                key(name, "keydown");
                el.value = value;
                typed.add(el);
                dispatch(el, new InputEvent("input", {bubbles: true, composed: true, data: more ? value.slice(was.length) : null,
                    inputType: more ? "insertText" : "deleteContentBackward"}));
                key(name, "keyup");
            }
            if (!clicked) return false;
            submitStopped = false;
            if (textEntry(el)) {
                focusOn(el, true);
                const went = key("Enter", "keydown") && key("Enter", "keypress");
                if (went) {
                    if (typed.delete(el)) dispatch(el, new Event("change", {bubbles: true}));
                    // Native editors send Return here for inputs and search textareas.
                    const form = el.localName === "input" || el.localName === "textarea" ? el.form : null;
                    form?.requestSubmit(controlsOf(form).find(b => !b.disabled && b.type === "submit") || null);
                }
                key("Enter", "keyup");
                return !went || submitStopped;
            }
            const went = dispatch(el, new PointerEvent("click", {bubbles: true, cancelable: true, composed: true, detail: 1, pointerType: "mouse", view: window}), true);
            return !went || submitStopped;
        };
        // A date or time is typed part by part, with Tab moving between them.
        const segmentsOf = el => {
            const date = el.type === "date" || el.type === "datetime-local", time = el.type === "time" || el.type === "datetime-local";
            if (el.localName !== "input" || !date && !time) return null;
            if (!segments.has(el)) {
                const [, y = "", m = "", d = "", h = "", min = ""] = /^(?:(\d+)-(\d\d)-(\d\d))?T?(?:(\d\d):(\d\d))?/.exec(el.value);
                segments.set(el, {at: 0, parts: [...date ? [m, d, y] : [], ...time ? [h && String(h % 12 || 12), min, h && (h < 12 ? "a" : "p")] : []]});
            }
            return segments.get(el);
        };
        function typeSegment(el, state, key) {
            const last = state.at === state.parts.length - 1, half = last && el.type !== "date";
            if (key === "Backspace") state.parts[state.at] = "";
            else if (half) { if (/^[ap]$/i.test(key)) state.parts[state.at] = key.toLowerCase(); }
            else if (/^\d$/.test(key)) state.parts[state.at] = (state.parts[state.at] + key).slice(el.type !== "time" && state.at === 2 ? -4 : -2);
            const two = part => String(part).padStart(2, "0");
            const date = el.type === "time" ? [] : state.parts.slice(0, 3), time = state.parts.slice(date.length);
            if (!state.parts.every(Boolean)) return "";
            const text = [];
            if (date.length) text.push(`${date[2].padStart(4, "0")}-${two(date[0])}-${two(date[1])}`);
            if (time.length) text.push(`${two(time[0] % 12 + (time[2] === "p" ? 12 : 0))}:${two(time[1])}`);
            return text.join("T");
        }
        function keyDown(value) {
            const key = keys[value] || value;
            const modifier = ["Shift", "Control", "Alt", "Meta"].includes(key);
            if (modifier) held.add(key);
            const chord = held.has("Control") || held.has("Alt") || held.has("Meta");
            // A key shows the focus of whatever already has it.
            if (!modifier && !chord) {
                pointed = false;
                if (focused) { call("focus", handles.get(focused), "", "visible"); revision++; }
            }
            const target = document.activeElement || document.documentElement;
            if (!dispatch(target, new KeyboardEvent("keydown", {...physicalKey(key), bubbles: true, cancelable: true, composed: true, view: window, ...modifiers()}))) return;
            if (held.has("Alt") && key.length === 1) {
                const el = queryAll(document, "[accesskey]").find(el => el.getAttribute("accesskey").toLowerCase() === key.toLowerCase());
                if (el) { focusOn(el, true); el.click(); }
            }
            if (modifier || chord) return;
            if (key === "Escape") {
                const menu = focused?.closest("select:open");
                if (menu) {
                    flag(menu, "open", false);
                    menu.focus({preventScroll:true});
                    return;
                }
                const top = topWatcher();
                if (popovers.has(top)) hidePopover(top);
                else if (top && top.closedBy !== "none") top.requestClose();
                return;
            }
            if (key === "Tab") {
                const parts = focused && segmentsOf(focused), step = held.has("Shift") ? -1 : 1;
                if (parts?.parts[parts.at + step] !== undefined) { parts.at += step; return; }
                const order = tabbable();
                if (!order.length) return;
                const at = order.indexOf(focused);
                const next = !focused?.isConnected && step > 0 && resume.find(el => order.includes(el)) || order[at < 0 ? (step > 0 ? 0 : order.length - 1) : (at + step + order.length) % order.length];
                focusOn(next, true);
                return;
            }
            if ((key.length === 1 || key === "Enter") &&
                !dispatch(target, new KeyboardEvent("keypress", {key, bubbles: true, cancelable: true, composed: true, view: window, ...modifiers()}))) return;
            const el = focused;
            if (el === target && el?.localName === "select" && key.startsWith("Arrow") && navigateList(el, key)) return;
            if (driven && !(el && (textEntry(el) || key === " " && /^(button|summary|input)$/.test(el.localName))) && scrollKey(aimed ?? target, key)) return;
            if (!el || el !== target) return;
            if ((key === "Enter" || key === " ") && (el.localName === "button" || el.localName === "summary" ||
                el.localName === "input" && !textEntry(el)) || key === "Enter" && el.localName === "a") {
                el.click();
                return;
            }
            if (el instanceof TextControl && selectable(el) && key.startsWith("Arrow")) {
                moveCaret(el, key, held.has("Shift"));
                return;
            }
            if (!textEntry(el) || el.readOnly || !("value" in el) || key.length !== 1 && key !== "Backspace") return;
            const parts = segmentsOf(el);
            if (parts) setValue(el, typeSegment(el, parts, key));
            else if (selectable(el)) {
                let {start, end} = fieldSelection(el);
                if (key === "Backspace" && start === end) {
                    if (!start) return;
                    start = previousCharacter(el.value, start);
                }
                el.setRangeText(key === "Backspace" ? "" : key, start, end, "end");
            } else el.value = key === "Backspace" ? el.value.slice(0, -1) : el.value + key;
            typed.add(el);
            reveal(el, "nearest");
            dispatch(el, new InputEvent("input", {bubbles: true, composed: true, data: key.length === 1 ? key : null,
                inputType: key === "Backspace" ? "deleteContentBackward" : "insertText"}));
        }
        function keyUp(value) {
            const key = keys[value] || value;
            held.delete(key);
            dispatch(document.activeElement || document.documentElement,
                new KeyboardEvent("keyup", {...physicalKey(key), bubbles: true, cancelable: true, composed: true, view: window, ...modifiers()}));
        }
        // The nearest box around an element that can still scroll some way.
        function scrollable(target, left, top) {
            for (let a = target; a; a = a.parentElement) {
                const page = a === document.documentElement, style = getComputedStyle(a);
                if (!page && !/auto|scroll/.test(style.overflowX + style.overflowY)) continue;
                const at = scrolledTo(a);
                const x = left && (page || /auto|scroll/.test(style.overflowX)) && scrollOffset(a, at.left + left, true) !== at.left;
                const y = top && (page || /auto|scroll/.test(style.overflowY)) && scrollOffset(a, at.top + top, false) !== at.top;
                if (x || y) return a;
            }
            return null;
        }
        function userScroll(target, left, top, {directed = true, behavior = "instant"} = {}) {
            const box = scrollable(target, left, top);
            if (!box) return false;
            const at = scrolledTo(box), by = magnified(box);
            scrollBox(box, {left:at.left + left / by, top:at.top + top / by}, {directed, behavior});
            return true;
        }
        // A list box advances along its block axis, including when
        // that axis runs from right to left.
        function navigateList(el, key) {
            if (el.disabled || !el.multiple && el.size <= 1) return false;
            const mode = getComputedStyle(el).writingMode;
            const keys = mode === "horizontal-tb" ? ["ArrowUp", "ArrowDown"] :
                mode.endsWith("-rl") ? ["ArrowRight", "ArrowLeft"] : ["ArrowLeft", "ArrowRight"];
            const step = key === keys[0] ? -1 : key === keys[1] ? 1 : 0;
            if (!step) return false;
            const options = el.options;
            for (let i = el.selectedIndex + step; i >= 0 && i < options.length; i += step) {
                const option = options[i];
                if (option.disabled || option.parentElement.disabled || option.hidden) continue;
                reveal(option, "nearest", "nearest", "instant");
                chooseOption(el, option, false);
                break;
            }
            return true;
        }
        function scrollKey(target, key) {
            const box = scrollable(target, 0, 1) ?? scrollable(target, 0, -1) ?? scrollable(target, 1, 0) ?? scrollable(target, -1, 0);
            if (!box) return false;
            const page = box === document.documentElement, style = getComputedStyle(box), by = magnified(box), high = page ? window.innerHeight : box.clientHeight * by;
            const pad = v => v.endsWith("%") ? parseFloat(v) * high / 100 : parseFloat(v) * by || 0;
            const far = Math.max(1, high * 0.875 - pad(style.scrollPaddingTop) - pad(style.scrollPaddingBottom)), back = key === "PageUp" || key === " " && held.has("Shift");
            const move = {ArrowLeft: [-40, 0], ArrowRight: [40, 0], ArrowUp: [0, -40], ArrowDown: [0, 40], PageUp: [0, -far], PageDown: [0, far],
                " ": [0, back ? -far : far], Home: [0, -box.scrollHeight * by], End: [0, box.scrollHeight * by]}[key];
            const paged = key === " " || key.startsWith("Page");
            return Boolean(move) && userScroll(target, ...move, {directed:paged ? "page" : true, behavior:"smooth"});
        }
        // A finger scrolls what is under it, which snaps once it's let go.
        let drag = null;
        function touch(type, x, y) {
            if (type === "down") drag = {x, y, target:hit(x, y) ?? document.documentElement, box:null};
            if (!drag) return;
            const left = drag.x - x, top = drag.y - y;
            if (type === "move" && (left || top)) {
                if (!drag.box) {
                    drag.box = scrollable(drag.target, left, top);
                    drag.from = drag.box && {...scrolledTo(drag.box)};
                }
                const by = drag.box ? magnified(drag.box) : 1;
                if (drag.box) scrollBox(drag.box, {left:drag.from.left + left / by, top:drag.from.top + top / by}, {snaps:false, behavior:"instant"});
            }
            if (type === "up") {
                if (drag.box) scrollBox(drag.box, scrolledTo(drag.box), {directed:true, behavior:"instant", from:drag.from});
                drag = null;
            }
        }
        // The input driver acts as a user, for tests of interaction. A page in
        // the browser has none.
        if (call("driver", 1, "", "")) {
            driven = true;
            // A control the user changed, or tried to submit, shows its validity.
            window.addEventListener("change", event => {
                if (event.target?.nodeType === 1) flag(event.target, "user", true);
            }, true);
            window.elseDriver = {
                show(visible) { hidePage(!visible); },
                click(el, at) {
                    const inside = hit(at.x, at.y);
                    move(at.x, at.y, inside && el.contains(inside) ? inside : el);
                    press();
                    release();
                },
                sendKeys(el, text) {
                    if (document.activeElement !== el) focusOn(el, true);
                    aimed = document.activeElement === el ? null : el;
                    for (const value of Array.from(String(text))) {
                        if (value === "\uE000") { for (const key of Array.from(held)) keyUp(key); continue; }
                        keyDown(value);
                        if (!["Shift", "Control", "Alt", "Meta"].includes(keys[value])) keyUp(value);
                    }
                    for (const key of Array.from(held)) keyUp(key);
                    aimed = null;
                },
                // WebDriver action sequences: each source acts once per tick.
                actions(sources) {
                    const ticks = Math.max(0, ...sources.map(source => source.actions.length));
                    for (let tick = 0; tick < ticks; tick++) {
                        for (const source of sources) {
                            const action = source.actions[tick];
                            if (!action) continue;
                            const finger = source.parameters?.pointerType === "touch";
                            switch (action.type) {
                            case "scroll": {
                                let x = action.x || 0, y = action.y || 0;
                                if (action.origin && action.origin !== "viewport") {
                                    const rect = action.origin.getBoundingClientRect();
                                    x += rect.x + rect.width / 2; y += rect.y + rect.height / 2;
                                }
                                const target = hit(x, y) ?? document.documentElement, left = action.deltaX || 0, top = action.deltaY || 0;
                                if (dispatch(target, new WheelEvent("wheel", {bubbles: true, cancelable: true, composed: true, view: window,
                                    clientX: x, clientY: y, deltaX: left, deltaY: top, ...modifiers()}))) userScroll(target, left, top);
                                break;
                            }
                            case "pointerMove": {
                                let x = action.x || 0, y = action.y || 0, target;
                                if (action.origin === "pointer") { x += pointer.x; y += pointer.y; }
                                else if (action.origin && action.origin !== "viewport") {
                                    const rect = action.origin.getBoundingClientRect();
                                    x += rect.x + rect.width / 2; y += rect.y + rect.height / 2;
                                    const inside = hit(x, y);
                                    if (!action.x && !action.y && !activeTransitions.size) target = inside && action.origin.contains(inside) ? inside : action.origin;
                                }
                                move(x, y, target);
                                if (finger) touch("move", x, y);
                                break;
                            }
                            case "pointerDown": press(action.button || 0); if (finger) touch("down", pointer.x, pointer.y); break;
                            case "pointerUp": release(action.button || 0); if (finger) touch("up", pointer.x, pointer.y); break;
                            case "keyDown": keyDown(action.value); break;
                            case "keyUp": keyUp(action.value); break;
                            }
                        }
                    }
                },
            };
        }
    }
    function tabbable() {
        // Hosts and slots own separate tabindex scopes. Expand each scope
        // at its owner's position, including assigned nodes only once.
        function scope(nodes) {
            const stops = new Set(), nested = new Map(), positive = [], normal = [];
            const pending = Array.from(nodes).reverse();
            while (pending.length) {
                const el = pending.pop();
                if (el.nodeType !== 1) continue;
                const root = roots.get(el);
                if (root) nested.set(el, root.childNodes);
                else if (el.localName === "slot" && el.getRootNode() instanceof ShadowRoot) {
                    const assigned = el.assignedNodes();
                    nested.set(el, assigned.length ? assigned : el.childNodes);
                } else {
                    const children = el.children;
                    for (let i = children.length - 1; i >= 0; i--) pending.push(children[i]);
                }
                if (el.tabIndex >= 0 && focusable(el)) stops.add(el);
                if (!stops.has(el) && (!nested.has(el) || parseInt(el.getAttribute("tabindex"), 10) < 0)) continue;
                (el.tabIndex > 0 ? positive : normal).push(el);
            }
            positive.sort((a, b) => a.tabIndex - b.tabIndex);
            const order = [];
            for (const el of positive.concat(readingOrder(normal))) {
                if (stops.has(el)) order.push(el);
                if (nested.has(el)) for (const child of scope(nested.get(el))) order.push(child);
            }
            return order;
        }
        return scope(document.childNodes);
    }
    // readingOrder puts elements that are in document order in the order that
    // reading-flow gives the items of the containers around them.
    function readingOrder(all) {
        const kids = new Map(), stops = new Set(all), top = [];
        for (let el of all) {
            while (el) {
                const parent = el.parentElement || el.getRootNode().host || null;
                const list = parent ? kids.get(parent) : top;
                if (list) {
                    if (!list.includes(el)) list.push(el);
                    break;
                }
                kids.set(parent, [el]);
                el = parent;
            }
        }
        const styleOf = el => computedStyle(el, "");
        const items = el => (kids.get(el) || []).flatMap(kid => styleOf(kid).getPropertyValue("display") === "contents" ? items(kid) : [kid]);
        const seen = new Set(), out = [];
        const visit = el => {
            if (seen.has(el)) return;
            seen.add(el);
            if (stops.has(el)) out.push(el);
            if (kids.has(el)) inFlow(styleOf(el), () => items(el), kids.get(el)).forEach(visit);
        };
        top.forEach(visit);
        return out;
    }
    function inFlow(style, items, plain) {
        const flow = style.getPropertyValue("reading-flow");
        if (!flow || flow === "normal") return plain;
        const kind = flow.startsWith("flex-") ? /flex$/ : flow.startsWith("grid-lanes-") ? /grid-lanes$/ : flow.startsWith("grid-") ? /grid$/ : /./;
        if (!kind.test(style.getPropertyValue("display"))) return plain;
        const list = items();
        const styles = new Map(list.map(el => [el, computedStyle(el, "")]));
        const number = name => el => Number(styles.get(el).getPropertyValue(name)) || 0;
        const by = (...keys) => list.sort((a, b) => keys.reduce((n, key) => n || key(a) - key(b), 0));
        const rtl = style.getPropertyValue("direction") === "rtl" ? -1 : 1;
        const rects = new Map(list.map(el => [el, el.getBoundingClientRect()]));
        const down = el => rects.get(el).top, across = el => rtl * (rtl < 0 ? rects.get(el).right : rects.get(el).left);
        const sideways = style.getPropertyValue("grid-lanes-direction").startsWith("row");
        switch (flow) {
        case "grid-rows": by(down, across); break;
        case "grid-columns": by(across, down); break;
        case "grid-lanes-flow": sideways ? by(across, down) : by(down, across); break;
        case "grid-lanes-track": sideways ? by(down, across) : by(across, down); break;
        case "source-order": break;
        default: by(number("order"));
        }
        if (flow === "flex-visual") {
            const direction = style.getPropertyValue("flex-direction"), back = direction.endsWith("reverse");
            const main = direction.startsWith("column") ? down : across;
            const lines = [];
            let last;
            for (const el of list) {
                const at = back ? -main(el) : main(el);
                if (!lines.length || at < last) lines.push([]);
                lines.at(-1).push(el);
                last = at;
            }
            if (back) lines.forEach(line => line.reverse());
            if (style.getPropertyValue("flex-wrap") === "wrap-reverse") lines.reverse();
            list.splice(0, list.length, ...lines.flat());
        }
        return by(number("reading-order"));
    }
    // Elements that take focus without a tabindex of their own.
    // Scripts can focus a box that scrolls, though the tab key passes it.
    const scrolls = el => /auto|scroll/.test(getComputedStyle(el).overflowX + getComputedStyle(el).overflowY);
    function visibleForFocus(el) {
        const [why, , hidden] = invoke(el, "measure", "visibility");
        // Slots can take focus even though their default display is contents.
        return !hidden && (!why || why === "idle" || why === "contents" && el.localName === "slot");
    }
    function focusable(el) {
        if (!el.isConnected) return false;
        const name = el.localName;
        const control = ["button", "input", "select", "textarea"].includes(name);
        if (control && el.hasAttribute("disabled")) return false;
        // Open customizable pickers render their options in the top layer.
        if (name === "option") {
            const menu = el.closest("select:open");
            if (menu && getComputedStyle(menu).appearance === "base-select")
                return !el.matches(":disabled") && !menu.disabled && !el.hidden;
        }
        // Only what is rendered takes the focus.
        if (!visibleForFocus(el)) return false;
        if (!Number.isNaN(parseInt(el.getAttribute("tabindex"), 10))) return true;
        if (name === "a" || name === "area") return el.hasAttribute("href");
        if (name === "input") return (el.getAttribute("type") || "").toLowerCase() !== "hidden";
        if (control || name === "iframe" || name === "dialog" && el.open) return true;
        if (name === "summary") return el.parentNode?.localName === "details";
        const editable = el.getAttribute("contenteditable");
        return editable !== null && editable.toLowerCase() !== "false";
    }
    class SourceElement extends HTMLElement {
        get src() { return this.hasAttribute("src") ? invoke(this,"url",this.getAttribute("src"),"href") : ""; }
        set src(value) { this.setAttribute("src",value); }
    };
    // An image tells the page once when its picture has loaded or could not
    // be, for each address it is given. Those still unsettled are told when
    // the picture comes.
    const told = new WeakMap(), unsettled = new Set();
    // What has loaded is there at once for another element that shows it.
    const available = new Set(), blobData = new WeakMap();
    function settle(img) {
        const url = img.getAttribute("src");
        const blob = img.localName === "img" && !img.srcset && url ? blobs.get(url.split("#")[0]) : undefined;
        if (blob && !blobData.has(blob)) {
            blobData.set(blob,"");
            blob.bytes().then(bytes => {
                let text = "";
                for (let i=0; i<bytes.length; i+=8192) text += String.fromCharCode(...bytes.subarray(i,i+8192));
                blobData.set(blob,"data:" + (blob.type || "image/png") + ";base64," + btoa(text));
                host.settleImages();
            });
        }
        const picture = blob && blobData.get(blob);
        if (blob && picture === "") return;
        if (picture && told.get(img) !== url && invoke(img,"blobImage",url,picture)) {
            const state = invoke(img, "measure", "pictured");
            told.set(img,url);
            unsettled.delete(img);
            dispatch(img,new Event(state > 0 ? "load" : "error"));
            return;
        }
        const src = img.localName === "object" ? img.getAttribute("data") : img.localName === "embed" || img.localName === "input" ? img.getAttribute("src") : img.currentSrc;
        if (!src && unsettled.delete(img) && img.localName === "img" && img.getAttribute("src") === "")
            dispatch(img, new Event("error"));
        if (!src || told.get(img) === src) return;
        const state = invoke(img, "measure", "pictured");
        if (!state) return;
        told.set(img, src);
        unsettled.delete(img);
        if (state > 0) available.add(src);
        dispatch(img, new Event(state > 0 ? "load" : "error"));
    }
    const imageTimers = new WeakMap();
    function awaitPicture(img) {
        told.delete(img);
        unsettled.add(img);
        if (imageTimers.has(img)) clearTimeout(imageTimers.get(img));
        const delay = img.localName === "img" ? invoke(img,"imageDelay") : 0;
        imageTimers.set(img,setTimeout(() => {
            imageTimers.delete(img);
            if (delay) { invoke(img,"imageReady"); invoke(document,"frames"); }
            settle(img);
        }, delay));
    }
    host.settleImages = () => {
        for (const img of [...document.querySelectorAll("img, input[type=image][src], object[data], embed[src]"), ...unsettled]) settle(img);
    };
    // Where an element is from the start of the page, before any transforms.
    function pagePlace(el, side) {
        if (!handles.has(el)) throw TypeError("Illegal invocation");
        let at = el["offset" + side];
        for (let box = el.offsetParent; box; box = box.offsetParent) at += box["offset" + side] + (box === el.ownerDocument.body ? 0 : box["client" + side]);
        return at;
    }
    window.HTMLImageElement = class HTMLImageElement extends SourceElement {
        get srcset() { return this.getAttribute("srcset") ?? ""; }
        set srcset(value) { this.setAttribute("srcset", value); }
        get sizes() { return this.getAttribute("sizes") ?? ""; }
        set sizes(value) { this.setAttribute("sizes", value); }
        get currentSrc() {
            const src = invoke(this, "measure", "currentSrc");
            return src ? invoke(this, "url", src, "href") : "";
        }
        get x() { return pagePlace(this, "Left"); }
        get y() { return pagePlace(this, "Top"); }
        get naturalWidth() { return invoke(this,"measure","naturalWidth"); }
        get naturalHeight() { return invoke(this,"measure","naturalHeight"); }
        // Without a src there is nothing to wait for.
        get complete() { return !this.currentSrc || invoke(this, "measure", "pictured") !== 0; }
    };
    window.HTMLSourceElement = class HTMLSourceElement extends HTMLElement {};
    for (const name of ["width", "height"]) {
        for (const type of [HTMLSourceElement,HTMLImageElement]) Object.defineProperty(type.prototype, name, {
            configurable:true, enumerable:true,
            get() {
                if (type === HTMLImageElement && this.isConnected && this.getClientRects().length)
                    return Math.round(parseFloat(getComputedStyle(this)[name]) || 0);
                const value = parseInt(this.getAttribute(name), 10);
                if (value >= 0) return value;
                return type === HTMLImageElement ? (name === "width" ? this.naturalWidth : this.naturalHeight) : 0;
            },
            set(value) { this.setAttribute(name, value >>> 0); }
        });
    }
    window.Image = function Image(width, height) {
        const el = document.createElement("img");
        if (width !== undefined) el.setAttribute("width", String(width >>> 0));
        if (height !== undefined) el.setAttribute("height", String(height >>> 0));
        return el;
    };
    window.Image.prototype = HTMLImageElement.prototype;
    // include dom/canvas.js
    const blobs = new Map();
    window.objectURLs = blobs;
    // include dom/frames.js
    // include dom/media.js
    // include dom/forms.js
    class MathMLElement extends Element {}
    Object.defineProperty(MathMLElement.prototype, "style", Object.getOwnPropertyDescriptor(HTMLElement.prototype, "style"));
    window.MathMLElement = MathMLElement;
    // include dom/svg.js
    // Table collections include only direct children of their designated
    // containers. Header and footer rows bracket the body even out of order.
    const tableLists = new WeakMap();
    function tableList(owner, name, read) {
        if (!tableLists.has(owner)) tableLists.set(owner, {});
        const lists = tableLists.get(owner);
        return lists[name] ??= live(read, true);
    }
    const parts = (el, ...names) => Array.from(el.children).filter(k => k.namespaceURI === htmlSpace && names.includes(k.localName));
    const positionIn = (list, el) => list ? Array.prototype.indexOf.call(list, el) : -1;
    function insertPart(parent, list, name, index) {
        index |= 0;
        if (index < -1 || index > list.length) throw new DOMException("Invalid insertion index", "IndexSizeError");
        const part = parent.ownerDocument.createElement(name);
        const before = list[index] ?? null;
        if (parent instanceof HTMLTableElement) {
            parent = before?.parentNode ?? list[list.length-1]?.parentNode ?? parent.tBodies[parent.tBodies.length-1] ?? parent.createTBody();
        }
        return parent.insertBefore(part, before);
    }
    function deletePart(list, index) {
        index |= 0;
        if (index === -1 && !list.length) return;
        const part = list[index === -1 ? list.length-1 : index];
        if (!part) throw new DOMException("Invalid deletion index", "IndexSizeError");
        part.remove();
    }
    window.HTMLTableElement = class HTMLTableElement extends HTMLElement {
        get rows() {
            return tableList(this, "rows", () => {
                const head = [], body = [], foot = [];
                for (const child of this.children) {
                    if (child instanceof HTMLTableRowElement) body.push(child);
                    else if (child instanceof HTMLTableSectionElement) {
                        const list = child.localName === "thead" ? head : child.localName === "tfoot" ? foot : body;
                        for (const row of child.rows) list.push(row);
                    }
                }
                return head.concat(body, foot);
            });
        }
        get tBodies() { return tableList(this, "bodies", () => parts(this, "tbody")); }
        createTBody() {
            const last = this.tBodies[this.tBodies.length-1];
            return this.insertBefore(this.ownerDocument.createElement("tbody"), last?.nextSibling ?? null);
        }
        insertRow(index = -1) { return insertPart(this, this.rows, "tr", index); }
        deleteRow(index) {
            if (!arguments.length) throw TypeError("Expected an index");
            deletePart(this.rows, index);
        }
    };
    window.HTMLTableSectionElement = class HTMLTableSectionElement extends HTMLElement {
        get rows() { return tableList(this, "rows", () => parts(this, "tr")); }
        insertRow(index = -1) { return insertPart(this, this.rows, "tr", index); }
        deleteRow(index) {
            if (!arguments.length) throw TypeError("Expected an index");
            deletePart(this.rows, index);
        }
    };
    window.HTMLTableRowElement = class HTMLTableRowElement extends HTMLElement {
        get cells() { return tableList(this, "cells", () => parts(this, "td", "th")); }
        get rowIndex() {
            let table = this.parentNode;
            if (table instanceof HTMLTableSectionElement) table = table.parentNode;
            return table instanceof HTMLTableElement ? positionIn(table.rows, this) : -1;
        }
        get sectionRowIndex() { return positionIn(this.parentNode?.rows, this); }
        insertCell(index = -1) { return insertPart(this, this.cells, "td", index); }
        deleteCell(index) {
            if (!arguments.length) throw TypeError("Expected an index");
            deletePart(this.cells, index);
        }
    };
    window.HTMLTableCellElement = class HTMLTableCellElement extends HTMLElement {
        get cellIndex() { return positionIn(this.parentNode?.cells, this); }
    };
    window.HTMLLegendElement = class HTMLLegendElement extends HTMLElement {
        get align() { return this.getAttribute("align") ?? ""; }
        set align(value) { this.setAttribute("align", value); }
    };
    window.HTMLTableCaptionElement = class HTMLTableCaptionElement extends HTMLElement {};
    window.HTMLTableColElement = class HTMLTableColElement extends HTMLElement {};
    for (const [type,key,limit] of [[HTMLTableColElement,"span",1000],[HTMLTableCellElement,"colSpan",1000],[HTMLTableCellElement,"rowSpan",65534]]) {
        Object.defineProperty(type.prototype, key, {configurable:true, enumerable:true,
            get() {
                const n = parseInt(this.getAttribute(key), 10);
                return n >= 0 && (n || key === "rowSpan") ? Math.min(limit, n) : 1;
            },
            set(v) { this.setAttribute(key, v >>> 0); }
        });
    }
    for (const [key, tag, suffix] of [["caption","caption","Caption"],["tHead","thead","THead"],["tFoot","tfoot","TFoot"]]) {
        const proto = HTMLTableElement.prototype;
        Object.defineProperty(proto, key, {configurable:true, enumerable:true,
            get() { return parts(this,tag)[0] ?? null; },
            set(el) {
                if (el != null) {
                    if (!(el instanceof (key === "caption" ? HTMLTableCaptionElement : HTMLTableSectionElement))) throw TypeError("Expected a table part");
                    if (el.localName !== tag) throw new DOMException("Wrong table section", "HierarchyRequestError");
                }
                this[key]?.remove();
                if (el == null) return;
                const before = key === "caption" ? this.firstChild : key === "tHead" ?
                    Array.from(this.children).find(child => child instanceof HTMLElement && !["caption","colgroup"].includes(child.localName)) : null;
                this.insertBefore(el, before ?? null);
            }
        });
        proto["create"+suffix] = function() { return this[key] ?? (this[key] = this.ownerDocument.createElement(tag)); };
        proto["delete"+suffix] = function() { this[key]?.remove(); };
    }
    for (const key of ["border", "rules", "frame", "cellPadding", "cellSpacing", "width", "align", "bgColor"]) {
        Object.defineProperty(HTMLTableElement.prototype, key, {configurable:true, enumerable:true,
            get() { return this.getAttribute(key) ?? ""; },
            set(v) { this.setAttribute(key, v); }
        });
    }
    window.HTMLUnknownElement = class HTMLUnknownElement extends HTMLElement {};
    const elementTypes = new Map([
        ["svg", SVGSVGElement], ["rect", SVGRectElement], ["path", SVGPathElement],
        ...["circle","ellipse","line","polyline","polygon"].map(name => [name, SVGGeometryElement]),
        ...["text", "tspan", "textPath"].map(name => [name, SVGTextContentElement]),
        ["LEGEND", HTMLLegendElement], ["TABLE", HTMLTableElement], ["TR", HTMLTableRowElement], ["TD", HTMLTableCellElement], ["TH", HTMLTableCellElement],
        ["THEAD", HTMLTableSectionElement], ["TBODY", HTMLTableSectionElement], ["TFOOT", HTMLTableSectionElement],
        ["COL", HTMLTableColElement], ["COLGROUP", HTMLTableColElement], ["CAPTION", HTMLTableCaptionElement],
        ["BUTTON", HTMLButtonElement], ["TEMPLATE", HTMLTemplateElement], ["FORM", HTMLFormElement],
        ["HTML", HTMLHtmlElement], ["BODY", HTMLBodyElement], ["DIV", HTMLDivElement],
        ["A", HTMLAnchorElement], ["IFRAME", HTMLIFrameElement], ["FRAME", HTMLFrameElement], ["OBJECT", HTMLObjectElement],
        ["SCRIPT", HTMLScriptElement], ["LINK", HTMLLinkElement],
        ["SLOT", HTMLSlotElement], ["INPUT", HTMLInputElement],
        ["TEXTAREA", HTMLTextAreaElement], ["DIALOG", HTMLDialogElement],
        ["IMG", HTMLImageElement], ["SOURCE", HTMLSourceElement], ["CANVAS", HTMLCanvasElement], ["VIDEO", HTMLVideoElement],
        ["AUDIO", HTMLAudioElement], ["SELECT", HTMLSelectElement], ["OPTION", HTMLOptionElement]
    ]);
    function reflectedURL(el,name) {
        const raw = el.getAttribute(name);
        return raw === null ? "" : invoke(el,"url",raw,"href") || raw;
    }
    function reflectFields(type, fields) {
        for (const [key,kind] of Object.entries(fields)) {
            const name = key === "httpEquiv" ? "http-equiv" : key.toLowerCase();
            Object.defineProperty(type.prototype,key,{configurable:true,enumerable:true,
                get() {
                    if (kind==="url") return reflectedURL(this,name);
                    const value = this.getAttribute(name);
                    if (kind==="boolean") return value!==null;
                    if (typeof kind==="number") {
                        const n = parseInt(/^[\t\n\f\r ]*[+-]?[0-9]+/.exec(value)?.[0],10);
                        return n>=-2147483648 && n<=2147483647 ? n || 0 : kind;
                    }
                    if (Array.isArray(kind)) return kind.includes(value?.toLowerCase()) ? value.toLowerCase() : "";
                    return value ?? "";
                },
                set(value) {
                    if (kind==="boolean") this.toggleAttribute(name,!!value);
                    else this.setAttribute(name,typeof kind==="number" ? value|0 :
                        kind==="color" && value===null ? "" : String(value));
                }
            });
        }
    }
    for (const [name,tags,fields] of [
        ["Meta",["META"],{name:"string",httpEquiv:"string",content:"string",media:"string",scheme:"string"}],
        ["Paragraph",["P"],{align:"string"}],
        ["Heading",["H1","H2","H3","H4","H5","H6"],{align:"string"}],
        ["HR",["HR"],{align:"string",color:"string",size:"string",width:"string",noShade:"boolean"}],
        ["Pre",["PRE"],{width:0}], ["Quote",["BLOCKQUOTE","Q"],{cite:"url"}],
        ["OList",["OL"],{reversed:"boolean",compact:"boolean",start:1}],
        ["UList",["UL"],{compact:"boolean"}], ["DList",["DL"],{compact:"boolean"}],
        ["LI",["LI"],{value:0}], ["Data",["DATA"],{value:"string"}],
        ["Time",["TIME"],{dateTime:"string"}], ["BR",["BR"],{clear:"string"}]
    ]) {
        const id = "HTML"+name+"Element";
        const type = window[id] = class extends HTMLElement {};
        Object.defineProperty(type,"name",{value:id});
        for (const tag of tags) elementTypes.set(tag,type);
        reflectFields(type,fields);
    }
    reflectFields(HTMLDivElement,{align:"string"});
    reflectFields(HTMLBodyElement,{text:"color",link:"color",vLink:"color",aLink:"color",bgColor:"color",background:"string"});
    reflectFields(HTMLAnchorElement,{target:"string",download:"string",ping:"string",hreflang:"string",
        coords:"string",charset:"string",rev:"string",shape:"string",referrerPolicy:["no-referrer",
        "no-referrer-when-downgrade","same-origin","origin","strict-origin","origin-when-cross-origin",
        "strict-origin-when-cross-origin","unsafe-url"]});
    window.Node = Node;
    window.Element = Element;
    // These have no objects of their own, but scripts ask what a value is.
    const isNode = (value, type) => handles.has(value) && value.nodeType === type;
    for (const [name, test] of [
        ["SVGElement", value => isNode(value, 1) && value.namespaceURI === "http://www.w3.org/2000/svg"],
        ...Object.entries({Body: ["body"], Br: ["br"], Div: ["div"], Head: ["head"], Heading: ["h1", "h2", "h3", "h4", "h5", "h6"], Html: ["html"],
            LI: ["li"], Label: ["label"], Paragraph: ["p"], Picture: ["picture"], Span: ["span"],
            Title: ["title"], UList: ["ul"]}).map(([name, tags]) =>
            [`HTML${name}Element`, value => isNode(value, 1) && value instanceof HTMLElement && tags.includes(value.localName)])]) {
        if (window[name]) continue;
        window[name] = class { static [Symbol.hasInstance](value) { return test(value); } };
        Object.defineProperty(window[name], "name", {value: name});
    }
    // Attributes that scripts also read and write as properties.
    for (const [key, name = key.toLowerCase()] of [["dir"], ["lang"], ["type"], ["placeholder"], ["alt"], ["rel"], ["accessKey"],
        ["htmlFor", "for"], ["pattern"], ["min"], ["max"], ["step"], ["label"], ["role"], ["slot"]]) {
        if (key in HTMLElement.prototype) continue;
        Object.defineProperty(HTMLElement.prototype, key, {
            configurable: true,
            get() {
                const value = this.getAttribute(name) || "";
                if (key === "dir") return /^(ltr|rtl|auto)$/i.test(value) ? value.toLowerCase() : "";
                if (key !== "type" || this.localName !== "input") return value;
                return inputTypes.includes(value.toLowerCase()) ? value.toLowerCase() : "text";
            },
            set(value) { this.setAttribute(name, String(value)); }
        });
    }
    Object.defineProperty(HTMLInputElement.prototype, "switch", {
        configurable: true, enumerable: true,
        get() { return this.hasAttribute("switch"); },
        set(value) { this.toggleAttribute("switch", Boolean(value)); }
    });
    const inputTypes = ["hidden", "text", "search", "tel", "url", "email", "password", "date", "month", "week", "time",
        "datetime-local", "number", "range", "color", "checkbox", "radio", "file", "submit", "image", "reset", "button"];
    for (const key of ["required", "readOnly", "multiple", "open", "selected", "autofocus", "inert", "noValidate", "formNoValidate", "defaultChecked"]) {
        if (key in HTMLElement.prototype) continue;
        const name = key === "defaultChecked" ? "checked" : key.toLowerCase();
        Object.defineProperty(HTMLElement.prototype, key, {
            configurable: true,
            get() { return key === "defaultChecked" && call("flagged", handles.get(this), "dirty-checked", "") ?
                call("flagged", handles.get(this), "default-checked", "") : this.hasAttribute(name); },
            set(value) {
                if (key === "defaultChecked" && call("flagged", handles.get(this), "dirty-checked", "")) flag(this, "default-checked", value);
                else this.toggleAttribute(name, Boolean(value));
            }
        });
    }
    for (const [key, name, tags, supported] of [["relList", "rel", ["a", "area", "form", "link"], ["alternate", "icon", "modulepreload", "stylesheet"]],
        ["headers", "headers", ["td","th"]], ["htmlFor", "for", ["output"]], ["sandbox", "sandbox", ["iframe"], ["allow-same-origin", "allow-scripts"]], ["sizes", "sizes", ["link"]]]) {
        const plain = Object.getOwnPropertyDescriptor(HTMLElement.prototype, key);
        Object.defineProperty(HTMLElement.prototype, key, {configurable: true, enumerable: true,
            get() { return tags.includes(this.localName) && this.namespaceURI === htmlSpace ? tokenList(this, name, supported) : plain?.get.call(this); },
            set(value) { if (tags.includes(this.localName) || plain) this.setAttribute(name, String(value)); }});
    }
    Object.defineProperties(HTMLElement.prototype, {
        headingOffset: {configurable: true, get() { return Math.min(Math.max(parseInt(this.getAttribute("headingoffset"), 10) || 0, 0), 8); },
            set(value) { this.setAttribute("headingoffset", String(value >>> 0)); }},
        headingReset: {configurable: true, get() { return this.hasAttribute("headingreset"); },
            set(on) { this.toggleAttribute("headingreset", Boolean(on)); }},
    });
    // The parts of a link's address. On other elements these are plain names
    // that a script may use for its own values.
    const linked = element => element.localName === "a" || element.localName === "area";
    for (const key of ["protocol", "hostname", "host", "port", "pathname", "search", "hash", "origin"]) {
        Object.defineProperty(HTMLElement.prototype, key, {configurable: true,
            get() { return linked(this) ? invoke(this, "url", this.getAttribute("href") || "", key) : undefined; },
            set(value) {
                if (!linked(this)) {
                    Object.defineProperty(this, key, {value, writable: true, enumerable: true, configurable: true});
                    return;
                }
                if (key === "origin" || !this.hasAttribute("href")) return;
                let address;
                try { address = new URL(this.href); } catch { return; }
                address[key] = value;
                this.setAttribute("href", address.href);
            }
        });
    }
    class DocumentFragment extends Node {
        constructor() { return made(wrap(invoke(document, "fragment")), new.target); }
        get nodeName() { return "#document-fragment"; }
        getElementById(id) { return wrap(invoke(this, "byID", domID(id))); }
    }
    window.DocumentFragment = DocumentFragment;
    const roots = new Map();
    function cloneTree(node,deep,fallback,destination) {
        const [id,shadows] = invoke(node,"clone",String(!!deep));
        for (const [host,root,mode,clonable] of shadows || []) attachRoot(wrap(host),wrap(root),mode,clonable);
        const clone=wrap(id);
        // Preserve the source registry independently at each level. Only
        // importNode provides a fallback for a missing association.
        function copy(source,target,otherwise) {
            if (source instanceof Element || source instanceof ShadowRoot) {
                const registry=source.customElementRegistry;
                const selected = registry===null && otherwise!==undefined ? otherwise : registry;
                registries.set(target, destination && registryData.get(selected)?.global ? globalRegistry(destination) : selected);
                if (target instanceof ShadowRoot) Object.defineProperty(target,"serializable",{value:source.serializable});
                if (roots.has(target)) copy(roots.get(source),roots.get(target),undefined);
            }
            if (deep) {
                let next=target.firstElementChild;
                for (let child=source.firstElementChild;child && next;child=child.nextElementSibling) {
                    copy(child,next,otherwise);
                    next=next.nextElementSibling;
                }
            }
        }
        copy(node,clone,fallback);
        return clone;
    }
    function attachRoot(host, root, mode, clonable = false) {
        Object.setPrototypeOf(root, ShadowRoot.prototype);
        Object.defineProperties(root, {host:{value:host}, mode:{value:mode},clonable:{value:clonable}});
        roots.set(host, root);
        return root;
    }
    host.deliverSlots = () => {
        for (const [host,root] of Array.from(roots)) {
            const names = new Set();
            for (const node of host.childNodes) {
                if (node.nodeType === 1) names.add(node.slot);
                else if (node.nodeType === 3) names.add("");
            }
            for (const slot of root.querySelectorAll("slot")) {
                if (names.delete(slot.name))
                    Promise.resolve().then(() => dispatch(slot, new Event("slotchange", {bubbles:true})));
            }
        }
    };
    class ShadowRoot extends DocumentFragment {
        get customElementRegistry() { return registries.has(this) ? registries.get(this) : this.ownerDocument?.customElementRegistry ?? null; }
        constructor() { throw TypeError("Illegal constructor"); }
        get adoptedStyleSheets() { return adopted.get(this) || adopt(this, []); }
        set adoptedStyleSheets(value) { adopt(this, value); }
        get styleSheets() { return sheetsIn(this); }
        get activeElement() {
            return focused?.isConnected ? retarget(focused, this) : null;
        }
        elementsFromPoint(x, y) { return hits(this, arguments, true); }
        elementFromPoint(x, y) { return hits(this, arguments)[0] || null; }
        setHTMLUnsafe(html) { setUnsafe(this, html); }
    }
    // A parser opt-out belongs to the created node, even after the
    // attribute is removed or the node is moved to another tree.
    function parsedRegistry(root,registry) {
        if (registry !== undefined && registry !== window.customElements)
            for (const el of queryAll(root,"*")) registries.set(el,registry);
        for (const id of invoke(root,"deferredElements") || []) registries.set(wrap(id),null);
    }
    function declaredRoots(list) {
        for (const [host,id,mode,clonable,deferred,serializable] of list || []) {
            const root=attachRoot(wrap(host),wrap(id),mode,clonable);
            Object.defineProperty(root,"serializable",{value:!!serializable});
            if (deferred) registries.set(root,null);
            parsedRegistry(root,deferred ? null : undefined);
        }
    }
    // Unlike innerHTML, this attaches the shadow roots that the HTML declares.
    function setUnsafe(node, html) {
        node.innerHTML = html;
        declaredRoots(invoke(node instanceof HTMLTemplateElement ? node.content : node,"attachDeclared"));
        revision++;
    }
    // Ordinary HTML serialization omits shadow trees. Insert a declarative
    // template before the light children of each included host.
    function getHTML(options = {}) {
        const requested = new Set(options.shadowRoots);
        const include = root => requested.has(root) || options.serializableShadowRoots && root.serializable;
        if (!requested.size && !options.serializableShadowRoots) return this.innerHTML;
        function contents(parent) {
            let html = "";
            for (const child of parent.childNodes) {
                if (child.nodeType === 3) html += child.data.replaceAll("&","&amp;").replaceAll("<","&lt;").replaceAll(">","&gt;");
                else if (child.nodeType === 8) html += "<!--" + child.data + "-->";
                else if (child instanceof Element) {
                    const outer = child.outerHTML, inner = child.innerHTML;
                    const end = outer.lastIndexOf("</");
                    if (end < 0 || /^(script|style|textarea|title|template)$/.test(child.localName)) html += outer;
                    else html += outer.slice(0,end-inner.length) + shadow(child) + contents(child) + outer.slice(end);
                }
            }
            return html;
        }
        function shadow(host) {
            const root = roots.get(host);
            if (!root || !include(root)) return "";
            let text = '<template shadowrootmode="' + root.mode + '"';
            if (root.delegatesFocus) text += ' shadowrootdelegatesfocus=""';
            if (root.serializable) text += ' shadowrootserializable=""';
            if (root.clonable) text += ' shadowrootclonable=""';
            const registry = root.customElementRegistry;
            if (registry ? !registryData.get(registry)?.global : host.customElementRegistry)
                text += ' shadowrootcustomelementregistry=""';
            return text + ">" + contents(root) + "</template>";
        }
        return shadow(this) + contents(this);
    }
    Element.prototype.getHTML = ShadowRoot.prototype.getHTML = getHTML;
    window.ShadowRoot = ShadowRoot;
    declaredRoots(call("declared",1,"",""));
    // What a tree sees of an element inside a shadow tree is its host.
    function retarget(el, root) {
        for (let at; el && (at = el.getRootNode()) !== root; ) el = at instanceof ShadowRoot ? at.host : null;
        return el;
    }
    function hits(root, args, all = false, caretRoots) {
        if (!handles.has(root)) throw TypeError("Illegal invocation");
        const [x, y] = Array.from(args, Number);
        if (args.length < 2 || !Number.isFinite(x) || !Number.isFinite(y)) throw TypeError("Expected two finite numbers");
        const doc = root.ownerDocument ?? root;
        if (doc !== window.document && !doc.defaultView) return caretRoots ? null : [];
        const [text, ...ids] = call("hit", handles.get(doc), `${x},${y}`, "");
        if (caretRoots) {
            let node = wrap(ids[0]);
            for (let at; node && (at = node.getRootNode()) instanceof ShadowRoot && !caretRoots.includes(at); )
                node = at.host;
            return node;
        }
        // What is on top by its text alone is listed where its box is.
        if (all && text && ids.lastIndexOf(ids[0]) > 0) ids.shift();
        let elements = ids.map(id => wrap(id));
        if (elements.length && activeTransitions.size) elements = transitionHits(doc,elements,x,y);
        return elements.map(el => retarget(el, root)).filter((el, i, list) => el && el !== list[i - 1]);
    }
    // include dom/sheets.js
    // Styles name their properties with the indexes that for-in lists.
    window.CSSStyleDeclaration = StoredStyle;
    window.CSSStyleProperties = CSSStyleProperties;
    for (const type of ["@position-try", "@page", "@font-face"].map(descriptorType)) window[type.name] = type;
    for (const type of [CSSRuleList, StyleSheetList, MediaList, StyleSheet, CSSStyleSheet, CSSRule, CSSGroupingRule, CSSConditionRule, CSSStyleRule,
        CSSNestedDeclarations, CSSLayerStatementRule, CSSFontFeatureValuesMap, HTMLStyleElement, ...Object.values(ruleClasses)]) {
        Object.defineProperty(window,type.name,{value:type, writable:true, configurable:true, enumerable:false});
        if (!type.name.startsWith("HTML")) Object.defineProperty(type.prototype, Symbol.toStringTag, {value: type.name, configurable: true});
    }
    elementTypes.set("STYLE", HTMLStyleElement);
    function assigned(node) {
        const root = roots.get(node.parentNode);
        if (!root || (node.nodeType !== 1 && node.nodeType !== 3)) return null;
        const name = node.nodeType === 1 ? node.slot : "";
        return queryAll(root, "slot").find(slot => (slot.getAttribute("name") || "") === name) || null;
    }
    for (const key of ["clientWidth","clientHeight","clientTop","clientLeft",
                       "offsetWidth","offsetHeight","offsetTop","offsetLeft",
                       "scrollHeight","scrollWidth"]) {
        Object.defineProperty(key.startsWith("offset") ? HTMLElement.prototype : Element.prototype, key, Object.getOwnPropertyDescriptor({
            get [key]() {
                if (this.localName === "html" && (key === "clientWidth" || key === "clientHeight") &&
                    this.ownerDocument.compatMode === "BackCompat" && this === this.ownerDocument.documentElement)
                    return invoke(this, "measure", key === "clientWidth" ? "offsetWidth" : "offsetHeight");
                if (this.localName === "body" && /^(client|scroll)(Width|Height)$/.test(key) &&
                    this === this.ownerDocument.scrollingElement) return invoke(this.ownerDocument.documentElement,"measure",key);
                return invoke(this, "measure", key);
            }
        }, key));
    }
    window.HTMLElement = HTMLElement;
    const location = document.location;

    // Session history stays in the worker. Only auxiliary windows and frames load entries.
    window.PageRevealEvent = class PageRevealEvent extends Event {
        constructor(type, init = {}) {
            super(type,init);
            Object.defineProperty(this,"viewTransition",{value:init?.viewTransition ?? null});
        }
    };
    window.PageSwapEvent = class PageSwapEvent extends Event {
        constructor(type, init = {}) {
            super(type,init);
            Object.defineProperties(this,{
                viewTransition:{value:init?.viewTransition ?? null},
                activation:{value:init?.activation ?? null}
            });
        }
    };
    window.PageTransitionEvent = class PageTransitionEvent extends Event {
        constructor(type,init={}) { super(type,init); this.persisted=Boolean(init.persisted); }
    };
    window.PopStateEvent = class PopStateEvent extends Event {
        constructor(type, init = {}) { super(type, init); this.state = init.state ?? null; }
    };
    window.HashChangeEvent = class HashChangeEvent extends Event {
        constructor(type, init = {}) {
            super(type, init);
            this.oldURL = String(init.oldURL ?? "");
            this.newURL = String(init.newURL ?? "");
        }
    };
    // include dom/history.js
    // What is hidden until it is found is shown once a fragment leads to it.
    function uncover(node) {
        for (let el = node.nodeType === 1 ? node : node.parentElement; el; el = el.parentElement) {
            if (el.getAttribute("hidden")?.toLowerCase() !== "until-found") continue;
            dispatch(el, new Event("beforematch", {bubbles:true}), true);
            el.removeAttribute("hidden");
        }
    }
    function* texts(node) {
        for (let child = node.firstChild; child; child = child.nextSibling) {
            if (child.nodeType === 3) yield child;
            else yield* texts(child);
        }
    }
    host.textDirectives = textDirectives;
    const phrasing = "a,abbr,b,bdi,bdo,cite,code,data,del,dfn,em,font,i,ins,kbd,label,mark,q,s,samp,small,span,strong,sub,sup,time,tt,u,var";
    // quotation matches whole words in any case, with any space between them.
    function quotation(text) {
        const word = "(?![\\p{sc=Han}\\p{sc=Hiragana}\\p{sc=Katakana}\\p{sc=Thai}])[\\p{L}\\p{N}_]";
        const begins = new RegExp("^" + word, "u").test(text), ends = new RegExp(word + "$", "u").test(text);
        const source = text.replace(/[\\^$.*+?()[\]{}|\/]/g, "\\$&").replace(/\s+/g, "\\s+");
        return new RegExp((begins ? `(?<!${word})` : "") + source + (ends ? `(?!${word})` : ""), "giu");
    }
    // textDirectives finds the text that the directive of a fragment quotes.
    function textDirectives(doc, directives) {
        const found = [];
        if (!doc.body) return found;
        // The text of each block, as the nodes it is in.
        const runs = [];
        let block;
        for (const node of texts(doc.body)) {
            const parent = node.parentElement;
            if (!parent || parent.closest('script,style,template,[hidden]:not([hidden="until-found" i])')) continue;
            const holder = parent.closest(`:not(${phrasing})`);
            if (holder !== block || !runs.length) runs.push({text: "", nodes: []});
            block = holder;
            const run = runs.at(-1);
            run.nodes.push([node, run.text.length]);
            run.text += node.data;
        }
        const place = (run, at, last) => {
            const [node, from] = run.nodes.findLast(([, from]) => last ? from < at : from <= at);
            return [node, at - from];
        };
        for (const directive of directives.split("&")) {
            if (!directive.startsWith("text=")) continue;
            const terms = directive.slice(5).split(",");
            if (terms.length > 2 || terms.includes("") || terms[0].endsWith("-") || terms[1]?.startsWith("-")) continue;
            let start, end;
            try { [start, end] = terms.map(term => quotation(decodeURIComponent(term))); }
            catch { continue; }
            let first, from;
            for (const run of runs) {
                let match;
                if (!first) {
                    start.lastIndex = 0;
                    if (!(match = start.exec(run.text))) continue;
                    [first, from] = place(run, match.index);
                    if (end) end.lastIndex = start.lastIndex;
                } else end.lastIndex = 0;
                if (end && !(match = end.exec(run.text))) continue;
                const [last, to] = place(run, match.index + match[0].length, true);
                found.push({first, from, last, to});
                break;
            }
        }
        return found;
    }
    // What a document that is not the page's was made as.
    const documentInfo = new WeakMap(), implementations = new WeakMap();
    let foreignDocuments = false;
    const isXML = doc => documentInfo.get(doc)?.type !== undefined && documentInfo.get(doc).type !== "text/html";
    function newDocument(text, kind, type, url = "about:blank") {
        const doc = initDocument(wrap(invoke(document, "document", text, kind)), null);
        documentInfo.set(doc, {type, url});
        if (type !== "text/html") foreignDocuments = true;
        return doc;
    }
    class DOMImplementation {
        constructor() { illegal(); }
        hasFeature() { return true; }
        createDocumentType(name, publicId, systemId) {
            if (arguments.length < 3) throw TypeError("Expected a name and two identifiers");
            name = String(name);
            if (/[\0\t\n\f\r >]/.test(name)) throw nameError(name);
            return owned(wrap(invoke(document, "newDoctype", name, `${publicId}\0${systemId}`)), implementations.get(this));
        }
        createDocument(space, name, doctype = null) {
            if (arguments.length < 2) throw TypeError("Expected a namespace and a name");
            if (doctype !== null && !(doctype instanceof DocumentType)) throw TypeError("Expected a document type");
            const doc = newDocument("", "empty", space === htmlSpace ? "application/xhtml+xml" : space === svgSpace ? "image/svg+xml" : "application/xml");
            Object.setPrototypeOf(doc, XMLDocument.prototype);
            const root = name === null || name === "" ? null : doc.createElementNS(space, name);
            if (doctype) doc.appendChild(doctype);
            if (root) doc.appendChild(root);
            return doc;
        }
        createHTMLDocument(title) {
            const doc = newDocument("<!doctype html>", "", "text/html");
            if (title !== undefined) {
                const el = doc.createElement("title");
                el.textContent = String(title);
                doc.head.append(el);
            }
            return doc;
        }
    }
    window.DOMImplementation = DOMImplementation;
    // The events that createEvent makes, by the older names too.
    const eventAliases = {events: "Event", htmlevents: "Event", svgevents: "Event", uievents: "UIEvent", mouseevents: "MouseEvent"};
    for (const name of ["BeforeUnloadEvent", "CompositionEvent", "CustomEvent", "DeviceMotionEvent", "DeviceOrientationEvent", "DragEvent", "Event",
        "FocusEvent", "HashChangeEvent", "KeyboardEvent", "MessageEvent", "MouseEvent", "StorageEvent", "TextEvent", "UIEvent"]) eventAliases[name.toLowerCase()] = name;
    // Each write parses a complete fragment. Keep one insertion point per
    // executing classic script so successive writes retain source order.
    const writePoints = new WeakMap(), documentStreams = new WeakMap();
    class Document extends Node {
        static parseHTMLUnsafe(html) {
            if (!arguments.length) throw TypeError("Expected HTML");
            const doc = newDocument(trusted(html, "HTML", "Document parseHTMLUnsafe"),"inert","text/html");
            documentInfo.get(doc).quirks = !doc.doctype || doc.doctype.name.toLowerCase()!=="html";
            declaredRoots(invoke(doc,"attachDeclared"));
            return doc;
        }
        get customElementRegistry() { return registries.has(this) ? registries.get(this) : this === document ? window.customElements : null; }
        constructor() { return Object.setPrototypeOf(newDocument("", "empty", "application/xml"), new.target.prototype); }
        get nodeName() { return "#document"; }
        get textContent() { return null; }
        set textContent(value) {}
        get implementation() {
            if (!implementations.has(this)) {
                const implementation = Object.create(DOMImplementation.prototype);
                implementations.set(this, implementation);
                implementations.set(implementation, this);
            }
            return implementations.get(this);
        }
        get doctype() {
            for (let n = this.firstChild; n; n = n.nextSibling) if (n.nodeType === 10) return n;
            return null;
        }
        get documentElement() { return wrap(invoke(this, "rootElement")); }
        get scrollingElement() {
            if (!handles.has(this)) throw TypeError("Illegal invocation");
            const root = this.documentElement;
            if (this === window.document ? !bodyScrollSource : this.compatMode !== "BackCompat") return root;
            const body = this.body;
            if (!root || !body || body.localName !== "body") return null;
            return !hasNoScrollBox(root) && !hasNoScrollBox(body) ? null : body;
        }
        get head() { return rootPart(this, "head"); }
        get body() {
            // During a parser script in the head, the body is still to come.
            if (popup && this.currentScript?.parentNode === this.head) return null;
            return rootPart(this, "body") || rootPart(this, "frameset");
        }
        set body(el) {
            if (!(el instanceof HTMLElement) || !["body", "frameset"].includes(el.localName)) throw el instanceof HTMLElement || el == null ?
                new DOMException("Expected a body element", "HierarchyRequestError") : TypeError("Expected an element");
            const old = this.body;
            if (old === el) return;
            if (old) old.parentNode.replaceChild(el, old);
            else if (this.documentElement) this.documentElement.appendChild(el);
            else throw new DOMException("The document has no root element", "HierarchyRequestError");
        }
        getElementById(id) { return wrap(invoke(this, "byID", domID(id))); }
        createElement(name, options = {}) {
            if (!arguments.length) throw TypeError("Expected a name");
            name = String(name);
            if (!elementName(name)) throw nameError(name);
            const type = documentInfo.get(this)?.type ?? "text/html";
            if (type === "text/html") name = name.replace(/[A-Z]+/g, c => c.toLowerCase());
            const el = owned(wrap(invoke(this, "element", name, type === "text/html" || type === "application/xhtml+xml" ? htmlSpace : "none")), this);
            registries.set(el, registryFor(this, options));
            return el.namespaceURI === htmlSpace ? upgrade(el) : el;
        }
        createElementNS(space, name, options = {}) {
            if (arguments.length < 2) throw TypeError("Expected a namespace and a name");
            const [uri, prefix, local] = splitName(space, name, elementName);
            const el = owned(wrap(invoke(this, "element", local, uri ?? "none")), this);
            registries.set(el, registryFor(this, options));
            if (prefix) invoke(el, "prefix", prefix);
            return uri === htmlSpace ? upgrade(el) : el;
        }
        createAttribute(name) {
            if (!arguments.length) throw TypeError("Expected a name");
            name = String(name);
            if (!attributeName(name)) throw nameError(name);
            if (!isXML(this)) name = name.replace(/[A-Z]+/g, c => c.toLowerCase());
            return newAttribute({name, local: name, space: null, prefix: null, el: null, value: ""}, this);
        }
        createAttributeNS(space, name) {
            if (arguments.length < 2) throw TypeError("Expected a namespace and a name");
            const [uri, prefix, local] = splitName(space, name, attributeName);
            return newAttribute({name: String(name), local, space: uri, prefix, el: null, value: ""}, this);
        }
        createDocumentFragment() { return owned(new DocumentFragment(), this); }
        createTextNode(text) {
            if (!arguments.length) throw TypeError("Expected text");
            return owned(wrap(invoke(this, "text", String(text))), this);
        }
        createComment(text) {
            if (!arguments.length) throw TypeError("Expected text");
            return owned(wrap(invoke(this, "comment", String(text))), this);
        }
        createCDATASection(text) {
            if (!isXML(this)) throw new DOMException("An HTML document has no CDATA sections", "NotSupportedError");
            if (String(text).includes("]]>")) throw new DOMException("The text would end the section", "InvalidCharacterError");
            return owned(wrap(invoke(this, "cdata", String(text))), this);
        }
        createProcessingInstruction(target, text) {
            if (arguments.length < 2) throw TypeError("Expected a target and text");
            target = String(target);
            if (!/^[:A-Z_a-z\u00c0-\u00d6\u00d8-\u00f6\u00f8-\u02ff\u0370-\u037d\u037f-\u1fff\u200c\u200d\u2070-\u218f\u2c00-\u2fef\u3001-\udfff\uf900-\ufdcf\ufdf0-\ufffd][-.0-9:A-Z_a-z\u00b7\u00c0-\u00d6\u00d8-\u00f6\u00f8-\u037d\u037f-\u1fff\u200c\u200d\u203f\u2040\u2070-\u218f\u2c00-\u2fef\u3001-\udfff\uf900-\ufdcf\ufdf0-\ufffd]*$/.test(target)) throw nameError(target);
            if (String(text).includes("?>")) throw new DOMException("The text would end the instruction", "InvalidCharacterError");
            return owned(wrap(invoke(this, "instruction", String(text), target)), this);
        }
        importNode(node, options = false) {
            if (!(node instanceof Node)) throw TypeError("Expected a node");
            if (node.nodeType === 9 || node instanceof ShadowRoot) throw new DOMException("The node cannot be copied", "NotSupportedError");
            if (node instanceof Attr) return this.adoptNode(node.cloneNode());
            const deep = typeof options === "object" && options ? !options.selfOnly : Boolean(options);
            if (options?.customElementRegistry === null) throw TypeError("Expected a registry");
            return upgradeTree(owned(cloneTree(node,deep,registryFor(this,options),this), this));
        }
        adoptNode(node) {
            if (!(node instanceof Node)) throw TypeError("Expected a node");
            if (node.nodeType === 9) throw new DOMException("A document cannot be adopted", "NotSupportedError");
            if (node instanceof ShadowRoot) throw new DOMException("A shadow root cannot be adopted", "HierarchyRequestError");
            if (node instanceof Attr) {
                node.ownerElement?.removeAttributeNode(node);
                attributeState.get(node).doc = this;
                return node;
            }
            if (node instanceof Element && this!==node.ownerDocument) adoptRegistry(node,this);
            node.remove();
            return owned(node, this);
        }
        // A copy keeps what the document was made as.
        cloneNode(deep = false) {
            const doc = initDocument(cloneTree(this,deep), null);
            documentInfo.set(doc, {type: this.contentType, url: this.URL});
            return Object.setPrototypeOf(doc, isXML(this) ? Object.getPrototypeOf(this) : Document.prototype);
        }
        open(...args) {
            if (args.length >= 3) return window.open(...args);
            if (isXML(this)) throw new DOMException("Not an HTML document","InvalidStateError");
            if (this.currentScript) return this;
            while (this.firstChild) this.removeChild(this.firstChild);
            documentStreams.set(this,[]);
            return this;
        }
        close() {
            const chunks = documentStreams.get(this);
            if (!chunks) return;
            documentStreams.delete(this);
            // Parse the complete stream so tokens split across writes survive.
            const parsed = newDocument(chunks.join(""), "inert", "text/html", document.URL);
            // A script can supply the root while the parser is still open.
            if (this.documentElement) {
                if (parsed.doctype && !this.doctype) this.insertBefore(parsed.doctype,this.documentElement);
                while (parsed.body?.firstChild) this.documentElement.appendChild(parsed.body.firstChild);
            } else while (parsed.firstChild) this.appendChild(parsed.firstChild);
            declaredRoots(invoke(this,"attachDeclared"));
            parsedRegistry(this,this.customElementRegistry);
            upgradeTree(this);
            // Those of a frame run in its own window.
            if (this !== window.document) for (const script of this.querySelectorAll("script")) invoke(script,"written");
            dispatch(this,new Event("DOMContentLoaded",{bubbles:true}),true);
            if (this.defaultView) dispatch(this.defaultView,new Event("load"),true);
        }
        writeln(...parts) { this.write(...parts, wrapTrusted("HTML", "\n")); }
        write(...parts) {
            const markup = trustedMarkup(parts);
            const stream = documentStreams.get(this);
            if (stream) {
                stream.push(markup);
                return;
            }
            const script = this.currentScript;
            if (!script?.parentElement) return;
            if (!writePoints.has(script)) writePoints.set(script, script.nextSibling);
            const parent = script.parentElement, before = writePoints.get(script);
            const holder = this.createElement(parent.localName);
            holder.innerHTML = requireTrusted ? wrapTrusted("HTML", markup) : markup;
            const scripts = holder.querySelectorAll("script");
            if (popup && parent === this.head) for (const link of holder.querySelectorAll('link[rel~="stylesheet"]')) {
                const done = () => {
                    renderBlockers.delete(link);
                    if (!renderBlockers.size) scheduleFrame();
                };
                renderBlockers.add(link);
                link.addEventListener("load",done,{once:true});
                link.addEventListener("error",done,{once:true});
            }
            while (holder.firstChild) parent.insertBefore(holder.firstChild, before?.parentNode === parent ? before : null);
            for (const node of scripts) invoke(node, "written");
        }
        createEvent(name) {
            const type = window[eventAliases[String(name).toLowerCase()]];
            if (!type) throw new DOMException("Unsupported event interface", "NotSupportedError");
            const event = new type("");
            eventState.get(event).uninitialized = true;
            return event;
        }
        get cookie() { return invoke(this, "cookie"); }
        set cookie(value) { invoke(this, "setCookie", String(value)); }
        get referrer() { return ""; }
        get title() { return (this.querySelector("title")?.textContent ?? "").trim().replace(/\s+/g, " "); }
        set title(value) {
            let el = this.querySelector("title");
            if (!el) {
                if (!this.head) return;
                el = this.head.appendChild(this.createElement("title"));
            }
            el.textContent = String(value);
        }
        get URL() { return this === window.document ? window.location.href : documentInfo.get(this)?.url ?? "about:blank"; }
        get documentURI() { return this.URL; }
        // Documents in this realm share one origin. Legacy assignments cannot relax it.
        get domain() { return messageOrigin === "null" ? "" : originHostname; }
        set domain(value) {}
        get baseURI() {
            const href = this.querySelector("base[href]")?.getAttribute("href");
            try { return new URL(href ?? "", this.URL).href; } catch { return this.URL; }
        }
        get characterSet() { return "UTF-8"; }
        get charset() { return this.characterSet; }
        get inputEncoding() { return this.characterSet; }
        get contentType() { return documentInfo.get(this)?.type ?? "text/html"; }
        get hidden() { return pageHidden; }
        get visibilityState() { return pageHidden ? "hidden" : "visible"; }
        hasFocus() { return this === window.document; }
        getElementsByName(name) {
            name = String(name);
            return live(() => queryAll(this, "[name]").filter(el => el.namespaceURI === htmlSpace && el.getAttribute("name") === name));
        }
        get defaultView() {
            if (this !== window.document) return null;
            if (!popup) return window;
            return popup.view === window && !popup.closed ? popup.proxy : null;
        }
        elementsFromPoint(x, y) { return hits(this, arguments, true); }
        elementFromPoint(x, y) { return hits(this, arguments)[0] || null; }
        get compatMode() { return documentInfo.get(this)?.quirks ? "BackCompat" : "CSS1Compat"; }
        get activeElement() {
            const own = focused?.isConnected ? focused.ownerDocument : null;
            if (own === this) return retarget(focused, this);
            // What has the focus in a frame gives it to the frame here.
            if (own && this === window.document) return own.defaultView?.frameElement ?? this.body;
            return this.defaultView ? this.body : null;
        }
        get adoptedStyleSheets() { return adopted.get(this) || adopt(this, []); }
        set adoptedStyleSheets(value) { adopt(this, value); }
        get styleSheets() { return sheetsIn(this); }
        get currentScript() {
            const script = wrap(call("script", 1, "", "")) || null, doc = script?.getRootNode({composed: true});
            if (this === window.document) return doc instanceof Document && doc !== this ? null : script;
            return doc === this ? script : null;
        }
        get fullscreenElement() { return fullscreen; }
        get fullscreenEnabled() { return true; }
        async exitFullscreen() {
            if (!fullscreen) throw TypeError("Nothing is fullscreen");
            setFullscreen(null);
        }
        get dir() { return this.documentElement?.dir || ""; }
        set dir(value) { if (this.documentElement) this.documentElement.dir = value; }
    }
    window.Document = Document;
    for (const [key,field] of Object.entries({fgColor:"text",linkColor:"link",vlinkColor:"vLink",alinkColor:"aLink",bgColor:"bgColor"})) {
        Object.defineProperty(Document.prototype,key,{configurable:true,enumerable:true,
            get() { return this.body?.[field] ?? ""; },
            set(value) { if (this.body) this.body[field] = value; }
        });
    }
    for (const [key, selector] of [["images","img"],["embeds","embed"],["plugins","embed"],["links","a[href], area[href]"],["forms","form"],["scripts","script"],["anchors","a[name]"]]) {
        const known = new WeakMap();
        Object.defineProperty(Document.prototype, key, {configurable: true, enumerable: true, get() {
            if (!known.has(this)) known.set(this, live(() => queryAll(this, selector), true));
            return known.get(this);
        }});
    }
    class XMLDocument extends Document {
        constructor() { illegal(); }
    }
    window.XMLDocument = XMLDocument;
    for (const type of [Document, XMLDocument, DocumentFragment, DOMImplementation])
        Object.defineProperty(type.prototype, Symbol.toStringTag, {value: type.name, configurable: true});
    function rootPart(doc, name) {
        const root = doc.documentElement;
        if (root?.localName !== "html") return null;
        for (let n = root.firstChild; n; n = n.nextSibling) if (n.nodeType === 1 && n.localName === name) return n;
        return null;
    }
    window.DOMParser = class DOMParser {
        parseFromString(text, type) {
            type = String(type);
            if (!["text/html", "text/xml", "application/xml", "application/xhtml+xml", "image/svg+xml"].includes(type)) throw TypeError("Expected a type of document");
            return newDocument(trusted(text, "HTML", "DOMParser parseFromString"), type === "text/html" ? "inert" : "xml", type, document.URL);
        }
    };
    window.XMLSerializer = class XMLSerializer {
        serializeToString(node) {
            if (!handles.has(node)) throw TypeError("Expected a node");
            return invoke(node, "xml");
        }
    };
    function initDocument(doc, location) {
        doc.location = location;
        for (const [name, side] of [["scrollX", "left"], ["pageXOffset", "left"], ["scrollY", "top"], ["pageYOffset", "top"]])
            replaceable(name, () => { const page = document.documentElement; return page ? scrolledTo(page)[side] : 0; });
        for (const name of ["innerWidth", "innerHeight", "outerWidth", "outerHeight", "screenX", "screenY", "screenLeft", "screenTop", "devicePixelRatio", "screen"]) {
            windowSize[name] = window[name];
            replaceable(name, () => windowSize[name]);
        }
        const viewport = visualViewport(window, doc);
        replaceable("visualViewport", () => viewport);
        window.scrollTo = function scrollTo(...args) { scrollPage(document, args); };
        window.scroll = function scroll(...args) { scrollPage(document, args); };
        window.scrollBy = function scrollBy(...args) { scrollPage(document, args, true); };
        // Only a window that a script opened can be moved or sized by one.
        Object.assign(window, {
            moveTo(x, y) { ofWindow(this); needs(arguments, 2); }, moveBy(x, y) { ofWindow(this); needs(arguments, 2); },
            resizeTo(width, height) { ofWindow(this); needs(arguments, 2); }, resizeBy(x, y) { ofWindow(this); needs(arguments, 2); },
        });
        return doc;
    }
    for (const proto of [Element.prototype, DocumentFragment.prototype, Document.prototype]) {
        Object.defineProperty(proto, "moveBefore", {configurable:true, enumerable:true, writable:true,
            value(node, ref) {
                if (arguments.length < 2 || !(node instanceof Node) || ref != null && !(ref instanceof Node))
                    throw TypeError("Expected a node and a reference child");
                // A detached subtree can move children within itself too.
                if (!(node instanceof Element || node instanceof CharacterData) ||
                    this.getRootNode({composed:true}) !== node.getRootNode({composed:true}))
                    throw new DOMException("Nodes must share a root", "HierarchyRequestError");
                invoke(document, "keep", "true");
                keeping = true;
                try { insertNode(this, node, ref === node && node.parentNode === this ? node.nextSibling : ref); }
                finally { keeping = false; invoke(document, "keep", ""); }
            }
        });
    }
    for (const proto of [window, Document.prototype, HTMLElement.prototype]) {
        for (const type of elementEvents) installHandler(proto, type);
    }
    for (const type of windowEvents) installHandler(window, type);
    installHandler(AbortSignal.prototype, "abort");
    installHandler(MediaQueryList.prototype, "change");
    for (const type of ["resize", "scroll", "scrollend"]) installHandler(VisualViewport.prototype, type);
    if (window.installXHR) {
        window.installXHR();
        delete window.installXHR;
        installHandler(XMLHttpRequest.prototype, "readystatechange");
        for (const type of ["loadstart","load","loadend","error","abort","progress","timeout"])
            installHandler(XMLHttpRequestEventTarget.prototype, type);
    }
    window.document = initDocument(wrap(1), location);
    if (document.doctype && invoke(document.doctype,"xmlDoctype")) {
        documentInfo.set(document, {type:"application/xhtml+xml", url:location.href});
        foreignDocuments = true;
        Object.setPrototypeOf(document, XMLDocument.prototype);
    }
    const bodyScrollSource = document.doctype && invoke(document.doctype,"implicitDoctype");
    // A document that is not framed is its own parent and top.
    window.parent = window.top = window;
    window.opener = popup?.opener ?? null;
    if (popup) {
        popup.view = window;
        popup.release = persist => {
            scheduled = false;
            if (!persist) for (const channel of localChannels) channel.close();
            releaseDocument(persist ? "freeze" : "close");
        };
        window.close = popup.close;
        Object.defineProperty(window,"closed",{get:()=>popup.closed});
        window.resizeTo = (width,height) => {
            if (popup.view !== window || popup.closed) return;
            popup.width = windowSize.outerWidth = windowSize.innerWidth = Math.max(1,width|0);
            popup.height = windowSize.outerHeight = windowSize.innerHeight = Math.max(1,height|0);
        };
    }
    const startAt = installNavigation(window,document,location,popupEntry);
    startAt();
    // Named access: an element with an id is a property of the window,
    // unless something else already has the name.
    // The windows of its frames are too, by their order and their names.
    const frameWindow = key => {
        if (typeof key !== "string" || !key) return null;
        const list = invoke(document, "windowFrames").map(wrap);
        if (!list.length) return null;
        const el = /^\d+$/.test(key) ? list[key] : list.find(el => el.getAttribute("name") === key);
        return el?.contentWindow ?? null;
    };
    window.frames = window;
    Object.defineProperty(window, "length", {configurable:true, enumerable:true, get: () => invoke(document, "windowFrames").length, set(value) {
        Object.defineProperty(window, "length", {configurable:true, enumerable:true, writable:true, value});
    }});
    const byID = key => typeof key === "string" && key ? document.getElementById(key) : null;
    class Window extends EventTarget {
        constructor() { throw TypeError("Illegal constructor"); }
    }
    Object.defineProperty(Window.prototype, Symbol.toStringTag, {value: "Window", configurable: true});
    Object.defineProperty(window, "Window", {value: Window, writable: true, configurable: true});
    Object.setPrototypeOf(window, new Proxy(Object.create(Window.prototype), {
        has: (target, key) => key in target || !!frameWindow(key) || !!byID(key),
        get: (target, key, receiver) => key in target ? Reflect.get(target, key, receiver) : frameWindow(key) ?? byID(key) ?? undefined,
    }));
    const leaveTraversal = installTraversal(n => handles.has(n), n => handles.get(n));
    function beforeRemove(node, contents) {
        if (leaving && !keeping && (contents || node.parentNode)) leaving(node, contents);
        leaveTraversal(node, contents);
        for (const el of closeWatchers) {
            if ((!contents || node !== el) && node.contains(el)) {
                closeWatchers.delete(el);
                popovers.delete(el);
                dialogFocus.delete(el);
            }
        }
        if (!liveRanges.size || contents && node instanceof CharacterData) return;
        const id = handles.get(node), parent = contents ? node : node.parentNode;
        if (!parent) return;
        const at = contents ? 0 : invoke(node, "index");
        moveBoundaries(b => {
            if (contents ? b.node === node : b.node === parent) b.offset = contents ? 0 : b.offset - (b.offset > at);
            else if (handles.has(b.node) && call("contains", id, handles.get(b.node), "")) Object.assign(b, {node: parent, offset: at});
        });
    }
    // The boundaries of the ranges that scripts still hold.
    const liveRanges = new Set();
    function moveBoundaries(move) {
        for (const ref of liveRanges) {
            const range = ref.deref();
            if (range) {
                move(range.start);
                move(range.end);
            } else liveRanges.delete(ref);
        }
    }
    const insertable = (parent, node, next) => handles.has(node) && handles.has(parent) ?
        invoke(parent, "insertable", handles.get(node), next ? handles.get(next) : 0) : "HierarchyRequestError";
    window.installIDBHandler = installHandler;
    let frameRegistry;
    window.domRanges = {dispatch,hits, framesOpen, setRegistryFactory: fn => frameRegistry=fn, invoke, insertable, rectList, id: node => handles.get(node), watchRange: range => liveRanges.add(new WeakRef(range))};
    let hasDefinitions = false;

    // A registry visits documents in their original association order.
    // Do not retain documents after their frame goes away.
    function associate(registry,doc) {
        const data=registryData.get(registry);
        if (!data || !doc || data.seen.has(doc)) return;
        data.seen.add(doc);
        data.documents.push(new WeakRef(doc));
    }
    function globalRegistry(doc) {
        const registry = doc.customElementRegistry;
        return registryData.get(registry)?.global ? registry : null;
    }
    function adoptRegistry(node,doc) {
        if (node instanceof ShadowRoot && adopted.has(node) && sheetDocument(node) !== sheetDocument(doc))
            adopt(node,[]);
        for (const el of [node,...queryAll(node,"*")]) {
            const registry=el.customElementRegistry;
            if (roots.has(el)) adoptRegistry(roots.get(el),doc);
            associate(registry,doc);
            if (registryData.get(registry)?.global) registries.set(el,globalRegistry(doc));
            else if (registry===null) registries.set(el,doc.customElementRegistry);
        }
    }
    function registryFor(node, options) {
        const registry = options?.customElementRegistry;
        if (registry === undefined) return node.customElementRegistry;
        if (registry !== null && !registryData.has(registry)) throw TypeError("Expected a custom element registry");
        if (registryData.get(registry)?.global && registry !== node.customElementRegistry)
            throw new DOMException("Global registry belongs to another document", "NotSupportedError");
        associate(registry,node);
        return registry;
    }
    const upgraded = new WeakSet(), connected = new WeakSet(), failed = new WeakSet();
    function upgrade(node) {
        if (upgraded.has(node) || node.namespaceURI !== htmlSpace) return node;
        const ctor = node.customElementRegistry?.get(node.localName);
        if (!ctor) return node;
        upgraded.add(node);
        flag(node, "defined", true);
        Object.setPrototypeOf(node, ctor.prototype);
        const previous = upgrading, outer=constructing;
        upgrading = node;
        constructing=ctor;
        try {
            if (new ctor()!==node) throw TypeError("Custom constructor returned a different element");
        } catch(error) {
            failed.add(node);
            flag(node,"defined",false);
            reportListenerError(error);
            return node;
        } finally {
            upgrading = previous;
            constructing=outer;
        }
        if (node.attributeChangedCallback && ctor.observedAttributes) {
            for (const [, name, space, , value] of attributeRows(node)) if (ctor.observedAttributes.includes(name))
                node.attributeChangedCallback(name, null, value, space);
        }
        return node;
    }
    function connect(node) {
        if (!upgraded.has(node) || failed.has(node) || connected.has(node)) return;
        connected.add(node);
        node.connectedCallback?.();
    }
    function candidates(node) {
        const children = Array.from(invoke(node, "custom"),wrap);
        if (node.nodeType === 1 && node.localName.includes("-")) children.unshift(node);
        return children;
    }
    // Definitions made by a blocking script also apply to elements
    // parsed between that script and the next one.
    host.resumeBody = () => {
        for (const id of invoke(document, "resumed")) {
            for (const el of candidates(wrap(id))) {
                if (el.isConnected) connect(upgrade(el));
            }
        }
    };
    function upgradeTree(node) {
        if (hasDefinitions) for (const element of candidates(node)) upgrade(element);
        return node;
    }
    class CustomElementRegistry {
        constructor() {
            registryData.set(this, {definitions:new Map(), waiting:new Map(), seen:new WeakSet(), documents:[]});
        }
        initialize(root) {
            if (registryData.get(this).global && (root instanceof Document || root.ownerDocument?.customElementRegistry !== this))
                throw new DOMException("Cannot initialize a document with a global registry", "NotSupportedError");
            associate(this,root.ownerDocument || root);
            for (const el of [root, ...queryAll(root,"*")]) {
                if (el.customElementRegistry === null) registries.set(el,this);
                if (el instanceof Element && el.customElementRegistry === this) {
                    upgrade(el);
                    if (el.isConnected) connect(el);
                }
            }
        }
        getName(ctor) {
            for (const [name, value] of registryData.get(this).definitions) if (value === ctor) return name;
            return null;
        }
        upgrade(root) { for (const el of candidates(root)) if (el.customElementRegistry === this) upgrade(el); }
        get(name) { return registryData.get(this).definitions.get(String(name)); }
        whenDefined(name) {
            const {definitions, waiting} = registryData.get(this);
            if (definitions.has(name)) return Promise.resolve(definitions.get(name));
            if (!waiting.has(name)) {
                let resolve;
                const promise = new Promise(done => { resolve = done; });
                waiting.set(name, {promise, resolve});
            }
            return waiting.get(name).promise;
        }
        define(name, ctor, options) {
            const {definitions, waiting} = registryData.get(this);
            if (typeof ctor !== "function") throw TypeError("Expected constructor");
            if (definitions.has(name) || this.getName(ctor) || (options?.extends && !registryData.get(this).global))
                throw new DOMException("Unsupported definition", "NotSupportedError");
            if (!/^[a-z][a-z0-9.-]*-[a-z0-9.-]*$/.test(name)) throw new DOMException("Invalid custom element", "SyntaxError");
            hasDefinitions = true;
            definitions.set(name, ctor);
            waiting.get(name)?.resolve(ctor);
            waiting.delete(name);
            const pending=[];
            for (const ref of registryData.get(this).documents) {
                const doc=ref.deref();
                if (!doc?.defaultView) continue;
                const frame=doc.defaultView.frameElement;
                if (frame && (!frame.isConnected || loadedFrame(frame)?.view.document!==doc)) continue;
                for (const id of invoke(doc,"custom",name)) {
                    const node=wrap(id);
                    if (node.customElementRegistry===this) pending.push(node);
                }
            }
            for (const node of pending) {
                upgrade(node);
                if (node.isConnected) connect(node);
            }
        }
    };
    window.CustomElementRegistry = CustomElementRegistry;
    window.customElements = new CustomElementRegistry();
    registryData.get(window.customElements).global=true;
    associate(window.customElements,document);
    parsedRegistry(document,window.customElements);
    const activeTransitions = new Map();
    // Suppress drawing of the intermediate document until the update settles.
    const blockedDocuments = new Map();
    function resumeRendering(doc,transition) {
        if (blockedDocuments.get(doc) !== transition) return;
        blockedDocuments.delete(doc);
        if (frames.size) {
            call("frames",1,"","");
            scheduleFrame();
        }
    }
    // A page that is hidden has no use for its transitions. They are skipped in
    // a task of their own, after its documents hear of the change.
    let pageHidden = false;
    function hidePage(hidden) {
        if (hidden === pageHidden) return;
        pageHidden = hidden;
        for (const doc of [document, ...Array.from(framesOpen, el => el.isConnected && loadedFrame(el)?.view.document)])
            if (doc) dispatch(doc, new Event("visibilitychange", {bubbles:true}), true);
        if (!hidden) return scheduleFrame();
        setTimeout(() => {
            if (!pageHidden) return;
            for (const transition of [...activeTransitions.values()]) hideTransition(transition);
            reveals.delete(window);
        }, 0);
    }
    let hideTransition;
    function transitionPromise() {
        let resolve, reject;
        const promise = new Promise((ok, fail) => { resolve = ok; reject = fail; });
        return {promise, resolve, reject};
    }
    const transitionRoots = new WeakMap();
    function transitionTypeFlag(types,type,on) {
        const root = transitionRoots.get(types);
        if (root && type && !/\s|^none$|^-ua-/i.test(type)) flag(root,"transition-type-"+type,on);
    }
    const transitionToken = Symbol();
    class ViewTransitionTypeSet {
        #values = new Set();
        constructor(token = null, types) {
            if (token !== transitionToken) illegal();
            if (types != null) for (const type of types) this.add(type);
        }
        get size() { return this.#values.size; }
        entries() { return this.#values.entries(); }
        keys() { return this.#values.keys(); }
        values() { return this.#values.values(); }
        forEach(callback, receiver = undefined) {
            if (typeof callback !== "function") throw TypeError("Expected a callback");
            this.#values.forEach(value => callback.call(receiver, value, value, this));
        }
        add(type) {
            type = String(type);
            if (!this.#values.has(type)) {
                this.#values.add(type);
                transitionTypeFlag(this,type,true);
            }
            return this;
        }
        delete(type) {
            type = String(type);
            if (!this.#values.delete(type)) return false;
            transitionTypeFlag(this,type,false);
            return true;
        }
        clear() {
            for (const type of this) this.delete(type);
        }
        has(type) { return this.#values.has(String(type)); }
    }
    // Capture only boxes participating in a transition. A name must be
    // unique in each of the two captures, even if it changes owners.
    function validScope(doc, scope) {
        if (scope === doc) return true;
        if (!scope.isConnected || scope.ownerDocument !== doc || scope === doc.documentElement) return false;
        const display = getComputedStyle(scope).display;
        return !/^(none|contents|inline|table-(row|column|header-group|footer-group|row-group|column-group))$/.test(display)
            && scope.getClientRects().length === 1;
    }
    function transitionBoxes(doc, scope = doc, roots, generated = new Map()) {
        if (!validScope(doc,scope)) return null;
        const boxes = new Map(), tree = scope.getRootNode();
        for (const [id,name] of invoke(scope,"transitionTargets")) {
            const el = wrap(id), owner = el.getRootNode();
            if (owner !== tree && !roots?.has(owner)) continue;
            if (call("flagged",id,"view-transition-participant","")) return null;
            if (el.getClientRects().length !== 1) continue;
            // Auto pairs replacements by ID. Anonymous elements and explicit
            // match-element names only pair with the same node.
            let key = name;
            if (name === "match-element" || name === "auto") {
                const identity = name === "auto" && el.id ? el.id : el;
                if (!generated.has(identity)) generated.set(identity,"-ua-vt-"+generated.size);
                key = generated.get(identity);
            }
            if (boxes.has(key)) return null;
            const style = getComputedStyle(el);
            const contains = el === scope && style.viewTransitionGroup === "contain";
            const paint = contains && /\b(paint|strict|content)\b/.test(style.contain);
            const clipX = paint || contains && style.overflowX !== "visible";
            const clipY = paint || contains && style.overflowY !== "visible";
            boxes.set(key,{el,clipX,clipY,anonymous:key !== name && (scope !== doc || owner !== doc),rect:el.getBoundingClientRect(),background:style.backgroundColor,backdrop:style.backdropFilter,
                classes:style.viewTransitionClass,mixBlendMode:style.mixBlendMode,textOrientation:style.textOrientation,colorScheme:style.colorScheme});
        }
        return boxes;
    }
    // Captured content leaves the live hit list. The overlay and its
    // groups expose the originating element at their painted positions.
    function transitionHits(doc,elements,x,y) {
        if (blockedDocuments.has(doc)) return [doc.documentElement];
        const inside = (left,top,width,height) => x >= left && x < left+width && y >= top && y < top+height;
        const accepts = style => style.display !== "none" && style.visibility !== "hidden" && style.pointerEvents !== "none";
        const size = (value,base) => value.endsWith("%") ? base*parseFloat(value)/100 :
            value.endsWith("px") ? parseFloat(value) : base;
        for (const [scope,transition] of activeTransitions) {
            const root = transition.transitionRoot, images = transitionImages.get(root);
            if (!images || root.ownerDocument !== doc) continue;
            const at = elements.findIndex(el=>root.contains(el) || el.contains(root));
            const captured = Array.from(images.after.values(),image=>image.el);
            elements = elements.filter(el=>el === doc.documentElement || !captured.some(node=>node.contains(el)));
            const overlay = computedStyle(root,"::view-transition");
            if (overlay.display === "none") continue;
            const box = scope === doc ? {left:0,top:0,width:doc.defaultView.innerWidth,height:doc.defaultView.innerHeight} : root.getBoundingClientRect();
            const dx = parseFloat(overlay.left)||0, dy = parseFloat(overlay.top)||0;
            let hit = accepts(overlay) && inside(box.left+dx,box.top+dy,size(overlay.width,box.width),size(overlay.height,box.height));
            if (!hit) for (const name of new Set([...images.before.keys(),...images.after.keys()])) {
                const group = computedStyle(root,"::view-transition-group("+name+")");
                if (!accepts(group)) continue;
                const rect = (images.after.get(name) ?? images.before.get(name)).rect;
                let left = rect.left, top = rect.top;
                if (group.transform && group.transform !== "none") {
                    const matrix = new DOMMatrix(group.transform);
                    left = (scope === doc ? 0 : left) + matrix.e;
                    top = (scope === doc ? 0 : top) + matrix.f;
                }
                if (inside(left+dx,top+dy,size(group.width,rect.width),size(group.height,rect.height))) {
                    hit = true;
                    break;
                }
            }
            if (!hit) continue;
            // The scope's own overflow applies to live children only.
            // Ancestor clips still apply to its entire stacking context.
            for (let el = root.parentElement; el; el = el.parentElement) {
                const style = computedStyle(el), r = el.getBoundingClientRect();
                if (style.overflowX !== "visible" && (x < r.left || x >= r.right) ||
                    style.overflowY !== "visible" && (y < r.top || y >= r.bottom)) {
                    hit = false;
                    break;
                }
            }
            if (hit) {
                elements = elements.filter(el=>el !== root);
                elements.splice(at < 0 ? elements.length : at,0,root);
            }
        }
        return elements;
    }
    // Keep pseudo-element effects on the root for script. The renderer
    // can use a still-connected participant as the group's live image.
    const transitionImages = new WeakMap();
    const transitionImage = window.transitionImage = (root,pseudo,animation) => {
        const name = /^::view-transition-group\(([\w-]+)\)$/.exec(pseudo)?.[1];
        const images = name && transitionImages.get(root);
        if (!images || images.stationary.has(animation)) return;
        return (images.after.get(name) ?? images.before.get(name))?.el;
    };
    // Keep anonymous groups distinct internally. A scoped transition does
    // not expose their generated identifiers outside the originating tree.
    transitionImage.publicName = (root,pseudo) => {
        const name = /\((-ua-vt-\d+)\)$/.exec(pseudo)?.[1];
        const images = name && transitionImages.get(root);
        if (!images || !(images.after.get(name) ?? images.before.get(name))?.anonymous) return pseudo;
        return pseudo.replace(name,"match-element");
    };
    transitionImage.blocked = doc => blockedDocuments.has(doc);
    transitionImage.parts = function*() {
        for (const transition of activeTransitions.values()) {
            const root = transition.transitionRoot, images = transitionImages.get(root);
            if (images) yield [root,images.parts];
        }
    };
    // Apply snapshot offsets to the live image only when composing a frame.
    // Layout and script continue to see the original participant coordinates.
    transitionImage.placements = function*() {
        for (const [root] of transitionImage.parts()) {
            const {before,after} = transitionImages.get(root);
            for (const name of new Set([...before.keys(), ...after.keys()])) {
                const {el} = after.get(name) ?? before.get(name);
                if (typeof name !== "string" || !el.isConnected || el === root) continue;
                const style = part => getComputedStyle(root,"::view-transition-"+part+"("+name+")");
                const group = style("group"), pair = style("image-pair");
                if (pair.opacity === "0" || group.opacity === "0" || pair.display === "none" || group.display === "none") {
                    yield [el,"opacity:0 !important;"];
                    continue;
                }
                if (group.position === "fixed") {
                    const inset = [group.top, group.right, group.bottom, group.left].join(" ");
                    yield [el,"position:fixed !important; inset:"+inset+" !important; margin:0 !important;"];
                    continue;
                }
                let image = style(after.has(name) ? "new" : "old");
                if (before.has(name) && after.has(name) && (image.opacity === "0" || image.display === "none"))
                    image = style("old");
                const offset = edge => [group,pair,image].reduce((sum,s) => sum + (parseFloat(s[edge]) || 0),0);
                const transform = pair.transform;
                const matrix = transform && transform !== "none" ? new DOMMatrix(transform) : null;
                const x = offset("left") + (matrix?.e ?? 0), y = offset("top") + (matrix?.f ?? 0);
                if (x || y) yield [el,"translate:"+x+"px "+y+"px !important;"];
            }
        }
    };
    const reveals = new WeakMap();
    function navigationTypes(doc) {
        const rule = invoke(doc,"navigationRule");
        return rule?.navigation === "auto" ? rule.types : null;
    }
    class ViewTransition {
        static { hideTransition = transition => transition.#skip(new DOMException("Page hidden", "InvalidStateError")); }
        #scope;
        #root;
        #doc;
        #types;
        #ready = transitionPromise();
        #updated = transitionPromise();
        #finished = transitionPromise();
        #groups = [];
        #waiting = [];
        #shadowRoots;
        waitUntil(promise) {
            if (!arguments.length) throw TypeError("Missing promise");
            const settled = Promise.resolve(promise).then(()=>{},()=>{});
            if (this.#active()) this.#waiting.push(settled);
        }
        constructor(token = null, scope, update, types, navigation, shadowRoots) {
            if (token !== transitionToken) illegal();
            this.#scope = scope;
            this.#shadowRoots = shadowRoots;
            const doc = this.#doc = scope instanceof Document ? scope : scope.ownerDocument;
            const root = this.#root = scope === doc ? doc.documentElement : scope;
            this.#types = new ViewTransitionTypeSet(token, types);
            activeTransitions.get(scope)?.skipTransition();
            activeTransitions.set(scope,this);
            if (root) {
                transitionRoots.set(this.#types,root);
                flag(root,"active-view-transition",true);
                for (const type of this.#types) transitionTypeFlag(this.#types,type,true);
            }
            if (!doc.defaultView || doc.defaultView.frameElement?.isConnected === false) {
                this.skipTransition();
                setTimeout(()=>this.#run(update),0);
                return;
            }
            if (navigation?.outbound) {
                // An outbound transition never starts animating in the old
                // document. Its ready promise rejects when the page swaps.
                this.ready.catch(() => {});
                this.#updated.resolve();
            }
            else {
                const snapshot = navigation?.snapshot;
                if (snapshot) {
                    this.ready.catch(()=>{});
                    this.#updated.resolve();
                }
                const start = () => {
                    if (snapshot && navigation.width && (navigation.width !== doc.defaultView?.innerWidth || navigation.height !== doc.defaultView?.innerHeight)) {
                        this.#end();
                        this.#finished.resolve();
                        this.#ready.reject(new DOMException("Viewport changed","InvalidStateError"));
                    } else this.#run(update,snapshot);
                };
                if (snapshot && popup && doc === document) startReveal = start;
                else if (pageHidden) {
                    setTimeout(start,0);
                    hideTransition(this);
                }
                else window.requestAnimationFrame(start);
            }
        }
        #active() { return activeTransitions.get(this.#scope) === this; }
        #end() {
            if (!this.#active()) return;
            activeTransitions.delete(this.#scope);
            resumeRendering(this.#doc,this);
            const root = transitionRoots.get(this.#types);
            if (root) {
                for (const type of this.#types) transitionTypeFlag(this.#types,type,false);
                transitionRoots.delete(this.#types);
                for (const {el,clip} of transitionImages.get(root)?.after.values() ?? []) {
                    flag(el,"view-transition-participant",false);
                    if (clip) flag(el,"view-transition-clip",false);
                }
                transitionImage.clear(root);
                transitionImages.delete(root);
                invoke(root,"transitionImages");
                flag(root,"active-view-transition",false);
            }
            for (const group of this.#groups) group.cancel();
        }
        #invalid() {
            this.#end();
            this.#ready.reject(new DOMException("Invalid view transition capture","InvalidStateError"));
        }
        async #run(update,snapshot) {
            // A skipped callback must still run before the next capture.
            const generated = new Map();
            const capture = () => transitionBoxes(this.#doc, this.#scope, this.#shadowRoots, generated);
            const before = this.#active() && (snapshot ?? capture());
            if (before === null) this.#invalid();
            if (this.#active() && this.#scope === this.#doc && update) blockedDocuments.set(this.#doc,this);
            const timer = setTimeout(() => {
                if (!this.#active()) return;
                this.#end();
                this.#ready.reject(new DOMException("View transition update timed out","TimeoutError"));
            },4000);
            try {
                await update?.();
                this.#updated.resolve();
            } catch (error) {
                this.#end();
                this.#updated.reject(error);
                this.#ready.reject(error);
                this.#finished.reject(error);
                return;
            } finally {
                clearTimeout(timer);
                resumeRendering(this.#doc,this);
            }
            if (!this.#active()) return this.#finished.resolve();
            const after = capture();
            if (!after) {
                this.#invalid();
                this.#finished.resolve();
                return;
            }
            const root = this.#root;
            const stationary = new Set(), parts = [];
            if (root) {
                transitionImages.set(root,{before,after,stationary,parts});
                const images = Object.create(null);
                for (const name of new Set([...before.keys(),...after.keys()])) {
                    const {classes,mixBlendMode,textOrientation,colorScheme} = after.get(name) ?? before.get(name);
                    // Each axis clips if either capture clipped the scope.
                    const clipX = before.get(name)?.clipX || after.get(name)?.clipX;
                    const clipY = before.get(name)?.clipY || after.get(name)?.clipY;
                    images[name] = {old:before.has(name),new:after.has(name),clipX,clipY,classes:classes === "none" ? "" : classes,mixBlendMode,textOrientation,colorScheme};
                }
                invoke(root,"transitionImages",JSON.stringify(images));
                for (const {el} of after.values()) flag(el,"view-transition-participant",true);
            }
            const animate = (pseudo,frames) => {
                parts.push(pseudo);
                const animations = transitionImage.start(root,pseudo,frames);
                this.#groups.push(...animations);
                return animations;
            };
            animate("::view-transition");
            for (const name of new Set([...before.keys(), ...after.keys()])) {
                const image = after.get(name);
                const prior = before.get(name), old = prior?.rect;
                if (typeof name !== "string") continue;
                const pseudo = part => "::view-transition-"+part+"("+name+")";
                if (prior && image) {
                    const {rect,background,backdrop} = image;
                    // Scoped groups stay inside the scope's clip and move
                    // from the live participant's final layout position.
                    const x = this.#scope === this.#doc ? 0 : rect.left;
                    const y = this.#scope === this.#doc ? 0 : rect.top;
                    const frame = r => ({height:r.height+"px",width:r.width+"px",
                        transform:"matrix(1, 0, 0, 1, "+(r.left-x)+", "+(r.top-y)+")"});
                    const frames = [frame(old),frame(rect)];
                    // For a solid fill the two captured images can be blended
                    // directly, including when script seeks the animation.
                    if (prior.background !== background) {
                        frames[0].backgroundColor = prior.background;
                        frames[1].backgroundColor = background;
                    }
                    // The live participant represents the visible snapshot. Clip its
                    // visual overflow at the image edge, independently of the
                    // overflow-clip-margin used when painting the source.
                    const visible = part => {
                        const style = getComputedStyle(root,"::view-transition-"+part+"("+name+")");
                        return style.opacity !== "0" && style.display !== "none" && style.overflowX !== "visible" && style.overflowY !== "visible";
                    };
                    if (visible("new") || visible("old")) {
                        image.clip = true;
                        flag(image.el,"view-transition-clip",true);
                    }
                    if (prior.backdrop !== backdrop && prior.backdrop && backdrop) {
                        frames[0].backdropFilter = prior.backdrop;
                        frames[1].backdropFilter = backdrop;
                    }
                    const groups = animate(pseudo("group"),frames);
                    if (prior.background === background && prior.backdrop === backdrop && old.left === rect.left && old.top === rect.top && old.width === rect.width && old.height === rect.height)
                        for (const group of groups) stationary.add(group);
                } else animate(pseudo("group"));
                animate(pseudo("image-pair"));
                if (prior) animate(pseudo("old"));
                if (image) animate(pseudo("new"));
            }
            transitionImage.sample(root);
            this.#ready.resolve();
            if (this.#groups.length) await Promise.allSettled(this.#groups.map(group=>group.finished));
            else await new Promise(resolve=>window.requestAnimationFrame(resolve));
            // Both fulfillment and rejection release a hold. A wait can
            // itself enqueue more work before the transition finishes.
            while (this.#active()) {
                const pending = root ? root.getAnimations({subtree:true}).filter(a =>
                    a.effect?.target === root && a.effect.pseudoElement?.startsWith("::view-transition") &&
                    a.playState !== "finished" && !this.#groups.includes(a)) : [];
                if (!pending.length && !this.#waiting.length) break;
                this.#groups.push(...pending);
                await Promise.allSettled([...this.#waiting.splice(0), ...pending.map(a=>a.finished)]);
            }
            this.#end();
            this.#finished.resolve();
        }
        skipTransition() { this.#skip(new DOMException("Transition skipped", "AbortError")); }
        #skip(reason) {
            if (!this.#active()) return;
            this.#end();
            this.#ready.reject(reason);
            this.updateCallbackDone.then(this.#finished.resolve, this.#finished.reject);
        }
        get types() { return this.#types; }
        get transitionRoot() { return this.#root; }
        get ready() { return #ready in this ? this.#ready.promise : Promise.reject(new TypeError("Invalid receiver")); }
        get finished() { return #finished in this ? this.#finished.promise : Promise.reject(new TypeError("Invalid receiver")); }
        get updateCallbackDone() { return #updated in this ? this.#updated.promise : Promise.reject(new TypeError("Invalid receiver")); }
    }
    function transitionScope(node) {
        return node.ownerDocument?.documentElement === node ? node.ownerDocument : node;
    }
    for (const type of [Document, Element]) {
        const methods = {
            get activeViewTransition() {
                if (!(this instanceof type)) illegal();
                return activeTransitions.get(transitionScope(this)) ?? null;
            },
            startViewTransition(options = {}) {
                if (!(this instanceof type)) illegal();
                const update = typeof options === "function" ? options : options?.update;
                if (update != null && typeof update !== "function") throw TypeError("Expected an update callback");
                const roots = new Set();
                const supplied = typeof options === "function" ? undefined : options?.shadowRoots;
                if (supplied !== undefined) {
                    for (const root of supplied) {
                        if (!(root instanceof ShadowRoot)) throw TypeError("Expected a ShadowRoot");
                        roots.add(root);
                    }
                }
                return new ViewTransition(transitionToken, transitionScope(this), update, options?.types, undefined, roots);
            }
        };
        Object.defineProperties(type.prototype, Object.getOwnPropertyDescriptors(methods));
    }
    for (const type of [ViewTransition, ViewTransitionTypeSet]) {
        Object.defineProperty(window, type.name, {value:type, writable:true, configurable:true});
        Object.defineProperty(type.prototype, Symbol.toStringTag, {value:type.name, configurable:true});
        for (const key of Object.getOwnPropertyNames(type.prototype))
            if (key !== "constructor") Object.defineProperty(type.prototype, key, {enumerable:true});
    }
    Object.defineProperty(ViewTransitionTypeSet.prototype, Symbol.iterator, {
        value:ViewTransitionTypeSet.prototype.values, configurable:true, writable:true
    });
    function showDocument(entry) {
        unrevealed.add(window);
        if (entry?.snapshot) {
            const types = navigationTypes(document);
            if (types) reveals.set(window,new ViewTransition(transitionToken, document,undefined,types,entry));
            delete entry.snapshot;
        }
        scheduleFrame();
    }
    const renderBlockers = new Set();
    let scheduled = false, startReveal, shown = false;
    function scheduleFrame() {
        if (!popup || !shown || pageHidden || renderBlockers.size || scheduled || popup.closed || popup.view !== window) return;
        scheduled = true;
        setTimeout(() => {
            scheduled = false;
            if (popup.closed || popup.view !== window) return;
            host.prepareFrame();
            startReveal?.();
            startReveal = undefined;
            // Run ready reactions before frame callbacks, and their jobs
            // before completing the animations started by the transition.
            setTimeout(() => {
                host.findAnimations();
                host.deliverFrame();
                setTimeout(() => host.deliverAnimations(),0);
            },0);
        },0);
    }
    if (popup) {
        window.window = window.self = window.parent = window.top = popup.proxy;
        host.showPopup = () => {
            if (shown) return;
            shown = true;
            startAt(true);
            showDocument(popupEntry);
        };
    }
    const frames = new Map();
    let frameID = 0;
    window.requestAnimationFrame = callback => {
        if (typeof callback !== "function") throw TypeError("Expected a callback");
        if (!frames.size) call("frames", 1, "", "");
        frames.set(++frameID, callback);
        scheduleFrame();
        return frameID;
    };
    window.cancelAnimationFrame = id => frames.delete(id);
    const unrevealed = new Set([window]);
    let autofocused = false;
    host.prepareFrame = () => {
        for (const view of [...unrevealed]) {
            unrevealed.delete(view);
            const frame=view.frameElement;
            if (view === window || frame?.isConnected && loadedFrame(frame)?.view === view)
                dispatch(view,new PageRevealEvent("pagereveal",{viewTransition:reveals.get(view)}),true);
            reveals.delete(view);
        }
        // The first element that asks for focus gets it once the page is ready.
        if (!autofocused && !focused) document.querySelector("[autofocus]")?.focus();
        autofocused = true;
        // What scripts scrolled hears of it ahead of the frame's callbacks.
        resizeFrames();
        stepGlides();
        reportSnaps();
        const pendingScroll = Array.from(scrolledBoxes, ([target, ended]) => [target, ended, adjusted.get(target)]);
        scrolledBoxes.clear();
        adjusted.clear();
        for (const [target, ended, adjustment] of pendingScroll) {
            // One that ended up where it was has not scrolled.
            const {box, was} = adjustment ?? {};
            if (box && offsets.get(box)?.left === was.left && offsets.get(box)?.top === was.top) continue;
            const bubbles = target instanceof Document;
            if (target === document) heard = pageAt();
            dispatch(target, new Event("scroll", {bubbles}));
            if (ended) dispatch(target, new Event("scrollend", {bubbles}));
        }
        reportMedia();
        keepAnchors();
        // An element that is no longer rendered cannot keep the focus.
        if (focused && !visibleForFocus(focused)) focused.blur();
    };
    host.deliverFrame = () => {
        for (const [menu,appearance] of openPickers) {
            if (!menu.isConnected || getComputedStyle(menu).appearance !== appearance)
                flag(menu,"open",false);
        }
        const now = frames.size ? performance.now() : 0;
        for (const id of Array.from(frames.keys())) {
            if (blockedDocuments.has(document) || popup && (popup.closed || popup.view !== window)) break;
            const callback = frames.get(id);
            frames.delete(id);
            callback?.(now);
        }
        // A captured box can fragment or disappear during a frame callback.
        for (const [scope,transition] of activeTransitions) {
            const images = transitionImages.get(transition.transitionRoot);
            if (!images || images.revision === revision) continue;
            images.revision = revision;
            const doc = scope.ownerDocument ?? scope;
            if (!validScope(doc,scope) || Array.from(images.after.values()).some(({el})=>!el.checkVisibility() || el.getClientRects().length !== 1))
                transition.skipTransition();
        }
        // Each element that content-visibility: auto starts or stops skipping is told.
        const changes = call("relevance", 1, "", "");
        for (let i = 0; i < changes.length; i += 2) {
            const el = wrap(changes[i]);
            if (el) dispatch(el, new ContentVisibilityAutoStateChangeEvent("contentvisibilityautostatechange", {bubbles: true, skipped: changes[i + 1]}));
        }
        for (const [el,events] of deferredMedia) {
            if (mediaHidden(el)) continue;
            deferredMedia.delete(el);
            for (const type of events) queueMedia(el,type);
        }
        // A callback that asked for another frame while others were waiting.
        if (frames.size && !blockedDocuments.has(document)) call("frames", 1, "", "");
    };
    // The startup snapshot has a single resize delivery, before painting.
    const resizeObservers = new Set();
    window.ResizeObserver = class ResizeObserver {
        constructor(callback) {
            if (typeof callback !== "function") throw TypeError("Expected a callback");
            this.callback = callback;
            this.targets = new Set();
        }
        observe(target) {
            if (!(target instanceof Element)) throw TypeError("Expected an element");
            this.sizes ??= new WeakMap();
            this.targets.add(target);
            resizeObservers.add(this);
            invoke(document,"frames");
        }
        unobserve(target) { this.targets.delete(target); this.sizes?.delete(target); }
        disconnect() { this.targets.clear(); this.sizes = new WeakMap(); resizeObservers.delete(this); }
    };
    host.observedRoots = function*() {
        for (const observer of resizeObservers) for (const target of observer.targets) {
            if (target.isConnected) yield target.ownerDocument.documentElement;
        }
    };
    host.deliverResize = () => {
        const batches = [];
        for (const observer of Array.from(resizeObservers)) {
            const entries = Array.from(observer.targets).filter(target => !skippedContent(target)).map(target => {
                const contentRect = new DOMRect(0, 0, target.clientWidth, target.clientHeight);
                const rect = target.getBoundingClientRect();
                return {target, contentRect,
                    contentBoxSize:[{inlineSize:contentRect.width, blockSize:contentRect.height}],
                    borderBoxSize:[{inlineSize:rect.width, blockSize:rect.height}]};
            }).filter(({target,contentRect:r}) => {
                const old = observer.sizes.get(target);
                if (old && old.width === r.width && old.height === r.height) return false;
                if (!old && !target.getClientRects().length) return false;
                observer.sizes.set(target,r);
                return true;
            });
            if (entries.length) batches.push([observer, entries]);
        }
        for (const [observer, entries] of batches) observer.callback(entries, observer);
        if (resizeObservers.size && host.hasMovingLayout?.()) call("frames", 1, "", "");
    };
    let timing;
    window.installNavigationTiming = callback => { timing = callback; };
    let ready = "loading";
    Object.defineProperty(document, "readyState", {get: () => ready});
    host.finishDocument = () => {
        ready = "interactive";
        timing("domInteractive");
        timing("domContentLoadedEventStart");
        dispatch(document, new Event("DOMContentLoaded", {bubbles:true}), true);
        timing("domContentLoadedEventEnd");
        pageSheetsLoaded();
        const list = frameElements().filter(el => el.localName === "iframe" || invoke(el, "frame"));
        asked = new WeakMap(list.map(el => [el, {}]));
        const waits = list.map(el => loadFrame(el)).filter(Boolean);
        for (const video of document.querySelectorAll("video")) {
            if (mediaLoads.has(video) || video.getAttribute("preload") === "none" ||
                !video.hasAttribute("src") && !video.querySelector("source[src]")) continue;
            video.load();
            const pending = mediaLoads.get(video)?.pending;
            if (pending) waits.push(pending);
        }
        const first = new Map(list.map(el => [el, asked.get(el)]));
        const loaded = () => {
            if (document.documentElement) invoke(document.documentElement, "measure", "settled");
            host.settleImages();
            // One that has been sent elsewhere since is told when that has loaded.
            // A drawing has been told of its picture.
            for (const frame of list) if (frame.isConnected && asked.get(frame) === first.get(frame) && !invoke(frame, "frame")?.[3]) frameLoaded(frame);
            ready = "complete";
            timing("domComplete");
            timing("loadEventStart");
            dispatch(window, new Event("load"), true);
            timing("loadEventEnd");
            dispatch(window, new PageTransitionEvent("pageshow"), true);
        };
        if (waits.length) Promise.all(waits).then(loaded);
        else loaded();
    };
})(domCall, mediaMatches);
