package engine

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"

	"github.com/elsebrowser/else/internal/css/media"
	"github.com/elsebrowser/else/internal/script/protocol"

	"github.com/hajimehoshi/ekuma"
)

func installWindow(ctx context.Context, vm *ekuma.Realm, w protocol.Window) error {
	u, err := url.Parse(w.URL)
	if err != nil {
		return err
	}
	info, _ := json.Marshal(map[string]any{
		"navigationInfo": w.Navigation,
		"navigator":      map[string]any{"userAgent": w.UserAgent, "cookieEnabled": w.Cookies},
		"innerWidth":     w.Width, "innerHeight": w.Height, "location": location(u),
	})
	if err := vm.Global().Set(ctx, "mediaMatches", vm.FuncOf("mediaMatches", func(_ context.Context, _ ekuma.Value, args []ekuma.Value) (any, error) {
		if len(args) != 4 {
			return false, nil
		}
		width, height := w.Width, w.Height
		if args[1].Type() == ekuma.TypeNumber && args[2].Type() == ekuma.TypeNumber {
			width, height = args[1].Int(), args[2].Int() // of a frame
		}
		return media.MatchScheme(args[0].String(), width, height, args[3].Bool()), nil
	})); err != nil {
		return err
	}
	if err := vm.Global().Set(ctx, "randomBytes", vm.FuncOf("randomBytes", func(_ context.Context, _ ekuma.Value, args []ekuma.Value) (any, error) {
		if len(args) != 1 || args[0].Type() != ekuma.TypeNumber || args[0].Int() < 0 || args[0].Int() > 65536 {
			return nil, errors.New("invalid random byte count")
		}
		data := make([]byte, args[0].Int())
		rand.Read(data)
		return vm.NewArrayBuffer(data), nil
	})); err != nil {
		return err
	}
	s, err := vm.ParseScript(ctx, "window.js", `((randomBytes,info,trace)=>{
 delete globalThis.randomBytes;
 const window=globalThis;
 window.window=window.self=window;
 const write=globalThis.consoleWrite;
 delete globalThis.consoleWrite;
 // Ekuma captures the stack headline at construction. A page can set a
 // message later, replace the stack or install getters on either property.
 const NativeError=Error, {isError}=Error, own=Object.getOwnPropertyDescriptor, has=Object.hasOwn;
 const stackOf=Function.call.bind(own(Error.prototype,"stack").get);
 const showError=value=>{
    const message=own(value,"message"), stack=own(value,"stack");
    const original=stackOf(value)||"Error";
    const text=stack&&has(stack,"value")&&typeof stack.value==="string"&&stack.value ? stack.value : original;
    const heading=text.split("\n",1)[0];
    const detail=message&&has(message,"value") ? message.value : undefined;
    if(typeof detail==="string"&&detail){
        const title=original.split("\n",1)[0].split(":",1)[0]+": "+detail;
        if(text===title||text.startsWith(title+"\n")||text===detail||text.startsWith(detail+"\n"))return text;
        return title+"\n"+text;
    }
    if(!trace)return text;
    const status=!message?"no own message":!has(message,"value")?"message accessor skipped":
        detail===""?"empty message":"non-string message";
    return heading+" [Else: "+status+"]"+text.slice(heading.length);
 };
 const show=value=>{
    if(typeof value==="string")return value;
    try{
        if(isError(value))return (trace?write(value)+"\n":"")+showError(value);
        if(typeof value==="object"&&value)return value.nodeType?"<"+String(value.nodeName).toLowerCase()+">":JSON.stringify(value)??String(value);
        return typeof value==="symbol"?value.toString():String(value);
    }catch{return "[object]"}
 };
 const line=level=>(...values)=>{
    if(!write)return;
    const args=values.slice(0,20);
    let text=args.map(show).join(" ");
    if(trace&&level==="error"){
        // A page sometimes logs only a string. Identify the logging site
        // without implying it is the site of a throw.
        let caller="";
        if(!args.some(isError)){
            try{caller=stackOf(new NativeError()).split("\n",3)[2]?.trim()||""}catch{}
        }
        text="[Else] console.error()"+(caller?" "+caller:"")+"\n"+text;
    }
    write(level,text);
 };
 const quiet=()=>{};
 window.console={log:line("log"),info:line("info"),debug:line("debug"),warn:line("warn"),error:line("error"),trace:line("debug"),dir:line("log"),table:line("log"),
    assert(ok,...values){if(!ok)line("error")("Assertion failed",...values)},
    group:line("log"),groupCollapsed:line("log"),groupEnd:quiet,count:quiet,countReset:quiet,time:quiet,timeLog:quiet,timeEnd:quiet,clear:quiet};
 window.scrollX=window.scrollY=window.pageXOffset=window.pageYOffset=0;
 // Fixed defaults keep host language preferences and CPU counts private.
 const languages=Object.freeze([`+strconv.Quote(browserLocale)+`]);
 Object.defineProperties(info.navigator,{
    language:{value:languages[0],enumerable:true},
    languages:{value:languages,enumerable:true},
    hardwareConcurrency:{value:1,enumerable:true},
    platform:{value:"MacIntel",enumerable:true},
    vendor:{value:"",enumerable:true},
    javaEnabled:{value:function javaEnabled(){return false;},writable:true,configurable:true,enumerable:true},
    onLine:{value:true,enumerable:true}
 });
 Object.assign(window,info);
 window.outerWidth=innerWidth;window.outerHeight=innerHeight;window.devicePixelRatio=1;
 window.Screen=class Screen{ constructor(){throw TypeError("Illegal constructor");} };
 for(const [name,value] of Object.entries({width:innerWidth,height:innerHeight,availWidth:innerWidth,availHeight:innerHeight,colorDepth:24,pixelDepth:24}))
    Object.defineProperty(Screen.prototype,name,{configurable:true,enumerable:true,get:()=>value});
 window.screen=Object.create(Screen.prototype);
 window.screenX=window.screenY=window.screenLeft=window.screenTop=0;
 window.isSecureContext=info.location.protocol==="https:";
 window.location.toString=()=>window.location.href;
 document.location=window.location;
 window.Navigator=class Navigator { constructor(){throw TypeError("Illegal constructor");} };
 Object.setPrototypeOf(navigator,Navigator.prototype);
 const typedName=Function.call.bind(Object.getOwnPropertyDescriptor(Object.getPrototypeOf(Uint8Array.prototype),Symbol.toStringTag).get);
 window.Crypto=class Crypto {
 constructor(){throw TypeError("Illegal constructor");}
 randomUUID(){
    const bytes=new Uint8Array(randomBytes(16));
    bytes[6]=(bytes[6]&15)|64;
    bytes[8]=(bytes[8]&63)|128;
    return Array.from(bytes,(b,i)=>([4,6,8,10].includes(i)?"-":"")+b.toString(16).padStart(2,"0")).join("");
 }
 getRandomValues(view){
    if(!ArrayBuffer.isView(view))throw TypeError("Expected an ArrayBuffer view");
    if(!/^(?:Uint8Clamped|(?:Uint|Int|BigInt|BigUint)\d+)Array$/.test(typedName(view)))
        throw new DOMException("Expected an integer typed array","TypeMismatchError");
    if(view.byteLength>65536)throw new DOMException("Random byte quota exceeded","QuotaExceededError");
    new Uint8Array(view.buffer,view.byteOffset,view.byteLength).set(new Uint8Array(randomBytes(view.byteLength)));
    return view;
 }};
 window.crypto=Object.create(Crypto.prototype);
})(randomBytes,`+string(info)+`,`+strconv.FormatBool(w.TraceAPIs)+`);`)
	if err != nil {
		return err
	}
	_, err = s.Evaluate(ctx)
	return err
}

func location(u *url.URL) map[string]string {
	search, hash := "", ""
	if u.RawQuery != "" {
		search = "?" + u.RawQuery
	}
	if u.Fragment != "" {
		hash = "#" + u.EscapedFragment()
	}
	return map[string]string{
		"href": u.String(), "pathname": u.EscapedPath(), "origin": u.Scheme + "://" + u.Host,
		"host": u.Host, "hostname": u.Hostname(), "protocol": u.Scheme + ":", "port": u.Port(),
		"search": search, "hash": hash,
	}
}
