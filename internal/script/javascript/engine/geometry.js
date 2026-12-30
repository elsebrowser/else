// Points, rectangles, quads and matrices. The writable classes extend the read
// only ones, as in Geometry Interfaces.
((call) => {
    const worker = !!globalThis.workerInfo;
    const zero = value => value === undefined ? 0 : Number(value);
    function dictionary(value) {
        if (value == null) return {};
        if (typeof value !== "object" && typeof value !== "function") throw TypeError("Expected an object");
        return value;
    }
    let setPoint, setRect, cells, flat, setFlat;
    class DOMPointReadOnly {
        #x; #y; #z; #w;
        constructor(x = 0, y = 0, z = 0, w = 1) {
            this.#x = Number(x); this.#y = Number(y); this.#z = Number(z); this.#w = Number(w);
        }
        static { setPoint = {x: (p, v) => { p.#x = v; }, y: (p, v) => { p.#y = v; }, z: (p, v) => { p.#z = v; }, w: (p, v) => { p.#w = v; }}; }
        static fromPoint(init = undefined) { const p = dictionary(init); return new this(p.x, p.y, p.z, p.w); }
        get x() { return this.#x; }
        get y() { return this.#y; }
        get z() { return this.#z; }
        get w() { return this.#w; }
        matrixTransform(init = undefined) {
            const x = this.#x, y = this.#y, z = this.#z, w = this.#w;
            const m = cells(matrixFrom(init));
            return new DOMPoint(...[0, 1, 2, 3].map(i => m[i] * x + m[4+i] * y + m[8+i] * z + m[12+i] * w));
        }
        toJSON() { return {x: this.#x, y: this.#y, z: this.#z, w: this.#w}; }
    }
    class DOMPoint extends DOMPointReadOnly {
        get x() { return super.x; }
        set x(value) { setPoint.x(this, Number(value)); }
        get y() { return super.y; }
        set y(value) { setPoint.y(this, Number(value)); }
        get z() { return super.z; }
        set z(value) { setPoint.z(this, Number(value)); }
        get w() { return super.w; }
        set w(value) { setPoint.w(this, Number(value)); }
    }
    class DOMRectReadOnly {
        #x; #y; #width; #height;
        constructor(x = 0, y = 0, width = 0, height = 0) {
            this.#x = Number(x); this.#y = Number(y); this.#width = Number(width); this.#height = Number(height);
        }
        static { setRect = {x: (r, v) => { r.#x = v; }, y: (r, v) => { r.#y = v; }, width: (r, v) => { r.#width = v; }, height: (r, v) => { r.#height = v; }}; }
        static fromRect(init = undefined) { const r = dictionary(init); return new this(r.x, r.y, r.width, r.height); }
        get x() { return this.#x; }
        get y() { return this.#y; }
        get width() { return this.#width; }
        get height() { return this.#height; }
        get left() { return Math.min(this.#x, this.#x + this.#width); }
        get right() { return Math.max(this.#x, this.#x + this.#width); }
        get top() { return Math.min(this.#y, this.#y + this.#height); }
        get bottom() { return Math.max(this.#y, this.#y + this.#height); }
        toJSON() {
            return {x: this.#x, y: this.#y, width: this.#width, height: this.#height,
                top: this.top, right: this.right, bottom: this.bottom, left: this.left};
        }
    }
    class DOMRect extends DOMRectReadOnly {
        get x() { return super.x; }
        set x(value) { setRect.x(this, Number(value)); }
        get y() { return super.y; }
        set y(value) { setRect.y(this, Number(value)); }
        get width() { return super.width; }
        set width(value) { setRect.width(this, Number(value)); }
        get height() { return super.height; }
        set height(value) { setRect.height(this, Number(value)); }
    }
    let making = false;
    class DOMRectList {
        #rects;
        constructor(rects = []) {
            if (!making) throw TypeError("Illegal constructor");
            this.#rects = rects;
            for (let i = 0; i < rects.length; i++) this[i] = rects[i];
        }
        get length() { return this.#rects.length; }
        item(index) { if (!arguments.length) throw TypeError("Missing index"); return this.#rects[index >>> 0] ?? null; }
    }
    Object.defineProperty(DOMRectList.prototype, Symbol.iterator, {value: Array.prototype.values, configurable: true, writable: true});
    window.rectList = rects => {
        making = true;
        try { return new DOMRectList(rects); } finally { making = false; }
    };
    class DOMQuad {
        #points;
        constructor(p1 = undefined, p2, p3, p4) { this.#points = [p1, p2, p3, p4].map(p => DOMPoint.fromPoint(p)); }
        static fromRect(init = undefined) {
            const r = dictionary(init), x = zero(r.x), y = zero(r.y), width = zero(r.width), height = zero(r.height);
            return new this({x, y}, {x: x + width, y}, {x: x + width, y: y + height}, {x, y: y + height});
        }
        static fromQuad(init = undefined) { const q = dictionary(init); return new this(q.p1, q.p2, q.p3, q.p4); }
        get p1() { return this.#points[0]; }
        get p2() { return this.#points[1]; }
        get p3() { return this.#points[2]; }
        get p4() { return this.#points[3]; }
        getBounds() {
            const xs = this.#points.map(p => p.x), ys = this.#points.map(p => p.y);
            const x = Math.min(...xs), y = Math.min(...ys);
            return new DOMRect(x, y, Math.max(...xs) - x, Math.max(...ys) - y);
        }
        toJSON() { const [p1, p2, p3, p4] = this.#points; return {p1, p2, p3, p4}; }
    }

    // A matrix holds its columns one after another, the translation last.
    const identity = [1,0,0,0, 0,1,0,0, 0,0,1,0, 0,0,0,1];
    const plane = [0, 1, 4, 5, 12, 13], letters = "abcdef";
    const names = identity.map((_, i) => `m${1 + (i >> 2)}${1 + i % 4}`);
    function times(a, b) {
        const out = new Array(16);
        for (let column = 0; column < 16; column += 4) for (let row = 0; row < 4; row++)
            out[column+row] = a[row] * b[column] + a[4+row] * b[column+1] + a[8+row] * b[column+2] + a[12+row] * b[column+3];
        return out;
    }
    function parse(text) {
        const bad = () => { throw new DOMException("The text is not a transform", "SyntaxError"); };
        if (text === "") return [identity, true];
        const match = /^\s*matrix(3d)?\(([^()]*)\)\s*$/i.exec(text), values = match?.[2].split(",").map(s => s.trim());
        if (match) {
            if (values.length !== (match[1] ? 16 : 6) || !values.every(s => /^[+-]?(?:\d*\.\d+|\d+)(?:e[+-]?\d+)?$/i.test(s) && Number.isFinite(Number(s)))) bad();
            return spread(values.map(Number));
        }
        const read = call("transform", 1, text, "");
        return read ? [read.slice(0, 16), read[16] === 0] : bad();
    }
    function spread(values) {
        if (values.length === 16) return [values, false];
        const out = [...identity];
        plane.forEach((index, i) => { out[index] = values[i]; });
        return [out, true];
    }
    // The matrix that a dictionary describes, which can name parts two ways.
    function matrixFrom(init, type = DOMMatrixReadOnly) {
        const from = dictionary(init);
        const values = names.map((name, i) => {
            const long = from[name] === undefined ? undefined : Number(from[name]);
            const at = plane.indexOf(i);
            if (at < 0) return long ?? identity[i];
            const short = from[letters[at]] === undefined ? undefined : Number(from[letters[at]]);
            if (long !== undefined && short !== undefined && !(long === short || Number.isNaN(long) && Number.isNaN(short)))
                throw TypeError(`${name} and ${letters[at]} differ`);
            return long ?? short ?? identity[i];
        });
        const deep = values.some((v, i) => !plane.includes(i) && v !== identity[i]);
        if (from.is2D && deep) throw TypeError("The matrix is not a flat one");
        const m = new type();
        const is2D = from.is2D === undefined ? !deep : Boolean(from.is2D);
        cells(m).splice(0, 16, ...is2D ? values.map((v, i) => plane.includes(i) ? v : identity[i]) : values);
        setFlat(m, is2D);
        return m;
    }
    function turn(x, y, z, degrees) {
        const length = Math.hypot(x, y, z);
        if (!length) return identity;
        x /= length; y /= length; z /= length;
        const half = degrees * Math.PI / 360, sc = Math.sin(half) * Math.cos(half), sq = Math.sin(half) ** 2;
        return [1 - 2*(y*y + z*z)*sq, 2*(x*y*sq + z*sc), 2*(x*z*sq - y*sc), 0,
            2*(x*y*sq - z*sc), 1 - 2*(x*x + z*z)*sq, 2*(y*z*sq + x*sc), 0,
            2*(x*z*sq + y*sc), 2*(y*z*sq - x*sc), 1 - 2*(x*x + y*y)*sq, 0, 0, 0, 0, 1];
    }
    const moved = (x, y, z) => [1,0,0,0, 0,1,0,0, 0,0,1,0, x,y,z,1];
    const sized = (x, y, z) => [x,0,0,0, 0,y,0,0, 0,0,z,0, 0,0,0,1];
    const slanted = (x, y) => [1,Math.tan(y * Math.PI / 180),0,0, Math.tan(x * Math.PI / 180),1,0,0, 0,0,1,0, 0,0,0,1];
    // Rows are cleared one at a time, from the largest pivot.
    function mutableCopy(matrix) {
        const out = new DOMMatrix(cells(matrix));
        setFlat(out, flat(matrix));
        return out;
    }
    function inverse(m) {
        // For an affine transform, invert the linear part and translation
        // together, dividing each cofactor by the determinant only once.
        if (!m[3] && !m[7] && !m[11] && m[15] === 1) {
            const [a,b,c,, d,e,f,, g,h,i,, x,y,z] = m;
            const rows = [[e*i-f*h, g*f-d*i, d*h-g*e],
                          [h*c-b*i, a*i-g*c, g*b-a*h],
                          [b*f-e*c, d*c-a*f, a*e-d*b]];
            const det = a*rows[0][0] + b*rows[0][1] + c*rows[0][2];
            if (det && Number.isFinite(det) && m.every(Number.isFinite)) {
                const out = [...identity];
                rows.forEach(([u,v,w], r) => {
                    out[r] = u/det; out[r+4] = v/det; out[r+8] = w/det;
                    out[r+12] = -(u*x + v*y + w*z)/det;
                });
                if (out.every(Number.isFinite)) return out;
            }
        }
        const rows = [0, 1, 2, 3].map(r => [0, 1, 2, 3].map(c => m[c*4+r]).concat([0, 1, 2, 3].map(c => Number(c === r))));
        for (let i = 0; i < 4; i++) {
            let best = i;
            for (let r = i + 1; r < 4; r++) if (Math.abs(rows[r][i]) > Math.abs(rows[best][i])) best = r;
            if (!rows[best][i] || !Number.isFinite(rows[best][i])) return null;
            [rows[i], rows[best]] = [rows[best], rows[i]];
            const pivot = rows[i][i];
            rows[i] = rows[i].map(v => v / pivot);
            for (let r = 0; r < 4; r++) if (r !== i && rows[r][i]) {
                const by = rows[r][i];
                rows[r] = rows[r].map((v, c) => v - by * rows[i][c]);
            }
        }
        return identity.map((_, i) => rows[i % 4][4 + (i >> 2)]);
    }
    class DOMMatrixReadOnly {
        #values;
        #flat = true;
        constructor(init = undefined) {
            let read = [identity, true];
            if (init !== undefined) {
                if (init !== null && typeof init === "object" && typeof init[Symbol.iterator] === "function") {
                    const values = Array.from(init, Number);
                    if (values.length !== 6 && values.length !== 16) throw TypeError("Expected six or sixteen values");
                    read = spread(values);
                } else if (worker) throw TypeError("Expected a sequence of numbers");
                else read = parse(String(init));
            }
            this.#values = [...read[0]];
            this.#flat = read[1];
        }
        static {
            cells = m => m.#values;
            flat = m => m.#flat;
            setFlat = (m, value) => { m.#flat = value; };
            names.forEach((name, i) => {
                for (const key of plane.includes(i) ? [name, letters[plane.indexOf(i)]] : [name]) {
                    const descriptor = Object.getOwnPropertyDescriptor({
                        get [key]() { return cells(this)[i]; },
                    }, key);
                    Object.defineProperty(this.prototype, key, descriptor);
                }
            });
        }
        static fromMatrix(init = undefined) { return matrixFrom(init, this); }
        static fromFloat32Array(array) {
            if (!(array instanceof Float32Array)) throw TypeError("Expected a Float32Array");
            return new this(array);
        }
        static fromFloat64Array(array) {
            if (!(array instanceof Float64Array)) throw TypeError("Expected a Float64Array");
            return new this(array);
        }
        get is2D() { return this.#flat; }
        get isIdentity() { return this.#values.every((v, i) => v === identity[i]); }
        scaleNonUniform(x = 1, y = 1) { return mutableCopy(this).scaleSelf(x, y); }
        flipX() { return mutableCopy(this).scaleSelf(-1, 1); }
        flipY() { return mutableCopy(this).scaleSelf(1, -1); }
        inverse() { return mutableCopy(this).invertSelf(); }
        transformPoint(point = undefined) { cells(this); return DOMPoint.fromPoint(point).matrixTransform(this); }
        toFloat32Array() { return new Float32Array(this.#values); }
        toFloat64Array() { return new Float64Array(this.#values); }
        toJSON() {
            cells(this);
            const out = {};
            for (const key of [...letters, ...names, "is2D", "isIdentity"]) out[key] = this[key];
            return out;
        }
        toString() {
            const values = this.#flat ? plane.map(i => this.#values[i]) : this.#values;
            if (!values.every(Number.isFinite)) throw new DOMException("The matrix has a value that is not finite", "InvalidStateError");
            return `${this.#flat ? "matrix" : "matrix3d"}(${values.join(", ")})`;
        }
    }
    class DOMMatrix extends DOMMatrixReadOnly {
        static {
            names.forEach((name, i) => {
                for (const key of plane.includes(i) ? [name, letters[plane.indexOf(i)]] : [name]) {
                    const descriptor = Object.getOwnPropertyDescriptor({
                        get [key]() { return cells(this)[i]; },
                        set [key](value) {
                            cells(this)[i] = Number(value);
                            if (!plane.includes(i) && cells(this)[i] !== identity[i]) setFlat(this, false);
                        }
                    }, key);
                    Object.defineProperty(this.prototype, key, descriptor);
                }
            });
        }
        #by(values, deep = false) {
            cells(this).splice(0, 16, ...times(cells(this), values));
            if (deep) setFlat(this, false);
            return this;
        }
        multiplySelf(other = undefined) {
            const m = matrixFrom(other);
            return this.#by(cells(m), !flat(m));
        }
        preMultiplySelf(other = undefined) {
            const m = matrixFrom(other);
            cells(this).splice(0, 16, ...times(cells(m), cells(this)));
            if (!flat(m)) setFlat(this, false);
            return this;
        }
        translateSelf(x = 0, y = 0, z = 0) { return this.#by(moved(Number(x), Number(y), Number(z)), Number(z) !== 0); }
        scaleSelf(x = 1, y = x, z = 1, originX = 0, originY = 0, originZ = 0) {
            const [ox, oy, oz] = [originX, originY, originZ].map(Number);
            this.#by(moved(ox, oy, oz), oz !== 0).#by(sized(Number(x), Number(y), Number(z)), Number(z) !== 1);
            return this.#by(moved(-ox, -oy, -oz));
        }
        scale3dSelf(scale = 1, originX = 0, originY = 0, originZ = 0) { return this.scaleSelf(scale, scale, scale, originX, originY, originZ); }
        rotateSelf(x = 0, y = undefined, z = undefined) {
            if (y === undefined && z === undefined) return this.#by(turn(0, 0, 1, Number(x)));
            [x, y, z] = [x, y, z].map(zero);
            return this.#by(turn(0, 0, 1, z)).#by(turn(0, 1, 0, y)).#by(turn(1, 0, 0, x), x !== 0 || y !== 0);
        }
        rotateFromVectorSelf(x = 0, y = 0) { return this.#by(turn(0, 0, 1, Math.atan2(Number(y), Number(x)) * 180 / Math.PI)); }
        rotateAxisAngleSelf(x = 0, y = 0, z = 0, angle = 0) { return this.#by(turn(Number(x), Number(y), Number(z), Number(angle)), Number(x) !== 0 || Number(y) !== 0); }
        skewXSelf(x = 0) { return this.#by(slanted(Number(x), 0)); }
        skewYSelf(y = 0) { return this.#by(slanted(0, Number(y))); }
        invertSelf() {
            const out = inverse(cells(this));
            if (!out) setFlat(this, false);
            cells(this).splice(0, 16, ...out ?? identity.map(() => NaN));
            return this;
        }
        setMatrixValue(text) {
            cells(this);
            if (!arguments.length) throw TypeError("Missing transform");
            const [values, is2D] = parse(String(text));
            cells(this).splice(0, 16, ...values);
            setFlat(this, is2D);
            return this;
        }
    }
    // Each of these gives a new matrix, where the one ending Self changes its own.
    for (const name of ["multiply", "translate", "scale", "scale3d", "rotate", "rotateFromVector", "rotateAxisAngle", "skewX", "skewY"])
        Object.defineProperty(DOMMatrixReadOnly.prototype, name, {configurable: true, writable: true, enumerable: true,
            value: {[name](...args) { return mutableCopy(this)[`${name}Self`](...args); }}[name]});
    for (const type of [DOMPointReadOnly, DOMPoint, DOMRectReadOnly, DOMRect, DOMRectList, DOMQuad, DOMMatrixReadOnly, DOMMatrix]) {
        // IDL operations are enumerable and mutable interfaces redeclare their factories.
        const base = Object.getPrototypeOf(type);
        if (base !== Function.prototype) {
            for (const name of Object.keys(base))
                Object.defineProperty(type, name, {value: base[name], writable: true, configurable: true, enumerable: true});
        }
        for (const name of Object.getOwnPropertyNames(type)) {
            if (name.startsWith("from")) Object.defineProperty(type, name, {enumerable: true});
        }
        for (const name of Object.getOwnPropertyNames(type.prototype)) {
            if (name !== "constructor") Object.defineProperty(type.prototype, name, {enumerable: true});
        }
        Object.defineProperty(window, type.name, {value: type, configurable: true, writable: true});
        Object.defineProperty(type.prototype, Symbol.toStringTag, {value: type.name, configurable: true});
    }
    if (worker) {
        delete DOMMatrixReadOnly.prototype.toString;
        delete DOMMatrix.prototype.setMatrixValue;
    } else {
        for (const [name, value] of Object.entries({SVGPoint: DOMPoint, SVGRect: DOMRect, SVGMatrix: DOMMatrix, WebKitCSSMatrix: DOMMatrix}))
            Object.defineProperty(window, name, {value, configurable: true, writable: true});
    }
})(domCall);
