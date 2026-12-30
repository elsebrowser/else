// Typed values of CSS properties, and the maps of them that elements and
// rules have. Every map reads and writes the text that the style of its owner
// has, so there is only one copy of it.
((call, {invoke, computedStyle, hasProperty, longhands, storedStyles, isElement}) => {
    delete window.typedStyles;
    const token = {}, wide = /^(initial|inherit|unset|revert|revert-layer|revert-rule)$/i;
    const illegal = () => { throw TypeError("Illegal constructor"); };
    const fail = text => { throw TypeError(text); };
    const wrong = text => { throw new DOMException(text, "SyntaxError"); };
    const origin = new WeakMap(); // the property that a parsed value is of
    const texts = new WeakMap();

    class CSSStyleValue {
        constructor(key = null, text) {
            if (new.target === CSSStyleValue || new.target === CSSImageValue) {
                if (key !== token) illegal();
                texts.set(this, text);
            }
        }
        static parse(property, text) {
            if (arguments.length < 2) fail("Expected a property and its value");
            return parseAll(property, text)[0];
        }
        static parseAll(property, text) {
            if (arguments.length < 2) fail("Expected a property and its value");
            return parseAll(property, text);
        }
        toString() { return texts.get(this) ?? illegal(); }
    }
    class CSSImageValue extends CSSStyleValue {}
    class CSSKeywordValue extends CSSStyleValue {
        #value;
        constructor(value) { super(); this.value = value; }
        get value() { return this.#value; }
        set value(value) {
            if (!(value = String(value))) fail("A keyword cannot be empty");
            this.#value = value;
        }
        toString() { return CSS.escape(this.#value); }
    }

    // A list whose entries a script can read and replace by number.
    const lists = new WeakMap(), checks = new WeakMap();
    const isIndex = key => typeof key === "string" && /^(0|[1-9]\d*)$/.test(key);
    const listHandler = {
        get: (target, key, self) => isIndex(key) ? lists.get(self)[key] : Reflect.get(target, key, self),
        has: (target, key) => isIndex(key) ? key < lists.get(target).length : Reflect.has(target, key),
        set(target, key, value, self) {
            if (!isIndex(key)) return Reflect.set(target, key, value, self);
            const list = lists.get(target);
            if (key > list.length) throw RangeError("The index is past the end of the list");
            list[key] = checks.get(target)(value);
            return true;
        },
        ownKeys: target => [...lists.get(target).keys()].map(String).concat(Reflect.ownKeys(target)),
        getOwnPropertyDescriptor: (target, key) => isIndex(key) && key < lists.get(target).length ?
            {value: lists.get(target)[key], writable: true, enumerable: true, configurable: true} : Reflect.getOwnPropertyDescriptor(target, key),
    };
    function listed(target, list, check) {
        const proxy = new Proxy(target, listHandler);
        for (const key of [target, proxy]) { lists.set(key, list); checks.set(key, check); }
        return proxy;
    }
    function iterable(type) {
        Object.defineProperty(type.prototype, "length", {
            get() { return lists.get(this).length; }, configurable: true, enumerable: true
        });
        for (const key of ["entries", "keys", "values", "forEach"])
            Object.defineProperty(type.prototype, key, {value: Array.prototype[key], writable: true, enumerable: true, configurable: true});
        Object.defineProperty(type.prototype, Symbol.iterator, {value: type.prototype.values, writable: true, configurable: true});
    }

    class CSSVariableReferenceValue {
        #variable; #fallback;
        constructor(variable, fallback = null) {
            this.variable = variable;
            if (fallback !== null && !(fallback instanceof CSSUnparsedValue)) fail("Expected a CSSUnparsedValue");
            this.#fallback = fallback;
        }
        get variable() { return this.#variable; }
        set variable(value) {
            if (!/^--[^]/.test(value = String(value))) fail("Expected the name of a custom property");
            this.#variable = value;
        }
        get fallback() { return this.#fallback; }
    }
    class CSSUnparsedValue extends CSSStyleValue {
        constructor(members) {
            super();
            if (members === null || typeof members !== "object") fail("Expected a list");
            const check = member => member instanceof CSSVariableReferenceValue ? member : String(member);
            return listed(this, Array.from(members, check), check);
        }
        toString() {
            // A comment keeps words apart that would be read as one.
            return lists.get(this).map(part => typeof part === "string" ? part : `var(${part.variable}${part.fallback ? "," + part.fallback : ""})`)
                .reduce((text, part) => text + (/[\w-]$/.test(text) && /^[\w-]/.test(part) ? "/**/" : "") + part, "");
        }
    }
    iterable(CSSUnparsedValue);

    // Each unit is a number of the first one of its kind.
    const inch = 96, fixed = {
        length: {px: 1, cm: inch / 2.54, mm: inch / 25.4, q: inch / 101.6, in: inch, pt: inch / 72, pc: inch / 6},
        angle: {deg: 1, grad: .9, rad: 180 / Math.PI, turn: 360},
        time: {s: 1, ms: .001}, frequency: {hz: 1, khz: 1000}, resolution: {dppx: 1, x: 1, dpi: 1 / inch, dpcm: 2.54 / inch}, flex: {fr: 1},
        percent: {percent: 1},
    };
    const kinds = new Map([["number", ""]]);
    for (const [kind, units] of Object.entries(fixed)) for (const unit of Object.keys(units)) kinds.set(unit, kind);
    for (const unit of ["em", "ex", "ch", "ic", "cap", "lh"]) kinds.set(unit, "length").set("r" + unit, "length");
    for (const size of ["", "s", "l", "d"]) for (const side of ["vw", "vh", "vi", "vb", "vmin", "vmax"]) kinds.set(size + side, "length");
    for (const side of ["cqw", "cqh", "cqi", "cqb", "cqmin", "cqmax"]) kinds.set(side, "length");
    const suffix = unit => unit === "number" ? "" : unit === "percent" ? "%" : unit;
    // What one of a unit is in the first unit of its kind, if that is fixed.
    const canonical = unit => {
        const kind = kinds.get(unit.toLowerCase()), size = fixed[kind]?.[unit.toLowerCase()];
        return size === undefined ? [unit, 1] : [Object.keys(fixed[kind])[0], size];
    };

    // A type maps each kind to its power, and has the kind that a percentage
    // stands for in it.
    const typeOf = unit => {
        const kind = kinds.get(unit.toLowerCase());
        return kind ? {[kind]: 1} : {};
    };
    const powers = type => Object.entries(type).filter(([kind, power]) => kind !== "percentHint" && power);
    function hinted(type, hint) {
        const out = {...type, percentHint: hint};
        if (hint !== "percent" && out.percent) {
            out[hint] = (out[hint] ?? 0) + out.percent;
            out.percent = 0;
        }
        return out;
    }
    const sameType = (a, b) => [...powers(a), ...powers(b)].every(([kind]) => (a[kind] ?? 0) === (b[kind] ?? 0));
    function agree(a, b) {
        if (a.percentHint && b.percentHint && a.percentHint !== b.percentHint) return null;
        const hint = a.percentHint || b.percentHint;
        return hint ? [hinted(a, hint), hinted(b, hint)] : [a, b];
    }
    function addTypes(a, b) {
        const pair = agree(a, b);
        if (!pair) return null;
        [a, b] = pair;
        if (sameType(a, b)) return a;
        if ((a.percent || b.percent) && [...powers(a), ...powers(b)].some(([kind]) => kind !== "percent"))
            for (const kind of Object.keys(fixed)) if (kind !== "percent") {
                const [x, y] = [hinted(a, kind), hinted(b, kind)];
                if (sameType(x, y)) return x;
            }
        return null;
    }
    function multiplyTypes(a, b) {
        const pair = agree(a, b);
        if (!pair) return null;
        const out = {...pair[0]};
        for (const [kind, power] of powers(pair[1])) out[kind] = (out[kind] ?? 0) + power;
        return out;
    }
    const inverted = type => Object.fromEntries(Object.entries(type).map(([kind, power]) => [kind, kind === "percentHint" ? power : -power]));

    const numeric = value => value instanceof CSSNumericValue ? value : typeof value === "object" || typeof value === "string" && !value.trim() || Number.isNaN(Number(value)) ?
        fail("Expected a number or a CSSNumericValue") : new CSSUnitValue(value, "number");
    const all = values => values.map(numeric);
    const sameUnit = values => values.every(v => v instanceof CSSUnitValue && v.unit === values[0].unit);
    function mixed(values, combine) {
        return values.map(v => types(v)).reduce((a, b) => a && combine(a, b)) ?? fail("The types of the values do not go together");
    }
    let types, summed;
    const extended = (self, type, values) => [...(self instanceof type ? self.values : [self]), ...values];
    class CSSNumericValue extends CSSStyleValue {
        constructor(key = null) { if (key !== token) illegal(); super(); }
        static parse(text) {
            if (!arguments.length) fail("Expected a value");
            return readNumber(String(text).trim(), true) ?? wrong("The text is not a number");
        }
        add(...values) {
            values = extended(this, CSSMathSum, all(values));
            return sameUnit(values) ? new CSSUnitValue(values.reduce((sum, v) => sum + v.value, 0), values[0].unit) : new CSSMathSum(...values);
        }
        sub(...values) { return this.add(...all(values).map(negated)); }
        mul(...values) {
            values = extended(this, CSSMathProduct, all(values));
            if (values.every(v => v instanceof CSSUnitValue)) {
                const units = values.filter(v => v.unit !== "number");
                if (units.length < 2) return new CSSUnitValue(values.reduce((product, v) => product * v.value, 1), units[0]?.unit ?? "number");
            }
            return new CSSMathProduct(...values);
        }
        div(...values) { return this.mul(...all(values).map(reciprocal)); }
        min(...values) {
            values = extended(this, CSSMathMin, all(values));
            return sameUnit(values) ? new CSSUnitValue(Math.min(...values.map(v => v.value)), values[0].unit) : new CSSMathMin(...values);
        }
        max(...values) {
            values = extended(this, CSSMathMax, all(values));
            return sameUnit(values) ? new CSSUnitValue(Math.max(...values.map(v => v.value)), values[0].unit) : new CSSMathMax(...values);
        }
        equals(...values) { return all(values).every(v => alike(this, v)); }
        to(unit) {
            if (!(this instanceof CSSNumericValue) || !arguments.length) fail("Expected a unit");
            if (!kinds.has((unit = String(unit)).toLowerCase())) wrong(`There is no unit ${unit}`);
            const sum = summed(this);
            if (sum?.length !== 1) fail("The value is not of one unit");
            return converted(single(sum[0]) ?? fail("The value has a compound unit"), unit.toLowerCase());
        }
        toSum(...units) {
            if (!(this instanceof CSSNumericValue)) illegal();
            for (const unit of units = units.map(unit => String(unit).toLowerCase())) if (!kinds.has(unit)) wrong(`There is no unit ${unit}`);
            const sum = summed(this) ?? fail("The value is not a sum");
            const values = sum.map(item => single(item) ?? fail("The value has a compound unit"));
            if (!units.length) return new CSSMathSum(...values.sort((a, b) => a.unit < b.unit ? -1 : 1));
            const out = units.map(unit => values.reduce((total, v, i) => {
                const [from, by] = canonical(v?.unit ?? ""), [to, size] = canonical(unit);
                if (!v || from !== to) return total;
                values[i] = null;
                return total + v.value * by / size;
            }, 0));
            if (values.some(Boolean)) fail("The value has other units");
            return new CSSMathSum(...out.map((value, i) => new CSSUnitValue(value, units[i])));
        }
        type() {
            const type = types(this), out = Object.fromEntries(powers(type));
            if (type.percentHint) out.percentHint = type.percentHint;
            return out;
        }
    }
    function converted(value, unit) {
        const [from, by] = canonical(value.unit), [to, size] = canonical(unit);
        if (from !== to) fail(`${value.unit} cannot be converted to ${unit}`);
        return new CSSUnitValue(value.unit === unit ? value.value : value.value * by / size, unit);
    }
    const negated = v => v instanceof CSSMathNegate ? v.value : v instanceof CSSUnitValue ? new CSSUnitValue(-v.value, v.unit) : new CSSMathNegate(v);
    function reciprocal(v) {
        if (v instanceof CSSMathInvert) return v.value;
        if (!(v instanceof CSSUnitValue) || v.unit !== "number") return new CSSMathInvert(v);
        if (!v.value) throw RangeError("Division by zero");
        return new CSSUnitValue(1 / v.value, "number");
    }
    function alike(a, b) {
        if (a.constructor !== b.constructor) return false;
        if (a instanceof CSSUnitValue) return a.value === b.value && a.unit === b.unit;
        const x = partsOf(a), y = partsOf(b);
        return x.length === y.length && x.every((v, i) => alike(v, y[i]));
    }
    const partsOf = v => v instanceof CSSMathClamp ? [v.lower, v.value, v.upper] : v.values ? [...v.values] : [v.value];

    class CSSUnitValue extends CSSNumericValue {
        #value; #unit;
        constructor(value, unit) {
            if (arguments.length < 2) fail("Expected a value and its unit");
            super(token);
            if (!kinds.has((unit = String(unit)).toLowerCase())) fail(`There is no unit ${unit}`);
            this.value = value;
            this.#unit = unit.toLowerCase();
        }
        get value() { return this.#value; }
        set value(value) {
            if (!Number.isFinite(value = Number(value))) fail("Expected a finite number");
            this.#value = value;
        }
        get unit() { return this.#unit; }
        toString() { return written(this.#value) + suffix(this.#unit); }
    }
    const written = value => String(Number(value.toPrecision(6)));

    let making = false;
    class CSSNumericArray {
        #values;
        constructor(values = null) {
            if (!making) illegal();
            this.#values = values;
            values.forEach((value, i) => Object.defineProperty(this, i, {value, enumerable: true}));
            lists.set(this, values);
        }
    }
    iterable(CSSNumericArray);
    function frozen(values) {
        making = true;
        try { return new CSSNumericArray(values); } finally { making = false; }
    }
    class CSSMathValue extends CSSNumericValue {
        get operator() { return operators.get(this.constructor) ?? illegal(); }
        toString() { return mathText(this, false, false); }
    }
    function combined(name, combine) {
        return {[name]: class extends CSSMathValue {
            #values;
            constructor(...values) {
                super(token);
                if (!(values = all(values)).length) wrong("Expected at least one value");
                mixed(values, combine);
                this.#values = frozen(values);
            }
            get values() { return this.#values; }
        }}[name];
    }
    function unary(name) {
        return {[name]: class extends CSSMathValue {
            #value;
            constructor(value) { super(token); this.#value = numeric(value); }
            get value() { return this.#value; }
        }}[name];
    }
    const CSSMathSum = combined("CSSMathSum", addTypes);
    const CSSMathProduct = combined("CSSMathProduct", multiplyTypes);
    const CSSMathMin = combined("CSSMathMin", addTypes);
    const CSSMathMax = combined("CSSMathMax", addTypes);
    const CSSMathNegate = unary("CSSMathNegate");
    const CSSMathInvert = unary("CSSMathInvert");
    class CSSMathClamp extends CSSMathValue {
        #parts;
        constructor(lower, value, upper) {
            super(token);
            mixed(this.#parts = all([lower, value, upper]), addTypes);
        }
        get lower() { return this.#parts[0]; }
        get value() { return this.#parts[1]; }
        get upper() { return this.#parts[2]; }
    }
    const operators = new Map([[CSSMathSum, "sum"], [CSSMathProduct, "product"], [CSSMathMin, "min"], [CSSMathMax, "max"],
        [CSSMathNegate, "negate"], [CSSMathInvert, "invert"], [CSSMathClamp, "clamp"]]);
    types = v => {
        if (v instanceof CSSUnitValue) return typeOf(v.unit);
        const parts = partsOf(v);
        return v instanceof CSSMathInvert ? inverted(types(parts[0])) : mixed(parts, v instanceof CSSMathProduct ? multiplyTypes : addTypes);
    };
    // The text inside brackets, which the outermost sum need not have.
    function mathText(v, nested, bare, css = false) {
        const inner = part => mathText(part, true, false, css), open = nested ? "(" : "calc(";
        const wrap = text => bare ? text : open + text + ")";
        if (v instanceof CSSUnitValue) {
            if (!css) return v.toString();
            const [unit, scale] = canonical(v.unit);
            return written(v.value * scale) + suffix(unit);
        }
        if (v instanceof CSSMathMin || v instanceof CSSMathMax || v instanceof CSSMathClamp)
            return `${v.operator}(${partsOf(v).map(part => mathText(part, true, true, css)).join(", ")})`;
        if (v instanceof CSSMathNegate) return wrap("-" + inner(v.value));
        if (v instanceof CSSMathInvert) return wrap("1 / " + inner(v.value));
        const [type, plus, minus] = v instanceof CSSMathSum ? [CSSMathNegate, " + ", " - "] : [CSSMathInvert, " * ", " / "];
        const values = [...v.values];
        if (css) {
            // CSS expressions list numbers, percentages, then dimensions
            // by canonical unit. Preserve the order of like terms.
            const rank = part => part instanceof CSSUnitValue ? suffix(canonical(part.unit)[0]) : "~";
            values.sort((a, b) => rank(a) < rank(b) ? -1 : rank(a) > rank(b) ? 1 : 0);
        }
        return wrap(values.map((part, i) => !i ? inner(part) : part instanceof type ? minus + inner(part.value) : plus + inner(part)).join(""));
    }
    // A value as the sum of numbers, each with the powers of its units.
    const sameUnits = (a, b) => Object.keys({...a, ...b}).every(unit => (a[unit] ?? 0) === (b[unit] ?? 0));
    function combine(a, b) {
        const units = {...a};
        for (const unit in b) if (!(units[unit] = (units[unit] ?? 0) + b[unit])) delete units[unit];
        return units;
    }
    summed = v => {
        if (v instanceof CSSUnitValue) {
            const [unit, size] = canonical(v.unit);
            return [{value: v.value * size, units: unit === "number" ? {} : {[unit]: 1}}];
        }
        const parts = partsOf(v).map(summed);
        if (parts.includes(null)) return null;
        if (v instanceof CSSMathSum) {
            const out = [];
            for (const {value, units} of parts.flat()) {
                const found = out.find(item => sameUnits(item.units, units));
                if (found) found.value += value;
                else out.push({value, units});
            }
            return out;
        }
        if (v instanceof CSSMathNegate) return parts[0].map(({value, units}) => ({value: -value, units}));
        if (v instanceof CSSMathProduct) return parts.reduce((a, b) => a.flatMap(x => b.map(y => ({value: x.value * y.value, units: combine(x.units, y.units)}))));
        if (parts.some(part => part.length !== 1)) return null;
        const values = parts.map(([item]) => item.value), {units} = parts[0][0];
        if (v instanceof CSSMathInvert) return [{value: 1 / values[0], units: Object.fromEntries(Object.entries(units).map(([unit, power]) => [unit, -power]))}];
        if (!parts.every(([item]) => sameUnits(item.units, units))) return null;
        return [{units, value: v instanceof CSSMathMin ? Math.min(...values) : v instanceof CSSMathMax ? Math.max(...values) :
            Math.max(values[0], Math.min(values[1], values[2]))}];
    };
    function single({value, units}) {
        const names = Object.keys(units);
        return !names.length ? new CSSUnitValue(value, "number") : names.length === 1 && units[names[0]] === 1 ? new CSSUnitValue(value, names[0]) : null;
    }

    // Reads a number or a piece of mathematics, which the style engine checks
    // and simplifies first.
    const plainNumber = /^([+-]?(?:\d*\.\d+|\d+\.?)(?:e[+-]?\d+)?)(%|[a-z]*)$/i;
    function unitNumber(text) {
        const match = plainNumber.exec(text);
        if (!match) return null;
        const unit = match[2] === "%" ? "percent" : match[2] || "number";
        return kinds.has(unit.toLowerCase()) ? new CSSUnitValue(match[1], unit) : null;
    }
    function readNumber(text, simplify = false) {
        const plain = unitNumber(text);
        if (plain || !/^(calc|min|max|clamp)\([^]*\)$/i.test(text)) return plain;
        if (simplify) text = call("simplify", 1, text, "");
        if (!text) return null;
        const value = readMath(/^(calc|min|max|clamp)\(/i.test(text) ? text : `calc(${text})`);
        return value instanceof CSSUnitValue ? new CSSMathSum(value) : value;
    }
    function readMath(text) {
        const tokens = text.match(/(?:\d*\.\d+|\d+\.?)(?:e[+-]?\d+)?(?:%|[a-z]+)?|[a-z][a-z0-9-]*\(|[-+*/(),]|\s+|[^]/gi).filter(t => t.trim());
        let at = 0;
        const eat = t => tokens[at] === t && ++at;
        const bad = {};
        const one = (list, type) => list.length === 1 ? list[0] : new type(...list);
        function sum() {
            const list = [product()];
            while (tokens[at] === "+" || tokens[at] === "-") list.push(tokens[at++] === "-" ? new CSSMathNegate(product()) : product());
            return one(list, CSSMathSum);
        }
        function product() {
            const list = [factor()];
            while (tokens[at] === "*" || tokens[at] === "/") list.push(tokens[at++] === "/" ? new CSSMathInvert(factor()) : factor());
            return one(list, CSSMathProduct);
        }
        function factor() {
            if (eat("-")) {
                const value = factor();
                return value instanceof CSSUnitValue ? negated(value) : new CSSMathNegate(value);
            }
            eat("+");
            const t = tokens[at++] ?? "", name = t.toLowerCase();
            if (t === "(" || name === "calc(") {
                const value = sum();
                if (!eat(")")) throw bad;
                return value;
            }
            if (name === "min(" || name === "max(" || name === "clamp(") {
                const list = [sum()];
                while (eat(",")) list.push(sum());
                if (!eat(")") || name === "clamp(" && list.length !== 3) throw bad;
                return new (name === "min(" ? CSSMathMin : name === "max(" ? CSSMathMax : CSSMathClamp)(...list);
            }
            return unitNumber(t) ?? (() => { throw bad; })();
        }
        try {
            const value = sum();
            return at === tokens.length ? value : null;
        } catch (error) {
            if (error === bad || error instanceof TypeError) return null;
            throw error;
        }
    }

    const radians = v => v.to("rad").value;
    const ofType = (value, kind, also) => {
        value = numeric(value);
        const list = powers(types(value));
        return !kind && !list.length || list.length === 1 && list[0][1] === 1 && (list[0][0] === kind || list[0][0] === also) ? value : fail(`Expected ${kind || "a number"}`);
    };
    // Colour channels retain their numeric types, including CSS math.
    // A bare number is a fraction for a channel expressed in percentages.
    function channel(value, kind) {
        if (kind === "hwb-hue" && value !== "none" && !(value instanceof CSSNumericValue)) fail("Expected a hue angle");
        if (kind === "hue" && value === undefined) return new CSSKeywordValue(value);
        if (value === "none" || value instanceof CSSKeywordValue && value.value === "none") return new CSSKeywordValue("none");
        if (typeof value === "number") {
            if (kind === "hue") return CSS.deg(value);
            if (kind === "number") return CSS.number(value);
            return CSS.percent(value * 100);
        }
        if (value instanceof CSSNumericValue) {
            const dims = powers(types(value));
            if ((kind === "rgb" || kind === "number") && !dims.length) return value;
            const unit = kind.endsWith("hue") ? "angle" : "percent";
            if (dims.length === 1 && dims[0][0] === unit && dims[0][1] === 1) return value;
        }
        wrong("Invalid color channel");
    }
    class CSSColorValue extends CSSStyleValue {
        constructor(key = null) {
            super();
            if (key !== token) illegal();
        }
        static parse(text) {
            if (!arguments.length) fail("Expected a color");
            text = String(text);
            const parsed = call("typedColor", 1, text, "");
            if (!parsed) wrong("Invalid color");
            if (typeof parsed === "string") return new CSSKeywordValue(parsed);
            const [space, channels] = parsed;
            const spec = colorSpaces[space];
            if (!spec || /^color\(/i.test(text.trim()))
                return new CSSColor(space, channels.slice(0, 3).map(v => v ?? "none"), channels[3] ?? 0);
            const args = channels.map((v, i) => {
                if (v === null) return "none";
                if (i === 3) return CSS.percent(v * 100);
                const kind = spec.kinds[i];
                if (kind.endsWith("hue")) return CSS.deg(v);
                if (kind === "rgb") return CSS.number(v * 255);
                if (kind === "number") return CSS.number(v);
                return CSS.percent(v * 100 / spec.ranges[i]);
            });
            return new spec.type(...args);
        }
    }
    class CSSColor extends CSSColorValue {
        #space;
        #alpha;
        #channels;
        constructor(space, values, alpha = 1) {
            super(token);
            if (arguments.length < 2) fail("Expected a color space and channels");
            this.colorSpace = space;
            this.alpha = alpha;
            this.channels = values;
        }
        get colorSpace() { return this.#space; }
        set colorSpace(value) {
            if (!(#space in this)) illegal();
            const name = String(value).toLowerCase();
            if (!/^(srgb(-linear)?|display-p3(-linear)?|a98-rgb|prophoto-rgb|rec2020|xyz(-d50|-d65)?)$/.test(name))
                wrong("Unknown color space");
            this.#space = new CSSKeywordValue(name);
        }
        get channels() { return this.#channels; }
        set channels(values) {
            const validate = value => channel(value, "percent");
            const next = Array.from(values, validate);
            if (!this.#channels) this.#channels = new Proxy([], {
                set(array, key, value) {
                    if (isIndex(key)) {
                        if (Number(key) > array.length) throw RangeError("Index out of bounds");
                        value = validate(value);
                    } else if (key === "length" && value > array.length) throw RangeError("Cannot create holes");
                    return Reflect.set(array, key, value);
                },
                deleteProperty(array, key) {
                    if (!isIndex(key)) return Reflect.deleteProperty(array, key);
                    if (Number(key) !== array.length - 1) return false;
                    array.pop();
                    return true;
                }
            });
            this.#channels.length = 0;
            for (const value of next) this.#channels.push(value);
        }
        get alpha() { return this.#alpha; }
        set alpha(value) { this.#alpha = ofType(value, ""); }
        toString() { return "color(" + this.colorSpace + " " + this.channels.join(" ") + " / " + this.alpha + ")"; }
    }
    function colorSpace(name, fields, kinds, ranges) {
        const channels = [...fields, "alpha"];
        const type = {[name]: class extends CSSColorValue {
            constructor(first, second, third, alpha = 1) {
                super(token);
                if (arguments.length < 3) fail("Expected three color channels");
                this[fields[0]] = first;
                this[fields[1]] = second;
                this[fields[2]] = third;
                this.alpha = alpha;
            }
            toString() {
                const values = channels.slice(0, 3).map(field => this[field]);
                return name.slice(3).toLowerCase() + "(" + values.join(" ") + " / " + this.alpha + ")";
            }
        }}[name];
        channels.forEach((field, i) => {
            const values = new WeakMap();
            Object.defineProperty(type.prototype, field, {
                enumerable: true, configurable: true,
                get() { return values.get(this) ?? illegal(); },
                set(value) { if (!(this instanceof type)) illegal(); values.set(this, channel(value, kinds[i] ?? "percent")); }
            });
        });
        return {type, kinds, ranges};
    }
    const colorSpaces = {
        srgb: colorSpace("CSSRGB", "rgb", ["rgb", "rgb", "rgb"]),
        hsl: colorSpace("CSSHSL", "hsl", ["hue", "percent", "percent"], [0, 100, 100]),
        hwb: colorSpace("CSSHWB", "hwb", ["hwb-hue", "percent", "percent"], [0, 100, 100]),
        lab: colorSpace("CSSLab", "lab", ["percent", "number", "number"], [100]),
        oklab: colorSpace("CSSOKLab", "lab", ["percent", "number", "number"], [1]),
        lch: colorSpace("CSSLCH", "lch", ["percent", "percent", "hue"], [100, 150]),
        oklch: colorSpace("CSSOKLCH", "lch", ["percent", "percent", "hue"], [1, .4])
    };

    // Transform functions serialize calculations as CSS expressions.
    // Standalone CSSMathValue objects keep their original operand order.
    function transformText(parts, ...args) {
        return args.reduce((out, value, i) => out +
            (value instanceof CSSMathValue ? mathText(value, false, false, true) : value) + parts[i+1], parts[0]);
    }
    // Transforms.
    const accessor = (kind, also) => {
        const values = new WeakMap();
        return {values, get() { return values.get(this) ?? illegal(); }, set(value) { values.set(this, ofType(value, kind, also)); }, enumerable: true, configurable: true};
    };
    const flats = new WeakMap();
    class CSSTransformComponent {
        constructor(key = null) { if (key !== token) illegal(); }
        get is2D() { return flats.get(this) ?? illegal(); }
        set is2D(value) {
            if (!flats.has(this) && !(this instanceof CSSTransformComponent)) illegal();
            if (!(this instanceof CSSSkew || this instanceof CSSSkewX || this instanceof CSSSkewY)) flats.set(this, Boolean(value));
        }
        toMatrix() { if (!flats.has(this)) illegal(); return new DOMMatrix(); }
        toString() { if (!flats.has(this)) illegal(); return ""; }
    }
    class CSSTranslate extends CSSTransformComponent {
        constructor(x, y, z = undefined) {
            if (arguments.length < 2) fail("Expected two lengths");
            super(token);
            this.x = x; this.y = y;
            this.z = z === undefined ? new CSSUnitValue(0, "px") : z;
            this.is2D = z === undefined;
        }
        toMatrix() { return new DOMMatrix().translate(this.x.to("px").value, this.y.to("px").value, this.is2D ? 0 : this.z.to("px").value); }
        toString() { return this.is2D ? transformText`translate(${this.x}, ${this.y})` : transformText`translate3d(${this.x}, ${this.y}, ${this.z})`; }
    }
    class CSSRotate extends CSSTransformComponent {
        constructor(first, ...rest) {
            const args = [first, ...rest];
            super(token);
            if (args.length !== 1 && args.length < 4) fail("Expected an angle");
            const [x, y, z, angle] = args.length === 1 ? [0, 0, 1, args[0]] : args;
            this.x = x; this.y = y; this.z = z;
            this.angle = angle;
            this.is2D = args.length === 1;
        }
        toMatrix() {
            const angle = this.angle.to("deg").value;
            return this.is2D ? new DOMMatrix().rotate(angle) : new DOMMatrix().rotateAxisAngle(...[this.x, this.y, this.z].map(v => v.to("number").value), angle);
        }
        toString() { return this.is2D ? transformText`rotate(${this.angle})` : transformText`rotate3d(${this.x}, ${this.y}, ${this.z}, ${this.angle})`; }
    }
    class CSSScale extends CSSTransformComponent {
        constructor(x, y, z = undefined) {
            if (arguments.length < 2) fail("Expected two numbers");
            super(token);
            this.x = x; this.y = y;
            this.z = z === undefined ? 1 : z;
            this.is2D = z === undefined;
        }
        toMatrix() {
            const [x, y, z] = [this.x, this.y, this.z].map(v => v.to("number").value);
            return this.is2D ? new DOMMatrix().scale(x, y) : new DOMMatrix().scale(x, y, z);
        }
        toString() { return this.is2D ? transformText`scale(${this.x}, ${this.y})` : transformText`scale3d(${this.x}, ${this.y}, ${this.z})`; }
    }
    const slant = (x, y) => new DOMMatrix([1, Math.tan(y), Math.tan(x), 1, 0, 0]);
    class CSSSkew extends CSSTransformComponent {
        constructor(ax, ay) {
            if (arguments.length < 2) fail("Expected two angles");
            super(token); flats.set(this, true);
            this.ax = ax; this.ay = ay;
        }
        toMatrix() { return slant(radians(this.ax), radians(this.ay)); }
        toString() { return this.ay instanceof CSSUnitValue && !this.ay.value ? transformText`skew(${this.ax})` : transformText`skew(${this.ax}, ${this.ay})`; }
    }
    class CSSSkewX extends CSSTransformComponent {
        constructor(ax) { super(token); flats.set(this, true); this.ax = ax; }
        toMatrix() { return slant(radians(this.ax), 0); }
        toString() { return transformText`skewX(${this.ax})`; }
    }
    class CSSSkewY extends CSSTransformComponent {
        constructor(ay) { super(token); flats.set(this, true); this.ay = ay; }
        toMatrix() { return slant(0, radians(this.ay)); }
        toString() { return transformText`skewY(${this.ay})`; }
    }
    class CSSPerspective extends CSSTransformComponent {
        #length;
        constructor(length) { super(token); this.length = length; flats.set(this, false); }
        get is2D() { return false; }
        set is2D(_) {}
        get length() { return this.#length; }
        set length(value) {
            if (typeof value === "string" || value instanceof CSSKeywordValue) {
                if (String(value).toLowerCase() !== "none") fail("Expected a length or none");
                this.#length = value instanceof CSSKeywordValue ? value : new CSSKeywordValue(value);
            } else this.#length = ofType(value, "length");
        }
        toMatrix() {
            const m = new DOMMatrix();
            if (this.#length instanceof CSSKeywordValue) return m;
            const depth = this.#length.to("px").value;
            m.m34 = -1 / Math.max(depth, 1);
            return m;
        }
        toString() { return transformText`perspective(${this.#length instanceof CSSUnitValue && this.#length.value < 0 ? `calc(${this.#length})` : this.#length})`; }
    }
    class CSSMatrixComponent extends CSSTransformComponent {
        #matrix;
        get matrix() { return this.#matrix; }
        set matrix(value) {
            if (!(value instanceof DOMMatrix)) fail("Expected a DOMMatrix");
            this.#matrix = value;
        }
        constructor(matrix, options = {}) {
            if (!(matrix instanceof DOMMatrixReadOnly)) fail("Expected a matrix");
            super(token);
            this.matrix = DOMMatrix.fromMatrix(matrix);
            this.is2D = options?.is2D ?? matrix.is2D;
        }
        toMatrix() {
            const m = this.matrix;
            return this.is2D ? new DOMMatrix([m.a, m.b, m.c, m.d, m.e, m.f]) : DOMMatrix.fromMatrix(m);
        }
        toString() { return this.toMatrix().toString(); }
    }
    for (const [type, fields] of [[CSSTranslate, {x: ["length", "percent"], y: ["length", "percent"], z: ["length"]}],
        [CSSScale, {x: [""], y: [""], z: [""]}], [CSSRotate, {x: [""], y: [""], z: [""], angle: ["angle"]}],
        [CSSSkew, {ax: ["angle"], ay: ["angle"]}], [CSSSkewX, {ax: ["angle"]}], [CSSSkewY, {ay: ["angle"]}]])
        for (const [name, kinds] of Object.entries(fields)) Object.defineProperty(type.prototype, name, accessor(...kinds));
    class CSSTransformValue extends CSSStyleValue {
        constructor(parts) {
            super();
            const check = part => part instanceof CSSTransformComponent ? part : fail("Expected a CSSTransformComponent");
            const list = Array.from(parts, check);
            if (!list.length) fail("Expected at least one transform");
            return listed(this, list, check);
        }
        get is2D() { return lists.get(this).every(part => part.is2D); }
        toMatrix() { return lists.get(this).reduce((m, part) => m.multiply(part.toMatrix()), new DOMMatrix()); }
        toString() { return lists.get(this).join(" "); }
    }
    iterable(CSSTransformValue);

    // The parts of a text that a character parts, outside brackets and strings.
    function split(text, mark) {
        const out = [];
        let depth = 0, quote = "", part = "";
        for (let i = 0; i < text.length; i++) {
            const c = text[i];
            if (c === "\\") { part += c + (text[++i] ?? ""); continue; }
            if (quote) { if (c === quote) quote = ""; }
            else if (c === '"' || c === "'") quote = c;
            else if (c === "(" || c === "[" || c === "{") depth++;
            else if (c === ")" || c === "]" || c === "}") depth--;
            else if (!depth && (mark === " " ? !c.trim() : c === mark)) {
                if (part.trim() || mark !== " ") out.push(part.trim());
                part = "";
                continue;
            }
            part += c;
        }
        return part.trim() || mark !== " " ? [...out, part.trim()] : out;
    }
    function readTransform(text) {
        const px = value => new CSSUnitValue(value, "px"), deg = value => new CSSUnitValue(value, "deg");
        const zeros = {translate: "0px", rotate: "0deg", skew: "0deg", perspective: "0px"};
        const parts = [];
        for (const item of split(text, " ")) {
            const [, name, inner] = /^([a-z0-9]+)\(([^]*)\)$/i.exec(item) ?? [];
            if (!name) return null;
            const how = name.toLowerCase(), args = split(inner, ",");
            if (how === "perspective" && args[0].toLowerCase() === "none") { parts.push(new CSSPerspective(new CSSKeywordValue("none"))); continue; }
            const zero = Object.entries(zeros).find(([start]) => how.startsWith(start))?.[1];
            const v = args.map((arg, i) => readNumber(arg === "0" && zero && !(how === "rotate3d" && i < 3) ? zero : arg));
            if (v.includes(null)) return null;
            const plain = () => v.map(n => n.to("number").value);
            // The size of a scale can be a percentage.
            if (how.startsWith("scale")) v.forEach((n, i) => { if (n.unit === "percent") v[i] = new CSSUnitValue(n.value / 100, "number"); });
            const make = {
                translate: () => new CSSTranslate(v[0], v[1] ?? px(0)), translatex: () => new CSSTranslate(v[0], px(0)), translatey: () => new CSSTranslate(px(0), v[0]),
                translatez: () => new CSSTranslate(px(0), px(0), v[0]), translate3d: () => new CSSTranslate(...v),
                scale: () => new CSSScale(v[0], v[1] ?? v[0]), scalex: () => new CSSScale(v[0], 1), scaley: () => new CSSScale(1, v[0]),
                scalez: () => new CSSScale(1, 1, v[0]), scale3d: () => new CSSScale(...v),
                rotate: () => new CSSRotate(v[0]), rotatex: () => new CSSRotate(1, 0, 0, v[0]), rotatey: () => new CSSRotate(0, 1, 0, v[0]),
                rotatez: () => new CSSRotate(0, 0, 1, v[0]), rotate3d: () => new CSSRotate(...v),
                skew: () => new CSSSkew(v[0], v[1] ?? deg(0)), skewx: () => new CSSSkewX(v[0]), skewy: () => new CSSSkewY(v[0]),
                perspective: () => new CSSPerspective(v[0]),
                matrix: () => new CSSMatrixComponent(new DOMMatrixReadOnly(plain())), matrix3d: () => new CSSMatrixComponent(new DOMMatrixReadOnly(plain())),
            }[how];
            if (!make) return null;
            parts.push(make());
        }
        return parts.length ? new CSSTransformValue(parts) : null;
    }

    function readUnparsed(text) {
        text = text.replace(/("(?:[^"\\]|\\[^])*"|'(?:[^'\\]|\\[^])*')|\/\*[^]*?\*\/(?=(var\()?)/gi, (_, quoted) => quoted ?? "\0");
        text = text.replace(/\0(?!var\()/gi, "/**/");
        const out = [];
        let plain = "";
        for (let i = 0; i < text.length;) {
            if (text[i] === "\0") { i++; continue; }
            const quoted = /^("(?:[^"\\]|\\[^])*"?|'(?:[^'\\]|\\[^])*'?|\\[^])/.exec(text.slice(i));
            if (quoted) { plain += quoted[0]; i += quoted[0].length; continue; }
            if (!/^var\(/i.test(text.slice(i, i + 4)) || /[\w-]/.test(text[i-1] ?? "")) { plain += text[i++]; continue; }
            let depth = 1, end = i + 4;
            for (; end < text.length && depth; end++) depth += text[end] === "(" ? 1 : text[end] === ")" ? -1 : 0;
            const inner = text.slice(i + 4, depth ? end : end - 1), comma = inner.indexOf(",");
            const name = (comma < 0 ? inner : inner.slice(0, comma)).trim();
            if (plain) out.push(plain);
            plain = "";
            out.push(new CSSVariableReferenceValue(name, comma < 0 ? null : readUnparsed(inner.slice(comma + 1))));
            i = end;
        }
        if (plain) out.push(plain);
        return new CSSUnparsedValue(out);
    }

    // What the style engine keeps of a value that a property is given, or null.
    const known = new Map();
    function specified(name, text) {
        const key = `${name}\0${text}`;
        if (!known.has(key)) {
            const rule = call("declare", 1, "", JSON.stringify({Rule: "", Name: name, Value: text, Important: false}));
            if (known.size > 2000) known.clear();
            known.set(key, rule ? call("property", 1, rule, `/${name}`)[0] || text : null);
        }
        return known.get(key);
    }
    const takes = (name, text) => specified(name, text) !== null;
    const manyValued = /^(transition|animation)-(?!behavior$)|^background-(?!color$)|^mask-(?!type$|border)/;
    // Lists with spaces between their values.
    const spaced = name => /^(-webkit-|backdrop-)?filter$/.test(name);
    // Words of these that are names, or have more than one part.
    const untyped = (name, text) => /^grid-(row|column)-(start|end)$/.test(name) && text !== "auto" ||
        name === "font-palette" && text.startsWith("--") ||
        /^(font-family|vertical-align)$/.test(name) || /^(transition-property|will-change)$/.test(name) && !/^(none|auto)$/i.test(text);
    const substitutes = /(^|[^\w-])(var|env|attr|if|inherit)\(/i;
    const custom = name => name.startsWith("--");
    function propertyOf(name) {
        name = String(name);
        if (custom(name)) return name;
        name = name.toLowerCase();
        return hasProperty(name) && name !== "src" ? name : fail(`There is no property ${name}`);
    }
    const alphaValue = /^(?:(?:fill|stroke|flood|stop)-)?opacity$|^shape-image-threshold$/;
    // A logical pair with equal sides serializes as a single typed value.
    const logicalPair = /^(?:(margin|padding|inset)-(block|inline)|border-(block|inline)(-(width|style|color|start|end))?)$/;
    const logicalBorder = /^border-(block|inline)(-(start|end))?$/;
    const whole = name => name === "mask" || longhands(name).length > 0 && !logicalPair.test(name);
    // The typed form of one value of a property.
    // A computed list or pair stays a compound value even when its CSS
    // serialization collapses to one item.
    const compound = (name, text) => /^(border-image-(outset|repeat|slice|width)|column-rule-(style|width)|border-(start|end)-(start|end)-radius|scroll-snap-align)$/.test(name) ||
        name === "offset-rotate" && text === "reverse";
    function typed(name, text, computed = false) {
        const base = () => new (!whole(name) && /^(url|src|image|image-set|cross-fade|element|(-webkit-)?(repeating-)?(linear|radial|conic)-gradient)\(/i.test(text) &&
            takes(name, "linear-gradient(red, red)") ? CSSImageValue : CSSStyleValue)(token, text);
        if (name === "background-size" && !substitutes.test(text)) text = text.replace(/ auto$/, "");
        const value = custom(name) || substitutes.test(text) ? readUnparsed(text) : wide.test(text) ? new CSSKeywordValue(text) :
            whole(name) || untyped(name, text) || computed && compound(name, text) ? base() : typedLonghand(name, text) ?? base();
        origin.set(value, name);
        return value;
    }
    function typedLonghand(name, text) {
        if (name === "transform" && text.includes("(")) return readTransform(text);
        if (/^(?:--|-?[a-z_])[\w-]*$/i.test(text)) {
            const colour = !/^currentcolor$/i.test(text) && takes("color", text) && takes(name, "#010203");
            return colour ? null : new CSSKeywordValue(text);
        }
        const value = readNumber(text);
        // A length can be written as 0 alone.
        return value instanceof CSSUnitValue && value.unit === "number" && !value.value && !takes(name, "7") && !takes(name, ".7") ? new CSSUnitValue(0, "px") : value;
    }
    const typedAll = (name, text, computed) => (manyValued.test(name) && !substitutes.test(text) && !untyped(name, text) ? split(text, ",") : [text]).map(item => typed(name, item, computed));
    function parseAll(property, text) {
        const name = propertyOf(property);
        text = String(text).trim();
        const value = text ? specified(name, text) : null;
        if (value === null) fail(`"${text}" is not a value of ${name}`);
        // A reference stays as it was written.
        return typedAll(name, custom(name) || substitutes.test(text) || alphaValue.test(name) && text.endsWith("%") ? text : value);
    }
    // The text that a property is given for a value, if it takes one like it.
    function textFor(name, value) {
        const refuse = () => fail(`${value} is not a value of ${name}`);
        if (!(value instanceof CSSStyleValue)) {
            const text = String(value).trim();
            if (custom(name) || substitutes.test(text)) return [text];
            if (!text || specified(name, text) === null) refuse();
            return manyValued.test(name) ? split(text, ",") : [text];
        }
        const text = value.toString();
        if (value instanceof CSSUnparsedValue) return [text];
        if (origin.has(value) && origin.get(value) !== name && texts.has(value) && !(value instanceof CSSImageValue)) refuse();
        if (custom(name)) refuse();
        if (name === "all" && !wide.test(text)) refuse();
        if (value instanceof CSSNumericValue && (/^grid-(row|column)-(start|end)$/.test(name) || name === "column-span")) refuse();
        if (value instanceof CSSNumericValue && (whole(name) || logicalBorder.test(name))) refuse();
        if (value instanceof CSSUnitValue) {
            if (takes(name, text)) {
                const got = typedLonghand(name, text);
                if (got instanceof CSSUnitValue && got.unit !== value.unit) refuse();
                return [text];
            }
            // Flexible tracks have no calc() representation for a negative value.
            if (value.unit === "fr") refuse();
            return takes(name, `calc(${text})`) ? [`calc(${text})`] : refuse();
        }
        return takes(name, text) ? [text] : refuse();
    }
    const alone = text => wide.test(text) || substitutes.test(text);

    function registeredItems(name, [kind, ...items]) {
        if (!kind) return null;
        return items.map(text => {
            let value;
            if (kind === "<custom-ident>" || !kind.startsWith("<")) value = new CSSKeywordValue(text);
            else if (kind === "<image>" && /^url\(/i.test(text)) value = new CSSImageValue(token, text);
            else if (!["<url>", "<color>", "<image>", "<string>", "<transform-function>"].includes(kind)) value = readNumber(text);
            value ??= new CSSStyleValue(token, text);
            origin.set(value, name);
            return value;
        });
    }

    const owners = new WeakMap();
    class StylePropertyMapReadOnly {
        constructor(key = null, owner) {
            if (key !== token) illegal();
            owners.set(this, owner);
        }
        get(property) { return this.getAll(property)[0]; }
        getAll(property) {
            const name = propertyOf(property), owner = owners.get(this), text = owner.read(name);
            // The computed all shorthand has no single CSS-wide keyword.
            if (!text && owner.computed && name === "all" && owner.names().length) return [typed(name, "", true)];
            if (text && owner.computed && custom(name)) {
                const values = registeredItems(name, owner.items(name, text));
                if (values) return values;
            }
            return text ? typedAll(name, text, owner.computed) : [];
        }
        has(property) { return this.getAll(property).length > 0; }
        get size() { return owners.get(this).names().length; }
        *entries() { for (const name of owners.get(this).names()) yield [name, this.getAll(name)]; }
        *keys() { yield* owners.get(this).names(); }
        *values() { for (const [, list] of this.entries()) yield list; }
        forEach(callback, self = undefined) { for (const [name, list] of this.entries()) callback.call(self, list, name, this); }
    }
    Object.defineProperty(StylePropertyMapReadOnly.prototype, Symbol.iterator, {value: StylePropertyMapReadOnly.prototype.entries, writable: true, configurable: true});
    class StylePropertyMap extends StylePropertyMapReadOnly {
        set(property, ...values) {
            const name = propertyOf(property), many = manyValued.test(name);
            if (!values.length || values.length > 1 && !many) fail(`${name} takes one value`);
            const list = values.flatMap(value => textFor(name, value));
            if (values.length > 1 && (list.some(alone) || values.some(value => value instanceof CSSUnparsedValue))) fail("A reference has to be the only value");
            owners.get(this).write(name, list.join(", "));
        }
        append(property, ...values) {
            const name = propertyOf(property);
            const gap = spaced(name) ? " " : ", ";
            if (custom(name) || !manyValued.test(name) && gap === ", ") fail(`${name} does not take a list`);
            if (!values.length) return;
            if (values.some(value => value instanceof CSSUnparsedValue)) fail("A reference cannot be part of a list");
            const list = values.flatMap(value => textFor(name, value)), old = owners.get(this).read(name);
            if (!old && owners.get(this).names().some(sh => longhands(sh).includes(name) && substitutes.test(owners.get(this).read(sh))))
                fail("A pending shorthand cannot be extended");
            if (list.some(alone) || old && (alone(old) || gap === " " && old === "none")) fail("The value cannot be part of a list");
            owners.get(this).write(name, [...old ? [old] : [], ...list].join(gap));
        }
        delete(property) { owners.get(this).write(propertyOf(property), ""); }
        clear() { owners.get(this).clear(); }
    }

    const maps = new WeakMap(), computedMaps = new WeakMap();
    function mapOf(owner) {
        if (!maps.has(owner)) maps.set(owner, new StylePropertyMap(token, {
            read(name) {
                const style = owner.style;
                if (alphaValue.test(name) || name.endsWith("-timing-function") ||
                    /^(column-count|orphans|widows|scroll-snap-type)$/.test(name)) {
                    const row = storedStyles.get(style)?.().rows.find(r => r[0] === name);
                    if (row) return row[1];
                }
                return style.getPropertyValue(name);
            },
            write: (name, text) => text ? owner.style.setProperty(name, text) : owner.style.removeProperty(name),
            names: () => [...owner.style],
            clear: () => { owner.style.cssText = ""; },
        }));
        return maps.get(owner);
    }
    function inOrder(a, b) {
        const rank = name => custom(name) ? 2 : name.startsWith("-") ? 1 : 0;
        if (rank(a) !== rank(b)) return rank(a) - rank(b);
        return a < b ? -1 : 1;
    }
    function mapGetter(name, accepts) {
        const get = function() {
            if (!accepts(this)) illegal();
            return mapOf(this);
        };
        Object.defineProperty(get, "name", {value: "get " + name});
        return {configurable: true, enumerable: true, get};
    }
    for (const type of [HTMLElement, SVGElement, MathMLElement]) {
        Object.defineProperty(type.prototype, "attributeStyleMap", mapGetter("attributeStyleMap", isElement));
    }
    // Keep all longhands of each layer in a computed background. Shorter
    // lists repeat to match the image list. Only the last layer has a color.
    function computedBackground(style) {
        const layers = key => split(style.getPropertyValue("background-" + key), ",");
        const [image, repeat, attachment, position, size, origin, clip] =
            ["image", "repeat", "attachment", "position", "size", "origin", "clip"].map(layers);
        return image.map((value, index) => {
            const at = list => list[index % list.length];
            const color = index === image.length - 1 ? style.getPropertyValue("background-color") + " " : "";
            return color + [value, at(repeat), at(attachment), at(position), "/", at(size), at(origin), at(clip)].join(" ");
        }).join(", ");
    }
    Element.prototype.computedStyleMap = function computedStyleMap() {
        if (!isElement(this)) illegal();
        if (!computedMaps.has(this)) {
            const style = computedStyle(this, "", true);
            computedMaps.set(this, new StylePropertyMapReadOnly(token, {
                computed: true,
                items: (name, text) => invoke(this, "variableItems", name, text),
                read(name) {
                    if (!style.length) return "";
                    // Omit the initial medium width when serializing a logical
                    // border with no line. Its computed width is already in px.
                    if (logicalBorder.test(name) && style.getPropertyValue(name + "-style") === "none" &&
                        style.getPropertyValue(name + "-color") === "currentcolor" &&
                        style.getPropertyValue(name + "-width") === "3px") return "none";
                    return name === "background" ? computedBackground(style) : style.getPropertyValue(name);
                },
                names: () => [...style].sort(inOrder)
            }));
        }
        return computedMaps.get(this);
    };
    Object.defineProperty(CSSStyleRule.prototype, "styleMap", mapGetter("styleMap", obj => obj instanceof CSSStyleRule));

    // A worker has unit factories and identifier escaping, without the
    // document's highlight registry, property registration or style maps.
    if (globalThis.workerInfo) window.CSS = {escape: CSS.escape};
    for (const unit of kinds.keys()) if (unit !== "x") {
        const name = {q: "Q", hz: "Hz", khz: "kHz"}[unit] ?? unit;
        CSS[name] = {[name](value) {
            if (!arguments.length) fail("Expected a number");
            return new CSSUnitValue(value, name);
        }}[name];
    }
    for (const type of [CSSStyleValue, CSSImageValue, CSSColorValue, CSSColor, ...Object.values(colorSpaces).map(space => space.type), CSSKeywordValue, CSSVariableReferenceValue, CSSUnparsedValue, CSSNumericValue, CSSUnitValue, CSSNumericArray,
        CSSMathValue, CSSMathSum, CSSMathProduct, CSSMathMin, CSSMathMax, CSSMathNegate, CSSMathInvert, CSSMathClamp, CSSTransformComponent, CSSTranslate, CSSRotate,
        CSSScale, CSSSkew, CSSSkewX, CSSSkewY, CSSPerspective, CSSMatrixComponent, CSSTransformValue, StylePropertyMapReadOnly, StylePropertyMap]) {
        // Web IDL operations and attributes are enumerable.
        for (const object of [type, type.prototype]) {
            for (const key of Object.getOwnPropertyNames(object)) {
                if (object === type ? ["length", "name", "prototype"].includes(key) : key === "constructor") continue;
                const {get, set} = Object.getOwnPropertyDescriptor(object, key);
                if (get) Object.defineProperty(get, "name", {value: "get " + key});
                if (set) Object.defineProperty(set, "name", {value: "set " + key});
                Object.defineProperty(object, key, {enumerable: true});
            }
        }
        Object.defineProperty(window, type.name, {value: type, configurable: true, writable: true});
        Object.defineProperty(type.prototype, Symbol.toStringTag, {value: type.name, configurable: true});
    }
})(typedStyles.call, typedStyles);
