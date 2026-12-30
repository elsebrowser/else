((parse, form) => {
    delete globalThis.parseURL;
    delete globalThis.formString;
    const usv = value => `${value}`.toWellFormed();
    const escape = s => form(s, true);
    const decode = s => form(s, false);
    function pairs(query) {
        const entries = [];
        for (const part of query.replace(/^\?/, "").split("&")) {
            if (!part) continue;
            const i = part.indexOf("=");
            entries.push(i < 0 ? [decode(part), ""] : [decode(part.slice(0,i)), decode(part.slice(i+1))]);
        }
        return entries;
    }
    function requireArgs(args, n) {
        if (args.length < n) throw TypeError("Missing argument");
    }
    const lists = new WeakMap();
    const owners = new WeakMap();
    function update(params) {
        const owner = owners.get(params);
        if (owner) owner(params.toString());
    }
    class URLSearchParams {
        constructor(init = "") {
            let list;
            if (Object(init) !== init) {
                list = pairs(usv(init));
            } else if (init[Symbol.iterator] != null) {
                list = [];
                for (const pair of init) {
                    if (!pair?.[Symbol.iterator]) throw TypeError("Expected a name/value pair");
                    const values = [...pair];
                    if (values.length !== 2) throw TypeError("Expected a name/value pair");
                    list.push(values.map(usv));
                }
            } else {
                const record = new Map();
                for (const key of Object.keys(init)) record.set(usv(key), usv(init[key]));
                list = [...record];
            }
            lists.set(this, list);
        }
        get size() { return lists.get(this).length; }
        append(name, value) {
            requireArgs(arguments, 2);
            lists.get(this).push([usv(name), usv(value)]);
            update(this);
        }
        delete(name, value = undefined) {
            requireArgs(arguments, 1);
            name = usv(name);
            if (value !== undefined) value = usv(value);
            lists.set(this, lists.get(this).filter(([k,v]) => k !== name || (value !== undefined && v !== value)));
            update(this);
        }
        get(name) {
            requireArgs(arguments, 1);
            name = usv(name);
            return lists.get(this).find(([k]) => k === name)?.[1] ?? null;
        }
        getAll(name) {
            requireArgs(arguments, 1);
            name = usv(name);
            return lists.get(this).filter(([k]) => k === name).map(([,v]) => v);
        }
        has(name, value = undefined) {
            requireArgs(arguments, 1);
            name = usv(name);
            if (value !== undefined) value = usv(value);
            return lists.get(this).some(([k,v]) => k === name && (value === undefined || value === v));
        }
        set(name, value) {
            requireArgs(arguments, 2);
            name = usv(name);
            value = usv(value);
            let found = false;
            const next = [];
            for (const pair of lists.get(this)) {
                if (pair[0] !== name) next.push(pair);
                else if (!found) { next.push([name,value]); found = true; }
            }
            if (!found) next.push([name,value]);
            lists.set(this, next);
            update(this);
        }
        sort() {
            lists.get(this).sort(([a],[b]) => a < b ? -1 : a > b ? 1 : 0);
            update(this);
        }
        *entries() {
            // Re-read on every step, including after the owner changes its search.
            for (let i = 0; i < this.size; i++) yield lists.get(this)[i].slice();
        }
        *keys() { for (const [k] of this) yield k; }
        *values() { for (const [,v] of this) yield v; }
        forEach(fn, thisArg = undefined) {
            if (typeof fn !== "function") throw TypeError("Expected callback");
            for (const [k,v] of this) fn.call(thisArg,v,k,this);
        }
        toString() {
            return lists.get(this).map(([k,v]) => escape(k)+"="+escape(v)).join("&");
        }
    }
    URLSearchParams.prototype[Symbol.iterator] = URLSearchParams.prototype.entries;

    function resolve(input, base) {
        return base === undefined ? parse(usv(input)) : parse(usv(input),usv(base));
    }
    // Parsing a complete URL trims surrounding spaces. Component setters
    // must preserve them even at the end of a URL.
    const component = v => usv(v).replaceAll(" ", "%20");
    class URL {
        #parts;
        #params;
        constructor(input, base = undefined) {
            requireArgs(arguments,1);
            this.#parts = resolve(input,base);
            if (!this.#parts) throw TypeError("Invalid URL");
            this.#params = new URLSearchParams(this.#parts.search);
            owners.set(this.#params, query => { this.#replace("search",query ? "?"+query : ""); });
        }
        static canParse(input, base = undefined) {
            requireArgs(arguments,1);
            return !!resolve(input,base);
        }
        static parse(input, base = undefined) {
            requireArgs(arguments,1);
            const result = resolve(input,base);
            return result ? new URL(result.href) : null;
        }
        get href() { return this.#parts.href; }
        set href(value) {
            const result = resolve(value);
            if (!result) throw TypeError("Invalid URL");
            this.#parts = result;
            lists.set(this.#params,pairs(result.search));
        }
        get origin() { return this.#parts.origin; }
        get searchParams() { return this.#params; }
        #replace(key, value) {
            const p = this.#parts;
            const next = {...p, [key]: value};
            if (key === "hostname" || key === "port") {
                next.host = next.hostname + (next.port ? ":"+next.port : "");
            }
            const auth = next.username + (next.password ? ":"+next.password : "");
            const authority = p.host ? "//"+(auth ? auth+"@" : "")+next.host : "";
            const result = parse(next.protocol+authority+next.pathname+next.search+next.hash);
            if (result) this.#parts = result;
        }
        get protocol() { return this.#parts.protocol; }
        set protocol(v) {
            const scheme = usv(v).split(":")[0];
            if (/^[a-z][a-z0-9+.\-]*$/i.test(scheme)) this.#replace("protocol",scheme+":");
        }
        get host() { return this.#parts.host; }
        set host(v) {
            const host = usv(v);
            if (!this.host || !host || /[/@?#]/.test(host)) return;
            if (host.includes(":") && !host.endsWith("]")) this.#replace("host",host);
            else this.#replace("hostname",host);
        }
        get hostname() { return this.#parts.hostname; }
        set hostname(v) {
            const host = usv(v);
            if (this.host && host && !/[/@?#]/.test(host) && (!host.includes(":") || host.endsWith("]"))) this.#replace("hostname",host);
        }
        get port() { return this.#parts.port; }
        set port(v) {
            const port = usv(v);
            if (this.host && /^\d*$/.test(port)) this.#replace("port",port);
        }
        get username() { return this.#parts.username; }
        set username(v) { if (this.host) this.#replace("username",encodeURIComponent(usv(v))); }
        get password() { return this.#parts.password; }
        set password(v) { if (this.host) this.#replace("password",encodeURIComponent(usv(v))); }
        get pathname() { return this.#parts.pathname; }
        set pathname(v) {
            if (this.host) this.#replace("pathname","/"+component(v).replace(/^\//,"").replaceAll("?","%3F").replaceAll("#","%23"));
        }
        get search() { return this.#parts.search === "?" ? "" : this.#parts.search; }
        set search(v) {
            const query = component(v);
            this.#replace("search",query ? "?"+query.replace(/^\?/,"").replaceAll("#","%23") : "");
            lists.set(this.#params,pairs(this.#parts.search));
        }
        get hash() { return this.#parts.hash === "#" ? "" : this.#parts.hash; }
        set hash(v) {
            const hash = component(v);
            this.#replace("hash",hash ? "#"+hash.replace(/^#/,"") : "");
        }
        toString() { return this.href; }
        toJSON() { return this.href; }
    }
    window.URL = URL;
    window.URLSearchParams = URLSearchParams;
})(parseURL, formString);
