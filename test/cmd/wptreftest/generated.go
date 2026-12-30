package main

import (
	"html"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
)

// generated is a checkout with the files that WPT's own server makes for a
// test that is only a script: a page for each kind of global scope that the
// script says it is for, and the script that starts a worker.
type generated struct{ fs.FS }

// scopes are the kinds of scope of a .any.js test, with the end of the page's
// name and what a script calls the kind and the groups it is in.
var scopes = []struct {
	suffix string
	names  []string
}{
	{".any.html", []string{"window"}},
	{".any.worker.html", []string{"dedicatedworker", "worker"}},
	{".any.sharedworker.html", []string{"sharedworker", "worker"}},
	{".any.serviceworker.html", []string{"serviceworker", "worker"}},
	{".any.worker-module.html", []string{"dedicatedworker-module"}},
	{".any.sharedworker-module.html", []string{"sharedworker-module"}},
	{".any.serviceworker-module.html", []string{"serviceworker-module"}},
}

// sourceOf is the script that a generated file is for, or empty.
func sourceOf(name string) string {
	for _, end := range []string{".html", ".js"} {
		base, ok := strings.CutSuffix(name, end)
		if !ok {
			continue
		}
		for _, scope := range scopes {
			if stem, ok := strings.CutSuffix(base, strings.TrimSuffix(scope.suffix, ".html")); ok && scope.suffix != ".any.html" {
				return stem + ".any.js"
			}
		}
		if end == ".html" && (strings.HasSuffix(base, ".any") || strings.HasSuffix(base, ".window") || strings.HasSuffix(base, ".worker")) {
			return base + ".js"
		}
	}
	return ""
}

var metaLine = regexp.MustCompile(`^//\s*META:\s*(\w+)=(.*)$`)

type meta struct{ key, value string }

// metaOf reads the comments at the top of a script.
func metaOf(source []byte) (list []meta) {
	for line := range strings.Lines(string(source)) {
		m := metaLine.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil {
			break
		}
		list = append(list, meta{m[1], strings.TrimSpace(m[2])})
	}
	return list
}

// pagesOf lists the pages of a script that is a test, with their variants.
func pagesOf(root fs.FS, name string) (pages []string) {
	base := strings.TrimSuffix(name, ".js")
	kind := path.Ext(base)
	if base+".js" != name || kind != ".any" && kind != ".window" && kind != ".worker" {
		return nil
	}
	source, err := fs.ReadFile(root, name)
	if err != nil {
		return nil
	}
	global, variants := "window,dedicatedworker", []string{}
	for _, m := range metaOf(source) {
		switch m.key {
		case "global":
			global = m.value
		case "variant":
			variants = append(variants, m.value)
		}
	}
	if kind == ".any" {
		wanted := strings.Split(strings.ReplaceAll(global, " ", ""), ",")
		for _, scope := range scopes {
			if slices.ContainsFunc(scope.names, func(n string) bool { return slices.Contains(wanted, n) }) {
				pages = append(pages, strings.TrimSuffix(base, ".any")+scope.suffix)
			}
		}
	} else {
		pages = []string{base + ".html"}
	}
	if len(variants) == 0 {
		return pages
	}
	var all []string
	for _, page := range pages {
		for _, v := range variants {
			all = append(all, page+v)
		}
	}
	return all
}

func (g generated) ReadFile(name string) ([]byte, error) {
	// Match the GET rewrite in WPT's tools/serve/serve.py.
	if name == "resources/WebIDLParser.js" {
		name = "resources/webidl2/lib/webidl2.js"
	}
	body, err := fs.ReadFile(g.FS, name)
	if err == nil && strings.Contains(path.Base(name), ".sub.") {
		return []byte(substitute(name, string(body))), nil
	}
	if err == nil {
		return body, nil
	}
	source := sourceOf(name)
	if source == "" {
		return nil, err
	}
	script, found := fs.ReadFile(g.FS, source)
	if found != nil {
		return nil, err
	}
	return []byte(generate(name, source, metaOf(script))), nil
}

func generate(name, source string, list []meta) string {
	module := strings.Contains(path.Base(name), "-module.")
	if strings.HasSuffix(name, ".js") {
		load := func(src string) string {
			if module {
				return "import " + quoted(src) + ";\n"
			}
			return "importScripts(" + quoted(src) + ");\n"
		}
		// Imports run ahead of the rest of a module, so what sets it up is one.
		setup := "self.GLOBAL = {isWindow: () => false, isWorker: () => true, isShadowRealm: () => false};\n"
		code := setup
		if module {
			code = "import " + quoted("data:text/javascript,"+strings.TrimSpace(setup)) + ";\n"
		}
		code += load(harnessScript)
		for _, m := range list {
			if m.key == "title" && !module {
				code += "self.META_TITLE = " + quoted(m.value) + ";\n"
			}
			if m.key == "script" {
				code += load(m.value)
			}
		}
		return code + load("/"+source) + "done();\n"
	}
	head, scripts := "<!doctype html>\n<meta charset=utf-8>\n", ""
	for _, m := range list {
		switch m.key {
		case "title":
			head += "<title>" + html.EscapeString(m.value) + "</title>\n"
		case "timeout":
			head += `<meta name="timeout" content="` + html.EscapeString(m.value) + "\">\n"
		case "script":
			scripts += `<script src="` + html.EscapeString(m.value) + "\"></script>\n"
		}
	}
	harness := `<script src="` + harnessScript + `"></script><script src="` + reportScript + "\"></script>\n<div id=log></div>\n"
	if strings.HasSuffix(name, ".any.html") || strings.HasSuffix(name, ".window.html") {
		return head + "<script>self.GLOBAL = {isWindow: () => true, isWorker: () => false, isShadowRealm: () => false};</script>\n" +
			harness + scripts + `<script src="/` + html.EscapeString(source) + "\"></script>\n"
	}
	worker := quoted("/" + strings.TrimSuffix(name, ".html") + ".js")
	options := ""
	if module {
		options = `, {type: "module"}`
	}
	start := "fetch_tests_from_worker(new Worker(" + worker + " + location.search" + options + "));"
	if strings.Contains(name, ".any.sharedworker") {
		start = strings.Replace(start, "new Worker", "new SharedWorker", 1)
	}
	if strings.Contains(name, ".any.serviceworker") {
		start = `(async () => {
  const scope = "does/not/exist";
  await (await navigator.serviceWorker.getRegistration(scope))?.unregister();
  const registration = await navigator.serviceWorker.register(` + worker + ` + location.search, {scope` + strings.Replace(strings.TrimSuffix(options, "}"), "{", "", 1) + `});
  fetch_tests_from_worker(registration.installing);
})();`
	}
	return head + harness + "<script>" + start + "</script>\n"
}

func quoted(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "<", `\x3c`).Replace(s) + `"`
}
