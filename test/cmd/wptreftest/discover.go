package main

import (
	"io"
	"io/fs"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/net/html"
)

// References and helper pages are only rendered through the tests that use them.
var (
	referenceName = regexp.MustCompile(`(^|[-_])(not)?ref[0-9]*([-_.]|$)`)
	supportDirs   = []string{"reference", "references", "support", "resources", "test-plan", "tools"}
	pageTypes     = []string{".html", ".htm", ".xht", ".xhtml"}
)

// A page declaring variants runs with each query, including the bare
// path only when an empty variant is present.
func pageVariants(root fs.FS, name string) (out []string) {
	file, err := root.Open(name)
	if err != nil {
		return
	}
	defer file.Close()
	z := html.NewTokenizer(io.LimitReader(file, 16384))
	for {
		switch z.Next() {
		case html.ErrorToken:
			return
		case html.StartTagToken, html.SelfClosingTagToken:
			token := z.Token()
			tag := token.Data
			if tag == "body" {
				return
			}
			if tag != "meta" {
				continue
			}
			var kind, suffix string
			for _, attr := range token.Attr {
				switch attr.Key {
				case "name":
					kind = attr.Val
				case "content":
					suffix = attr.Val
				}
			}
			if strings.EqualFold(kind, "variant") && (suffix == "" || strings.HasPrefix(suffix, "?")) {
				out = append(out, suffix)
			}
		}
	}
}

func discover(root fs.FS, dirs []string) ([]string, error) {
	seen := map[string]bool{}
	for _, dir := range dirs {
		// A test can name query variants that must run against the same file.
		file, query, variant := strings.Cut(dir, "?")
		// So can it name one of the pages made for a script.
		if source := sourceOf(path.Clean(file)); source != "" {
			if made := pagesOf(root, source); slices.ContainsFunc(made, func(p string) bool { p, _, _ = strings.Cut(p, "?"); return p == path.Clean(file) }) {
				seen[path.Clean(dir)] = true
				continue
			}
		}
		err := fs.WalkDir(root, path.Clean(file), func(name string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			base := d.Name()
			if d.IsDir() {
				if slices.Contains(supportDirs, base) || strings.HasPrefix(base, ".") && base != "." {
					return fs.SkipDir
				}
				return nil
			}
			if slices.Contains(pageTypes, path.Ext(base)) && !strings.HasPrefix(base, ".") && !referenceName.MatchString(base) {
				if variant && name == path.Clean(file) {
					name += "?" + query
				} else if variants := pageVariants(root, name); len(variants) > 0 {
					for _, suffix := range variants {
						seen[name+suffix] = true
					}
					return nil
				}
				seen[name] = true
			}
			for _, page := range pagesOf(root, name) {
				seen[page] = true
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return slices.Sorted(maps.Keys(seen)), nil
}

// runAll drops pages that are neither reftests nor testharness.js tests. A
// test that runs out of time while the machine is busy has a second try once
// the rest are done, with few others beside it and longer limits.
