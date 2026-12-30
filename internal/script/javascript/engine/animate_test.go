package engine

import (
	"image"
	"strconv"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/script/protocol"

	"golang.org/x/net/html"
)

// animatedPage runs a script in a page and returns what the browser gets. The
// script notes things in the page's first paragraph.
func animatedPage(t *testing.T, page, script string) string {
	t.Helper()
	doc, _ := html.Parse(strings.NewReader("<!doctype html><p id=log></p>" + page))
	err := runInline(t, []string{`
 const $ = s => document.querySelector(s), log = [], note = (...text) => { log.push(text.join(" ")); $("#log").textContent = log.join("; "); };
 const thrown = f => { try { f(); return "nothing"; } catch (e) { return e.name; } };
 ` + script}, doc, protocol.Window{Width: 390, Height: 600})
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	if err := html.Render(&b, doc); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestAnimate(t *testing.T) {
	for _, c := range []struct {
		name, page, script string
		want, not          []string
	}{
		{"fade", `<i id=a>x</i>`, `
 const a = $("#a").animate([{opacity: 0, transform: "none"}, {opacity: 1, marginLeft: "2px"}], {duration: 300, easing: "ease-in", fill: "both"});
 note(a.playState, a.currentTime, a.effect.getComputedTiming().endTime, $("#a").getAnimations()[0] === a, document.getAnimations().length);
 a.finished.then(b => note("done", a === b, a.playState, a.currentTime));
 a.onfinish = e => note(e.type, e.currentTime);`,
			[]string{"running 0 300 true 1; done true finished 300; finish 300", "0% { opacity: 0; transform: none; animation-timing-function: ease-in; } 100% { opacity: 1; margin-left: 2px;",
				"animation-duration: 300ms", "animation-delay: 0ms", "animation-fill-mode: both", `data-else-animation="1"`}, nil},
		{"lists", `<i id=a>x</i>`, `
 const a = $("#a").animate({opacity: [0, .5, 1], color: "red", nonsense: "}"}, {duration: 1000, iterations: Infinity, direction: "alternate"});
 note(JSON.stringify(a.effect.getKeyframes().map(f => f.computedOffset))); note(thrown(() => a.finish()));`,
			[]string{"[0,0.5,1]; InvalidStateError", "50% { opacity: 0.5;", "100% { opacity: 1; color: red;", "animation-iteration-count: infinite", "animation-direction: alternate "}, []string{"nonsense:"}},
		// A second animation follows the first.
		{"chain", `<i id=a>x</i>`, `
 $("#a").animate({opacity: [0, 1]}, 200).finished.then(() => $("#a").animate({opacity: [1, 0]}, {duration: 100, delay: 50}).finished).then(() => { $("#a").style.color = "green"; });`,
			[]string{"animation-delay: 0ms, 250ms", "color: green"}, nil},
		// An animation that is dropped once it is over has yet to be seen.
		{"dropped", `<i id=a>x</i>`, `const a = $("#a").animate({opacity: 0}, {duration: 200, fill: "forwards"}); a.onfinish = () => { a.commitStyles(); a.cancel(); };`,
			[]string{`style="opacity: 0;"`, "animation-fill-mode: none", "animation-duration: 200ms"}, nil},
		{"cancelled", `<i id=a>x</i>`, `const a = $("#a").animate({opacity: 0}, 200); a.finished.catch(e => note(e.name)); a.cancel(); note(a.playState);`,
			[]string{"idle; AbortError"}, []string{"@keyframes"}},
		{"paused", `<i id=a>x</i>`, `const a = $("#a").animate({opacity: 0}, 200); a.pause(); a.currentTime = 50; note(a.playState);`,
			[]string{"paused", "animation-play-state: paused", "animation-delay: -50ms"}, nil},
		{"reversed", `<i id=a>x</i>`, `const a = $("#a").animate({opacity: 0}, {duration: 200, fill: "forwards"}); a.playbackRate = 2; a.reverse(); note(a.currentTime);`,
			[]string{"200", "animation-direction: reverse", "animation-duration: 100ms", "animation-delay: 0ms", "animation-fill-mode: backwards"}, nil},
		// What waits for a long animation doesn't happen while the page loads.
		{"long", `<i id=a>x</i>`, `$("#a").animate({opacity: 0}, 60000).onfinish = () => $("#a").remove();`, []string{"<i id=\"a\"", "60000ms"}, nil},
		{"endless", `<i id=a>x</i>`, `let n = 0; const go = () => { n++; $("#a").animate({opacity: 0}, 10).onfinish = go; }; go();`, []string{"else-animation-17"}, []string{"else-animation-18"}},
		{"styled", `<style>@keyframes in { from { opacity: 0 } to { opacity: 1 } } #a { animation: in 2s cubic-bezier(0, 0, 1, 1) 1s infinite } #b { animation: in 1s both }</style><i id=a>x</i><b id=b>y</b>`, `
 const [a] = $("#a").getAnimations(), [b] = $("#b").getAnimations();
 note(document.getAnimations().length, a.animationName, a instanceof CSSAnimation, a.effect.getTiming().duration, a.effect.getKeyframes().length);
 note(getComputedStyle($("#a")).animationDuration, typeof animationStyle);
 a.pause(); $("#a").animate({color: "red"}, 100);
 b.finished.then(() => note("b"));`,
			[]string{"2 in true 2000 2; 2s undefined; b", "animation-name: in, else-animation-1 ", "animation-timing-function: cubic-bezier(0, 0, 1, 1), linear", "animation-play-state: paused, running", "animation-delay: 1000ms, 0ms"},
			[]string{`<b id="b" data-else`}},
		{"pseudo", `<i id=a>x</i>`, `$("#a").animate({opacity: 0}, {duration: 100, pseudoElement: "::before"}); note($("#a").getAnimations().length, $("#a").getAnimations({subtree: true}).length);`,
			[]string{"0 1", `[data-else-animation="1"]::before {`}, nil},
		{"shadow", `<div id=h></div>`, `const r = $("#h").attachShadow({mode: "open"}); r.innerHTML = "<i>x</i>"; r.firstChild.animate({opacity: 0}, 100); note(r.getAnimations().length);`,
			[]string{">1<", "@keyframes else-animation-1"}, nil},
		{"wrong", `<i id=a>x</i>`, `
 for (const [frames, options] of [[7], [[{offset: 2}]], [[{offset: 1}, {offset: 0}]], [null, {easing: "wobbly"}], [null, {duration: -1}], [null, {fill: "up"}]]) note(thrown(() => $("#a").animate(frames, options)));
 note(thrown(() => $("#a").animate(null)));`,
			[]string{strings.Repeat("TypeError; ", 6) + "nothing"}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := animatedPage(t, c.page, c.script)
			for _, want := range c.want {
				if !strings.Contains(got, want) {
					t.Errorf("no %q in %s", want, got)
				}
			}
			for _, not := range c.not {
				if strings.Contains(got, not) {
					t.Errorf("%q in %s", not, got)
				}
			}
		})
	}
}

func TestReducedMotion(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader("<p></p>"))
	if err := runInline(t, []string{`if (!matchMedia("(prefers-reduced-motion: reduce)").matches) throw Error("not reduced")`}, doc, protocol.Window{ReducedMotion: true}); err != nil {
		t.Fatal(err)
	}
}

// Scripts read custom properties, and what refers to them, as they move.
func TestAnimatedCustomProperties(t *testing.T) {
	const page = `<style>@property --size { syntax: "<length>"; inherits: false; initial-value: 100px } @property --ink { syntax: "<color>"; inherits: true; initial-value: red }
 @keyframes grow { to { --size: 300px } } #a { width: var(--size); font-size: 10px } .t { transition: --size 100s linear -50s } .g { animation: grow 100s linear -50s }</style><div id=a>x</div>`
	const read = `const a = $("#a"), get = (name = "--size") => getComputedStyle(a).getPropertyValue(name);`
	for _, c := range []struct{ name, script, want string }{
		{"played", `const m = a.animate({"--size": ["100px", "200px"], "--ink": "blue"}, {duration: 1000, easing: "linear"}); m.pause(); m.currentTime = 500;
 note(get(), get("width"), get("--ink")); m.currentTime = 750; note(get()); m.cancel(); note(get());`, "150px 150px rgb(128, 0, 128); 175px; 100px"},
		{"eased", `const m = a.animate({"--size": ["100px", "200px"]}, {duration: 1000, easing: "steps(2, start)"}); note(get()); m.effect.setKeyframes({"--size": ["0px", "10em"]}); note(get()); m.finish(); note(get());`, "150px; 50px; 100px"},
		{"added", `const m = a.animate({"--size": ["10px", "20px"]}, {duration: 1000, composite: "add", iterationComposite: "accumulate", iterations: 3}); m.pause(); m.currentTime = 2500; note(get());`, "155px"},
		{"unregistered", `const m = a.animate({"--any": ["one", "two"]}, 1000); m.currentTime = 400; note(get("--any")); m.currentTime = 600; note(get("--any"));`, "one; two"},
		{"keyframes", `a.className = "g"; note(get(), get("width")); a.className = ""; note(get());`, "200px 200px; 100px"},
		{"transition", `a.className = "t"; get(); for (const type of ["transitionrun", "transitionstart"]) a.addEventListener(type, e => note(type, e.propertyName));
 a.style.setProperty("--size", "300px"); const [m] = a.getAnimations(); note(get(), get("width"), m instanceof CSSTransition, m.transitionProperty, m.playState);
 m.pause(); m.currentTime = 25000; note(get()); m.finish(); note(get(), a.getAnimations().length);`, "200px 200px true --size running; 250px; 300px 0; transitionrun --size; transitionstart --size"},
		{"own easing", `a.style.animation = "grow 100s linear"; const [m] = a.getAnimations(); m.currentTime = 25000; note(get(), m.effect.getKeyframes()[0].easing);`, "150px linear"},
		{"shorthand", `a.style.animation = "ease ease"; note(getComputedStyle(a).animation, getComputedStyle(a).animationName); a.style.animation = "4"; note(getComputedStyle(a).animation);`, "ease ease ease; 4"},
		{"steps that add", `const s = document.createElement("style"); s.textContent = "@keyframes f { from { animation-composition: add; margin-left: 10px } to { margin-left: 50px } }"; document.head.append(s);
 a.style.cssText = "margin-left: 5px; animation: f 100s linear"; const [m] = a.getAnimations(); m.currentTime = 0; note(get("margin-left")); m.currentTime = 50000; note(get("margin-left"));`, "15px; 32.5px"},
		{"filled while it runs", `a.style.animation = "grow 100s"; const [m] = a.getAnimations(); a.innerHTML = "<b>y</b>"; note(a.getAnimations()[0] === m); document.body.append(a); note(a.getAnimations()[0] === m);`, "true; false"},
		{"no transition", `get(); a.style.setProperty("--size", "300px"); note(get(), a.getAnimations().length);`, "300px 0"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := animatedPage(t, page, read+c.script); !strings.Contains(got, `<p id="log">`+c.want+`</p>`) {
				t.Errorf("no %q in %s", c.want, got[:strings.Index(got, "</p>")])
			}
		})
	}
}

// An animation from a style rule tells the page when it starts and ends,
// without a script having asked for the animations first. One that a rule holds
// still has started, and ends once a rule sets it going.
func TestStyleAnimationsTellOfTheirStartAndEnd(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><style>
		@keyframes move { to { margin-left: 10px } }
		#a { animation: move 1s }
		#b { animation: move 2s paused }
	</style><body><p id=a></p><p id=b></p><p id=out>`))
	err := runInline(t, []string{`
		const out = document.getElementById("out");
		for (const type of ["animationstart", "animationend"]) {
			document.body.addEventListener(type, e => out.textContent += type + " " + e.target.id + " " + e.animationName + " " + e.elapsedTime + "; ");
		}
		document.getElementById("a").onanimationend = () => document.getElementById("b").style.animationPlayState = "running";
	`}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
	got := ""
	for n := range doc.Descendants() {
		if n.Type == html.TextNode && n.Parent.Data == "p" {
			got += n.Data
		}
	}
	if want := "animationstart a move 0; animationstart b move 0; animationend a move 1; animationend b move 2; "; got != want {
		t.Errorf("events\n got %q\nwant %q", got, want)
	}
}

// An image tells the page when its picture has loaded or could not be: one
// in the page before the page's own load, and one a script makes once it has
// an address, which the page's load waits for. One whose picture hasn't come
// yet says nothing.
func TestImagesTellOfLoading(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><body><img id=here src=here.png><img id=broken src=broken.png><img id=late src=late.png><p id=out>`))
	err := runInline(t, []string{`
		const out = document.getElementById("out"), note = text => out.textContent += text + "; ";
		for (const img of document.images) for (const type of ["load", "error"]) img.addEventListener(type, () => note(type + " " + img.id));
		addEventListener("load", () => note("page"));
		const made = new Image();
		made.onload = () => {
			note("made " + made.naturalWidth + " " + made.complete);
			made.onload = () => note("again");
			made.onerror = () => note("made broken");
			made.src = "broken.png";
		};
		made.src = "here.png";
	`}, doc, protocol.Window{Images: map[string]image.Point{"here.png": {X: 20, Y: 10}, "broken.png": {}}})
	if err != nil {
		t.Fatal(err)
	}
	got := ""
	for n := range doc.Descendants() {
		if n.Type == html.TextNode && n.Parent.Data == "p" {
			got += n.Data
		}
	}
	if want := "load here; error broken; made 20 true; page; made broken; "; got != want {
		t.Errorf("events\n got %q\nwant %q", got, want)
	}
}

// The pictures that object and embed elements in a page show tell of loading.
func TestEmbeddedPicturesTellOfLoading(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><body><object id=drawing data=a.svg></object><embed id=photo src=b.png><object id=gone data=c.png></object><object id=late data=d.png></object><p id=out>`))
	err := runInline(t, []string{`
		const out = document.getElementById("out");
		for (const el of document.querySelectorAll("object, embed")) for (const type of ["load", "error"])
			el.addEventListener(type, () => out.textContent += type + " " + el.id + "; ");
	`}, doc, protocol.Window{Images: map[string]image.Point{"a.svg": {X: 16, Y: 8}, "b.png": {X: 20, Y: 10}, "c.png": {}}})
	if err != nil {
		t.Fatal(err)
	}
	got := ""
	for n := range doc.Descendants() {
		if n.Type == html.TextNode && n.Parent.Data == "p" {
			got += n.Data
		}
	}
	if want := "load drawing; load photo; error gone; "; got != want {
		t.Errorf("events\n got %q\nwant %q", got, want)
	}
}

func TestAnimatedPartsRevisitOnlyPreviousPseudos(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><style>
		@keyframes fade { to { opacity: 0 } }
		div::after { content: ""; animation: fade 1s infinite }
	</style><body><div></div>`))
	d := newDOM(doc, protocol.Window{Width: 390, Height: 600})
	el := doc.LastChild.LastChild.FirstChild
	id := d.id(el)
	parts, err := d.animated(doc, strconv.Itoa(id)+",::before")
	if err != nil || len(parts) != 2 || parts[0].([]any)[1] != "::before" || parts[1].([]any)[1] != "::after" {
		t.Fatalf("previous and current parts = %v, %v", parts, err)
	}
}

func TestAnimationDiscoveryOnlyForGeneratedBackdrops(t *testing.T) {
	got := animatedPage(t, `<style>
		@keyframes fade { to { opacity: 0 } }
		::backdrop { animation: fade 10s }
	</style><dialog></dialog><div popover></div>`, `
		const dialog = $("dialog");
		note(document.getAnimations().length);
		dialog.showModal();
		const open = document.getAnimations();
		note(open.length, open[0]?.effect.pseudoElement);
		dialog.close();
		note(document.getAnimations().length);
	`)
	if !strings.Contains(got, "0; 1 ::backdrop; 0") {
		t.Fatal(got)
	}
}

func TestRepeatingPseudoCancellation(t *testing.T) {
	got := animatedPage(t, `<style>
		@keyframes fade { to { opacity: 0 } }
		div.on::after { content: ""; animation: fade 1s infinite }
	</style><div class=on></div>`, `
		document.addEventListener("animationiteration", e => {
			note(e.pseudoElement, e.elapsedTime);
			if (e.elapsedTime === 2) {
				e.target.className = "";
				note(document.getAnimations().length);
			}
		});
		document.addEventListener("animationcancel", e => note("cancel", e.pseudoElement));
	`)
	if !strings.Contains(got, "::after 1; ::after 2; 0; cancel ::after") {
		t.Fatal(got)
	}
}

// An animation that repeats tells of each time it starts over, and one that
// a rule takes away while it runs tells that it was cancelled.
func TestStyleAnimationsTellOfRepeatingAndBeingCancelled(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><style>
		@keyframes move { to { margin-left: 10px } }
		#a { animation: move 1s 3 }
		#b.on { animation: move 100s }
	</style><body><p id=a></p><p id=b class=on></p><p id=out>`))
	err := runInline(t, []string{`
		const out = document.getElementById("out"), b = document.getElementById("b");
		for (const type of ["animationiteration", "animationend", "animationcancel"]) {
			document.body.addEventListener(type, e => out.textContent += type + " " + e.target.id + " " + e.elapsedTime + "; ");
		}
		document.getElementById("a").addEventListener("animationend", () => { b.className = ""; b.getAnimations(); });
	`}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
	got := ""
	for n := range doc.Descendants() {
		if n.Type == html.TextNode && n.Parent.Data == "p" {
			got += n.Data
		}
	}
	if want := "animationiteration a 1; animationiteration a 2; animationend a 3; animationcancel b 3; "; got != want {
		t.Errorf("events\n got %q\nwant %q", got, want)
	}
}

// A script reads the values of animations and transitions as they are at the
// moment: what it plays itself, what the style's own animations have reached,
// and a transition that has just been set off, with display among them.
func TestScriptsReadMotionAsItIs(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><style>
		@keyframes grow { from { width: 10px; display: grid } to { width: 20px; display: flex } }
		#a { animation: grow 100s -50s linear }
		#d { color: green } #e { color-scheme: dark; color: light-dark(red, currentColor) }
	</style><body><p id=a></p><p id=b style="position: absolute"></p><p id=c></p><div id=d><p id=e></p></div><p id=out>`))
	err := runInline(t, []string{`
		const $ = id => document.getElementById(id), read = (el, name) => getComputedStyle(el).getPropertyValue(name);
		const got = [read($("a"), "width"), read($("a"), "display")];
		const played = $("b").animate([{left: "0px", easing: "step-start"}, {left: "100px"}], {duration: 1000, fill: "forwards", easing: "cubic-bezier(0, 1.5, 1, 1.5)"});
		played.currentTime = 250;
		got.push(read($("b"), "left"));
		const c = $("c");
		c.style.display = "grid";
		read(c, "display");
		Object.assign(c.style, {transitionProperty: "display", transitionDuration: "100s", transitionDelay: "-50s", transitionTimingFunction: "steps(1, end)", transitionBehavior: "allow-discrete"});
		c.style.display = "flex";
		got.push(read(c, "display"), read($("e"), "color"));
		$("out").textContent = got.join(" ");
	`}, doc, protocol.Window{})
	if err != nil {
		t.Fatal(err)
	}
	got := ""
	for n := range doc.Descendants() {
		if n.Type == html.TextNode && n.Parent.Data == "p" {
			got += n.Data
		}
	}
	if want := "15px flex 200px grid rgb(0, 128, 0)"; got != want {
		t.Errorf("read %q, want %q", got, want)
	}
}

// A page can define its own finishAnimations helper, as WPT's popover tests do.
func TestAnimationPageHelper(t *testing.T) {
	animatedPage(t, "<div></div>", `
 function finishAnimations(element) { element.getAnimations().forEach(a => a.finish()); }
 finishAnimations($("div"));
 `)
}

// A transition shorter than a frame, set off as another ends, still tells the
// page when it ends.
func TestShortTransitionsAllTellOfTheirEnd(t *testing.T) {
	ManyPages = true
	defer func() { ManyPages = false }()
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><style>
		div::after { content: ""; transition: padding-left .01s; padding-left: 1px }
		div.on::after { padding-left: 10px }
	</style><body><p id=out>`))
	err := runInline(t, []string{`
		const out = document.getElementById("out");
		function go(left) {
			const div = document.createElement("div");
			document.body.append(div);
			getComputedStyle(div).paddingLeft;
			div.className = "on";
			div.addEventListener("transitionend", e => {
				out.textContent += e.pseudoElement + " " + left + "; ";
				div.remove();
				if (left > 1) Promise.resolve().then(() => go(left - 1));
			});
		}
		go(3);
	`}, doc, protocol.Window{Frames: 100})
	if err != nil {
		t.Fatal(err)
	}
	got := ""
	for n := range doc.Descendants() {
		if n.Type == html.TextNode && n.Parent.Data == "p" {
			got += n.Data
		}
	}
	if want := "::after 3; ::after 2; ::after 1; "; got != want {
		t.Errorf("events %q, want %q", got, want)
	}
}

func TestHeldAnimations(t *testing.T) {
	doc, _ := html.Parse(strings.NewReader(`<!doctype html><style>@keyframes grow { to { width: 9px } }</style><p>`))
	s, err := Start(t.Context(), protocol.Inline([]string{`var a = document.querySelector("p"); a.style.animation = "grow 100s linear"; var [m] = a.getAnimations();`}), doc,
		protocol.Window{}, func(err error) { t.Error(err) }, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.call(t.Context(), "animate.js", "host.holdAnimations()"); err != nil {
		t.Fatal(err)
	}
	if err := evaluate(t.Context(), &s.vm, "check.js", `if (m.playState !== "paused" || a.getAnimations()[0] !== m) throw Error(m.playState)`); err != nil {
		t.Error(err)
	}
}
