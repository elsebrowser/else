package snapshot

import "bytes"

// reveal takes out the rules that hide a page's own elements until a script
// defines them, as in "my-menu:not(:defined){visibility:hidden;opacity:0}".
// Comparisons run without scripts, so such a page would otherwise be blank in
// both browsers. The page keeps its length, and other rules are left alone.
func reveal(page []byte) []byte {
	guard := []byte("visibility:hidden;opacity:0")
	if !bytes.Contains(page, guard) || !bytes.Contains(page, []byte(":not(:defined)")) {
		return page
	}
	page = bytes.Clone(page)
	for rest := page; ; {
		end := bytes.IndexByte(rest, '}')
		if end < 0 {
			return page
		}
		rule := rest[:end]
		rest = rest[end+1:]
		open := bytes.LastIndexByte(rule, '{')
		if open < 0 || !bytes.Contains(rule[:open], []byte(":not(:defined)")) {
			continue
		}
		body := rule[open+1:]
		if bytes.Equal(bytes.TrimRight(bytes.TrimSpace(body), ";"), guard) {
			copy(body, bytes.Repeat([]byte(" "), len(body)))
		}
	}
}
