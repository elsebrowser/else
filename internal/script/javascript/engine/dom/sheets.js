    const adopted = new Map(), sheetText = new WeakMap();
    // The rules of the faces that scripts have added go with the document's sheets.
    let fontSheets = [];
    host.showFonts = sheets => {
        fontSheets = sheets;
        updateSheets(document, adopted.get(document) ?? []);
    };
    host.fontCall = (op, a = "", b = "") => call(op, 1, a, b);
    function updateSheets(root, sheets) {
        if (root === document) sheets = [...sheets, ...fontSheets];
        invoke(root, "sheets", sheets.filter(sheet => !sheet.disabled).map(sheet => {
            const media = sheet.media.mediaText, {base} = sheetOptions.get(sheet);
            const text = base ? call("absolute", 1, sheetText.get(sheet), base) : sheetText.get(sheet);
            return media ? `@media ${media} { ${text} }` : text;
        }).join("\n"));
        revision++;
    }
    window.animationSkipped = el => invoke(el,"measure","animationSkipped");
    window.sendMotion = (op, node, value) => {
        const result = invoke(node, op, value);
        if (op !== "turning" && op !== "rendered" && !(op === "clock" && !result)) revision++;
        return result;
    };
    window.sendRules = (root, text) => invoke(root, "animations", text);
    const backingSheets = new WeakMap();
    function putSheet(list,key,sheet) {
        Object.defineProperty(list,key,{value:sheet,writable:true,enumerable:true,configurable:true});
    }
    function sheetDocument(root) {
        const doc = root.ownerDocument || root;
        return templateHosts.get(doc) || doc;
    }
    function adopt(root, value) {
        if (!handles.has(root)) throw TypeError("Illegal invocation");
        const checked = sheet => {
            if (!(sheet instanceof CSSStyleSheet)) throw TypeError("Expected style sheets");
            if (!sheetText.has(sheet)) throw new DOMException("Only constructed sheets can be adopted", "NotAllowedError");
            if (sheetOptions.get(sheet).document !== sheetDocument(root))
                throw new DOMException("The sheet belongs to another document", "NotAllowedError");
            return sheet;
        };
        // Validate the entire assignment before changing the live array.
        if (value == null || typeof value[Symbol.iterator] !== "function") throw TypeError("Expected a sequence");
        const next = Array.from(value, checked);
        if (adopted.has(root)) {
            const sheets = adopted.get(root), list = backingSheets.get(sheets);
            list.length = 0;
            for (const sheet of next) putSheet(list,list.length,sheet);
            updateSheets(root,list);
            return sheets;
        }
        const index = key => typeof key === "string" && String(key >>> 0) === key && key !== "4294967295";
        const sheets = new Proxy(next, {
            set(list, key, value) {
                if (key === "length") {
                    if (+value > list.length) return false;
                    list.length = value;
                } else if (index(key)) {
                    if (+key > list.length) return false;
                    putSheet(list,key,checked(value));
                } else return Reflect.set(list,key,value);
                updateSheets(root,list);
                return true;
            },
            defineProperty(list,key,desc) {
                if (!index(key) && key !== "length") return Reflect.defineProperty(list,key,desc);
                if ("get" in desc || "set" in desc || desc.writable === false ||
                    (key === "length" ? desc.configurable || desc.enumerable : desc.configurable === false || desc.enumerable === false)) return false;
                return !("value" in desc) || this.set(list,key,desc.value);
            },
            deleteProperty(list, key) {
                if (!index(key)) return Reflect.deleteProperty(list,key);
                if (+key !== list.length-1) return false;
                list.length--;
                updateSheets(root,list);
                return true;
            },
        });
        backingSheets.set(sheets,next);
        adopted.set(root,sheets);
        if (next.length) updateSheets(root,next);
        return sheets;
    }
    // A sheet's text is the source of truth, in its style element, in the
    // constructed sheet or in the copy of a linked one: the rules are read
    // from it and a change rewrites it.
    const sheetOwners = new WeakMap(), ownedSheets = new WeakMap(), ruleLists = new WeakMap(), ruleFields = new WeakMap();
    const externalSheets = new WeakMap(), importRules = new WeakMap(), sheetOptions = new WeakMap(), replacing = new WeakSet();
    const illegal = () => { throw TypeError("Illegal constructor"); };
    function source(sheet) {
        if (sheet instanceof CSSRule) return ruleFields.get(sheet).body;
        const external = externalSheets.get(sheet);
        if (external) return external.text ??= call("sheetText", 1, external.url, "");
        const owner = sheetOwners.get(sheet);
        return owner ? owner.textContent : sheetText.get(sheet);
    }
    // What a rule contributes to its sheet's text.
    function ruleText(rule) {
        const f = ruleFields.get(rule);
        if (f.prelude) return `${f.prelude} { ${f.body} }`;
        if (f.selector) return `${f.selector} { ${[f.style, f.body].filter(Boolean).join(" ")} }`;
        return rule.cssText;
    }
    // Where a sheet or rule holds its rules, for what may be among them.
    function inside(owner) {
        const group = owner instanceof CSSRule ? "group" : "";
        for (; owner instanceof CSSRule; owner = ruleFields.get(owner).sheet) {
            if (owner instanceof CSSStyleRule) return "style";
            if (owner instanceof CSSScopeRule) return "scope";
            if (owner instanceof CSSKeyframesRule) return "keyframes";
            if (owner instanceof CSSPageRule) return "page";
        }
        return group;
    }
    function topSheet(owner) {
        while (owner instanceof CSSRule) owner = ruleFields.get(owner).sheet;
        return owner;
    }
    function setText(sheet, text) {
        sheetText.set(sheet, text);
        for (const [root, sheets] of adopted) if (sheets.includes(sheet)) updateSheets(root, sheets);
        if (fontSheets.includes(sheet)) host.showFonts(fontSheets);
    }
    function save(sheet) {
        if (!sheet) return; // of a rule that was deleted
        const state = ruleLists.get(sheet);
        const text = state.list.map(ruleText).join("\n");
        const owner = sheetOwners.get(sheet);
        if (sheet instanceof CSSRule) {
            const f = ruleFields.get(sheet);
            state.text = f.body = text;
            save(f.sheet);
        } else if (externalSheets.has(sheet)) {
            const external = externalSheets.get(sheet);
            external.text = text;
            call("editSheet", 1, external.url, text);
            revision++;
        } else if (owner) owner.textContent = text;
        else setText(sheet, text);
        state.namespaces = null;
        state.text = source(sheet);
    }
    function ruleClass(parsed) {
        if (parsed.selector) return CSSStyleRule;
        if (parsed.nested) return CSSNestedDeclarations;
        if (parsed.at === "@layer" && !parsed.prelude) return CSSLayerStatementRule;
        return ruleClasses[parsed.at];
    }
    function makeRule(sheet, parsed) {
        let rule = Object.create(ruleClass(parsed).prototype);
        // Keyframes can be read by index.
        if (parsed.at === "@keyframes") rule = new Proxy(rule, {
            get(target, key, self) {
                return typeof key === "string" && /^\d+$/.test(key) ? rulesOf(self)[key] : Reflect.get(target, key, self);
            },
        });
        ruleFields.set(rule, {...parsed, sheet, style: parsed.style || ""});
        return rule;
    }
    // What may be in a sheet or rule, with the namespaces its sheet declares.
    function context(owner) {
        const state = ruleLists.get(topSheet(owner));
        if (!state) return inside(owner);
        // All nested groups share the same top-level namespace declarations.
        state.namespaces ??= state.list.filter(rule => rule instanceof CSSNamespaceRule)
            .map(rule => `\n${rule.prefix} ${rule.namespaceURI}`).join("");
        return inside(owner) + state.namespaces;
    }
    function rulesOf(sheet) {
        let state = ruleLists.get(sheet);
        if (!state) ruleLists.set(sheet, state = {list: [], text: null});
        const text = source(sheet);
        if (state.text !== text) {
            const parsed = !text ? [] : call("rules", 1, text, sheet instanceof CSSRule ? context(sheet) : "").filter(rule => rule.valid && !(rule.at === "@import" && sheetText.has(sheet)));
            for (const rule of state.list) ruleFields.get(rule).sheet = null;
            state.list.splice(0, state.list.length, ...parsed.map(rule => makeRule(sheet, rule)));
            state.namespaces = null;
            state.text = text;
        }
        return state.list;
    }
    class CSSRuleList {
        constructor() { illegal(); }
        get length() { return listItems.get(this)().length; }
        item(index) { needs(arguments, 1); return listItems.get(this)()[index >>> 0] ?? null; }
    }
    class StyleSheetList {
        constructor() { illegal(); }
        get length() { return listItems.get(this)().length; }
        item(index) { needs(arguments, 1); return listItems.get(this)()[index >>> 0] ?? null; }
    }
    for (const type of [CSSRuleList, StyleSheetList])
        Object.defineProperty(type.prototype, Symbol.iterator, {value: Array.prototype[Symbol.iterator], configurable: true, writable: true});
    // The rules of a sheet or rule, as a page sees them.
    function shownRules(owner) {
        rulesOf(owner);
        const state = ruleLists.get(owner);
        return state.shown ??= indexedObject(CSSRuleList, () => state.list);
    }
    const sheetLists = new WeakMap();
    function sheetsIn(root) {
        if (!handles.has(root)) throw TypeError("Illegal invocation");
        if (!sheetLists.has(root)) {
            let seen = -1, list;
            sheetLists.set(root, indexedObject(StyleSheetList, () => {
                if (seen !== revision) {
                    list = queryAll(root, "style, link").map(el => el.sheet).filter(Boolean);
                    seen = revision;
                }
                return list;
            }));
        }
        return sheetLists.get(root);
    }
    const mediaSources = new WeakMap();
    function mediaQueries(list) { return call("media", 1, mediaSources.get(list).read(), ""); }
    class MediaList {
        constructor() { illegal(); }
        get length() { return mediaQueries(this).length; }
        get mediaText() { return mediaQueries(this).join(", "); }
        set mediaText(value) { mediaSources.get(this).write(call("media", 1, String(value ?? ""), "").join(", ")); }
        item(index) { needs(arguments, 1); return mediaQueries(this)[index >>> 0] ?? null; }
        appendMedium(medium) {
            if (!arguments.length) throw TypeError("Expected a medium");
            const list = mediaQueries(this), added = call("media", 1, String(medium), "");
            if (added.length === 1 && !list.includes(added[0])) this.mediaText = [...list, added[0]].join(", ");
        }
        deleteMedium(medium) {
            if (!arguments.length) throw TypeError("Expected a medium");
            const list = mediaQueries(this), [removed, ...more] = call("media", 1, String(medium), "");
            if (removed === undefined || more.length) return;
            if (!list.includes(removed)) throw new DOMException("No such medium", "NotFoundError");
            this.mediaText = list.filter(query => query !== removed).join(", ");
        }
        toString() { return this.mediaText; }
    }
    function mediaList(read, write) {
        const list = new Proxy(Object.create(MediaList.prototype), {
            get(target, key, self) {
                return typeof key === "string" && /^\d+$/.test(key) ? mediaQueries(self)[key] : Reflect.get(target, key, self);
            },
        });
        mediaSources.set(list, {read, write});
        return list;
    }
    class CSSRule {
        constructor() { illegal(); }
        get type() { return 0; }
        get cssText() {
            const f = ruleFields.get(this);
            const own = f.selector ? f.style : "";
            const rules = rulesOf(this).map(rule => rule.cssText).filter(Boolean);
            if (f.selector && !rules.length) return `${f.selector} { ${own}${own ? " " : ""}}`;
            return `${f.prelude || f.selector} {\n${[own, ...rules].filter(Boolean).map(text => `  ${text}\n`).join("")}}`;
        }
        set cssText(_) {}
        get parentStyleSheet() { return topSheet(ruleFields.get(this).sheet); }
        get parentRule() { const {sheet} = ruleFields.get(this); return sheet instanceof CSSRule ? sheet : null; }
    }
    // A rule's style, for the kinds that have one.
    function ruleStyle(rule, kind = "") {
        const f = ruleFields.get(rule);
        return f.object ||= styleObject(() => f.sourceStyle ?? f.style, text => { delete f.sourceStyle; f.style = text; save(f.sheet); }, kind, rule);
    }
    const oneLine = (head, text) => `${head} { ${text}${text ? " " : ""}}`;
    // A rule that holds others, such as @media, reads them from its body.
    class CSSGroupingRule extends CSSRule {
        get cssRules() { return shownRules(this); }
        insertRule(text, index = 0) { return insertRule(this, arguments.length, text, index); }
        deleteRule(index) { deleteRule(this, arguments.length, index); }
    }
    class CSSConditionRule extends CSSGroupingRule {
        get conditionText() { return ruleFields.get(this).condition; }
    }
    class CSSMediaRule extends CSSConditionRule {
        get type() { return 4; }
        get conditionText() { return this.media.mediaText; }
        get matches() {
            if (!(this instanceof CSSMediaRule)) throw TypeError("Illegal invocation");
            const view = this.parentStyleSheet?.ownerNode?.ownerDocument.defaultView ?? window;
            return view.matchMedia(this.conditionText).matches;
        }
        get media() {
            const f = ruleFields.get(this);
            return f.mediaList ||= mediaList(() => f.prelude.slice(6), text => { f.prelude = `@media ${text}`; save(f.sheet); });
        }
        set media(value) { this.media.mediaText = value; }
    }
    class CSSSupportsRule extends CSSConditionRule {
        get matches() {
            if (!(this instanceof CSSSupportsRule)) throw TypeError("Illegal invocation");
            return CSS.supports(this.conditionText);
        }
        get type() { return 12; }
    }
    class CSSContainerRule extends CSSConditionRule {
        get containerName() { return ruleFields.get(this).name; }
        get containerQuery() { return ruleFields.get(this).query; }
        get conditions() {
            const f = ruleFields.get(this);
            return f.list ??= Object.freeze(f.conditions.map(([name,query]) => ({name, query})));
        }
    }
    class CSSSupportsConditionRule extends CSSGroupingRule {
        get name() { return ruleFields.get(this).name; }
    }
    class CSSStartingStyleRule extends CSSGroupingRule {}
    class CSSLayerBlockRule extends CSSGroupingRule {
        get name() { return ruleFields.get(this).names[0] ?? ""; }
    }
    class CSSLayerStatementRule extends CSSRule {
        get nameList() { return ruleFields.get(this).nameList ||= Object.freeze([...ruleFields.get(this).names]); }
        get cssText() { return `@layer ${this.nameList.join(", ")};`; }
        set cssText(_) {}
    }
    class CSSScopeRule extends CSSGroupingRule {
        get start() { return ruleFields.get(this).start || null; }
        get end() { return ruleFields.get(this).end || null; }
    }
    const cssString = text => `"${String(text).replace(/["\\]/g, "\\$&").replace(/[\0-\x1f\x7f]/g, c => `\\${c.charCodeAt(0).toString(16)} `)}"`;
    class CSSImportRule extends CSSRule {
        get type() { return 3; }
        get href() { return ruleFields.get(this).href; }
        get media() {
            const f = ruleFields.get(this);
            return f.mediaList ||= mediaList(() => f.media.join(", "), text => { f.media = call("media", 1, text, ""); save(f.sheet); });
        }
        set media(value) { this.media.mediaText = value; }
        get layerName() { return ruleFields.get(this).layer ?? null; }
        get supportsText() { return ruleFields.get(this).supports ?? null; }
        get styleSheet() {
            const f = ruleFields.get(this);
            if (f.child === undefined) {
                f.child = f.load ? externalSheet(call("sheet", 1, f.href, sheetBase(topSheet(this)))) : null;
                if (f.child) importRules.set(f.child, this);
            }
            return f.child;
        }
        get cssText() {
            const f = ruleFields.get(this);
            const layer = f.layer == null ? "" : f.layer ? ` layer(${f.layer})` : " layer";
            const supports = f.supports == null ? "" : ` supports(${f.supports})`;
            return `@import url(${cssString(f.href)})${layer}${supports}${f.media.length ? " " + f.media.join(", ") : ""};`;
        }
        set cssText(_) {}
    }
    class CSSNamespaceRule extends CSSRule {
        get type() { return 10; }
        get prefix() { return ruleFields.get(this).prefix; }
        get namespaceURI() { return ruleFields.get(this).uri; }
        get cssText() { return `@namespace ${this.prefix ? CSS.escape(this.prefix) + " " : ""}url(${cssString(this.namespaceURI)});`; }
        set cssText(_) {}
    }
    class CSSPositionTryRule extends CSSRule {
        get name() { return ruleFields.get(this).name; }
        get style() { return ruleStyle(this, "@position-try"); }
        set style(value) { this.style.cssText = value; }
        get cssText() { return oneLine("@position-try " + this.name, ruleFields.get(this).style); }
        set cssText(_) {}
    }
    class CSSFontFaceRule extends CSSRule {
        get type() { return 5; }
        get style() { return ruleStyle(this, "@font-face"); }
        set style(value) { this.style.cssText = value; }
        get cssText() { return oneLine("@font-face", ruleFields.get(this).style); }
        set cssText(_) {}
    }
    class CSSMarginRule extends CSSRule {
        get type() { return 9; }
        get name() { return ruleFields.get(this).name; }
        get style() { return ruleStyle(this); }
        set style(value) { this.style.cssText = value; }
        get cssText() { return oneLine("@" + this.name, ruleFields.get(this).style); }
        set cssText(_) {}
    }
    class CSSPageRule extends CSSGroupingRule {
        get type() { return 6; }
        get selectorText() { return ruleFields.get(this).name; }
        set selectorText(value) {
            const f = ruleFields.get(this);
            const [parsed, ...more] = call("rules", 1, `@page ${value} {}`, "");
            if (more.length || !parsed?.valid) return;
            f.name = parsed.name;
            save(f.sheet);
        }
        get style() { return ruleStyle(this, "@page"); }
        set style(value) { this.style.cssText = value; }
        get cssText() {
            const body = [ruleFields.get(this).style, ...rulesOf(this).map(ruleText)].filter(Boolean).join(" ");
            return oneLine(this.selectorText ? `@page ${this.selectorText}` : "@page", body);
        }
        set cssText(_) {}
    }
    function keyframeKey(text) {
        const [parsed, ...more] = call("rules", 1, `${text} {}`, "keyframes");
        return !more.length && parsed?.valid ? parsed.key : null;
    }
    class CSSKeyframeRule extends CSSRule {
        get type() { return 8; }
        get keyText() { return ruleFields.get(this).key; }
        set keyText(value) {
            if (!ruleFields.has(this)) throw TypeError("Illegal invocation");
            const f = ruleFields.get(this), key = keyframeKey(value);
            if (key === null) throw new DOMException("Invalid keyframe selector", "SyntaxError");
            f.key = key;
            save(f.sheet);
        }
        get style() { return ruleStyle(this, "@keyframes"); }
        set style(value) { this.style.cssText = value; }
        get cssText() { return oneLine(this.keyText, ruleFields.get(this).style); }
        set cssText(_) {}
    }
    class CSSKeyframesRule extends CSSRule {
        get type() { return 7; }
        get name() { return ruleFields.get(this).name; }
        set name(value) {
            const f = ruleFields.get(this);
            const [parsed] = call("rules", 1, `@keyframes ${cssString(value)} {}`, "");
            if (!parsed?.valid) return;
            f.name = parsed.name;
            f.written = parsed.written;
            save(f.sheet);
        }
        get cssRules() {
            if (!ruleFields.has(this)) throw TypeError("Illegal invocation");
            return shownRules(this);
        }
        get length() { return this.cssRules.length; }
        appendRule(text) {
            if (!ruleFields.has(this)) throw TypeError("Illegal invocation");
            if (!arguments.length) throw TypeError("Missing argument");
            const list = rulesOf(this), [parsed, ...more] = call("rules", 1, String(text), "keyframes");
            if (more.length || !parsed?.valid) return;
            list.push(makeRule(this, parsed));
            save(this);
        }
        findRule(key) {
            if (!ruleFields.has(this)) throw TypeError("Illegal invocation");
            if (!arguments.length) throw TypeError("Missing argument");
            key = keyframeKey(key);
            return key === null ? null : rulesOf(this).findLast(rule => rule.keyText === key) ?? null;
        }
        deleteRule(key) {
            if (!arguments.length) throw TypeError("Missing argument");
            const list = rulesOf(this), rule = this.findRule(key);
            if (!rule) return;
            list.splice(list.indexOf(rule), 1);
            ruleFields.get(rule).sheet = null;
            save(this);
        }
        get cssText() { return `@keyframes ${ruleFields.get(this).written} {\n${rulesOf(this).map(rule => `  ${rule.cssText}\n`).join("")}}`; }
        set cssText(_) {}
    }
    class CSSCounterStyleRule extends CSSRule {
        get type() { return 11; }
        get name() { return ruleFields.get(this).name; }
        set name(value) {
            const f = ruleFields.get(this);
            const [parsed, ...more] = call("rules", 1, `@counter-style ${value} {}`, "");
            if (more.length || !parsed?.valid) return;
            f.name = parsed.name;
            save(f.sheet);
        }
        get cssText() { return oneLine(`@counter-style ${this.name}`, ruleFields.get(this).style); }
        set cssText(_) {}
    }
    for (const name of ["system", "symbols", "additive-symbols", "negative", "prefix", "suffix", "range", "pad", "speak-as", "fallback"]) {
        const key = name.replace(/-./, s => s[1].toUpperCase());
        const read = rule => ruleStyle(rule, "@counter-style").getPropertyValue(name);
        Object.defineProperty(CSSCounterStyleRule.prototype, key, {
            configurable: true, enumerable: true,
            get() { return read(this); },
            // A value that would leave the rule without a use is ignored.
            set(value) {
                value = String(value);
                if (!value.trim()) return;
                const style = ruleStyle(this, "@counter-style"), old = read(this);
                const system = (style.getPropertyValue("system") || "symbolic").split(" ")[0];
                style.setProperty(name, value);
                const now = read(this), few = system === "alphabetic" || system === "numeric" ? 2 : 1;
                if (name === "system" && now.split(" ")[0] !== system
                    || name === "symbols" && (system === "extends" || now.split(" ").length < few)
                    || name === "additive-symbols" && system === "extends") style.setProperty(name, old);
            },
        });
    }
    class CSSViewTransitionRule extends CSSRule {
        get navigation() { return ruleFields.get(this).navigation; }
        get types() { return Object.freeze(ruleFields.get(this).types); }
        get cssText() {
            const nav = this.navigation ? "navigation: "+this.navigation+"; " : "";
            const types = this.types.length ? "types: "+this.types.map(CSS.escape).join(" ")+"; " : ruleFields.get(this).none ? "types: none; " : "";
            return "@view-transition { "+nav+types+"}";
        }
    }
    class CSSPropertyRule extends CSSRule {
        get name() { return ruleFields.get(this).name; }
        get syntax() { return ruleFields.get(this).syntax; }
        get inherits() { return ruleFields.get(this).inherits; }
        get initialValue() { return ruleFields.get(this).initial ?? null; }
        get cssText() {
            const initial = this.initialValue === null ? "" : ` initial-value: ${this.initialValue};`;
            return `@property ${CSS.escape(this.name)} { syntax: ${cssString(this.syntax)}; inherits: ${this.inherits};${initial} }`;
        }
        set cssText(_) {}
    }
    class CSSFontPaletteValuesRule extends CSSRule {
        get name() { return ruleFields.get(this).name; }
        get fontFamily() { return ruleStyle(this, "@font-palette-values").getPropertyValue("font-family"); }
        get basePalette() { return ruleStyle(this, "@font-palette-values").getPropertyValue("base-palette"); }
        get overrideColors() { return ruleStyle(this, "@font-palette-values").getPropertyValue("override-colors"); }
        get cssText() { return oneLine(`@font-palette-values ${CSS.escape(this.name)}`, ruleFields.get(this).style); }
        set cssText(_) {}
    }
    // The blocks of a rule in the order they are written, and how many
    // numbers each of their names can have.
    const featureBlocks = {"swash": 1, "stylistic": 1, "ornaments": 1, "annotation": 1, "character-variant": 2, "styleset": Infinity, "historical-forms": 1};
    const featureMaps = new WeakMap();
    class CSSFontFeatureValuesMap {
        constructor() { illegal(); }
        get size() { return featureMaps.get(this).values.size; }
        get(name) { return featureMaps.get(this).values.get(String(name))?.slice(); }
        has(name) { return featureMaps.get(this).values.has(String(name)); }
        set(name, values) {
            const map = featureMaps.get(this);
            const list = Array.from(typeof values === "object" && values ? values : [values], n => Number(n) >>> 0);
            if (!list.length || list.length > map.limit) throw new DOMException("Too many values", "InvalidAccessError");
            map.values.set(String(name), list);
            save(map.fields.sheet);
            return this;
        }
        delete(name) {
            const map = featureMaps.get(this), found = map.values.delete(String(name));
            if (found) save(map.fields.sheet);
            return found;
        }
        clear() {
            const map = featureMaps.get(this);
            map.values.clear();
            save(map.fields.sheet);
        }
        forEach(run, self = undefined) { for (const [name, values] of this) run.call(self, values, name, this); }
        keys() { return featureMaps.get(this).values.keys(); }
        values() { return Array.from(featureMaps.get(this).values.values(), list => list.slice()).values(); }
        entries() { return Array.from(featureMaps.get(this).values, ([name, list]) => [name, list.slice()]).values(); }
    }
    Object.defineProperty(CSSFontFeatureValuesMap.prototype, Symbol.iterator, {value: CSSFontFeatureValuesMap.prototype.entries, writable: true, configurable: true});
    class CSSFontFeatureValuesRule extends CSSRule {
        get type() { return 14; }
        get fontFamily() { return ruleFields.get(this).name; }
        set fontFamily(value) {
            const f = ruleFields.get(this);
            const [parsed, ...more] = call("rules", 1, `@font-feature-values ${value} {}`, "");
            if (more.length || !parsed?.valid) return;
            f.name = parsed.name;
            save(f.sheet);
        }
        get cssText() {
            const f = ruleFields.get(this), out = f.display ? [`font-display: ${f.display};`] : [];
            for (const kind in featureBlocks) {
                const values = Array.from(featureMap(this, kind), ([name, list]) => `${CSS.escape(name)}: ${list.join(" ")};`);
                if (values.length) out.push(`@${kind} { ${values.join(" ")} }`);
            }
            return oneLine(`@font-feature-values ${f.name}`, out.join(" "));
        }
        set cssText(_) {}
    }
    function featureMap(rule, kind) {
        const f = ruleFields.get(rule);
        f.maps ||= {};
        if (!f.maps[kind]) {
            f.maps[kind] = Object.create(CSSFontFeatureValuesMap.prototype);
            featureMaps.set(f.maps[kind], {values: new Map(f.blocks[kind] || []), limit: featureBlocks[kind], fields: f});
        }
        return f.maps[kind];
    }
    for (const kind in featureBlocks) Object.defineProperty(CSSFontFeatureValuesRule.prototype, kind.replace(/-(.)/, (_, c) => c.toUpperCase()), {
        configurable: true, enumerable: true, get() { return featureMap(this, kind); },
    });
    function checkIndex(index, end) {
        index >>>= 0;
        if (index > end) throw new DOMException("No rule at that index", "IndexSizeError");
        return index;
    }
    function insertRule(owner, given, text, index) {
        if (!given) throw TypeError("Expected a rule");
        if (replacing.has(owner)) throw new DOMException("The sheet is being replaced", "NotAllowedError");
        const list = rulesOf(owner);
        index = checkIndex(index, list.length);
        const [parsed, ...more] = call("rules", 1, String(text), context(owner));
        if (!more.length && parsed?.misplaced) throw new DOMException("Rule cannot be nested", "HierarchyRequestError");
        // Declarations alone need one that is supported.
        const known = !parsed?.nested || parsed.declarations.some(([name, value]) => call("supports", 1, `(${name}: ${value})`, ""));
        if (more.length || !parsed?.valid || !known || parsed.at === "@import" && sheetText.has(owner))
            throw new DOMException("Invalid rule", "SyntaxError");
        if (!(owner instanceof CSSRule)) {
            // Imports come first, then namespaces. A named layer can come before either.
            const place = rule => rule.at === "@import" ? 0 : rule.at === "@namespace" ? 1 : rule.at === "@layer" && !rule.prelude ? null : 2;
            const places = list.map(rule => place(ruleFields.get(rule))), at = place(parsed);
            if (at !== null && (places.slice(0, index).some(p => p !== null && p > at) || places.slice(index).some(p => p !== null && p < at)))
                throw new DOMException("Rule is out of order", "HierarchyRequestError");
            if (at === 1 && places.some(p => p !== 0 && p !== 1)) throw new DOMException("The sheet has other rules", "InvalidStateError");
        }
        list.splice(index, 0, makeRule(owner, parsed));
        save(owner);
        return index;
    }
    function deleteRule(owner, given, index) {
        if (!given) throw TypeError("Expected an index");
        if (replacing.has(owner)) throw new DOMException("The sheet is being replaced", "NotAllowedError");
        const list = rulesOf(owner);
        index = checkIndex(index, list.length - 1);
        if (list[index] instanceof CSSNamespaceRule && list.some(rule => !(rule instanceof CSSNamespaceRule || rule instanceof CSSImportRule)))
            throw new DOMException("The sheet has other rules", "InvalidStateError");
        const [rule] = list.splice(index, 1);
        ruleFields.get(rule).sheet = null;
        save(owner);
    }
    class CSSStyleRule extends CSSGroupingRule {
        get type() { return 1; }
        get selectorText() { return ruleFields.get(this).selector; }
        set selectorText(value) {
            const f = ruleFields.get(this);
            const [parsed, ...more] = call("rules", 1, String(value) + "{}", context(f.sheet));
            if (more.length || !parsed?.selector) return;
            f.selector = parsed.selector;
            save(f.sheet);
        }
        get style() { return ruleStyle(this); }
        set style(value) { this.style.cssText = value; }
    }
    // Declarations that follow a nested rule.
    class CSSNestedDeclarations extends CSSRule {
        get style() { return ruleStyle(this); }
        set style(value) { this.style.cssText = value; }
        get cssText() { return ruleFields.get(this).style; }
        set cssText(_) {}
    }
    Object.defineProperty(Element.prototype, "matchContainer", {enumerable:true});
    const ruleClasses = {"@view-transition": CSSViewTransitionRule, "@media": CSSMediaRule, "@supports": CSSSupportsRule, "@supports-condition": CSSSupportsConditionRule, "@container": CSSContainerRule, "@layer": CSSLayerBlockRule,
        "@position-try": CSSPositionTryRule, "@scope": CSSScopeRule, "@starting-style": CSSStartingStyleRule, "@import": CSSImportRule, "@namespace": CSSNamespaceRule, "@font-face": CSSFontFaceRule, "@page": CSSPageRule, margin: CSSMarginRule,
        "@keyframes": CSSKeyframesRule, "keyframe": CSSKeyframeRule, "@counter-style": CSSCounterStyleRule, "@property": CSSPropertyRule,
        "@font-palette-values": CSSFontPaletteValuesRule, "@font-feature-values": CSSFontFeatureValuesRule};
    const ruleTypes = {STYLE_RULE: 1, CHARSET_RULE: 2, IMPORT_RULE: 3, MEDIA_RULE: 4, FONT_FACE_RULE: 5, PAGE_RULE: 6, KEYFRAMES_RULE: 7,
        KEYFRAME_RULE: 8, MARGIN_RULE: 9, NAMESPACE_RULE: 10, COUNTER_STYLE_RULE: 11, SUPPORTS_RULE: 12, FONT_FEATURE_VALUES_RULE: 14};
    for (const [name, value] of Object.entries(ruleTypes))
        for (const target of [CSSRule, CSSRule.prototype]) Object.defineProperty(target, name, {value, enumerable: true});
    class StyleSheet {
        constructor() { illegal(); }
        get type() { return "text/css"; }
        get href() { return externalSheets.get(this)?.url ?? null; }
        get ownerNode() {
            const owner = sheetOwners.get(this);
            return owner?.isConnected && owner.sheet === this ? owner : null;
        }
        get parentStyleSheet() { return this.ownerRule?.parentStyleSheet ?? null; }
        get title() { return this.ownerNode?.getAttribute("title") || null; }
        get media() {
            const options = sheetOptions.get(this) || {}, owner = sheetOwners.get(this), rule = importRules.get(this);
            sheetOptions.set(this, options);
            if (rule) return rule.media;
            return options.list ||= owner ? mediaList(() => owner.getAttribute("media") || "", text => owner.setAttribute("media", text)) :
                mediaList(() => options.media || "", text => { options.media = text; if (sheetText.has(this)) setText(this, sheetText.get(this)); });
        }
        set media(value) { this.media.mediaText = value; }
        get disabled() {
            const owner = sheetOwners.get(this);
            return owner ? call("flagged", handles.get(owner), "sheet-disabled", "") : Boolean(sheetOptions.get(this)?.disabled);
        }
        set disabled(on) {
            const owner = sheetOwners.get(this);
            if (owner) return flag(owner, "sheet-disabled", Boolean(on));
            const options = sheetOptions.get(this) || {};
            options.disabled = Boolean(on);
            sheetOptions.set(this, options);
            if (sheetText.has(this)) setText(this, sheetText.get(this));
        }
    }
    function readable(sheet) {
        if (externalSheets.get(sheet)?.closed) throw new DOMException("The sheet is from another origin", "SecurityError");
    }
    function constructed(sheet) {
        if (!sheetText.has(sheet) || replacing.has(sheet)) throw new DOMException("The sheet cannot be replaced", "NotAllowedError");
    }
    function replaceText(sheet, text) {
        for (const rule of ruleLists.get(sheet)?.list || []) ruleFields.get(rule).sheet = null;
        setText(sheet, text);
        if (/@import/i.test(text)) { rulesOf(sheet); save(sheet); }
    }
    class CSSStyleSheet extends StyleSheet {
        constructor({baseURL, media = "", disabled = false} = {}) {
            const sheet = Object.create(new.target.prototype);
            const base = baseURL === undefined ? "" : call("sheet", 1, String(baseURL), "")?.[0];
            if (base === undefined) throw new DOMException("Invalid base URL", "NotAllowedError");
            sheetText.set(sheet, "");
            sheetOptions.set(sheet, {document, base, media: typeof media === "string" ? media : media.mediaText, disabled: Boolean(disabled)});
            return sheet;
        }
        replaceSync(text) {
            needs(arguments, 1);
            constructed(this);
            replaceText(this, String(text));
        }
        async replace(text) {
            constructed(this);
            text = String(text);
            replacing.add(this);
            await null;
            replacing.delete(this);
            replaceText(this, text);
            return this;
        }
        get ownerRule() {
            const rule = importRules.get(this);
            return rule && ruleFields.get(rule).sheet ? rule : null;
        }
        get cssRules() { readable(this); return shownRules(this); }
        get rules() { return this.cssRules; }
        insertRule(text, index = 0) { readable(this); return insertRule(this, arguments.length, text, index); }
        deleteRule(index) { readable(this); deleteRule(this, arguments.length, index); }
        addRule(selector = "undefined", body = "undefined", index = this.cssRules.length) { this.insertRule(`${selector} { ${body} }`, index); return -1; }
        removeRule(index = 0) { this.deleteRule(index); }
    }
    const sheetBase = sheet => externalSheets.get(sheet)?.url ?? "";
    // A sheet that was fetched for a link or an import, or null without one.
    function externalSheet(info) {
        if (!info?.[1]) return null;
        const [url, , open] = info;
        const sheet = Object.create(CSSStyleSheet.prototype);
        externalSheets.set(sheet, {url, closed: !open});
        return sheet;
    }
    // A dynamically inserted same-origin link may not be among the sheets
    // supplied with the initial document. Use the window's normal fetch queue.
    const loadingLinks = new WeakMap();
    let resourceTiming;
    window.installResourceTiming = callback => {
        resourceTiming = callback;
        return () => host.timeFonts?.();
    };
    host.resourceTiming = (...entry) => resourceTiming?.(...entry);
    async function loadLinkedStyle(el) {
        if (loadingLinks.has(el) || typeof host.frameFetch !== "function" || el.integrity) return;
        const url = invoke(el,"linkSheet",el.getAttribute("href") || "")?.[0];
        if (!url || !invoke(el,"canLoadStyle",url)) return;
        const request = {};
        loadingLinks.set(el,request);
        const start = performance.now();
        let text;
        try {
            const reply = await host.frameFetch(url);
            const type = reply.headers.get("content-type")?.split(";")[0].trim().toLowerCase();
            if (reply.ok && (!type || type === "text/css") && (!reply.url || new URL(reply.url).origin === location.origin))
                text = await reply.text();
        } catch {}
        if (loadingLinks.get(el) !== request) return;
        loadingLinks.delete(el);
        if (!el.isConnected || el.disabled) return;
        resourceTiming?.(url,"link",start);
        if (text === undefined || !invoke(el,"linkedStyle",url,text)) {
            dispatch(el,new Event("error"));
            return;
        }
        revision++;
        sheetLoaded(el);
    }
    // A sheet that a script adds loads after the script.
    const loadedSheets = [], scriptSheets = new WeakSet();
    let titled = false;
    function sheetLoaded(el) {
        if (!el.isConnected) return;
        if (!el.sheet) {
            if (el instanceof HTMLLinkElement) loadLinkedStyle(el);
            return;
        }
        scriptSheets.add(el);
        // The first title is the preferred one, wherever later sheets go.
        if (!titled && el.title && el.getRootNode() === document) {
            const others = queryAll(document, "style[title], link[title]").filter(other => other !== el && other.title && other.sheet);
            flag(others[0] || el, "sheet-preferred", true);
            titled = true;
        }
        if (loadedSheets.includes(el)) return;
        if (loadedSheets.push(el) === 1) setTimeout(() => {
            for (const el of loadedSheets.splice(0)) if (el.isConnected) dispatch(el, new Event("load"));
        }, 0);
    }
    // The sheets that came with the page load before the page has.
    function pageSheetsLoaded() {
        for (const el of document.querySelectorAll("style, link")) {
            if (!scriptSheets.has(el) && el.sheet) dispatch(el, new Event("load"));
        }
    }
    function ownSheet(el, make) {
        if (!handles.has(el)) throw TypeError("Illegal invocation");
        if (!el.isConnected) return null;
        if (!ownedSheets.has(el)) {
            const sheet = make();
            if (!sheet) return null;
            sheetOwners.set(sheet, el);
            ownedSheets.set(el, sheet);
        }
        return ownedSheets.get(el);
    }
    class HTMLStyleElement extends HTMLElement {
        get sheet() { return ownSheet(this, () => Object.create(CSSStyleSheet.prototype)); }
        get media() { return this.getAttribute("media") || ""; }
        set media(value) { this.setAttribute("media", value); }
        get disabled() { return this.sheet?.disabled ?? false; }
        set disabled(on) { if (this.sheet) this.sheet.disabled = on; }
    }
    Object.defineProperties(HTMLLinkElement.prototype, {
        sheet: {configurable: true, get() {
            const rel = this.rel.toLowerCase().split(/\s+/);
            if (!rel.includes("stylesheet") || this.disabled || !this.getAttribute("href")) return null;
            // Another address is another sheet.
            const info = invoke(this,"linkSheet",this.getAttribute("href")), old = ownedSheets.get(this);
            if (old && externalSheets.get(old).url !== info?.[0]) ownedSheets.delete(this);
            return ownSheet(this, () => externalSheet(info));
        }},
        disabled: {configurable: true, get() { return this.hasAttribute("disabled"); }, set(on) {
            const was = this.disabled;
            this.toggleAttribute("disabled", Boolean(on));
            if (on) ownedSheets.delete(this);
            if (!was || on) return;
            flag(this, "sheet-enabled", true);
            sheetLoaded(this);
        }},
    });
