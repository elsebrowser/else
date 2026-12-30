    // Keep the brand and the original string private. In particular neither a
    // borrowed prototype nor an overridden toString can supply trusted text.
    const requireTrusted = call("trustedTypes", 1, "", "");
    const trustedValues = new WeakMap(), policies = new Map();
    const readTrusted = trustedValues.get.bind(trustedValues);
    const saveTrusted = trustedValues.set.bind(trustedValues);
    const lookupPolicy = policies.get.bind(policies), savePolicy = policies.set.bind(policies);
    const makeObject = Object.create, asString = String, applyRule = Reflect.apply;
    class TrustedValue {
        constructor() { throw TypeError("Illegal constructor"); }
        toString() { return readTrusted(this).text; }
        toJSON() { return readTrusted(this).text; }
    }
    class TrustedHTML extends TrustedValue {}
    class TrustedScript extends TrustedValue {}
    class TrustedScriptURL extends TrustedValue {}
    const brands = {HTML: TrustedHTML.prototype, Script: TrustedScript.prototype, ScriptURL: TrustedScriptURL.prototype};
    function wrapTrusted(kind, text) {
        const value = makeObject(brands[kind]);
        saveTrusted(value, {kind, text});
        return value;
    }
    function convertRule(rule, input, args, optional) {
        if (!rule) {
            if (optional) return null;
            throw TypeError("Missing Trusted Types policy callback");
        }
        const result = applyRule(rule, undefined, [asString(input), ...args]);
        return result == null ? (optional ? null : "") : asString(result);
    }
    const rules = new WeakMap(), readRules = rules.get.bind(rules), setRules = rules.set.bind(rules);
    class TrustedTypePolicy {
        constructor() { throw TypeError("Illegal constructor"); }
        get name() { return readRules(this).name; }
        createHTML(input, ...args) { return wrapTrusted("HTML", convertRule(readRules(this).HTML, input, args)); }
        createScript(input, ...args) { return wrapTrusted("Script", convertRule(readRules(this).Script, input, args)); }
        createScriptURL(input, ...args) { return wrapTrusted("ScriptURL", convertRule(readRules(this).ScriptURL, input, args)); }
    }
    class TrustedTypePolicyFactory {
        constructor() { throw TypeError("Illegal constructor"); }
        createPolicy(name, options = {}) {
            name = asString(name);
            const callbacks = {name, HTML: options.createHTML, Script: options.createScript, ScriptURL: options.createScriptURL};
            for (const fn of [callbacks.HTML, callbacks.Script, callbacks.ScriptURL])
                if (fn !== undefined && typeof fn !== "function") throw TypeError("Expected policy callback");
            const duplicate = !!lookupPolicy(name);
            if ((duplicate && name === "default") || !call("trustedPolicy", 1, name, duplicate))
                throw TypeError("Disallowed Trusted Types policy: " + name);
            const policy = makeObject(TrustedTypePolicy.prototype);
            setRules(policy, callbacks);
            savePolicy(name, policy);
            return policy;
        }
        get defaultPolicy() { return lookupPolicy("default") ?? null; }
        get emptyHTML() { return emptyHTML; }
        get emptyScript() { return emptyScript; }
        isHTML(value) { return readTrusted(value)?.kind === "HTML"; }
        isScript(value) { return readTrusted(value)?.kind === "Script"; }
        isScriptURL(value) { return readTrusted(value)?.kind === "ScriptURL"; }
    }
    const emptyHTML = wrapTrusted("HTML", ""), emptyScript = wrapTrusted("Script", "");
    Object.assign(window, {TrustedHTML, TrustedScript, TrustedScriptURL, TrustedTypePolicy, TrustedTypePolicyFactory,
        trustedTypes: makeObject(TrustedTypePolicyFactory.prototype)});

    function trusted(value, kind, sink) {
        const entry = readTrusted(value);
        if (entry?.kind === kind) return entry.text;
        if (!requireTrusted) return asString(value);
        const type = "Trusted" + kind;
        const rule = readRules(lookupPolicy("default"))?.[kind];
        const text = convertRule(rule, value, [type, sink], true);
        if (text == null) throw TypeError(sink + " requires " + type);
        return text;
    }
    function trustedAttribute(el, name, value, namespace) {
        if (!requireTrusted || namespace) return asString(value);
        const tag = invoke(el, "local");
        if (tag === "script" && (name === "src" || name === "href"))
            return trusted(value, "ScriptURL", "HTMLScriptElement src");
        if (tag === "iframe" && name === "srcdoc") return trusted(value, "HTML", "HTMLIFrameElement srcdoc");
        if (name.startsWith("on")) return trusted(value, "Script", "Element setAttribute");
        return asString(value);
    }
    function trustedMarkup(parts) {
        let text = "", allTrusted = true;
        for (const part of parts) {
            const entry = readTrusted(part);
            if (entry?.kind === "HTML") text += entry.text;
            else { allTrusted = false; text += asString(part); }
        }
        if (allTrusted) return text;
        return trusted(text, "HTML", "Document write");
    }
    window.trustedWorkerURL = (url, sink) => trusted(url, "ScriptURL", sink);
    if (requireTrusted) {
        const evaluate = window.eval;
        window.eval = value => typeof value === "string" || readTrusted(value)?.kind === "Script" ?
            evaluate(trusted(value, "Script", "eval")) : value;
        for (const sample of [function(){}, async function(){}, function*(){}, async function*(){}]) {
            const proto = Object.getPrototypeOf(sample), Original = proto.constructor;
            const Checked = function(...args) {
                for (let i = 0; i < args.length; i++) args[i] = trusted(args[i], "Script", "Function");
                return applyRule(Original, undefined, args);
            };
            Checked.prototype = proto;
            proto.constructor = Checked;
            if (proto === Function.prototype) window.Function = Checked;
        }
    }
