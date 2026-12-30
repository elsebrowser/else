    const svgFunctions = {matrix: [1,[6]], translate: [2,[1,2]], scale: [3,[1,2]], rotate: [4,[1,3]], skewX: [5,[1]], skewY: [6,[1]]};
    const svgTransforms = new WeakMap();
    // Each transform keeps its function, and the list that its changes are written to.
    class SVGTransform {
        constructor(name = "matrix", args = [1,0,0,1,0,0]) { svgTransforms.set(this, {name, args}); }
        get type() { return svgFunctions[svgTransforms.get(this).name][0]; }
        get angle() {
            const {name, args} = svgTransforms.get(this);
            return name === "rotate" || name.startsWith("skew") ? args[0] : 0;
        }
        get matrix() {
            const {name, args: [a, b, c, d, e, f]} = svgTransforms.get(this), m = new DOMMatrix();
            switch (name) {
            case "translate": return m.translate(a, b ?? 0);
            case "scale": return m.scale(a, b ?? a);
            case "rotate": return m.translate(b ?? 0, c ?? 0).rotate(a).translate(-(b ?? 0), -(c ?? 0));
            case "skewX": return m.skewX(a);
            case "skewY": return m.skewY(a);
            }
            return new DOMMatrix([a, b, c, d, e, f]);
        }
        setMatrix(m = {}) {
            const {a, b, c, d, e, f} = DOMMatrix.fromMatrix(m);
            changeTransform(this, "matrix", [a, b, c, d, e, f]);
        }
        setTranslate(x, y) { changeTransform(this, "translate", [x, y]); }
        setScale(x, y) { changeTransform(this, "scale", [x, y]); }
        setRotate(angle, x, y) { changeTransform(this, "rotate", [angle, x, y]); }
        setSkewX(angle) { changeTransform(this, "skewX", [angle]); }
        setSkewY(angle) { changeTransform(this, "skewY", [angle]); }
    }
    ["UNKNOWN","MATRIX","TRANSLATE","SCALE","ROTATE","SKEWX","SKEWY"].forEach((name, value) => {
        for (const target of [SVGTransform, SVGTransform.prototype])
            Object.defineProperty(target, "SVG_TRANSFORM_" + name, {value, enumerable:true});
    });
    function changeTransform(item, name, args) {
        args = args.map(Number);
        if (!args.every(Number.isFinite)) throw TypeError("Expected finite numbers");
        const own = svgTransforms.get(item);
        Object.assign(own, {name, args});
        if (own.list) writeTransforms(own.list);
    }
    const svgLists = new WeakMap();
    function writeTransforms(list) {
        const own = svgLists.get(list);
        own.text = own.items.map(item => {
            const {name, args} = svgTransforms.get(item);
            return name + "(" + args.join(", ") + ")";
        }).join(" ");
        own.node.setAttribute(own.name, own.text);
    }
    function readTransforms(list) {
        const own = svgLists.get(list), text = own.node.getAttribute(own.name) ?? "";
        if (own.text === text) return own.items;
        own.items.forEach(item => { svgTransforms.get(item).list = null; });
        own.text = text;
        own.items = [];
        const number = "[+-]?(?:\\d+\\.?\\d*|\\.\\d+)(?:e[+-]?\\d+)?";
        const one = new RegExp("[\\s,]*(matrix|translate|scale|rotate|skewX|skewY)\\s*\\(\\s*(" + number + "(?:\\s*,?\\s*" + number + ")*)\\s*\\)", "iy");
        while (text.slice(one.lastIndex).trim()) {
            const found = one.exec(text), name = found?.[1], args = found?.[2].match(new RegExp(number, "gi")).map(Number);
            if (!svgFunctions[name]?.[1].includes(args.length)) return own.items = [];
            const item = new SVGTransform(name, args);
            svgTransforms.get(item).list = list;
            own.items.push(item);
        }
        return own.items;
    }
    function heldTransform(list, item) {
        if (!(item instanceof SVGTransform)) throw TypeError("Expected an SVGTransform");
        const own = svgTransforms.get(item);
        if (own.list) item = new SVGTransform(own.name, [...own.args]);
        svgTransforms.get(item).list = list;
        return item;
    }
    function transformAt(list, index) {
        const items = readTransforms(list), i = index >>> 0;
        if (i >= items.length) throw new DOMException("There is no such transform", "IndexSizeError");
        return i;
    }
    class SVGTransformList {
        constructor(node, name) { svgLists.set(this, {node, name, items: [], text: ""}); }
        get length() { return readTransforms(this).length; }
        get numberOfItems() { return this.length; }
        getItem(index) { return svgLists.get(this).items[transformAt(this, index)]; }
        clear() { replaceTransforms(this, 0, Infinity); }
        initialize(item) { return replaceTransforms(this, 0, Infinity, item); }
        appendItem(item) { return replaceTransforms(this, this.length, 0, item); }
        insertItemBefore(item, index) { return replaceTransforms(this, Math.min(index >>> 0, this.length), 0, item); }
        replaceItem(item, index) { return replaceTransforms(this, transformAt(this, index), 1, item); }
        removeItem(index) {
            const item = this.getItem(index);
            replaceTransforms(this, index >>> 0, 1);
            return item;
        }
        createSVGTransformFromMatrix(matrix) {
            const item = new SVGTransform();
            item.setMatrix(matrix);
            return item;
        }
        consolidate() {
            const items = readTransforms(this);
            if (!items.length) return null;
            return this.initialize(this.createSVGTransformFromMatrix(items.reduce((m, item) => m.multiply(item.matrix), new DOMMatrix())));
        }
        *[Symbol.iterator]() { yield* readTransforms(this); }
    }
    function replaceTransforms(list, at, count, item) {
        const items = readTransforms(list), added = item === undefined ? [] : [heldTransform(list, item)];
        for (const old of items.splice(at, count, ...added)) svgTransforms.get(old).list = null;
        writeTransforms(list);
        return added[0];
    }
    const animatedTransforms = new WeakMap();
    class SVGAnimatedTransformList {
        constructor(node, name) {
            const list = new SVGTransformList(node, name);
            Object.defineProperties(this, {baseVal: {value: list}, animVal: {value: list}});
        }
    }
    Object.assign(window, {SVGTransform, SVGTransformList, SVGAnimatedTransformList});
    class SVGGraphicsElement extends HTMLElement {
        get transform() {
            if (!animatedTransforms.has(this)) animatedTransforms.set(this, new SVGAnimatedTransformList(this, "transform"));
            return animatedTransforms.get(this);
        }
        get ownerSVGElement() { return this.parentElement?.closest("svg") ?? null; }
        getCTM() {
            const matrix = invoke(this,"measure","svgMatrix");
            return matrix ? new DOMMatrix(matrix) : null;
        }
        getScreenCTM() {
            let root = this;
            while (root.ownerSVGElement) root = root.ownerSVGElement;
            const rect = root.getBoundingClientRect(), matrix = this.getCTM();
            return matrix && new DOMMatrix().translate(rect.left,rect.top).multiply(matrix);
        }
        getBBox() { return new DOMRect(...invoke(this, "measure", "extent")); }
    }
    window.SVGGraphicsElement = SVGGraphicsElement;
    const svgClocks = new WeakMap();
    function svgRegion(el,rect,enclose) {
        if (!(el instanceof SVGGraphicsElement) || !el.isConnected || !(rect.width>0 && rect.height>0)) return false;
        if (el instanceof SVGGeometryElement)
            return invoke(el,"svgGeometry",enclose ? "enclose" : "intersect",[rect.x,rect.y,rect.width,rect.height].join(","));
        const shapes = Array.from(el.querySelectorAll("path,rect,circle,ellipse,line,polygon,polyline"));
        return shapes.length>0 && shapes[enclose ? "every" : "some"](child => svgRegion(child,rect,enclose));
    }
    function svgRegionList(root,rect,reference,enclose) {
        const scope = reference && root.contains(reference) ? reference : root;
        return staticList(Array.from(scope.querySelectorAll("path,rect,circle,ellipse,line,polygon,polyline"))
            .filter(el => !el.closest("defs,symbol") && svgRegion(el,rect,enclose)));
    }
    class SVGSVGElement extends SVGGraphicsElement {
        createSVGRect() { return new DOMRect(); }
        createSVGPoint() { return new DOMPoint(); }
        createSVGMatrix() { return new DOMMatrix(); }
        createSVGTransform() { return new SVGTransform(); }
        createSVGTransformFromMatrix(matrix) {
            const item = new SVGTransform();
            item.setMatrix(matrix);
            return item;
        }
        checkIntersection(el,rect) { return svgRegion(el,rect,false); }
        checkEnclosure(el,rect) { return svgRegion(el,rect,true); }
        getIntersectionList(rect,reference) { return svgRegionList(this,rect,reference,false); }
        getEnclosureList(rect,reference) { return svgRegionList(this,rect,reference,true); }
        getCurrentTime() {
            const clock = svgClocks.get(this);
            return clock?.paused ? clock.time : (clock?.time || 0) + (performance.now() - (clock?.start || 0)) / 1000;
        }
        animationsPaused() { return !!svgClocks.get(this)?.paused; }
        setCurrentTime(time) {
            if (!Number.isFinite(+time)) throw TypeError("Invalid animation time");
            svgClocks.set(this, {time: Math.max(0, +time), start: performance.now(), paused: this.animationsPaused()});
        }
        pauseAnimations() {
            this.setCurrentTime(this.getCurrentTime());
            svgClocks.get(this).paused = true;
        }
        unpauseAnimations() {
            this.setCurrentTime(this.getCurrentTime());
            svgClocks.get(this).paused = false;
        }
    }
    const lengthUnits = [null, "", "%", "em", "ex", "px", "cm", "mm", "in", "pt", "pc"];
    const svgLengths = new WeakMap();
    function seconds(text) {
        if (!text) return 0;
        return text.endsWith("ms") ? Number(text.slice(0,-2))/1000 : Number(text.replace(/s$/, ""));
    }
    class SVGLength {
        constructor(node, name, animated) { svgLengths.set(this, {node, name, animated}); }
        get unitType() {
            const {node, name} = svgLengths.get(this);
            const unit = (node.getAttribute(name) || "0").trim().match(/^[+-]?(?:\d+\.?\d*|\.\d+)(?:e[+-]?\d+)?([a-z]*|%)$/i);
            return Math.max(0, lengthUnits.indexOf(unit?.[1].toLowerCase()));
        }
        get value() {
            const {node, name, animated} = svgLengths.get(this);
            const svg = node.closest("svg");
            function resolve(raw) {
                const axis = name === "width" ? "clientWidth" : "clientHeight";
                return invoke(node, "svgLength", raw || "0", raw?.includes("%") ? svg?.[axis] || 0 : 0);
            }
            const base = resolve(node.getAttribute(name));
            if (animated && svg) {
                for (const a of node.children) {
                    if (a.localName !== "animate" || a.getAttribute("attributeName") !== name || !a.hasAttribute("to")) continue;
                    const elapsed = svg.getCurrentTime() - seconds(a.getAttribute("begin"));
                    const duration = seconds(a.getAttribute("dur"));
                    if (!(elapsed >= 0 && duration > 0) || (elapsed >= duration && a.getAttribute("fill") !== "freeze")) continue;
                    const from = a.hasAttribute("from") ? resolve(a.getAttribute("from")) : base;
                    return from + (resolve(a.getAttribute("to")) - from) * Math.min(1, elapsed / duration);
                }
            }
            return base;
        }
        set value(v) {
            const {node, name, animated} = svgLengths.get(this);
            if (animated) throw new DOMException("Read-only animated length", "NoModificationAllowedError");
            if (!Number.isFinite(+v)) throw TypeError("Invalid length");
            const unit = lengthUnits[this.unitType];
            const scale = unit && unit !== "%" ? invoke(node, "svgLength", "1" + unit, 0) : 0;
            node.setAttribute(name, scale ? (+v / scale) + unit : String(+v));
        }
    }
    ["UNKNOWN","NUMBER","PERCENTAGE","EMS","EXS","PX","CM","MM","IN","PT","PC"].forEach((name, value) => {
        for (const target of [SVGLength, SVGLength.prototype])
            Object.defineProperty(target, "SVG_LENGTHTYPE_" + name, {value, enumerable:true});
    });
    class SVGAnimatedLength {
        constructor(node, name) {
            Object.defineProperties(this, {
                baseVal: {value: new SVGLength(node, name, false)},
                animVal: {value: new SVGLength(node, name, true)}
            });
        }
    }
    const rectLengths = new WeakMap();
    function rectLength(node, name) {
        if (!rectLengths.has(node)) rectLengths.set(node, {});
        return rectLengths.get(node)[name] ??= new SVGAnimatedLength(node, name);
    }
    class SVGGeometryElement extends SVGGraphicsElement {
        getTotalLength() { return invoke(this,"svgGeometry","length",""); }
        getPointAtLength(distance) {
            if (!Number.isFinite(+distance)) throw TypeError("Expected a finite distance");
            const point = invoke(this,"svgGeometry","point",String(+distance));
            if (!point) throw new DOMException("Empty path","InvalidStateError");
            return new DOMPoint(...point);
        }
        isPointInStroke(point) { return svgContains(this,"stroke",point); }
        isPointInFill(point) { return svgContains(this,"fill",point); }
    }
    function svgContains(el,op,point) {
        const x = Number(point?.x ?? 0), y = Number(point?.y ?? 0);
        return Number.isFinite(x) && Number.isFinite(y) && invoke(el,"svgGeometry",op,x+","+y);
    }
    class SVGPathElement extends SVGGeometryElement {}
    Object.assign(window,{SVGGeometryElement,SVGPathElement});
    class SVGRectElement extends SVGGeometryElement {
        get width() { return rectLength(this, "width"); }
        get height() { return rectLength(this, "height"); }
    }
    Object.assign(window, {SVGSVGElement, SVGRectElement, SVGLength, SVGAnimatedLength});
    class SVGTextContentElement extends SVGGraphicsElement {
        getCharNumAtPosition(point = {}) {
            const x = Number(point.x ?? 0), y = Number(point.y ?? 0);
            return invoke(this,"measure","characters").findIndex(([left,base,right,up,down]) =>
                x >= Math.min(left,right) && x <= Math.max(left,right) && y >= base - up && y <= base + down);
        }
        getNumberOfChars() { return invoke(this, "measure", "characters").length; }
        getComputedTextLength() { return invoke(this, "measure", "characters").reduce((sum, [x, , end]) => sum + end - x, 0); }
        getStartPositionOfChar(index) { return characterAt(this, index, 0); }
        getEndPositionOfChar(index) { return characterAt(this, index, 2); }
    }
    function characterAt(el, index, edge) {
        const at = invoke(el, "measure", "characters")[index >>> 0];
        if (!at) throw new DOMException("There is no such character", "IndexSizeError");
        return new DOMPoint(at[edge], at[1]);
    }
    window.SVGTextContentElement = SVGTextContentElement;
