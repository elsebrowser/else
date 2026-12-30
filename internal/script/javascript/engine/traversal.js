// Installed before any page script. Keep iterator bookkeeping in this realm.
globalThis.installTraversal = (isNode, handle) => {
    delete globalThis.installTraversal;
    const ACCEPT = 1, REJECT = 2, SKIP = 3;
    window.NodeFilter = Object.freeze({
        FILTER_ACCEPT: ACCEPT, FILTER_REJECT: REJECT, FILTER_SKIP: SKIP,
        SHOW_ALL: 0xffffffff, SHOW_ELEMENT: 1, SHOW_ATTRIBUTE: 2, SHOW_TEXT: 4, SHOW_CDATA_SECTION: 8, SHOW_ENTITY_REFERENCE: 16,
        SHOW_ENTITY: 32, SHOW_PROCESSING_INSTRUCTION: 64, SHOW_COMMENT: 128, SHOW_NOTATION: 2048,
        SHOW_DOCUMENT: 256, SHOW_DOCUMENT_TYPE: 512, SHOW_DOCUMENT_FRAGMENT: 1024
    });
    const flags = {
        ELEMENT_NODE: 1, ATTRIBUTE_NODE: 2, TEXT_NODE: 3, CDATA_SECTION_NODE: 4, ENTITY_REFERENCE_NODE: 5, ENTITY_NODE: 6,
        PROCESSING_INSTRUCTION_NODE: 7, NOTATION_NODE: 12, COMMENT_NODE: 8, DOCUMENT_NODE: 9,
        DOCUMENT_TYPE_NODE: 10, DOCUMENT_FRAGMENT_NODE: 11,
        DOCUMENT_POSITION_DISCONNECTED: 1, DOCUMENT_POSITION_PRECEDING: 2,
        DOCUMENT_POSITION_FOLLOWING: 4, DOCUMENT_POSITION_CONTAINS: 8,
        DOCUMENT_POSITION_CONTAINED_BY: 16, DOCUMENT_POSITION_IMPLEMENTATION_SPECIFIC: 32
    };
    Object.assign(Node, flags);
    Object.assign(Node.prototype, flags);
    function requireNode(n) {
        if (!isNode(n)) throw TypeError("Expected a node");
        return n;
    }
    Node.prototype.compareDocumentPosition = function(other) {
        requireNode(other);
        if (this === other) return 0;
        if (this.contains(other)) return 16 | 4;
        if (other.contains(this)) return 8 | 2;
        if (this.getRootNode() !== other.getRootNode())
            return 1 | 32 | (handle(this) < handle(other) ? 4 : 2);
        let a = this, b = other;
        while (!a.parentNode.contains(other)) a = a.parentNode;
        while (b.parentNode !== a.parentNode) b = b.parentNode;
        while ((a = a.nextSibling)) if (a === b) return 4;
        return 2;
    };

    // Return the next node outside a subtree without leaving the root.
    function following(node, root) {
        while (node && node !== root) {
            if (node.nextSibling) return node.nextSibling;
            node = node.parentNode;
        }
        return null;
    }
    function preceding(node, root) {
        if (node === root) return null;
        if (!node.previousSibling) return node.parentNode;
        node = node.previousSibling;
        while (node.lastChild) node = node.lastChild;
        return node;
    }
    class Traversal {
        #active = false;
        constructor(root, mask = 0xffffffff, filter = null) {
            Object.defineProperties(this, {
                root: {value: requireNode(root)},
                whatToShow: {value: mask >>> 0},
                filter: {value: filter}
            });
        }
        accept(node) {
            if (this.#active) throw Error("Recursive node filter");
            if (!(this.whatToShow & (1 << (node.nodeType - 1)))) return SKIP;
            const filter = this.filter;
            if (!filter) return ACCEPT;
            this.#active = true;
            try {
                return typeof filter === "function" ? filter(node) : filter.acceptNode(node);
            } finally { this.#active = false; }
        }
    }

    class TreeWalker extends Traversal {
        #current;
        constructor(...args) {
            super(...args);
            this.#current = this.root;
        }
        get currentNode() { return this.#current; }
        set currentNode(node) { this.#current = requireNode(node); }
        parentNode() {
            let n = this.currentNode;
            while (n !== this.root && (n = n.parentNode))
                if (this.accept(n) === ACCEPT) return this.currentNode = n;
            return null;
        }
        // SKIP exposes descendants at the current level. REJECT prunes them.
        #relative(reverse, sibling) {
            const child = reverse ? "lastChild" : "firstChild";
            const next = reverse ? "previousSibling" : "nextSibling";
            let boundary = this.currentNode;
            while (boundary) {
                if (sibling && boundary === this.root) break;
                let n = boundary[sibling ? next : child];
                const stop = sibling ? boundary.parentNode : boundary;
                while (n) {
                    const result = this.accept(n);
                    if (result === ACCEPT) return this.currentNode = n;
                    if (result === SKIP && n[child]) {
                        n = n[child];
                        continue;
                    }
                    while (n && n !== stop && !n[next]) n = n.parentNode;
                    if (!n || n === stop) break;
                    n = n[next];
                }
                if (!sibling || !stop || stop === this.root || this.accept(stop) === ACCEPT) break;
                boundary = stop;
            }
            return null;
        }
        firstChild() { return this.#relative(false, false); }
        lastChild() { return this.#relative(true, false); }
        nextSibling() { return this.#relative(false, true); }
        previousSibling() { return this.#relative(true, true); }
        nextNode() {
            let n = this.currentNode, descend = true;
            while ((n = (descend && n.firstChild) || following(n, this.root))) {
                const result = this.accept(n);
                if (result === ACCEPT) return this.currentNode = n;
                descend = result !== REJECT;
            }
            return null;
        }
        previousNode() {
            let n = this.currentNode;
            while (n && n !== this.root) {
                if (!n.previousSibling) {
                    n = n.parentNode;
                    if (n && this.accept(n) === ACCEPT) return this.currentNode = n;
                    continue;
                }
                n = n.previousSibling;
                let result = this.accept(n);
                while (result !== REJECT && n.lastChild) {
                    n = n.lastChild;
                    result = this.accept(n);
                }
                if (result === ACCEPT) return this.currentNode = n;
            }
            return null;
        }
    }

    const iterators = new Set();
    class NodeIterator extends Traversal {
        #position;
        #candidate;
        constructor(...args) {
            super(...args);
            this.#position = {node: this.root, before: true};
            iterators.add(this);
        }
        get referenceNode() { return this.#position.node; }
        get pointerBeforeReferenceNode() { return this.#position.before; }
        #step(forward) {
            if (this.#candidate) throw Error("Recursive node filter");
            // Filtering can remove either position. Keep the public reference
            // separate until acceptance, and return the original filtered node.
            const cursor = this.#candidate = {...this.#position};
            try {
                while (cursor.node) {
                    const n = cursor.node;
                    if (forward !== cursor.before)
                        cursor.node = forward ? n.firstChild || following(n, this.root) : preceding(n, this.root);
                    cursor.before = !forward;
                    const filtered = cursor.node;
                    if (filtered && this.accept(filtered) === ACCEPT) {
                        this.#position = cursor;
                        return filtered;
                    }
                }
                return null;
            } finally { this.#candidate = null; }
        }
        nextNode() { return this.#step(true); }
        previousNode() { return this.#step(false); }
        removing(n, children) {
            if ((!children && n === this.root) || !this.root.contains(n)) return;
            for (const cursor of [this.#position, this.#candidate]) {
                if (!cursor || (children && n === cursor.node) || !n.contains(cursor.node)) continue;
                const next = cursor.before && following(n, this.root);
                cursor.node = next || (children ? n : preceding(n, this.root));
                cursor.before = !!next;
            }
        }
    }
    window.TreeWalker = TreeWalker;
    window.NodeIterator = NodeIterator;
    Document.prototype.createTreeWalker = function(...args) { return new TreeWalker(...args); };
    Document.prototype.createNodeIterator = function(...args) { return new NodeIterator(...args); };
    return (node, children) => {
        for (const it of iterators) it.removing(node, children);
    };
};
