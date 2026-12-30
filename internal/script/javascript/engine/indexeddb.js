// Like Storage, these databases live in the startup window.
(() => {
    const handler = window.installIDBHandler;
    const databases = new Map();
    function invalid() { throw new DOMException("Invalid key", "DataError"); }
    function rank(k) {
        if (typeof k === "number" && !Number.isNaN(k)) return 1;
        if (k instanceof Date && !Number.isNaN(+k)) return 2;
        if (typeof k === "string") return 3;
        if (k instanceof ArrayBuffer || ArrayBuffer.isView(k)) {
            try { new Uint8Array(ArrayBuffer.isView(k) ? k.buffer : k,0,0); }
            catch { invalid(); }
            return 4;
        }
        if (Array.isArray(k)) return 5;
        invalid();
    }
    function compare(a,b) {
        const type = rank(a), other = rank(b);
        if (type !== other) return Math.sign(type - other);
        if (type <= 3) return a < b ? -1 : a > b ? 1 : 0;
        if (type === 4) {
            a = new Uint8Array(a.buffer ?? a, a.byteOffset, a.byteLength);
            b = new Uint8Array(b.buffer ?? b, b.byteOffset, b.byteLength);
        }
        for (let i = 0; i < Math.min(a.length,b.length); i++) {
            const order = compare(a[i],b[i]);
            if (order) return order;
        }
        return Math.sign(a.length - b.length);
    }
    class DOMStringList {
        constructor() { throw TypeError("Illegal constructor"); }
        item(index) {
            if (!arguments.length) throw TypeError("Expected an index");
            index >>>= 0;
            return index < this.length ? this[index] : null;
        }
        contains(name) {
            if (!arguments.length) throw TypeError("Expected a name");
            return Array.prototype.includes.call(this, String(name));
        }
        [Symbol.iterator]() { return Array.prototype.values.call(this); }
    }
    function nameList(names) {
        const list = Object.create(DOMStringList.prototype);
        let i = 0;
        for (const name of [...names].sort())
            Object.defineProperty(list,i++,{value:name,enumerable:true});
        Object.defineProperty(list,"length",{value:i});
        return list;
    }
    class IDBKeyRange {
        constructor(lower, upper, lowerOpen, upperOpen) {
            this.lower = structuredClone(lower);
            this.upper = structuredClone(upper);
            this.lowerOpen = !!lowerOpen;
            this.upperOpen = !!upperOpen;
        }
        static only(k) { return this.bound(k,k); }
        static lowerBound(k,open) { rank(k); return new this(k,undefined,open,true); }
        static upperBound(k,open) { rank(k); return new this(undefined,k,true,open); }
        static bound(a,b,lo,hi) {
            const order = compare(a,b);
            if (order > 0 || !order && (lo || hi)) invalid();
            return new this(a,b,lo,hi);
        }
        includes(k) {
            return (this.lower === undefined || compare(k,this.lower) >= Number(this.lowerOpen)) &&
                   (this.upper === undefined || compare(k,this.upper) <= -Number(this.upperOpen));
        }
    }
    class IDBRecord {
        #data;
        constructor(key, primaryKey, value) { this.#data = structuredClone({key,primaryKey,value}); }
        get key() { return this.#data.key; }
        get primaryKey() { return this.#data.primaryKey; }
        get value() { return this.#data.value; }
    }
    class IDBRequest extends EventTarget {
        readyState = "pending";
        error = null;
        constructor(source, transaction) {
            super();
            this.source = source;
            this.transaction = transaction;
        }
        finish(result) {
            this.result = result;
            this.readyState = "done";
            this.dispatchEvent(new Event("success"));
        }
    }
    class IDBOpenDBRequest extends IDBRequest {}
    class IDBTransaction extends EventTarget {
        #scope;
        get objectStoreNames() {
            return this.#scope ? nameList(this.#scope) : this.db.objectStoreNames;
        }
        #pending = 0;
        #done = false;
        #committing = false;
        commit() {
            if (this.#done || this.#committing) throw new DOMException("Transaction inactive","InvalidStateError");
            this.#committing = true;
        }
        constructor(db,mode,names) {
            super();
            Object.assign(this,{db,mode});
            // Upgrade transactions include stores created by the upgrade itself.
            if (names) this.#scope = new Set(names);
            queueMicrotask(() => this.#complete());
        }
        #complete() {
            if (!this.#pending && !this.#done) {
                this.#done = true;
                this.dispatchEvent(new Event("complete"));
            }
        }
        objectStore(name) {
            name = String(name);
            const data = this.db.stores.get(name);
            if (!data || this.#scope && !this.#scope.has(name)) throw new DOMException("Missing store","NotFoundError");
            return new IDBObjectStore(this,data);
        }
        request(source, read) {
            if (this.#done || this.#committing) throw new DOMException("Inactive transaction","TransactionInactiveError");
            const request = new IDBRequest(source,this);
            this.#pending++;
            queueMicrotask(() => {
                try { request.finish(read()); }
                finally { this.#pending--; this.#complete(); }
            });
            return request;
        }
    }
    function field(value,path) {
        if (Array.isArray(path)) return path.map(p => field(value,p));
        return path === "" ? value : path.split(".").reduce((v,k) => v?.[k],value);
    }
    class QuerySource {
        get(key) { return this.read(key,1,"value",true); }
        getKey(key) { return this.read(key,1,"primaryKey",true); }
        getAll(query,count) { return this.read(query,count,"value"); }
        getAllKeys(query,count) { return this.read(query,count,"primaryKey"); }
        getAllRecords(options = {}) { return this.read(options); }
        read(query,count,part,single) {
            let direction = "next";
            if (query && Object.getPrototypeOf(query) === Object.prototype)
                ({query,count,direction = "next"} = query);
            if (!["next","prev","nextunique","prevunique"].includes(direction)) throw TypeError("Invalid direction");
            if (count !== undefined && !(count >= 0 && count <= 4294967295)) throw TypeError("Invalid count");
            const range = query == null || query instanceof IDBKeyRange ? query : IDBKeyRange.only(query);
            const store = this.objectStore ?? this;
            return store.transaction.request(this, () => {
                const rows = [];
                for (const {primaryKey,value} of store.data.rows) {
                    const key = store === this ? primaryKey : field(value,this.keyPath);
                    const keys = this.multiEntry && Array.isArray(key) ? [...new Set(key)] : [key];
                    for (const k of keys) {
                        try { rank(k); } catch { continue; }
                        if (!range || range.includes(k)) rows.push({key:k,primaryKey,value});
                    }
                }
                rows.sort((a,b) => compare(a.key,b.key) || compare(a.primaryKey,b.primaryKey));
                let result = direction.endsWith("unique") ? rows.filter((r,i) => !i || compare(r.key,rows[i-1].key)) : rows;
                if (direction.startsWith("prev")) result.reverse();
                if (count) result = result.slice(0,count);
                const values = result.map(r => part ? structuredClone(r[part]) : new IDBRecord(r.key,r.primaryKey,r.value));
                return single ? values[0] : values;
            });
        }
    }
    class IDBIndex extends QuerySource {
        constructor(objectStore, index) { super(); Object.assign(this,index,{objectStore}); }
    }
    class IDBObjectStore extends QuerySource {
        constructor(transaction,data) {
            super();
            const {name,keyPath,autoIncrement} = data;
            Object.assign(this,{transaction,data,name,keyPath,autoIncrement});
        }
        get indexNames() { return nameList(this.data.indexes.keys()); }
        createIndex(name,keyPath,options = {}) {
            name = String(name);
            if (this.transaction.mode !== "versionchange") throw new DOMException("Not upgrading","InvalidStateError");
            this.data.indexes.set(name,{name,keyPath,multiEntry:!!options.multiEntry});
            return this.index(name);
        }
        index(name) {
            name = String(name);
            if (!this.data.indexes.has(name)) throw new DOMException("Missing index","NotFoundError");
            return new IDBIndex(this,this.data.indexes.get(name));
        }
        put(input,key) {
            if (this.transaction.mode === "readonly") throw new DOMException("Read only","ReadOnlyError");
            const value = structuredClone(input);
            if (this.keyPath !== null) {
                if (key !== undefined) invalid();
                key = field(value,this.keyPath);
            }
            if (key === undefined && this.autoIncrement) {
                key = this.data.next++;
                if (this.keyPath !== null) value[this.keyPath] = key;
            }
            rank(key);
            const primaryKey = structuredClone(key);
            if (typeof key === "number") this.data.next = Math.max(this.data.next,Math.floor(key)+1);
            return this.transaction.request(this, () => {
                const rows = this.data.rows;
                const i = rows.findIndex(row => !compare(row.primaryKey, primaryKey));
                rows[i < 0 ? rows.length : i] = {primaryKey,value};
                return structuredClone(primaryKey);
            });
        }
    }
    class IDBDatabase extends EventTarget {
        constructor(name, version, stores) { super(); Object.assign(this,{name,version,stores}); }
        get objectStoreNames() { return nameList(this.stores.keys()); }
        createObjectStore(name, {keyPath = null, autoIncrement = false} = {}) {
            if (!this.upgrade) throw new DOMException("Not upgrading","InvalidStateError");
            name = String(name);
            if (this.stores.has(name)) throw new DOMException("Duplicate store","ConstraintError");
            this.stores.set(name,{name,keyPath,autoIncrement,next:1,rows:[],indexes:new Map()});
            return this.upgrade.objectStore(name);
        }
        close() { this.closed = true; }
        transaction(names,mode = "readonly") {
            if (this.closed) throw new DOMException("Closed connection","InvalidStateError");
            return new IDBTransaction(this,mode,typeof names === "string" ? [names] : Array.from(names,String));
        }
    }
    class IDBFactory {
        cmp(a,b) { return compare(a,b); }
        deleteDatabase(name) {
            const request = new IDBOpenDBRequest(null,null);
            queueMicrotask(() => { databases.delete(String(name)); request.finish(); });
            return request;
        }
        open(name,version) {
            name = String(name);
            const request = new IDBOpenDBRequest(null,null);
            queueMicrotask(() => {
                const prior = databases.get(name), oldVersion = prior?.version ?? 0;
                const db = new IDBDatabase(name,version ?? (oldVersion || 1),new Map(prior?.stores));
                if (db.version < oldVersion) {
                    request.error = new DOMException("Older version","VersionError");
                    request.readyState = "done";
                    request.dispatchEvent(new Event("error"));
                    return;
                }
                if (db.version === oldVersion) return request.finish(db);
                request.result = db;
                const tx = request.transaction = db.upgrade = new IDBTransaction(db,"versionchange");
                tx.addEventListener("complete", () => {
                    request.transaction = db.upgrade = null;
                    databases.set(name,db);
                    queueMicrotask(() => request.finish(db));
                });
                const event = new Event("upgradeneeded");
                Object.assign(event,{oldVersion,newVersion:db.version});
                request.dispatchEvent(event);
            });
            return request;
        }
    }
    for (const name of ["success","error"]) handler(IDBRequest.prototype,name);
    handler(IDBOpenDBRequest.prototype,"upgradeneeded");
    handler(IDBTransaction.prototype,"complete");
    for (const type of [DOMStringList,IDBFactory,IDBDatabase,IDBRequest,IDBOpenDBRequest,IDBTransaction,IDBObjectStore,IDBIndex,IDBRecord,IDBKeyRange]) {
        Object.defineProperty(type.prototype,Symbol.toStringTag,{value:type.name});
        window[type.name] = type;
    }
    window.indexedDB = new IDBFactory();
})();
