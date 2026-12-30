    // DOM strings and text control offsets both count UTF-16 code units.
    const fieldSelections = new WeakMap();
    // A script can change many controls in a turn. Queue their notifications
    // in order without consuming a separate page timer for each selection.
    const pendingSelect = [];
    function deliverSelect() {
        for (const el of pendingSelect.splice(0)) dispatch(el, new Event("select", {bubbles: true}), true);
    }
    function selectable(el) {
        return el.localName === "textarea" || ["text", "search", "tel", "url", "password"].includes(el.type);
    }
    function fieldSelection(el) {
        const state = fieldSelections.get(el) || {start: 0, end: 0, direction: "none"};
        const length = el.value.length;
        state.end = Math.min(length, state.end);
        state.start = Math.min(state.start, state.end);
        return state;
    }
    function updateSelection(el, start, end, direction, notify = true) {
        if (!selectable(el)) throw new DOMException("Not a text field", "InvalidStateError");
        end = Math.min(end >>> 0, el.value.length);
        start = Math.min(start >>> 0, end);
        if (direction !== "forward" && direction !== "backward") direction = "none";
        const old = fieldSelections.get(el);
        fieldSelections.set(el, {start, end, direction});
        if (notify && focused === el && el.localName === "input" && start === end && (end === 0 || end === el.value.length)) {
            const style = getComputedStyle(el), vertical = style.writingMode !== "horizontal-tb";
            const reverse = (style.direction === "rtl") !== (style.writingMode === "sideways-lr");
            const at = end === 0 ? 0 : (reverse ? -1 : 1) * (vertical ? el.scrollHeight : el.scrollWidth);
            scrollBox(el, vertical ? {top:at} : {left:at}, {behavior:"instant", snaps:false});
        }
        if (notify && (start !== (old?.start ?? 0) || end !== (old?.end ?? 0) || direction !== (old?.direction ?? "none"))) {
            if (pendingSelect.push(el) === 1) setTimeout(deliverSelect, 0);
        }
    }
    function previousCharacter(text, pos) {
        return pos >= 2 && text.codePointAt(pos - 2) > 0xffff ? pos - 2 : Math.max(0, pos - 1);
    }
    function moveCaret(el, key, extend) {
        const {start, end, direction} = fieldSelection(el), text = el.value;
        const anchor = direction === "backward" ? end : start;
        let pos = direction === "backward" ? start : end;
        if (key === "ArrowLeft") pos = !extend && start !== end ? start : previousCharacter(text, pos);
        else if (key === "ArrowRight") pos = !extend && start !== end ? end : pos + (text.codePointAt(pos) > 0xffff ? 2 : 1);
        else {
            const line = text.slice(0, pos).lastIndexOf("\n") + 1, column = pos - line;
            if (key === "ArrowUp") {
                const previous = text.slice(0, line - 1).lastIndexOf("\n") + 1;
                pos = line ? Math.min(line - 1, previous + column) : 0;
            } else {
                const next = text.indexOf("\n", pos) + 1;
                pos = next ? next + Math.min(column, text.slice(next).split("\n", 1)[0].length) : text.length;
            }
        }
        if (extend) updateSelection(el, Math.min(anchor, pos), Math.max(anchor, pos), pos < anchor ? "backward" : "forward");
        else updateSelection(el, pos, pos);
    }
    function fieldValue(el, text) {
        if (el.localName === "textarea") return text.replace(/\r\n?/g, "\n");
        if (!selectable(el)) return text;
        text = text.replace(/[\r\n]/g, "");
        return el.type === "url" ? text.replace(/^[\t\f ]+|[\t\f ]+$/g, "") : text;
    }
    class TextControl extends HTMLElement {
        get selectionStart() { return selectable(this) ? fieldSelection(this).start : null; }
        set selectionStart(value) {
            const {end, direction} = fieldSelection(this);
            updateSelection(this, value, Math.max(value >>> 0, end), direction);
        }
        get selectionEnd() { return selectable(this) ? fieldSelection(this).end : null; }
        set selectionEnd(value) {
            const {start, direction} = fieldSelection(this);
            updateSelection(this, start, value, direction);
        }
        get selectionDirection() { return selectable(this) ? fieldSelection(this).direction : null; }
        set selectionDirection(value) {
            const {start, end} = fieldSelection(this);
            updateSelection(this, start, end, String(value));
        }
        select() {
            if (selectable(this)) updateSelection(this, 0, this.value.length);
        }
        setSelectionRange(start, end, direction) {
            if (arguments.length < 2) throw TypeError("Expected start and end");
            updateSelection(this, start, end, direction);
        }
        setRangeText(replacement, start, end, mode = "preserve") {
            if (!arguments.length || arguments.length === 2) throw TypeError("Expected a replacement and optional range");
            if (!["preserve", "select", "start", "end"].includes(mode)) throw TypeError("Unknown selection mode");
            if (!selectable(this)) throw new DOMException("Not a text field", "InvalidStateError");
            const old = fieldSelection(this), value = this.value;
            if (arguments.length === 1) ({start, end} = old);
            start >>>= 0;
            end >>>= 0;
            if (start > end) throw new DOMException("Reversed range", "IndexSizeError");
            start = Math.min(start, value.length);
            end = Math.min(end, value.length);
            replacement = String(replacement);
            setValue(this, value.slice(0, start) + replacement + value.slice(end), false);
            const after = start + replacement.length;
            if (mode === "select") updateSelection(this, start, after);
            else if (mode === "start") updateSelection(this, start, start);
            else if (mode === "end") updateSelection(this, after, after);
            else {
                // Endpoints inside the replacement move to its respective edges.
                const adjust = (pos, edge) => pos > end ? pos + after - end : pos > start ? edge : pos;
                updateSelection(this, adjust(old.start, start), adjust(old.end, after));
            }
        }
    }
    const selectedFiles = new WeakMap(), fileLists = new WeakMap();
    window.FileList = class FileList {
        constructor() { throw TypeError("Illegal constructor"); }
        item(index) { return fileLists.get(this)[index >>> 0] ?? null; }
        get length() { return fileLists.get(this).length; }
        [Symbol.iterator]() { return fileLists.get(this)[Symbol.iterator](); }
    };
    function fileList() {
        const list = Object.create(FileList.prototype);
        fileLists.set(list,[]);
        return list;
    }
    window.DataTransfer = class DataTransfer {
        constructor() {
            const list = fileList(), files = fileLists.get(list);
            const entries = [];
            const items = {
                get length() { return entries.length; },
                add(file) {
                    if (!(file instanceof File)) throw TypeError("Expected a file");
                    const index = files.length;
                    files.push(file);
                    const entry = {kind:"file",type:file.type,getAsFile:()=>file};
                    entries.push(entry);
                    Object.defineProperty(list,index,{enumerable:true,configurable:true,get:()=>files[index]});
                    Object.defineProperty(items,index,{enumerable:true,configurable:true,get:()=>entries[index]});
                    return entry;
                },
                remove(index) {
                    index >>>= 0;
                    if (index>=files.length) return;
                    entries.splice(index,1);
                    files.splice(index,1);
                    delete list[files.length];
                    delete items[files.length];
                },
                clear() { while (files.length) this.remove(files.length-1); }
            };
            Object.defineProperties(this,{files:{value:list},items:{value:items}});
        }
    };
    window.cloneFiles = (list,copy) => {
        const transfer = new DataTransfer();
        for (const file of fileLists.get(list)) transfer.items.add(copy(file));
        return transfer.files;
    };
    window.HTMLInputElement = class HTMLInputElement extends TextControl {
        get [Symbol.toStringTag]() { return "HTMLInputElement"; }
        get src() { return this.hasAttribute("src") ? invoke(this,"url",this.getAttribute("src"),"href") : ""; }
        set src(value) { this.setAttribute("src",value); }
        get width() { return this.type !== "image" ? 0 : this.offsetWidth || invoke(this,"measure","naturalWidth"); }
        set width(value) { this.setAttribute("width",value >>> 0); }
        get height() { return this.type !== "image" ? 0 : this.offsetHeight || invoke(this,"measure","naturalHeight"); }
        set height(value) { this.setAttribute("height",value >>> 0); }
        get form() { return formOwner(this); }
        get files() {
            if (this.type!=="file") return null;
            if (!selectedFiles.has(this)) selectedFiles.set(this,fileList());
            return selectedFiles.get(this);
        }
        set files(list) {
            if (list==null) return;
            if (!fileLists.has(list)) throw TypeError("Expected a FileList");
            if (this.type!=="file") return;
            selectedFiles.set(this,list);
            flag(this,"has-files",list.length>0);
        }
        get value() {
            if (this.type==="file") return this.files.length ? "C:\\fakepath\\"+this.files[0].name : "";
            return fieldValue(this, inputValues.get(this) ?? this.getAttribute("value") ?? "");
        }
        set value(value) {
            if (this.type==="file") {
                if (String(value ?? "")) throw new DOMException("Cannot set a file path","InvalidStateError");
                this.files = fileList();
            } else if (["button", "reset", "submit", "image", "hidden"].includes(this.type)) {
                inputValues.delete(this);
                this.setAttribute("value", String(value ?? ""));
            } else setValue(this, value);
        }
        get defaultValue() { return this.getAttribute("value") ?? ""; }
        set defaultValue(value) { this.setAttribute("value", value); }
        get indeterminate() { return call("flagged", handles.get(this), "indeterminate", ""); }
        set indeterminate(on) { flag(this, "indeterminate", on); }
    };
    function controlCount(el, name, fallback) {
        const value = parseInt(el.getAttribute(name), 10);
        return value > 0 && value <= 2147483647 ? value : fallback;
    }
    function setControlCount(el, name, value, fallback) {
        const count = value >>> 0;
        if (!count && fallback) throw new DOMException("The " + name + " value must be positive", "IndexSizeError");
        el.setAttribute(name, count > 2147483647 ? fallback : count);
    }
    window.HTMLTextAreaElement = class HTMLTextAreaElement extends TextControl {
        get form() { return formOwner(this); }
        get rows() { return controlCount(this, "rows", 2); }
        set rows(value) { setControlCount(this, "rows", value, 2); }
        get cols() { return controlCount(this, "cols", 20); }
        set cols(value) { setControlCount(this, "cols", value, 20); }
        get [Symbol.toStringTag]() { return "HTMLTextAreaElement"; }
        get value() { return fieldValue(this, inputValues.get(this) ?? this.textContent); }
        set value(value) { setValue(this, value); }
        get defaultValue() { return this.textContent; }
        set defaultValue(value) { this.textContent = value; }
    };
    // A control's value and other state the tree does not hold are kept
    // where selectors can match them.
    function setValue(el, value, move = true) {
        const text = fieldValue(el, String(value ?? ""));
        const changed = move && selectable(el) && el.value !== text;
        inputValues.set(el, text);
        if (changed) updateSelection(el, text.length, text.length, "none", false);
        call("value", handles.get(el), inputValues.get(el), "");
        revision++;
    }
    const openPickers = new Map();
    function flag(el, name, on, source) {
        if (name === "open" && el.localName === "select") {
            if (on) openPickers.set(el,getComputedStyle(el).appearance);
            else openPickers.delete(el);
        }
        call("flag", handles.get(el), name, on ? (handles.get(source) || "1") : "");
        revision++;
    }
    const validityNames = ["valueMissing", "typeMismatch", "patternMismatch", "tooLong", "tooShort", "rangeUnderflow",
        "rangeOverflow", "stepMismatch", "badInput", "customError"];
    const customErrors = new WeakMap(), validityStates = new WeakMap(), validityOwners = new WeakMap();
    const constraints = el => call("validity", handles.get(el), "", "");
    window.ValidityState = class ValidityState {
        constructor() { throw TypeError("Illegal constructor"); }
        get [Symbol.toStringTag]() { return "ValidityState"; }
    };
    for (const name of [...validityNames, "valid"]) {
        Object.defineProperty(ValidityState.prototype, name, {configurable:true, enumerable:true, get() {
            const el = validityOwners.get(this);
            if (!el) throw TypeError("Expected a ValidityState");
            const result = constraints(el);
            return name === "valid" ? result.length === 1 : result.includes(name);
        }});
    }
    Object.defineProperties(HTMLElement.prototype, {
        willValidate: {configurable: true, get() { return constraints(this)[0]; }},
        validity: {configurable: true, get() {
            if (!validityStates.has(this)) {
                const state = Object.create(ValidityState.prototype);
                validityStates.set(this, state);
                validityOwners.set(state, this);
            }
            return validityStates.get(this);
        }},
        validationMessage: {configurable: true, get() {
            const result = constraints(this);
            return result[0] && result.length > 1 ? customErrors.get(this) || "Invalid value" : "";
        }},
    });
    HTMLElement.prototype.setCustomValidity = function(message) {
        customErrors.set(this, String(message));
        flag(this, "custom-error", String(message) !== "");
    };
    HTMLElement.prototype.checkValidity = function() {
        const controls = this.localName === "form" ? controlsOf(this) : [this];
        let valid = true;
        for (const el of controls) {
            const result = constraints(el);
            if (!result[0] || result.length === 1) continue;
            valid = false;
            dispatch(el, new Event("invalid", {cancelable: true}), true);
        }
        return valid;
    };
    HTMLElement.prototype.reportValidity = function() { return this.checkValidity(); };
    // Escape reaches only the newest close watcher. A dialog with
    // closedby=none still shields earlier watchers from the same key.
    const closeWatchers = new Set(), dialogFocus = new WeakMap(), closingDialogs = new WeakSet();
    const isModal = el => call("flagged", handles.get(el), "modal", "");
    function topWatcher(dialogsOnly = false) {
        let last;
        for (const el of closeWatchers) {
            if (!el.isConnected) closeWatchers.delete(el);
            else if (!dialogsOnly || !popovers.has(el)) last = el;
        }
        // Dialogs parsed with an open attribute have no show() call.
        return last || queryAll(document, "dialog[open]").at(-1);
    }
    function nearestDialog(target, x, y) {
        let dialog = target;
        while (dialog && !(dialog instanceof HTMLDialogElement && dialog.open)) dialog = flatParent(dialog);
        // A backdrop targets its modal. Overflowing children count as inside.
        if (dialog && target === dialog && isModal(dialog)) {
            const rect = dialog.getBoundingClientRect();
            if (x < rect.left || y < rect.top || x >= rect.right || y >= rect.bottom) return null;
        }
        return dialog;
    }
    function toggleEvent(el, type, open, source = null) {
        const event = new Event(type, {cancelable: type === "beforetoggle" && open});
        event.oldState = open ? "closed" : "open";
        event.newState = open ? "open" : "closed";
        event.source = source;
        return dispatch(el, event);
    }
    function showDialog(dialog, modal) {
        if (dialog.open) {
            if (isModal(dialog) === modal) return;
            throw new DOMException("The dialog is already open", "InvalidStateError");
        }
        if (modal && (!dialog.isConnected || dialog.matches(":popover-open")))
            throw new DOMException("Cannot show a modal dialog", "InvalidStateError");
        if (!toggleEvent(dialog, "beforetoggle", true) || dialog.open || modal && !dialog.isConnected) return;
        dialogFocus.set(dialog, focused);
        dialog.open = true;
        if (modal) flag(dialog, "modal", true);
        dismissPopovers(popoverAt(flatParent(dialog)));
        const controls = queryAll(dialog, "*").filter(focusable);
        focusOn(controls.find(el => el.autofocus) || controls[0] || dialog, true);
        Promise.resolve().then(() => toggleEvent(dialog, "toggle", true));
    }
    window.HTMLDialogElement = class HTMLDialogElement extends HTMLElement {
        get closedBy() {
            const mode = this.getAttribute("closedby")?.toLowerCase();
            return ["any", "closerequest", "none"].includes(mode) ? mode : isModal(this) ? "closerequest" : "none";
        }
        set closedBy(value) { this.setAttribute("closedby", value); }
        show() { showDialog(this, false); }
        showModal() { showDialog(this, true); }
        close(value) {
            if (!this.open || closingDialogs.has(this)) return;
            closingDialogs.add(this);
            toggleEvent(this, "beforetoggle", false);
            closingDialogs.delete(this);
            if (!this.open) return;
            const modal = isModal(this), previous = dialogFocus.get(this);
            dialogFocus.delete(this);
            this.open = false;
            if (value !== undefined) this.returnValue = String(value);
            if (previous && (modal || focused && focused !== this && this.contains(focused))) focusOn(previous, true);
            Promise.resolve().then(() => {
                toggleEvent(this, "toggle", false);
                dispatch(this, new Event("close"));
            });
        }
        requestClose(value) {
            if (this.open && this.isConnected && dispatch(this, new Event("cancel", {cancelable: true}))) this.close(value);
        }
    };
    // Hints can coexist with an unrelated auto chain. A popover opened
    // inside a hint joins the hint chain, even when declared auto.
    const popovers = new Map(), hidingPopovers = new Set();
    const popoverOpen = el => call("flagged", handles.get(el), "popover-open", "");
    const flatParent = el => assigned(el) || el.parentElement || el.parentNode?.host;
    function popoverAt(target) {
        if (!popovers.size) return null;
        for (let el = target; el; el = flatParent(el)) {
            if (popovers.has(el)) return el;
            const invoked = (el.localName === "button" || el.localName === "input") && el.popoverTargetElement;
            if (popovers.has(invoked)) return invoked;
        }
        return null;
    }
    function inPopoverChain(el, ancestor) {
        for (; el; el = popovers.get(el)?.parent) if (el === ancestor) return true;
        return false;
    }
    function dismissPopovers(keep, hintsOnly = false) {
        for (const [el, state] of [...popovers].reverse()) {
            if (hintsOnly && !state.hint || inPopoverChain(keep, el)) continue;
            if (popovers.get(el) === state) hidePopover(el);
        }
    }
    function hidePopover(el) {
        if (hidingPopovers.has(el) || !popoverOpen(el)) return;
        hidingPopovers.add(el);
        for (const child of [...popovers.keys()].reverse()) {
            if (child !== el && inPopoverChain(child, el)) hidePopover(child);
        }
        toggleEvent(el, "beforetoggle", false);
        popovers.delete(el);
        closeWatchers.delete(el);
        flag(el, "popover-open", false);
        hidingPopovers.delete(el);
        Promise.resolve().then(() => toggleEvent(el, "toggle", false));
    }
    Object.defineProperty(HTMLElement.prototype, "popover", {
        configurable: true, enumerable: true,
        get() {
            const value = this.getAttribute("popover")?.toLowerCase();
            if (value === undefined) return null;
            return value === "" || value === "auto" ? "auto" : value === "hint" ? "hint" : "manual";
        },
        set(value) {
            if (value == null) this.removeAttribute("popover");
            else this.setAttribute("popover", value);
        }
    });
    HTMLElement.prototype.showPopover = function(options) {
        const type = this.popover, source = options?.source ?? null;
        if (!type) throw new DOMException("Not a popover", "NotSupportedError");
        if (popoverOpen(this)) return;
        if (!this.isConnected || isModal(this) || this === fullscreen)
            throw new DOMException("Cannot show this popover", "InvalidStateError");
        if (!toggleEvent(this, "beforetoggle", true, source) || popoverOpen(this) || !this.isConnected || !this.popover) return;
        if (type !== "manual") {
            const parent = popoverAt(flatParent(this)) || popoverAt(source);
            const hint = type === "hint" || Boolean(popovers.get(parent)?.hint);
            dismissPopovers(parent, hint);
            if (!this.isConnected || !this.popover) return;
            popovers.set(this, {parent, hint, source});
            closeWatchers.add(this);
        }
        flag(this, "popover-open", true, source);
        Promise.resolve().then(() => toggleEvent(this, "toggle", true, source));
    };
    HTMLElement.prototype.hidePopover = function() {
        if (!this.hasAttribute("popover")) throw new DOMException("Not a popover", "NotSupportedError");
        hidePopover(this);
    };
    HTMLElement.prototype.togglePopover = function(force) {
        const open = popoverOpen(this);
        const want = typeof force === "boolean" ? force : force?.force ?? !open;
        if (want !== open) want ? this.showPopover(force) : this.hidePopover();
        return popoverOpen(this);
    };
    const inputValues = new WeakMap();
    const formElements = new WeakMap();
    window.HTMLFormElement = class HTMLFormElement extends HTMLElement {
        get elements() {
            if (!formElements.has(this)) formElements.set(this, live(() => controlsOf(this).filter(el => el.type !== "image"), true));
            return formElements.get(this);
        }
        get length() { return this.elements.length; }
    };
    // Template contents share an inert owner document with other templates
    // in the same document, including templates nested in those contents.
    const templateOwners = new WeakMap(), templateHosts = new WeakMap();
    function templateOwner(doc) {
        if (templateHosts.has(doc)) return doc;
        if (!templateOwners.has(doc)) {
            const inert = newDocument("", "empty", "text/html");
            templateOwners.set(doc,inert);
            templateHosts.set(inert,doc);
        }
        return templateOwners.get(doc);
    }
    window.HTMLTemplateElement = class HTMLTemplateElement extends HTMLElement {
        get shadowRootCustomElementRegistry() { return this.getAttribute("shadowrootcustomelementregistry") ?? ""; }
        set shadowRootCustomElementRegistry(value) { this.setAttribute("shadowrootcustomelementregistry",value); }
        get content() {
            const fragment=owned(wrap(invoke(this,"template")),templateOwner(this.ownerDocument));
            templateContents.add(fragment);
            return fragment;
        }
    };
    window.HTMLSlotElement = class HTMLSlotElement extends HTMLElement {};
    window.HTMLHtmlElement = class HTMLHtmlElement extends HTMLElement {};
    window.HTMLBodyElement = class HTMLBodyElement extends HTMLElement {
        get onload() { return this.ownerDocument.defaultView?.onload ?? null; }
        set onload(handler) {
            const view = this.ownerDocument.defaultView;
            if (view) view.onload = handler;
        }
    };
    window.HTMLDivElement = class HTMLDivElement extends HTMLElement {};
    window.HTMLAnchorElement = class HTMLAnchorElement extends HTMLElement {};
    window.HTMLButtonElement = class HTMLButtonElement extends HTMLElement {
        get form() { return formOwner(this); }
        get type() {
            const type = (this.getAttribute("type") || "").toLowerCase();
            if (["reset", "submit", "button"].includes(type)) return type;
            return this.hasAttribute("command") || this.hasAttribute("commandfor") || this.parentElement?.localName === "select" ? "button" : "submit";
        }
        set type(value) { this.setAttribute("type", value); }
        get command() { return this.getAttribute("command") || ""; }
        set command(value) { this.setAttribute("command", value); }
        get value() { return this.getAttribute("value") || ""; }
        set value(value) { this.setAttribute("value", value); }
    };
    // An explicit element reference survives disconnection. Writing the
    // content attribute switches back to ID lookup, even for the empty ID.
    const popoverTargets = new WeakMap();
    for (const proto of [HTMLButtonElement.prototype, HTMLInputElement.prototype]) {
        Object.defineProperties(proto, {
            popoverTargetElement: {
                configurable: true, enumerable: true,
                get() {
                    const root = this.getRootNode();
                    const target = popoverTargets.get(this);
                    if (!target) {
                        const id = this.getAttribute("popovertarget");
                        return id && root.getElementById?.(id) || null;
                    }
                    for (let scope = root; scope; scope = scope.host?.getRootNode()) {
                        if (scope === target.getRootNode()) return target;
                    }
                    return null;
                },
                set(target) {
                    if (target == null) return this.removeAttribute("popovertarget");
                    if (!(target instanceof Element)) throw TypeError("Expected an element");
                    this.setAttribute("popovertarget", "");
                    popoverTargets.set(this, target);
                }
            },
            popoverTargetAction: {
                configurable: true, enumerable: true,
                get() {
                    const action = this.getAttribute("popovertargetaction")?.toLowerCase();
                    return action === "show" || action === "hide" ? action : "toggle";
                },
                set(value) { this.setAttribute("popovertargetaction", value); }
            }
        });
    }
