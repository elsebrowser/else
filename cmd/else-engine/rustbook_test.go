//go:build jsfixture

package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"image"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/elsebrowser/else/internal/lib/ipc"
	"github.com/elsebrowser/else/internal/supervisor/service"
)

// These stand in for the two scripts of the Rust Book that its theme menu
// and its search need, which are not kept here. They do what mdBook's do with
// the page's own elements and styles. ELSE_RUST_BOOK_SCRIPTS names a
// directory with the book's own scripts and search index to use instead.
var rustBookScripts = map[string]string{
	"book-609e4cb8.js": `(() => {
const toggle = document.getElementById("mdbook-theme-toggle"), list = document.getElementById("mdbook-theme-list");
const themes = ["light", "rust", "coal", "navy", "ayu"];
toggle.addEventListener("click", () => {
	const open = list.style.display === "block";
	list.style.display = open ? "none" : "block";
	toggle.setAttribute("aria-expanded", !open);
});
list.addEventListener("click", e => {
	const button = e.target.closest(".theme");
	if (!button) return;
	const theme = button.id.replace("mdbook-theme-", "");
	document.documentElement.classList.remove(...themes);
	document.documentElement.classList.add(themes.includes(theme) ? theme : default_theme);
	try { localStorage.setItem("mdbook-theme", theme) } catch (e) {}
	list.style.display = "none";
	toggle.setAttribute("aria-expanded", false);
});
})();`,
	"searcher-09f2665d.js": `(() => {
const wrapper = document.getElementById("mdbook-search-wrapper"), bar = document.getElementById("mdbook-searchbar");
const outer = document.getElementById("mdbook-searchresults-outer"), results = document.getElementById("mdbook-searchresults");
const header = document.getElementById("mdbook-searchresults-header");
let asked = false;
function show() {
	if (!asked) {
		asked = true;
		const script = document.createElement("script");
		script.src = path_to_root + window.path_to_searchindex_js;
		script.onload = find;
		document.head.append(script);
	}
	wrapper.classList.toggle("hidden");
	if (!wrapper.classList.contains("hidden")) bar.focus();
}
function find() {
	const term = bar.value.trim().toLowerCase();
	results.replaceChildren();
	if (!term || !window.search) { outer.classList.add("hidden"); return; }
	const found = window.search.filter(page => page.title.toLowerCase().includes(term) || page.body.toLowerCase().includes(term));
	for (const page of found) {
		const item = document.createElement("li"), link = document.createElement("a");
		link.href = path_to_root + page.url;
		link.textContent = page.title;
		item.append(link);
		results.append(item);
	}
	header.textContent = found.length + " search results for '" + term + "':";
	outer.classList.remove("hidden");
}
document.getElementById("mdbook-search-toggle").addEventListener("click", show);
document.addEventListener("keydown", e => {
	if (e.altKey || e.ctrlKey || e.metaKey || e.target.localName === "input") return;
	if (e.key === "s" || e.key === "/") { e.preventDefault(); show(); }
});
bar.addEventListener("input", find);
document.getElementById("mdbook-searchbar-outer").addEventListener("submit", e => e.preventDefault());
})();`,
	"searchindex-52b0e2b4.js": `window.search = [
	{url: "ch01-01-installation.html", title: "Installation", body: "Installing rustup on Linux or macOS"},
	{url: "ch01-02-hello-world.html", title: "Hello, World!", body: "Writing and running a Rust program"},
	{url: "ch01-03-hello-cargo.html", title: "Hello, Cargo!", body: "Cargo is Rust's build system and package manager"},
];`,
}

// The Rust Book's sidebar toggle, theme menu and search work as they are
// used in the Mac app: with clicks, with its buttons, with keys and by typing.
func TestSupervisedRustBook(t *testing.T) {
	scriptWorkers(t)
	// Each layout after a change is compared with a fresh one.
	checks := filepath.Join(t.TempDir(), "relayout")
	if err := os.WriteFile(checks, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ELSE_TEST_RELAYOUT", checks)
	defer func() {
		data, _ := os.ReadFile(checks)
		if strings.Contains(string(data), "false") || len(data) == 0 {
			t.Errorf("layouts after a change, unlike fresh ones where false: %s", data)
		}
	}()
	const chapter = "/book/ch01-02-hello-world.html"
	root := filepath.Join("..", "..", "testdata", "fixtures", "sites", "rustdoc")
	if _, err := os.Stat(root); err != nil {
		t.Skip("no " + root)
	}
	own := os.Getenv("ELSE_RUST_BOOK_SCRIPTS")
	var indexed atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Hide ReadFrom, as some sandboxes block the sendfile call it makes.
		w = struct{ http.ResponseWriter }{w}
		name := strings.TrimPrefix(r.URL.Path, "/book/")
		if strings.HasPrefix(name, "searchindex") {
			indexed.Add(1)
		}
		switch script, stood := rustBookScripts[name]; {
		case r.URL.Path == chapter:
			http.ServeFile(w, r, filepath.Join(root, "index.html"))
		case own != "" && strings.HasSuffix(name, ".js"):
			http.ServeFile(w, r, filepath.Join(own, filepath.Base(name)))
		case stood:
			w.Header().Set("Content-Type", "text/javascript")
			fmt.Fprint(w, script)
		default:
			http.FileServer(http.Dir(root)).ServeHTTP(w, r)
		}
	}))
	defer srv.Close()
	in, input := io.Pipe()
	output, out := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := service.Serve(t.Context(), in, out, fixturePeer)
		out.CloseWithError(io.EOF)
		done <- err
	}()
	rd := bufio.NewReader(output)
	id, enc := int64(0), json.NewEncoder(input)
	ask := func(r request) (event, []byte) {
		t.Helper()
		id++
		r.RequestID, r.Generation, r.Scale = id, 1, 1
		if err := enc.Encode(r); err != nil {
			t.Fatal(err)
		}
		h, data := readFrame(t, rd)
		if h.Type == "error" {
			t.Fatalf("%s: %s", r.Type, h.Text)
		}
		return h, data
	}
	page := request{Type: "layout", URL: srv.URL + chapter, Width: 1280, Viewport: 800, Native: true, Motion: true}
	// The page as it is shown: its controls, and its elements and where they are.
	var shown event
	var nodes []treeNode
	var boxes []elementBox
	look := func() {
		t.Helper()
		shown, _ = ask(page)
		for _, kind := range []string{"dom", "boxes"} {
			_, data := ask(request{Type: kind})
			var err error
			if kind == "dom" {
				err = json.Unmarshal(data, &nodes)
			} else {
				err = json.Unmarshal(data, &boxes)
			}
			if err != nil {
				t.Fatal(kind, err)
			}
		}
	}
	element := func(mark string) int {
		return slices.IndexFunc(nodes, func(n treeNode) bool { return n.Element && strings.Contains(n.Label, mark) })
	}
	where := func(mark string) image.Rectangle {
		node := element(mark)
		for _, b := range boxes {
			if b.Node == node && node >= 0 {
				return b.Bounds
			}
		}
		return image.Rectangle{}
	}
	control := func(label string) ipc.Control {
		t.Helper()
		for _, c := range shown.Controls {
			if c.Label == label || c.Name == label {
				return c
			}
		}
		t.Fatalf("no control %q", label)
		return ipc.Control{}
	}
	at := 1.0
	frame := func(r request) *ipc.Motion {
		t.Helper()
		at++
		r.Type, r.LayoutID, r.Time = "frame", shown.LayoutID, at
		h, _ := ask(r)
		if h.Motion == nil {
			t.Fatal("no motion")
		}
		look()
		return h.Motion
	}
	click := func(mark string) *ipc.Motion {
		t.Helper()
		b := where(mark)
		if b.Empty() {
			t.Fatalf("%s is not shown", mark)
		}
		middle := b.Min.Add(b.Size().Div(2))
		return frame(request{Pointer: &ipc.Pointer{Page: middle, Fixed: image.Pt(middle.X, -1), Clicked: true}})
	}
	use := func(u ipc.Use) *ipc.Motion {
		t.Helper()
		return frame(request{Uses: []ipc.Use{u}})
	}
	// A change is painted over what is shown, or needs a new layout.
	changed := func(m *ipc.Motion) bool { return len(m.Changed) > 0 || m.Relayout }
	themed := func(name string) bool {
		class, _, _ := strings.Cut(strings.SplitN(nodes[element("<html")].Label, `class="`, 2)[1], `"`)
		return slices.Contains(strings.Fields(class), name)
	}
	look()
	frame(request{})

	// The sidebar is open in a wide window. Its toggle closes and opens it.
	const text, toggle = `id="mdbook-content"`, `id="mdbook-sidebar-toggle"`
	open := where(text)
	if open.Min.X < 250 || where(`href="ch01-01-installation.html"`).Empty() {
		t.Fatalf("the sidebar starts closed: text at %v", open)
	}
	if m := click(toggle); !changed(m) || where(text).Min.X >= open.Min.X-200 {
		t.Errorf("the sidebar did not close: %+v, text at %v and not %v", m, where(text), open)
	}
	if m := click(toggle); !changed(m) || where(text) != open {
		t.Errorf("the sidebar did not open again: %+v, text at %v and not %v", m, where(text), open)
	}

	// The theme button opens a menu of the browser's own buttons, and one of
	// them changes the colours of the page.
	const menu = `id="mdbook-theme-list"`
	if !where(menu).Empty() || !themed("light") {
		t.Fatalf("the theme menu starts open at %v, or the page is not light: %s", where(menu), nodes[element("<html")].Label)
	}
	if click(`id="mdbook-theme-toggle"`); where(menu).Empty() || control("Rust").Bounds.Empty() {
		t.Fatalf("the theme menu did not open: %v, its button at %v", where(menu), control("Rust").Bounds)
	}
	if m := use(ipc.Use{ID: control("Rust").ID, Clicked: true}); !changed(m) || !themed("rust") || themed("light") {
		t.Errorf("the theme did not change: %+v, %s", m, nodes[element("<html")].Label)
	}

	// A key opens the search, which fetches its index. Typing finds chapters,
	// and Return does not send the form.
	const bar, found = `id="mdbook-searchbar"`, `<a href="ch01-03-hello-cargo.html`
	if !where(bar).Empty() || indexed.Load() != 0 {
		t.Fatalf("the search starts open at %v, with %d requests for its index", where(bar), indexed.Load())
	}
	if frame(request{Keys: []ipc.Key{{Key: "s"}}}); where(bar).Empty() || control("searchbar").Bounds.Empty() {
		t.Fatalf("the search did not open: %v", where(bar))
	}
	frame(request{}) // the index arrives
	if indexed.Load() != 1 {
		t.Errorf("%d requests for the search index", indexed.Load())
	}
	term := "cargo"
	m := use(ipc.Use{ID: control("searchbar").ID, Value: &term})
	// The book's own search waits for its index, and for typing to stop.
	for range 20 {
		if !where(found).Empty() || m.Wake == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
		at += 0.1
		m = frame(request{})
	}
	if where(found).Empty() {
		t.Errorf("nothing was found: %+v, results %s", m, nodes[max(0, element(`id="mdbook-searchresults-header"`))].Label)
		for _, n := range nodes[max(0, element(`id="mdbook-searchresults-outer"`)):] {
			t.Log(n.Label)
		}
	}
	if m := use(ipc.Use{ID: control("searchbar").ID, Clicked: true}); !m.Prevented || where(found).Empty() {
		t.Errorf("Return sent the form: %+v", m)
	}
	if click(`id="mdbook-search-toggle"`); !where(bar).Empty() {
		t.Errorf("the search did not close: %v", where(bar))
	}
	input.Close()
	if err := <-done; err != nil {
		t.Error(err)
	}
}
