// Ranges and the selection. A boundary's offset into character data counts
// UTF-16 units, while any other counts children. The document moves boundaries
// as it is edited, for as long as something holds the range.
(() => {
    const {dispatch,hits, framesOpen,setRegistryFactory,invoke, id, watchRange, insertable, rectList} = domRanges;
    delete window.domRanges;
    const text = n => n instanceof CharacterData;
    const length = n => n.nodeType === 2 ? 0 : invoke(n, "length");
    const rootOf = n => n.nodeType === 2 ? n : invoke(n, "top");
    const boxesOf = n => invoke(n, "measure", "rects").map(r => new DOMRect(...r));
    const contains = (a, b) => a.nodeType === 2 || b.nodeType === 2 ? a === b : invoke(a, "contains", id(b));
    function index(n) {
        if (!(n instanceof Node)) throw TypeError("Expected a node");
        if (!n.parentNode) throw new DOMException("The node has no parent", "InvalidNodeTypeError");
        return invoke(n, "index");
    }
    // Below 0 if the first is before the second, or null in another tree.
    function compare(a, i, b, j) {
        if (a === b) return i - j;
        if (a.nodeType === 2 || b.nodeType === 2) return null;
        return invoke(a, "order", id(b), `${i} ${j}`);
    }
    function check(n, offset) {
        if (!(n instanceof Node)) throw TypeError("Expected a node");
        if (n.nodeType === 10) throw new DOMException("A document type has no contents", "InvalidNodeTypeError");
        if (offset > length(n)) throw new DOMException("The offset is past the end", "IndexSizeError");
    }
    const states = new WeakMap();
    class AbstractRange {
        constructor() { if (new.target === AbstractRange) throw TypeError("Illegal constructor"); }
        get startContainer() { return states.get(this).start.node; }
        get startOffset() { return states.get(this).start.offset; }
        get endContainer() { return states.get(this).end.node; }
        get endOffset() { return states.get(this).end.offset; }
        get collapsed() {
            const {start, end} = states.get(this);
            return start.node === end.node && start.offset === end.offset;
        }
    }
    class StaticRange extends AbstractRange {
        constructor(init) {
            super();
            if (!init || !["startContainer", "startOffset", "endContainer", "endOffset"].every(key => key in init)) throw TypeError("Expected two boundaries");
            for (const node of [init.startContainer, init.endContainer]) {
                if (!(node instanceof Node)) throw TypeError("Expected a node");
                if ([2, 10].includes(node.nodeType)) throw new DOMException("The node has no contents", "InvalidNodeTypeError");
            }
            states.set(this, {start: {node: init.startContainer, offset: init.startOffset >>> 0}, end: {node: init.endContainer, offset: init.endOffset >>> 0}});
        }
    }
    const selectedText = Symbol();
    class Range extends AbstractRange {
        constructor() {
            super();
            const state = {start: {node: document, offset: 0}, end: {node: document, offset: 0}};
            states.set(this, state);
            watchRange(state);
        }
        get commonAncestorContainer() {
            const {start, end} = states.get(this);
            let n = start.node;
            while (n && !contains(n, end.node)) n = n.parentNode;
            return n;
        }
        setStart(n, i) {
            i >>>= 0;
            check(n, i);
            const {start, end} = states.get(this);
            const order = compare(n, i, end.node, end.offset);
            if (start.node!==n || start.offset!==i) states.get(this).changed?.();
            Object.assign(start, {node: n, offset: i});
            if (order === null || order > 0) Object.assign(end, start);
        }
        setEnd(n, i) {
            i >>>= 0;
            check(n, i);
            const {start, end} = states.get(this);
            const order = compare(n, i, start.node, start.offset);
            if (end.node!==n || end.offset!==i) states.get(this).changed?.();
            Object.assign(end, {node: n, offset: i});
            if (order === null || order < 0) Object.assign(start, end);
        }
        setStartBefore(n) { const i = index(n); this.setStart(n.parentNode, i); }
        setStartAfter(n) { const i = index(n); this.setStart(n.parentNode, i + 1); }
        setEndBefore(n) { const i = index(n); this.setEnd(n.parentNode, i); }
        setEndAfter(n) { const i = index(n); this.setEnd(n.parentNode, i + 1); }
        selectNode(n) { this.setStartBefore(n); this.setEndAfter(n); }
        selectNodeContents(n) { this.setStart(n, 0); this.setEnd(n, length(n)); }
        collapse(start = false) {
            const state = states.get(this);
            if (!this.collapsed) state.changed?.();
            if (start) Object.assign(state.end, state.start);
            else Object.assign(state.start, state.end);
        }
        cloneRange() {
            const copy = new Range(), from = states.get(this), to = states.get(copy);
            Object.assign(to.start, from.start);
            Object.assign(to.end, from.end);
            return copy;
        }
        detach() {}
        compareBoundaryPoints(how, source) {
            how &= 0xffff;
            if (!(source instanceof Range)) throw TypeError("Expected a range");
            if (how > 3) throw new DOMException("Expected a way to compare ranges", "NotSupportedError");
            const mine = states.get(this)[how === 0 || how === 3 ? "start" : "end"];
            const other = states.get(source)[how < 2 ? "start" : "end"];
            const order = compare(mine.node, mine.offset, other.node, other.offset);
            if (order === null) throw new DOMException("The ranges are in different trees", "WrongDocumentError");
            return Math.sign(order);
        }
        comparePoint(n, i) {
            i >>>= 0;
            if (!(n instanceof Node)) throw TypeError("Expected a node");
            const {start, end} = states.get(this);
            if (n !== start.node && compare(n, 0, start.node, 0) === null) throw new DOMException("The node is in a different tree", "WrongDocumentError");
            check(n, i);
            return compare(n, i, start.node, start.offset) < 0 ? -1 : compare(n, i, end.node, end.offset) > 0 ? 1 : 0;
        }
        isPointInRange(n, i) {
            if (!(n instanceof Node)) throw TypeError("Expected a node");
            const {start} = states.get(this);
            if (n !== start.node && compare(n, 0, start.node, 0) === null) return false;
            return this.comparePoint(n, i) === 0;
        }
        intersectsNode(n) {
            if (!(n instanceof Node)) throw TypeError("Expected a node");
            const {start, end} = states.get(this);
            if (n !== start.node && compare(n, 0, start.node, 0) === null) return false;
            const parent = n.parentNode;
            if (!parent) return true;
            const i = index(n);
            return compare(parent, i, end.node, end.offset) < 0 && compare(parent, i + 1, start.node, start.offset) > 0;
        }
        // Takes out what the range has, copies it, or drops it.
        #take(how) {
            const {start, end} = states.get(this);
            const {node: s, offset: from} = start, {node: e, offset: to} = end;
            const all = how === "drop" ? null : (s.ownerDocument || s).createDocumentFragment();
            if (this.collapsed) return all;
            const part = (n, a, b) => {
                if (all) {
                    const copy = n.cloneNode();
                    copy.data = n.data.slice(a, b);
                    all.appendChild(copy);
                }
                if (how !== "copy") n.replaceData(a, b - a, "");
            };
            if (s === e && text(s)) {
                part(s, from, to);
                return all;
            }
            const common = this.commonAncestorContainer;
            const under = n => {
                while (n.parentNode !== common) n = n.parentNode;
                return n;
            };
            const first = s === common ? null : under(s), last = e === common ? null : under(e);
            const whole = [];
            for (let n = first ? first.nextSibling : common.childNodes[from], stop = last || common.childNodes[to] || null; n && n !== stop; n = n.nextSibling) whole.push(n);
            if (all && whole.some(n => n.nodeType === 10)) throw new DOMException("A document type cannot be moved", "HierarchyRequestError");
            let node = s, offset = from;
            if (first) {
                node = common;
                offset = index(first) + 1;
            }
            const inside = (n, a, i, b, j) => {
                const rest = new Range();
                rest.setStart(a, i);
                rest.setEnd(b, j);
                const taken = rest.#take(how);
                if (!all) return;
                const copy = n.cloneNode();
                all.appendChild(copy);
                copy.appendChild(taken);
            };
            if (first) {
                if (text(first)) part(first, from, length(first));
                else inside(first, s, from, first, length(first));
            }
            for (const n of whole) {
                if (how === "copy") all.appendChild(n.cloneNode(true));
                else if (all) all.appendChild(n);
                else n.remove();
            }
            if (last) {
                if (text(last)) part(last, 0, to);
                else inside(last, last, 0, e, to);
            }
            if (how !== "copy") {
                Object.assign(start, {node, offset});
                Object.assign(end, {node, offset});
            }
            return all;
        }
        deleteContents() { this.#take("drop"); }
        extractContents() { return this.#take("move"); }
        cloneContents() { return this.#take("copy"); }
        insertNode(node) {
            if (!(node instanceof Node)) throw TypeError("Expected a node");
            const {node: s, offset} = states.get(this).start;
            const refuse = name => { throw new DOMException("The node cannot be put there", name); };
            if (s === node || s.nodeType === 2 || text(s) && (!(s instanceof Text) || !s.parentNode)) refuse("HierarchyRequestError");
            let next = s instanceof Text ? s : s.childNodes[offset] ?? null;
            const parent = next ? next.parentNode : s, problem = insertable(parent, node, next);
            if (problem) refuse(problem);
            if (s instanceof Text) next = s.splitText(offset);
            if (node === next) next = next.nextSibling;
            node.parentNode?.removeChild(node);
            const at = (next ? index(next) : length(parent)) + (node.nodeType === 11 ? length(node) : 1);
            parent.insertBefore(node, next);
            if (this.collapsed) this.setEnd(parent, at);
        }
        surroundContents(parent) {
            if (!(parent instanceof Node)) throw TypeError("Expected a node");
            const common = this.commonAncestorContainer;
            for (let n of [this.startContainer, this.endContainer])
                for (; n !== common; n = n.parentNode)
                    if (!(n instanceof Text)) throw new DOMException("The range has part of a node", "InvalidStateError");
            if ([9, 10, 11].includes(parent.nodeType)) throw new DOMException("The node cannot go around others", "InvalidNodeTypeError");
            const all = this.extractContents();
            while (parent.firstChild) parent.firstChild.remove();
            this.insertNode(parent);
            parent.appendChild(all);
            this.selectNode(parent);
        }
        createContextualFragment(html) {
            const node = this.startContainer, doc = node.ownerDocument || node;
            const el = node.nodeType === 1 ? node : node.parentElement;
            const holder = doc.createElement(!el || el.localName === "html" ? "body" : el.localName,{customElementRegistry:el?.customElementRegistry}), all = doc.createDocumentFragment();
            holder.innerHTML = html;
            if (holder.content instanceof DocumentFragment) return holder.content;
            all.append(...holder.childNodes);
            return all;
        }
        #visit(callback) {
            const {startContainer, startOffset, endContainer, endOffset} = this;
            const walk = n => {
                if (n instanceof Text) {
                    callback(n, n === startContainer ? startOffset : 0, n === endContainer ? endOffset : length(n));
                    return;
                }
                const children = n.childNodes;
                const stop = n === endContainer ? endOffset : children.length;
                for (let i = n === startContainer ? startOffset : 0; i < stop; i++) {
                    const child = children[i];
                    if (this.intersectsNode(child)) walk(child);
                }
            };
            if (this.commonAncestorContainer) walk(this.commonAncestorContainer);
        }
        // A selection reads rendered characters. Range.toString() keeps
        // the source characters and both use DOM offsets before conversion.
        [selectedText]() {
            let value = "";
            this.#visit((n, start, end) => {
                if (end > start) value += invoke(n, "selectionRun", n.data.slice(start, end), start);
            });
            return value;
        }
        toString() {
            let value = "";
            this.#visit((n, start, end) => { value += n.data.slice(start, end); });
            return value;
        }
        getClientRects() {
            const rects = [];
            this.#visit((n, start, end) => {
                const lines = boxesOf(n);
                // The snapshot retains line bounds but no glyph caret map.
                // Interpolate partial selections along the painted lines.
                const width = lines.reduce((sum, r) => sum + r.width, 0);
                const scale = width / Math.max(1, length(n));
                let x = 0;
                for (const r of lines) {
                    const lo = Math.max(0, start * scale - x), hi = Math.min(r.width, end * scale - x);
                    if (hi > lo || (this.collapsed && hi === lo && !rects.length))
                        rects.push(new DOMRect(r.x + lo, r.y, hi - lo, r.height));
                    x += r.width;
                }
            });
            return rectList(rects);
        }
        getBoundingClientRect() {
            const boxes = [...this.getClientRects()];
            if (!boxes.length) return new DOMRect();
            const x = Math.min(...boxes.map(r => r.left)), y = Math.min(...boxes.map(r => r.top));
            return new DOMRect(x, y, Math.max(...boxes.map(r => r.right)) - x, Math.max(...boxes.map(r => r.bottom)) - y);
        }
    }
    for (const [name, value] of Object.entries({START_TO_START: 0, START_TO_END: 1, END_TO_END: 2, END_TO_START: 3}))
        for (const target of [Range, Range.prototype]) Object.defineProperty(target, name, {value, enumerable: true});
    Document.prototype.createRange = function() {
        const range = new Range();
        range.setStart(this, 0);
        return range;
    };

    class CaretPosition {
        #node;
        #offset;
        constructor(key, node, offset) {
            if (key !== token) throw TypeError("Illegal constructor");
            this.#node = node;
            this.#offset = offset;
        }
        get offsetNode() { return this.#node; }
        get offset() { return this.#offset; }
        getClientRect() {
            if (!this.#node.isConnected || this.#offset > length(this.#node)) return null;
            const range = this.#node.ownerDocument.createRange();
            range.setStart(this.#node, this.#offset);
            range.collapse(true);
            return range.getClientRects()[0] ?? null;
        }
    }
    Document.prototype.caretPositionFromPoint = function caretPositionFromPoint(x, y, options = {}) {
        x = Number(x);
        y = Number(y);
        if (!Number.isFinite(x) || !Number.isFinite(y)) throw TypeError("Expected two finite numbers");
        const roots = Array.from(options?.shadowRoots ?? []);
        if (roots.some(r => !(r instanceof ShadowRoot))) throw TypeError("Expected shadow roots");
        let el = hits(this, [x, y], false, roots);
        if (!el) return null;
        // A child with pointer-events:none can still contain editable text.
        for (;;) {
            let inner;
            for (const child of el.children ?? []) {
                const r = child.getBoundingClientRect();
                if (x >= r.left && x < r.right && y >= r.top && y < r.bottom) inner = child;
            }
            if (!inner) break;
            el = inner;
        }
        if (el.parentNode && /^(audio|video|img|iframe)$/.test(el.localName))
            return new CaretPosition(token, el.parentNode, index(el));
        const control = el.localName === "textarea" || el.localName === "input";
        // Invert the same line interpolation used by Range.getClientRects.
        let nearest = Infinity, result;
        for (const n of el.childNodes) {
            if (!(n instanceof Text)) continue;
            const lines = boxesOf(n);
            const width = lines.reduce((sum,r) => sum+r.width, 0);
            if (!width) continue;
            let before = 0;
            for (const r of lines) {
                const dx = Math.max(r.left-x, 0, x-r.right);
                const dy = Math.max(r.top-y, 0, y-r.bottom);
                const distance = dx*dx + dy*dy;
                if (distance < nearest) {
                    const along = before + Math.max(0, Math.min(x-r.left, r.width));
                    const offset = y >= lines[lines.length-1].bottom && control ? el.value.length :
                        Math.round(along * (control ? el.value.length : length(n)) / width);
                    result = new CaretPosition(token, control ? el : n, offset);
                    nearest = distance;
                }
                before += r.width;
            }
        }
        if (control && !result) {
            const r = el.getBoundingClientRect();
            if (el.localName === "textarea") {
                const style = getComputedStyle(el);
                const line = parseFloat(style.lineHeight) || parseFloat(style.fontSize) * 1.2;
                const rows = el.value.split("\n").reduce((sum, row) =>
                    sum + Math.max(1, Math.ceil(row.length * parseFloat(style.fontSize) / (r.width || 1))), 0);
                if (y-r.top >= line * rows) return new CaretPosition(token, el, el.value.length);
            }
            const fraction = Math.max(0, Math.min(1, (x-r.left) / (r.width || 1)));
            return new CaretPosition(token, el, Math.round(fraction * el.value.length));
        }
        return result ?? new CaretPosition(token, el, 0);
    };

    Document.prototype.caretRangeFromPoint = function caretRangeFromPoint(x, y) {
        const position = this.caretPositionFromPoint(x | 0, y | 0);
        if (!position) return null;
        const range = this.createRange();
        const node = position.offsetNode;
        // Text control offsets are in the value, outside the DOM tree.
        if (node.localName === "input" || node.localName === "textarea") range.setStartBefore(node);
        else range.setStart(node, position.offset);
        range.collapse(true);
        return range;
    };

    // What is selected in a document: one range, and the end that moves.
    const selections = new WeakMap();
    let making = false;
    class Selection {
        #doc = null;
        #range = null;
        #backward = false;
        constructor(doc) {
            if (!making) throw TypeError("Illegal constructor");
            this.#doc = doc;
        }
        #pending = false;
        #belongs(node) { return node.getRootNode({composed:true}) === this.#doc; }
        get #shown() { return this.#range && this.#belongs(this.#range.startContainer) ? this.#range : null; }
        #notify() {
            // A synchronous geometry read must see the new selection,
            // even when selectionchange events are coalesced.
            if (this.#doc === document) keepRange(this.#shown);
            if (this.#pending) return;
            this.#pending = true;
            setTimeout(() => {
                this.#pending = false;
                dispatch(this.#doc,new Event("selectionchange"),true);
            },0);
        }
        #replace(range, backward = false) {
            const old = this.#range;
            if (old) delete states.get(old).changed;
            this.#range = range;
            if (range) states.get(range).changed = () => this.#notify();
            const same = this.#backward===backward && (old===range || old && range &&
                old.startContainer===range.startContainer && old.startOffset===range.startOffset &&
                old.endContainer===range.endContainer && old.endOffset===range.endOffset);
            this.#backward = backward;
            if (!same) this.#notify();
        }
        #end(anchor) {
            const range = this.#shown;
            return range && (anchor === this.#backward ? [range.endContainer, range.endOffset] : [range.startContainer, range.startOffset]);
        }
        #need() {
            if (!this.#shown) throw new DOMException("Nothing is selected", "InvalidStateError");
            return this.#range;
        }
        get anchorNode() { return this.#end(true)?.[0] ?? null; }
        get anchorOffset() { return this.#end(true)?.[1] ?? 0; }
        get focusNode() { return this.#end(false)?.[0] ?? null; }
        get focusOffset() { return this.#end(false)?.[1] ?? 0; }
        get isCollapsed() { return this.#shown?.collapsed ?? true; }
        get rangeCount() { return this.#shown ? 1 : 0; }
        get type() { return !this.#shown ? "None" : this.isCollapsed ? "Caret" : "Range"; }
        get direction() { return this.isCollapsed ? "none" : this.#backward ? "backward" : "forward"; }
        getRangeAt(i) {
            if (i >>> 0 || !this.#shown) throw new DOMException("There is no such range", "IndexSizeError");
            return this.#range;
        }
        addRange(range) {
            if (!(range instanceof Range)) throw TypeError("Expected a range");
            if (!this.#belongs(range.startContainer) || this.#shown) return;
            this.#replace(range);
        }
        removeRange(range) {
            if (!(range instanceof Range)) throw TypeError("Expected a range");
            if (range !== this.#shown) throw new DOMException("The range is not selected", "NotFoundError");
            this.#replace(null);
        }
        removeAllRanges() { this.#replace(null); }
        empty() { this.#replace(null); }
        collapse(node, offset = 0) {
            if (node === null) return this.empty();
            this.setBaseAndExtent(node, offset, node, offset);
        }
        setPosition(node, offset) { this.collapse(node, offset); }
        collapseToStart() { const range = this.#need(); this.collapse(range.startContainer, range.startOffset); }
        collapseToEnd() { const range = this.#need(); this.collapse(range.endContainer, range.endOffset); }
        modify(alter, direction, granularity) {
            if (!this.#shown || granularity !== "character" || !["move","extend"].includes(alter)) return;
            const forward = direction === "forward" || direction === "right";
            if (!forward && direction !== "backward" && direction !== "left") return;
            let node = this.focusNode, offset = this.focusOffset;
            const editable = (node.nodeType === 1 ? node : node.parentElement)?.closest("[contenteditable]");
            while (node) {
                if (node.nodeType === 3 && (forward ? offset < node.length : offset > 0)) {
                    if (forward) offset += node.data.codePointAt(offset) > 65535 ? 2 : 1;
                    else if (--offset > 0 && node.data.codePointAt(offset - 1) > 65535) offset--;
                    return alter === "extend" ? this.extend(node, offset) : this.collapse(node, offset);
                }
                const child = node.childNodes[forward ? offset : offset - 1];
                if (child) {
                    node = child;
                    offset = forward ? 0 : node.nodeType === 3 ? node.length : node.childNodes.length;
                } else {
                    if (node === editable || !node.parentNode) return;
                    offset = Array.prototype.indexOf.call(node.parentNode.childNodes, node) + Number(forward);
                    node = node.parentNode;
                }
            }
        }
        extend(node, offset = 0) {
            if (!(node instanceof Node)) throw TypeError("Expected a node");
            if (!this.#belongs(node)) return;
            this.#need();
            this.setBaseAndExtent(this.anchorNode, this.anchorOffset, node, offset);
        }
        setBaseAndExtent(anchor, from, focus, to) {
            from >>>= 0;
            to >>>= 0;
            check(anchor, from);
            check(focus, to);
            if (!this.#belongs(anchor) || !this.#belongs(focus)) return;
            const backward = compare(anchor,from,focus,to)>0;
            const range = new Range();
            range.setStart(...backward ? [focus,to] : [anchor,from]);
            range.setEnd(...backward ? [anchor,from] : [focus,to]);
            this.#replace(range,backward);
        }
        selectAllChildren(node) {
            if (!(node instanceof Node)) throw TypeError("Expected a node");
            if (node.nodeType === 10) check(node, 0);
            this.setBaseAndExtent(node, 0, node, node.childNodes.length);
        }
        deleteFromDocument() { this.#shown?.deleteContents(); }
        containsNode(node, partly = false) {
            const range = this.#shown, parent = node.parentNode;
            if (!range || !this.#belongs(node)) return false;
            if (partly || !parent) return range.intersectsNode(node);
            const i = index(node);
            return compare(parent, i, range.startContainer, range.startOffset) >= 0 && compare(parent, i + 1, range.endContainer, range.endOffset) <= 0;
        }
        toString() { return this.#shown?.[selectedText]() ?? ""; }
    }
    for (const type of [AbstractRange, StaticRange, Range, Selection, CaretPosition]) {
        window[type.name] = type;
        Object.defineProperty(type.prototype, Symbol.toStringTag, {value: type.name, configurable: true});
    }
    Document.prototype.getSelection = function() {
        if (this !== document && !this.defaultView) return null;
        if (!selections.has(this)) {
            making = true;
            selections.set(this, new Selection(this));
            making = false;
        }
        return selections.get(this);
    };
    window.getSelection = () => document.getSelection();
    // The page is shown with what is selected in it.
    let kept = false, painted = false;
    function keepRange(range) {
        const shown = Boolean(range) && !range.collapsed;
        if (shown) invoke(range.startContainer, "selection", String(range.startOffset), `${id(range.endContainer)} ${range.endOffset}`);
        else if (kept) invoke(document, "selection", "", "");
        kept = shown;
        return shown;
    }
    host.keepSelection = () => {
        const selection = selections.get(document), range = selection?.rangeCount ? selection.getRangeAt(0) : null;
        const shown = keepRange(range);
        const ranges = [];
        collect(document,registry,ranges);
        // Text fragment overlays paint above named highlights.
        const directives = String(document.location.href).split("#")[1]?.split(":~:")[1];
        if (directives) for (const {first,from,last,to} of host.textDirectives(document,directives))
            ranges.push({target:true,start:id(first),from,end:id(last),to});
        // A block caret overlays the next text cluster without changing
        // either the document selection or the author's highlight registry.
        const editor = document.activeElement;
        if (!shown && editor?.hasAttribute("contenteditable") && editor.getAttribute("contenteditable") !== "false") {
            let node = range?.startContainer ?? editor;
            let from = range?.startOffset ?? 0;
            if (editor.contains(node)) {
                if (node.nodeType === 1) {
                    node = node.childNodes[from];
                    from = 0;
                    while (node?.firstChild) node = node.firstChild;
                }
                if (node instanceof Text && from < node.length) {
                    const style = getComputedStyle(node.parentElement);
                    if (style.caretShape === "block")
                        ranges.push({caret:style.caretColor || "auto", start:id(node), from});
                }
            }
        }
        for (const frame of framesOpen) {
            const doc=frame.isConnected && frame.contentDocument;
            if (doc && registries.has(doc)) collect(doc,registries.get(doc),ranges);
        }
        if (ranges.length || painted) invoke(document,"highlights",JSON.stringify(ranges));
        painted = ranges.length > 0;
    };
    function collect(doc,registry,ranges) {
        const layers = [...registry].sort((a,b) => a[1].priority - b[1].priority);
        for (const [name,highlight] of layers) {
            for (const r of highlight) {
                const {startContainer:a,startOffset:i,endContainer:b,endOffset:j} = r;
                if (a.getRootNode({composed:true}) !== doc || b.getRootNode({composed:true}) !== doc || i > length(a) || j > length(b) || !(compare(a,i,b,j) < 0)) continue;
                ranges.push({name,start:id(a),from:i,end:id(b),to:j});
            }
        }
    }
    // Capture the native collection operations before author scripts can replace them.
    function collectionOps(type) {
        const ops = {};
        for (const [key, d] of Object.entries(Object.getOwnPropertyDescriptors(type.prototype)))
            ops[key] = Function.call.bind(d.get || d.value);
        return ops;
    }
    const sets = collectionOps(Set), maps = collectionOps(Map);
    function checkedRange(value) {
        if (!(value instanceof AbstractRange)) throw TypeError("Expected an AbstractRange");
        return value;
    }
    class Highlight {
        #ranges = new Set();
        #type = "highlight";
        #priority = 0;
        constructor(...ranges) { for (const r of ranges) sets.add(this.#ranges, checkedRange(r)); }
        get type() { return this.#type; }
        set type(v) {
            if (!(#type in this)) throw TypeError("Expected a Highlight");
            v = String(v);
            if (["highlight","spelling-error","grammar-error"].includes(v)) this.#type = v;
        }
        get priority() { return this.#priority; }
        set priority(v) { this.#priority = v | 0; }
        get size() { return sets.size(this.#ranges); }
        add(r) { sets.add(this.#ranges, checkedRange(r)); return this; }
        clear() { sets.clear(this.#ranges); }
        has(r) { return sets.has(this.#ranges, checkedRange(r)); }
        delete(r) { return sets.delete(this.#ranges, checkedRange(r)); }
        keys() { return sets.keys(this.#ranges); }
        values() { return sets.values(this.#ranges); }
        entries() { return sets.entries(this.#ranges); }
        forEach(fn, self = undefined) { sets.forEach(this.#ranges, r => fn.call(self,r,r,this)); }
    }
    const token = {};
    class HighlightRegistry {
        #items = new Map();
        #doc;
        constructor(key = null,doc=document) {
            if (key !== token) throw TypeError("Illegal constructor");
            this.#doc=doc;
        }
        get size() { return maps.size(this.#items); }
        set(name, value) {
            if (!(value instanceof Highlight)) throw TypeError("Expected a Highlight");
            maps.set(this.#items, String(name), value);
            return this;
        }
        get(name) { return maps.get(this.#items, String(name)); }
        clear() { maps.clear(this.#items); }
        has(name) { return maps.has(this.#items, String(name)); }
        delete(name) { return maps.delete(this.#items, String(name)); }
        keys() { return maps.keys(this.#items); }
        values() { return maps.values(this.#items); }
        entries() { return maps.entries(this.#items); }
        forEach(fn, self = undefined) { maps.forEach(this.#items, (v,k) => fn.call(self,v,k,this)); }
        highlightsFromPoint(x, y, options = {}) {
            x = +x;
            y = +y;
            if (!Number.isFinite(x) || !Number.isFinite(y) || (options != null && typeof options !== "object"))
                throw TypeError("Expected finite coordinates and hit test options");
            options ??= {};
            const results = [];
            const frame=this.#doc.defaultView?.frameElement;
            if (frame && (!frame.isConnected || !frame.getClientRects().length)) return results;
            for (const highlight of this.values()) {
                const ranges = [];
                for (const r of highlight) {
                    const root = r.startContainer.getRootNode();
                    if (root !== this.#doc && !options.shadowRoots?.includes(root)) continue;
                    if (r.collapsed || root !== r.endContainer.getRootNode()) continue;
                    const live = this.#doc.createRange();
                    try {
                        live.setStart(r.startContainer, r.startOffset);
                        live.setEnd(r.endContainer, r.endOffset);
                    } catch { continue; }
                    if ([...live.getClientRects()].some(b => x >= b.left && x < b.right && y >= b.top && y < b.bottom)) ranges.push(r);
                }
                if (ranges.length) results.unshift({highlight,ranges});
            }
            return results.sort((a,b) => b.highlight.priority - a.highlight.priority);
        }
    }
    for (const type of [Highlight, HighlightRegistry]) {
        const proto = type.prototype;
        for (const key of Object.getOwnPropertyNames(proto)) {
            if (key !== "constructor") Object.defineProperty(proto,key,{enumerable:true});
        }
        Object.defineProperty(proto, Symbol.iterator, {value:type === Highlight ? proto.values : proto.entries, configurable:true, writable:true});
        Object.defineProperty(proto, Symbol.toStringTag, {value:type.name, configurable:true});
        Object.defineProperty(window,type.name,{value:type,writable:true,configurable:true});
    }
    const registries = new WeakMap();
    setRegistryFactory(doc => {
        const registry = new HighlightRegistry(token,doc);
        registries.set(doc,registry);
        return registry;
    });
    const registry = new HighlightRegistry(token);
    Object.defineProperty(window.CSS, "highlights", {value:registry, enumerable:true});
})();
