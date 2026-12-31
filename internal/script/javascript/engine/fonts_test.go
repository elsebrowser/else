package engine

import (
	"fmt"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/css/selector"
	"github.com/elsebrowser/else/internal/css/style"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/render/typography"
	"github.com/elsebrowser/else/internal/script/protocol"

	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/net/html"
)

func TestDocumentFonts(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><style>
@font-face { font-family: "Web, One"; src: url(a.woff2); font-weight: 700 }
@font-face { font-family: Nothing }
@media (min-width: 1px) { @font-face { font-family: Two; src: url(b.woff2) } }
@media (min-width: 9000px) { @font-face { font-family: Wide; src: url(c.woff2) } }
</style><p>x</p>`))
	err := runInline(t, []string{`
 const same = (got, want) => { if (got !== want) throw Error(JSON.stringify(got) + " is not " + JSON.stringify(want)); };
 const log = [], p = document.querySelector("p"), note = text => { log.push(text); p.textContent = log.join(" "); };
 const fonts = document.fonts, [one, two] = fonts;
 same(fonts, document.fonts);
 same(fonts instanceof EventTarget, true);
 let handled = 0;
 fonts.onloading = () => handled++;
 fonts.dispatchEvent(new Event("loading"));
 fonts.onloading = null;
 fonts.dispatchEvent(new Event("loading"));
 same(handled, 1);
 same(fonts.size, 2);
 same(one.weight, "700");
 same(two.family, "Two");
 same(two.style, "normal");
 same([...fonts][0], one);
 same(fonts.has(one), true);
 same(fonts.check("12px serif"), true);
 same(fonts.check("12px two"), false);
 for (const bad of ["", "nonsense", "inherit", "12px var(--x)"]) {
  let name;
  try { fonts.check(bad); } catch (e) { name = e.name; }
  same(name, "SyntaxError");
 }
 fonts.load("nonsense").catch(e => note(e.name));
 fonts.load("12px serif, 'Web, One'").then(found => note("load:" + (found.length === 1 && found[0] === one && one.status)));
 fonts.ready.then(set => note("ready:" + (set === fonts && document.readyState + fonts.check("12px Two"))));
 addEventListener("load", () => note("event"));
 `}, doc, protocol.Window{Width: 390, Height: 600})
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	if err := html.Render(&b, doc); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"SyntaxError", "load:loaded", "event ready:completetrue"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("no %q in %s", want, b.String())
		}
	}
}

// Faces follow the sheets they come from.
func TestDocumentFontsFollowSheets(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<style>@font-face { font-family: One; src: url(a.woff2) }</style>`))
	err := runInline(t, []string{`
 const [face] = document.fonts;
 document.querySelector("style").remove();
 if (document.fonts.size || document.fonts.has(face)) throw Error("removed sheet");
 const sheet = new CSSStyleSheet();
 sheet.replaceSync("@font-face { font-family: Two; src: url(b.woff2) }");
 document.adoptedStyleSheets = [sheet];
 if ([...document.fonts].map(f => f.family).join() !== "Two") throw Error("adopted sheet");
 `}, doc, protocol.Window{Width: 390, Height: 600})
	if err != nil {
		t.Fatal(err)
	}
}

func TestLazyFontFaces(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<style>@font-face { font-family: One; src: url(a.woff2) }</style><p>pending</p>`))
	err := runInline(t, []string{`
 let reads=0;
 Object.defineProperty(document,"styleSheets",{configurable:true,get(){reads++;return []}});
 document.fonts.ready.then(async fonts=>{
   delete document.styleSheets;
   if(reads)throw Error("enumerated unused sheets");
   const [face]=fonts;
   if(face.status!=="loaded"||await face.loaded!==face||!fonts.check("12px One"))throw Error("late face");
   document.querySelector("p").textContent="ready";
 });
 `}, doc, protocol.Window{})
	var out strings.Builder
	if err != nil || html.Render(&out, doc) != nil || !strings.Contains(out.String(), "<p>ready</p>") {
		t.Fatal(err, out.String())
	}
}

// A page waiting for readiness shouldn't pay to parse every CSS rule.
func BenchmarkFontsReady(b *testing.B) {
	page := "<style>" + strings.Repeat(".title { color: red }\n", 2000) + "</style>"
	scripts := protocol.Inline([]string{`document.fonts.ready.then(() => document.title = "ready")`})
	b.ReportAllocs()
	for b.Loop() {
		doc, err := html.Parse(strings.NewReader(page))
		if err != nil {
			b.Fatal(err)
		}
		if err := RunScripts(b.Context(), scripts, doc, protocol.Window{}, func(err error) { b.Error(err) }); err != nil {
			b.Fatal(err)
		}
	}
}

// Text is measured in a web font that came with the window.
func TestMeasuresWebFonts(t *testing.T) {
	const page = `<!doctype html><style>
@font-face { font-family: Web; src: url(web.ttf) }
span { font: 100px Web }
</style><span>iiiiiiiiii</span>`
	script := func(want string) []string {
		return []string{`const w = document.querySelector("span").offsetWidth; if (!(w ` + want + `)) throw Error("width " + w)`}
	}
	const address = "https://example.com/"
	doc, _ := html.Parse(strings.NewReader(page))
	if err := runInline(t, script("< 500"), doc, protocol.Window{URL: address}); err != nil {
		t.Error("without the font:", err)
	}
	// Every letter of Go Mono is as wide as the next.
	fonts := map[string]*content.Document{address + "web.ttf": {MediaType: "font/ttf", Body: gomono.TTF}}
	doc, _ = html.Parse(strings.NewReader(page))
	if err := runInline(t, script("> 550"), doc, protocol.Window{URL: address, Fonts: fonts}); err != nil {
		t.Error("with the font:", err)
	}
	doc, _ = html.Parse(strings.NewReader(page))
	if err := runInline(t, script("< 500"), doc, protocol.Window{URL: address, Fonts: fonts, TrustedFontsOnly: true}); err != nil {
		t.Error("trusted fonts only:", err)
	}
}

// Text is measured in the fonts of the system that it is painted in, those that
// a script is the first to name as well.
func TestMeasuresSystemFonts(t *testing.T) {
	const text = "Will 한글이"
	want := func(family, language string) int {
		c := style.Computed{}
		c.Families, c.Size, c.Weight, c.Language = family, 100, 400, language
		fonts := style.Fonts{}
		fonts.AddSystem(style.Map{nil: c})
		styles := style.Map{nil: c}
		styles.BindFonts(fonts)
		if styles[nil].Web == nil {
			t.Skip("no " + family)
		}
		faces := typography.Faces{}
		defer faces.Close()
		_, width := faces.Measure(styles[nil].Style, text)
		return width.Round()
	}
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><style>span{font:100px sans-serif;white-space:nowrap}</style><span lang=ko>` + text + `</span><br><span>` + text + `</span>`))
	script := fmt.Sprintf(`
const [korean, plain] = document.querySelectorAll("span");
const check = (n, want) => { if (Math.abs(n.offsetWidth - want) > 1) throw Error("width " + n.offsetWidth + ", want " + want) };
check(korean, %d); check(plain, %d);
plain.style.fontFamily = "Georgia";
check(plain, %d);`, want("sans-serif", "ko"), want("sans-serif", ""), want("Georgia", ""))
	if err := runInline(t, []string{script}, doc, protocol.Window{URL: "https://example.com/"}); err != nil {
		t.Error(err)
	}
}

// As many characters as a width in ch names fit on a line of a font whose
// digits are not a whole number of pixels wide.
func TestCharacterWidths(t *testing.T) {
	interopScript(t, `<style>div{font:10px/1 monospace}</style><body>`, `
 for (let i=3; i<40; i++) for (const more of [0,1]) {
  const div=document.createElement("div");
  div.style.width=i+"ch";
  div.textContent="0 "+"0".repeat(i-2+more);
  document.body.append(div);
  if(div.offsetHeight!==(more ? 20 : 10))throw Error(i+"ch with "+more+" more is "+div.offsetHeight);
 }
 `)
}

// A face that a script makes is fetched, measured with and sent to the browser,
// and the set tells of what loaded and what did not.
func TestTrustedFontsOnly(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<!doctype html><p>waiting</p>"))
	scripts := protocol.Inline([]string{`
 const face = new FontFace("Made", "url(mono.ttf)");
 document.fonts.add(face);
 face.load().then(() => document.title = "loaded", () => document.querySelector("p").textContent = "blocked");`})
	_, err := Start(t.Context(), scripts, doc, protocol.Window{URL: "https://example.com/", TrustedFontsOnly: true, FetchLimit: 8}, func(err error) { t.Error(err) }, nil, func(q protocol.FetchRequest) *content.FetchResponse {
		t.Errorf("unexpected font request %s", q.URL)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	if err := html.Render(&b, doc); err != nil || !strings.Contains(b.String(), "<p>blocked</p>") {
		t.Fatalf("script font: %s %v", b.String(), err)
	}
}

func TestScriptFontFaces(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><style>span { font: 100px Made, serif }</style><span>iiiiiiiiii</span><p></p>`))
	fetch := func(q protocol.FetchRequest) *content.FetchResponse {
		if !q.Font || q.Method != "GET" {
			t.Errorf("unexpected request %+v", q)
		}
		if strings.HasSuffix(q.URL, "/mono.ttf") {
			return &content.FetchResponse{URL: q.URL, Status: 200, Body: gomono.TTF}
		}
		return nil
	}
	_, err := Start(t.Context(), protocol.Inline([]string{`
const p = document.querySelector("p"), span = document.querySelector("span"), log = [], note = text => { log.push(text); p.textContent = log.join(" "); };
const rejects = (promise, label) => promise.then(() => note(label + ":resolved"), e => note(label + ":" + e.name));
(async () => {
 await document.fonts.ready;
 const before = document.fonts.ready;
 for (const type of ["loading", "loadingdone", "loadingerror"]) document.fonts.addEventListener(type, e => note(type + ":" + e.fontfaces.map(f => f.family).join()));
 const face = new FontFace("Made", "url(mono.ttf)", {weight: "400"}), lost = new FontFace("Lost", "url(lost.ttf)");
 document.fonts.add(face).add(lost);
 if (document.adoptedStyleSheets.length || document.fonts.size !== 2) note("shown");
 const narrow = span.offsetWidth;
 const loads = [face.load(), lost.load().catch(e => note("lost:" + e.name))];
 note("status:" + document.fonts.status + (before !== document.fonts.ready));
 await Promise.all(loads);
 note("wider:" + (span.offsetWidth > narrow && span.offsetWidth > 550));
 await document.fonts.ready;
 note("checks:" + document.fonts.check("12px Made") + document.fonts.check("12px Lost"));
 await rejects(new FontFace("a", new ArrayBuffer(8)).loaded, "data");
 await rejects(new FontFace("a", "nonsense").load(), "source");
 await rejects(new FontFace("a", "url(mono.ttf)", {weight: "heavy"}).load(), "weight");
 await rejects(new FontFace("a", "local(nothing-has-this-name)").load(), "local");
 try { face.width = "wide"; } catch (e) { note("width:" + e.name + face.width); }
 note("deleted:" + document.fonts.delete(lost) + document.fonts.has(lost));
 note("end");
})();`}), doc, protocol.Window{URL: "https://example.com/", Width: 1200, Height: 600, FetchLimit: 8}, func(err error) { t.Error(err) }, nil, fetch)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	if err := html.Render(&b, doc); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"status:loadingtrue", "lost:NetworkError", "wider:true", "loading: ", "loadingdone:Made", "loadingerror:Lost", "checks:truefalse",
		"data:SyntaxError", "source:SyntaxError", "weight:SyntaxError", "local:NetworkError", "width:SyntaxErrornormal", "deleted:truefalse", "end"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("no %q in %s", want, b.String())
		}
	}
	if strings.Contains(b.String(), "shown") {
		t.Error("the page can see the sheet of a face:", b.String())
	}
}

// Only the files that hold the text asked for are loaded.
func TestFontLoadUsesUnicodeRange(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<style>
@font-face { font-family: Web; src: url(latin.ttf); unicode-range: U+0000-00FF }
@font-face { font-family: Web; src: url(greek.ttf); unicode-range: U+0370-03FF }
@font-face { font-family: Web; src: url(bold.ttf); font-weight: 700 }
</style>`))
	var asked []string
	fetch := func(q protocol.FetchRequest) *content.FetchResponse {
		asked = append(asked, q.URL)
		return &content.FetchResponse{URL: q.URL, Status: 200, Body: gomono.TTF}
	}
	_, err := Start(t.Context(), protocol.Inline([]string{`document.fonts.load("16px Web"); document.fonts.load("bold 16px Web", "x")`}), doc, protocol.Window{URL: "https://example.com/", FetchLimit: 8}, func(err error) { t.Error(err) }, nil, fetch)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(asked, " "); got != "https://example.com/latin.ttf https://example.com/bold.ttf" {
		t.Error("asked for", got)
	}
}

// Pages look at the shape of these to see what a browser can do.
func TestFontInterfaces(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><p>x</p>`))
	err := runInline(t, []string{`
 const same = (got, want) => { if (got !== want) throw Error(JSON.stringify(got) + " is not " + JSON.stringify(want)); };
 const throws = f => { try { f(); } catch (e) { return same(e.name, "TypeError"); } throw Error("did not throw: " + f); };
 same("fonts" in Document.prototype, true);
 same(Object.hasOwn(document, "fonts"), false);
 const {fonts} = document, face = new FontFace("a", "url(a.woff2)", {variant: "small-caps"});
 same(FontFace.length, 2);
 same(face.variant, "small-caps");
 same(new FontFace("a", "url(a.woff2)").variant, "normal");
 same([...Object.keys(FontFace.prototype)].includes("load"), true);
 same(Object.getOwnPropertyDescriptor(FontFace.prototype, "family").get.name, "get family");
 same(fonts.onloading, null);
 fonts.onloading = 1;
 same(fonts.onloading, null);
 const heard = () => {};
 fonts.onloading = heard;
 same(fonts.onloading, heard);
 same(fonts[Symbol.iterator], fonts.values);
 for (const bad of [() => FontFaceSet.prototype.status, () => FontFaceSet.prototype.onloading, () => fonts.delete(), () => fonts.has({}), () => fonts.check(), () => new FontFaceSet()]) throws(bad);
 const {loaded} = FontFace.prototype;
 same(loaded instanceof Promise, true);
 loaded.catch(() => {});
 `}, doc, protocol.Window{Width: 390, Height: 600})
	if err != nil {
		t.Fatal(err)
	}
}

// A font that a rule names is in the page's timeline once it is used.
func TestFontResourceTiming(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<style>@font-face { font-family: One; src: url("a.ttf?x=y(1)"), url(b.ttf) } @font-face { font-family: Two; src: url(c.ttf) } @font-face { font-family: One; src: url(d.ttf); unicode-range: U+FFFF } p { font-family: One }</style><p>x</p>`))
	font := &content.Document{MediaType: "font/ttf", Body: gomono.TTF}
	fonts := map[string]*content.Document{}
	for _, name := range []string{"a.ttf?x=y(1)", "b.ttf", "c.ttf", "d.ttf"} {
		fonts["https://example.org/"+name] = font
	}
	err := runInline(t, []string{`
 const count = name => performance.getEntriesByName("https://example.org/" + name, "resource").length;
 document.fonts.ready.then(() => {
   const counts = [count("a.ttf?x=y(1)"), count("b.ttf"), count("c.ttf"), count("d.ttf"), count("a.ttf?x=y(1)")];
   if (counts.join() !== "1,0,0,0,1") throw Error(counts.join());
   document.querySelector("p").textContent = "timed";
 });
 `}, doc, protocol.Window{URL: "https://example.org/", Base: "https://example.org/", Fonts: fonts})
	var out strings.Builder
	if err != nil || html.Render(&out, doc) != nil || !strings.Contains(out.String(), "<p>timed</p>") {
		t.Fatal(err, out.String())
	}
}

func TestFontResponseIsNotScript(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<p>pending</p>`))
	// The signature passes the network font check, but the body is not a valid font.
	const body = "wOF2: document.querySelector('p').textContent = 'executed'"
	fetched := false
	fetch := func(q protocol.FetchRequest) *content.FetchResponse {
		if !q.Font || q.URL != "https://example.com/icon.woff2" {
			t.Errorf("unexpected request %+v", q)
		}
		fetched = true
		return &content.FetchResponse{URL: q.URL, Status: 200, Body: []byte(body)}
	}
	const page = `new FontFace("Icon", "url(icon.woff2)").load().catch(e => {
		document.querySelector("p").textContent += " " + e.name;
	});`
	w := protocol.Window{URL: "https://example.com/", FetchLimit: 1}
	_, err := Start(t.Context(), protocol.Inline([]string{page}), doc, w, func(err error) { t.Error(err) }, nil, fetch)
	if err != nil {
		t.Fatal(err)
	}
	if got := selector.QueryAll(doc, "p")[0].FirstChild.Data; !fetched || got != "pending NetworkError" {
		t.Errorf("font fetched %v, result %q", fetched, got)
	}
}
