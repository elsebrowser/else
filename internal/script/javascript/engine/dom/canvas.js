    const contexts = new WeakMap(), patterns = new WeakMap(), gradients = new WeakMap(), standIns = new WeakMap(), standUnturned = new WeakMap();
    let turned = false;
    const paths = new WeakMap();
    function canvasTransform(init) {
        if (init != null && typeof init !== "object" && typeof init !== "function") throw TypeError("Expected a matrix dictionary");
        const {a,b,c,d,e,f,m11,m12,m21,m22,m41,m42} = init ?? {};
        return DOMMatrix.fromMatrix({a,b,c,d,e,f,m11,m12,m21,m22,m41,m42});
    }
    function finiteTransform(m) {
        return [m.a,m.b,m.c,m.d,m.e,m.f].every(Number.isFinite);
    }
    window.Path2D = class Path2D {
        constructor(path = undefined) {
            if (path !== undefined && !paths.has(path)) throw TypeError("Expected a path");
            paths.set(this, path ? paths.get(path).slice() : []);
        }
        rect(x,y,w,h) {
            const coords = [x,y,w,h].map(Number);
            if (coords.every(Number.isFinite)) paths.get(this).push({coords, matrix:new DOMMatrix()});
        }
        addPath(path, transform = undefined) {
            if (!paths.has(path)) throw TypeError("Expected a path");
            const m = canvasTransform(transform);
            if (!finiteTransform(m)) return;
            const source = paths.get(path), target = paths.get(this);
            for (let i=0, n=source.length; i<n; i++) {
                const {coords, matrix} = source[i];
                target.push({coords, matrix:m.multiply(matrix)});
            }
        }
    };
    const bitmaps = new WeakMap(), resetCanvas = new WeakMap();
    const offscreen = new WeakMap();
    function backing(source) {
        if (!offscreen.has(source)) return source;
        const canvas = offscreen.get(source);
        if (!canvas) throw new DOMException("Detached canvas","InvalidStateError");
        return canvas;
    }
    window.OffscreenCanvas = class OffscreenCanvas extends EventTarget {
        constructor(width,height) {
            super();
            if (arguments.length<2) throw TypeError("Expected width and height");
            const canvas = document.createElement("canvas");
            canvas.width = width;
            canvas.height = height;
            offscreen.set(this,canvas);
        }
        get width() { return offscreen.get(this)?.width ?? 0; }
        get height() { return offscreen.get(this)?.height ?? 0; }
        set width(value) { backing(this).width = value; }
        set height(value) { backing(this).height = value; }
        getContext(type) {
            const canvas = backing(this);
            if (String(type)!=="2d") return null;
            if (!contexts.has(canvas)) contexts.set(canvas,new OffscreenCanvasRenderingContext2D(this));
            return contexts.get(canvas);
        }
        async convertToBlob(options = {}) {
            const canvas = backing(this);
            if (!canvas.width || !canvas.height) throw new DOMException("Empty canvas","IndexSizeError");
            return new Promise((resolve,reject) => canvas.toBlob(blob =>
                blob ? resolve(blob) : reject(new DOMException("Could not encode image","EncodingError")),
                options.type,options.quality));
        }
        transferToImageBitmap() {
            const canvas = backing(this);
            if (!contexts.has(canvas)) throw new DOMException("Missing canvas context","InvalidStateError");
            const bitmap = Object.create(ImageBitmap.prototype);
            bitmaps.set(bitmap,{canvas,width:canvas.width,height:canvas.height});
            const next = document.createElement("canvas");
            next.width = canvas.width;
            next.height = canvas.height;
            contexts.set(next,contexts.get(canvas));
            contexts.delete(canvas);
            offscreen.set(this,next);
            return bitmap;
        }
    };
    // Transfer only after structured cloning has successfully visited every property.
    window.canvasTransfer = {
        has: source => offscreen.has(source) || bitmaps.has(source),
        isBitmap: source => bitmaps.has(source),
        ready: source => !!bitmaps.get(source) || !!offscreen.get(source) && !contexts.has(offscreen.get(source)),
        blank: source => bitmaps.has(source) ? Object.create(ImageBitmap.prototype) : new OffscreenCanvas(0,0),
        copyBitmap(source) {
            const value = bitmaps.get(source);
            if (!value) throw new DOMException("Closed image","DataCloneError");
            const canvas = document.createElement("canvas");
            canvas.width = value.width; canvas.height = value.height;
            canvas.getContext("2d").drawImage(source,0,0);
            const copy = Object.create(ImageBitmap.prototype);
            bitmaps.set(copy,{canvas,width:value.width,height:value.height});
            return copy;
        },
        move(from,to) {
            if (bitmaps.has(from)) {
                bitmaps.set(to,bitmaps.get(from));
                bitmaps.set(from,null);
                return;
            }
            offscreen.set(to,offscreen.get(from));
            offscreen.set(from,null);
        }
    };
    window.ImageBitmap = class ImageBitmap {
        constructor() { throw TypeError("Illegal constructor"); }
        get width() { return bitmaps.get(this)?.width ?? 0; }
        get height() { return bitmaps.get(this)?.height ?? 0; }
        close() {
            const source = bitmaps.get(this);
            if (source) source.canvas.width = 0;
            bitmaps.set(this, null);
        }
    };
    window.createImageBitmap = async function createImageBitmap(input) {
        const canvas = document.createElement("canvas");
        input = backing(input);
        let size;
        if (input instanceof Blob) {
            const bytes = await input.bytes();
            size = invoke(canvas, "decodeCanvas", bytes.length, bytes);
        } else if (input instanceof HTMLCanvasElement || input instanceof HTMLImageElement || bitmaps.has(input)) {
            canvas.width = input.naturalWidth ?? input.width;
            canvas.height = input.naturalHeight ?? input.height;
            if (canvas.width && canvas.height) {
                turned = true;
                try { canvas.getContext("2d").drawImage(input,0,0); } finally { turned = false; }
                size = [canvas.width,canvas.height];
            }
        } else throw TypeError("Expected an image source");
        if (!size) throw new DOMException("Cannot decode image", "InvalidStateError");
        const bitmap = Object.create(ImageBitmap.prototype);
        bitmaps.set(bitmap, {canvas,width:size[0],height:size[1]});
        return bitmap;
    };
    window.ImageData = class ImageData {
        constructor(width,height) {
            const pixels = width instanceof Uint8ClampedArray ? width : null;
            if (pixels) [width,height] = [height,arguments[2] ?? pixels.length/(4*height)];
            width = +width >>> 0;
            height = +height >>> 0;
            if (!width || !height || (pixels && pixels.length !== 4*width*height))
                throw new DOMException("Invalid pixel dimensions","IndexSizeError");
            Object.defineProperties(this, {
                width:{value:width}, height:{value:height}, colorSpace:{value:"srgb"},
                data:{value:pixels ?? new Uint8ClampedArray(width*height*4)}
            });
        }
    };
    function canvasRect(canvas, style, x, y, w, h, matrix, state, image) {
        const coords = [x,y,w,h].map(Number);
        if (coords.every(Number.isFinite))
            return invoke(canvas, "canvas", style, JSON.stringify({width:canvas.width, height:canvas.height,
                x:coords[0], y:coords[1], w:coords[2], h:coords[3], state, image,
                transform:matrix && [matrix.a,matrix.b,matrix.c,matrix.d,matrix.e,matrix.f]}));
    }
    // A script can't read a canvas that shows a picture from another origin.
    function checkReadable(canvas) {
        if (invoke(canvas,"canvasTainted")) throw new DOMException("The canvas shows a picture from another origin","SecurityError");
    }
    // The element that holds the pixels of what a page draws, if there are any.
    function canvasSource(input) {
        input = backing(input);
        // An SVG picture and one from a style are drawn as an image that shows them.
        const address = input?.localName==="image" && input.namespaceURI==="http://www.w3.org/2000/svg" ? input.getAttribute("href") ?? input.getAttribute("xlink:href") :
            input instanceof CSSImageValue ? /^url\((["']?)(.*)\1\)$/s.exec(String(input))?.[2] : undefined;
        if (address) {
            const stand = standIns.get(input) ?? document.createElement("img");
            standIns.set(input,stand);
            if (stand.getAttribute("src")!==address) stand.src = address;
            standUnturned.set(stand,!!input.style && getComputedStyle(input).imageOrientation==="none");
            input = stand;
        }
        const bitmap = bitmaps.get(input);
        if (bitmap===undefined && !(input instanceof HTMLCanvasElement || input instanceof HTMLImageElement))
            throw TypeError("Expected an image source");
        if (bitmap===null) throw new DOMException("Closed image bitmap","InvalidStateError");
        const source = bitmap?.canvas ?? input;
        if (source instanceof HTMLImageElement) {
            const src = source.currentSrc;
            if (!src || unsettled.has(source) && !available.has(src)) return null;
            const state = invoke(source,"measure","pictured");
            if (!state) return null;
            if (state<0) throw new DOMException("Broken image","InvalidStateError");
            return {source,width:source.naturalWidth,height:source.naturalHeight};
        }
        const {width,height} = bitmap ?? source;
        if (!width || !height) throw new DOMException("Empty canvas","InvalidStateError");
        return {source,width,height};
    }
    window.CanvasGradient = class CanvasGradient {
        constructor() { throw TypeError("Illegal constructor"); }
        addColorStop(offset, color) {
            const g = gradients.get(this);
            if (!g || arguments.length<2) throw TypeError("Expected offset and color");
            offset=+offset;
            if (!Number.isFinite(offset)) throw TypeError("Invalid offset");
            if (offset<0 || offset>1) throw new DOMException("Invalid offset","IndexSizeError");
            color=String(color);
            if (!invoke(g.canvas,"canvas",color)) throw new DOMException("Invalid color","SyntaxError");
            g.stops.push({offset,color});
        }
    };
    window.CanvasPattern = class CanvasPattern {
        constructor() { throw TypeError("Illegal constructor"); }
        setTransform(transform = undefined) {
            const pattern = patterns.get(this);
            if (!pattern) throw TypeError("Illegal invocation");
            const m = canvasTransform(transform);
            if (finiteTransform(m)) pattern.matrix = m;
        }
    };
    window.CanvasRenderingContext2D = class CanvasRenderingContext2D {
        #fill = "#000000";
        #matrix = new DOMMatrix();
        #stroke = "#000000";
        #lineWidth = 1;
        #join = "miter";
        #path = [];
        #clips = [];
        #stack = [];
        shadowColor = "transparent";
        shadowOffsetX = 0;
        shadowOffsetY = 0;
        #alpha = 1;
        #operation = "source-over";
        imageSmoothingEnabled = true;
        constructor(canvas) {
            Object.defineProperty(this, "canvas", {value:canvas});
            resetCanvas.set(this, () => {
                this.#matrix = new DOMMatrix();
                this.#stroke = this.#fill = "#000000";
                this.#lineWidth = 1;
                this.#join = "miter";
                this.#path = []; this.#clips = []; this.#stack = [];
                this.shadowColor = "transparent";
                this.shadowOffsetX = this.shadowOffsetY = 0;
                this.#alpha = 1;
                this.#operation = "source-over";
                this.imageSmoothingEnabled = true;
            });
        }
        get globalAlpha() { return this.#alpha; }
        set globalAlpha(v) { v = +v; if (v>=0 && v<=1) this.#alpha = v; }
        get globalCompositeOperation() { return this.#operation; }
        set globalCompositeOperation(v) {
            if (v==="source-over" || v==="destination-over" || v==="source-in") this.#operation = v;
        }
        #state() { return {alpha:this.#alpha, operation:this.#operation, clips:this.#clips}; }
        save() {
            this.#stack.push([this.#matrix,this.#clips,this.#fill,this.#stroke,this.#lineWidth,this.#join,
                this.#alpha,this.#operation,this.imageSmoothingEnabled,this.shadowColor,this.shadowOffsetX,this.shadowOffsetY]);
        }
        restore() {
            if (this.#stack.length) [this.#matrix,this.#clips,this.#fill,this.#stroke,this.#lineWidth,this.#join,
                this.#alpha,this.#operation,this.imageSmoothingEnabled,this.shadowColor,this.shadowOffsetX,this.shadowOffsetY] = this.#stack.pop();
        }
        transform(a,b,c,d,e,f) {
            const values = [a,b,c,d,e,f].map(v => +v);
            if (values.every(Number.isFinite)) this.#matrix = this.#matrix.multiply(new DOMMatrix(values));
        }
        translate(x,y) { this.transform(1,0,0,1,x,y); }
        scale(x,y) { this.transform(x,0,0,y,0,0); }
        rotate(angle) {
            const c = Math.cos(angle), s = Math.sin(angle);
            this.transform(c,s,-s,c,0,0);
        }
        createImageData(width,height) {
            if (width instanceof ImageData) return new ImageData(width.width,width.height);
            if (arguments.length<2) throw TypeError("Expected width and height");
            return new ImageData(Math.abs(width|0),Math.abs(height|0));
        }
        getImageData(x,y,w,h) {
            if (arguments.length<4) throw TypeError("Expected a source rectangle");
            x |= 0; y |= 0; w |= 0; h |= 0;
            if (w<0) { x+=w; w=-w; }
            if (h<0) { y+=h; h=-h; }
            if (w*h>8000000) throw RangeError("Image too large");
            checkReadable(backing(this.canvas));
            const pixels = new ImageData(w,h);
            if (!invoke(backing(this.canvas),"readCanvas",JSON.stringify([x,y,w,h]),new Uint8Array(pixels.data.buffer)))
                throw RangeError("Image too large");
            return pixels;
        }
        drawImage(input,dx,dy,...rest) {
            if (arguments.length<3 || ![0,2,6].includes(rest.length)) throw TypeError("Expected 3, 5 or 9 arguments");
            const values = [dx,dy,...rest].map(v => +v);
            if (!values.every(Number.isFinite)) return;
            const shown = canvasSource(input);
            if (!shown) return;
            const {source,width,height} = shown;
            let [sx,sy,sw,sh,x,y,w=width,h=height] = rest.length===6 ? values : [0,0,width,height,...values];
            if (!sw || !sh || !w || !h || !this.#alpha) return;
            if (sw<0) { sx+=sw; sw=-sw; }
            if (sh<0) { sy+=sh; sh=-sh; }
            if (w<0) { x+=w; w=-w; }
            if (h<0) { y+=h; h=-h; }
            canvasRect(backing(this.canvas),"image",x,y,w,h,this.#matrix,this.#state(),{
                source:handles.get(source),sx,sy,sw,sh,smooth:!!this.imageSmoothingEnabled,turn:turned,unturned:!!standUnturned.get(source)
            });
        }
        createLinearGradient(x0,y0,x1,y1) {
            const line=[x0,y0,x1,y1].map(Number);
            if (!line.every(Number.isFinite)) throw TypeError("Expected four finite coordinates");
            const gradient=Object.create(CanvasGradient.prototype);
            gradients.set(gradient,{canvas:backing(this.canvas),line,stops:[]});
            return gradient;
        }
        createPattern(input,repetition) {
            if (arguments.length<2) throw TypeError("Expected an image and a repetition");
            const repeat = {"":[true,true],"repeat":[true,true],"repeat-x":[true,false],"repeat-y":[false,true],"no-repeat":[false,false]}[repetition ?? ""];
            if (!repeat) throw new DOMException("Invalid repetition","SyntaxError");
            const shown = canvasSource(input);
            if (!shown) return null;
            const pattern = Object.create(CanvasPattern.prototype);
            // It shows the picture as it is when it is painted.
            patterns.set(pattern,{source:shown.source,repeat,matrix:new DOMMatrix()});
            return pattern;
        }
        get fillStyle() { return this.#fill; }
        set fillStyle(value) {
            if (patterns.has(value) || gradients.has(value)) { this.#fill = value; return; }
            const style = String(value);
            if (invoke(backing(this.canvas), "canvas", style)) this.#fill = style;
        }
        resetTransform() { this.#matrix = new DOMMatrix(); }
        getTransform() { return DOMMatrix.fromMatrix(this.#matrix); }
        setTransform(...args) {
            if (args.length > 1 && args.length < 6) throw TypeError("Expected a matrix or six numbers");
            const m = args.length < 2 ? canvasTransform(args[0]) : new DOMMatrix(args.slice(0,6));
            if (finiteTransform(m)) this.#matrix = m;
        }
        get strokeStyle() { return this.#stroke; }
        set strokeStyle(value) {
            if (patterns.has(value) || gradients.has(value)) { this.#stroke = value; return; }
            const style = String(value);
            if (invoke(backing(this.canvas),"canvas",style)) this.#stroke = style;
        }
        get lineWidth() { return this.#lineWidth; }
        set lineWidth(value) { value = +value; if (Number.isFinite(value) && value>0) this.#lineWidth = value; }
        get lineJoin() { return this.#join; }
        set lineJoin(value) { if (["round","miter","bevel"].includes(value)) this.#join = value; }
        #paint(style,x,y,w,h,matrix,stroke) {
            const state = this.#state();
            if (stroke) state.stroke = stroke;
            const pattern = patterns.get(style);
            if (pattern) {
                const m = this.#matrix.multiply(pattern.matrix).inverse();
                if (finiteTransform(m)) canvasRect(backing(this.canvas),"image",x,y,w,h,matrix,state,{
                    source:handles.get(pattern.source),pattern:[m.a,m.b,m.c,m.d,m.e,m.f],repeat:pattern.repeat,
                    smooth:!!this.imageSmoothingEnabled
                });
                return;
            }
            if (this.shadowColor!=="transparent" && (this.shadowOffsetX || this.shadowOffsetY)) {
                const shadow = DOMMatrix.fromMatrix(matrix);
                shadow.e += +this.shadowOffsetX;
                shadow.f += +this.shadowOffsetY;
                if (finiteTransform(shadow)) canvasRect(backing(this.canvas),String(this.shadowColor),x,y,w,h,shadow,state);
            }
            const gradient=gradients.get(style);
            if (gradient) {
                const m=this.#matrix.inverse();
                if (!finiteTransform(m)) return;
                state.gradient={line:gradient.line,stops:gradient.stops,inverse:[m.a,m.b,m.c,m.d,m.e,m.f]};
                style="transparent";
            }
            canvasRect(backing(this.canvas),style,x,y,w,h,matrix,state);
        }
        fillRect(x,y,w,h) { this.#paint(this.#fill,+x,+y,+w,+h,this.#matrix); }
        clearRect(x,y,w,h) { canvasRect(backing(this.canvas),"clear",x,y,w,h,this.#matrix,this.#state()); }
        strokeRect(x,y,w,h) {
            [x,y,w,h] = [x,y,w,h].map(v => +v);
            if (![x,y,w,h].every(Number.isFinite) || (!w && !h)) return;
            if (w<0) { x+=w; w=-w; }
            if (h<0) { y+=h; h=-h; }
            const line = this.#lineWidth, half = line/2;
            // A collapsed rectangle is a closed line with joins and no end caps.
            if ((!w || !h) && this.#join!=="round") {
                this.#paint(this.#stroke,w ? x : x-half,h ? y : y-half,w || line,h || line,this.#matrix);
                return;
            }
            this.#paint(this.#stroke,x-half,y-half,w+line,h+line,this.#matrix,
                {x,y,w,h,half,join:this.#join});
        }
        beginPath() { this.#path = []; }
        rect(x,y,w,h) {
            const coords = [x,y,w,h].map(v => +v);
            if (coords.every(Number.isFinite)) this.#path.push({coords,matrix:this.#matrix});
        }
        #rectangles(path) {
            if (path===undefined || path==="nonzero" || path==="evenodd") return this.#path;
            if (!paths.has(path)) throw TypeError("Expected a path");
            return paths.get(path).map(({coords,matrix}) => ({coords,matrix:this.#matrix.multiply(matrix)}));
        }
        clip(path = undefined) {
            const region = [];
            for (const {coords:[x,y,w,h],matrix} of this.#rectangles(path)) {
                const m = matrix.multiply(new DOMMatrix([w,0,0,h,x,y])).inverse();
                if (finiteTransform(m)) region.push([m.a,m.b,m.c,m.d,m.e,m.f]);
            }
            this.#clips = [...this.#clips,region];
        }
        fill(path = undefined) {
            for (const {coords,matrix} of this.#rectangles(path))
                if (finiteTransform(matrix)) this.#paint(this.#fill,...coords,matrix);
        }
    };
    window.ImageBitmapRenderingContext = class ImageBitmapRenderingContext {
        constructor() { throw TypeError("Illegal constructor"); }
        transferFromImageBitmap(bitmap) {
            const canvas = this.canvas;
            if (bitmap === null) { canvas.width = canvas.width; return; }
            if (!bitmaps.has(bitmap)) throw TypeError("Expected an image bitmap");
            const held = bitmaps.get(bitmap);
            if (!held) throw new DOMException("Closed image bitmap","InvalidStateError");
            const {width,height} = held;
            canvas.width = width; canvas.height = height;
            canvasRect(canvas,"image",0,0,width,height,null,{alpha:1,operation:"source-over",clips:[]},
                {source:handles.get(held.canvas),sx:0,sy:0,sw:width,sh:height,turn:true});
            bitmap.close();
        }
    };
    window.OffscreenCanvasRenderingContext2D = class OffscreenCanvasRenderingContext2D extends CanvasRenderingContext2D {};
    window.HTMLCanvasElement = class HTMLCanvasElement extends HTMLElement {
        toDataURL() {
            checkReadable(this);
            const png = canvasRect(this,"png",0,0,0,0);
            return png ? "data:image/png;base64," + png : "data:,";
        }
        toBlob(callback) {
            if (typeof callback !== "function") throw new TypeError("Expected a callback");
            checkReadable(this);
            const png = canvasRect(this,"png",0,0,0,0);
            setTimeout(() => {
                if (!png) return callback(null);
                const blob = new Blob([Uint8Array.from(atob(png), c => c.charCodeAt(0))], {type:"image/png"});
                blobData.set(blob,"data:image/png;base64,"+png);
                callback(blob);
            },0);
        }
        getContext(type) {
            const name = String(type);
            const old = contexts.get(this);
            if (old && (name === "2d" || name === "bitmaprenderer") && (old instanceof ImageBitmapRenderingContext) !== (name === "bitmaprenderer")) return null;
            if (name === "bitmaprenderer") {
                if (!old) {
                    const context = Object.create(ImageBitmapRenderingContext.prototype);
                    Object.defineProperty(context,"canvas",{value:this});
                    contexts.set(this,context);
                }
                return contexts.get(this);
            }
            if (name !== "2d") {
                call("unsupportedContext", 1, name, "");
                return null;
            }
            if (!contexts.has(this)) contexts.set(this,new CanvasRenderingContext2D(this));
            return contexts.get(this);
        }
    };
    for (const [name, size] of [["width", 300], ["height", 150]]) {
        Object.defineProperty(HTMLCanvasElement.prototype, name, {configurable: true, enumerable: true,
            get() { const n = parseInt(this.getAttribute(name), 10); return n >= 0 ? n : size; },
            set(value) { this.setAttribute(name, String(value >>> 0)); }});
    }
