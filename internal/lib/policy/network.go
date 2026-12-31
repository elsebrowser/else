package policy

import (
	"net/url"
	"regexp"
	"regexp/syntax"
	"strings"
)

type networkRule struct {
	raw, pattern, domains string
	allow, anchored, end  bool
	include, exclude      uint16
	party                 int
	re                    *regexp.Regexp
}

var types = map[string]uint16{
	"image": 1, "stylesheet": 2, "font": 4, "script": 8,
	"subdocument": 16, "xmlhttprequest": 32, "other": 64,
	"media": 128, "object": 256, "ping": 512, "websocket": 1024,
}

// Use a required literal as a lookup key for unanchored URL patterns.
const tokenSize = 5

func (f *filters) addNetwork(s string) {
	pattern, allow := strings.CutPrefix(s, "@@")
	options := ""
	// Regular expressions may contain a dollar anchor.
	if i := strings.LastIndex(pattern, "$"); i >= 0 && !(strings.HasPrefix(pattern, "/") && strings.HasSuffix(pattern, "/")) {
		pattern, options = pattern[:i], pattern[i+1:]
	}
	r := networkRule{raw: s, allow: allow}
	if allow && strings.HasPrefix(options, "generichide") {
		if h, ok := strings.CutPrefix(pattern, "||"); ok && strings.HasSuffix(h, "^") {
			f.noGeneric[strings.TrimSuffix(h, "^")] = true
		}
		if pattern != "" && !strings.HasSuffix(pattern, "^") {
			if f.genericExceptions == nil {
				f.genericExceptions = &filters{byHost: make(map[string][]networkRule), byToken: make(map[string][]networkRule)}
			}
			f.genericExceptions.addNetwork(pattern)
		}
		if ds, ok := strings.CutPrefix(options, "generichide,domain="); ok {
			for d := range strings.SplitSeq(ds, "|") {
				f.noGeneric[d] = true
			}
		}
		return
	}
	for opt := range strings.SplitSeq(options, ",") {
		switch {
		case opt == "":
		case opt == "third-party":
			r.party = 1
		case opt == "~third-party":
			r.party = -1
		case strings.HasPrefix(opt, "domain="):
			r.domains = opt[7:]
		default:
			name, neg := strings.CutPrefix(opt, "~")
			// Never broaden an unsupported restriction.
			bit := types[name]
			if bit == 0 {
				return
			}
			if neg {
				r.exclude |= bit
			} else {
				r.include |= bit
			}
		}
	}
	if pattern == "" {
		return
	}
	if len(pattern) > 1 && pattern[0] == '/' && strings.HasSuffix(pattern, "/") {
		re, err := regexp.Compile("(?i)" + pattern[1:len(pattern)-1])
		if err == nil {
			r.re = re
			key := requiredToken(pattern[1 : len(pattern)-1])
			f.byToken[key] = append(f.byToken[key], r)
		}
		return
	}
	pattern = strings.ToLower(pattern)
	host := ""
	wildcardHost := false
	if rest, ok := strings.CutPrefix(pattern, "||"); ok {
		i := strings.IndexAny(rest, "/^*|:")
		if i < 0 {
			i = len(rest)
		}
		if i == 0 || i < len(rest) && rest[i] == '*' || strings.HasSuffix(rest[:i], ".") {
			wildcardHost = true
			pattern = rest
		} else {
			host, pattern = rest[:i], rest[i:]
		}
		r.anchored = true
		if pattern == "^" {
			pattern = ""
		}
	} else {
		pattern, r.anchored = strings.CutPrefix(pattern, "|")
	}
	pattern, r.end = strings.CutSuffix(pattern, "|")
	r.pattern = pattern
	if wildcardHost || strings.ContainsAny(pattern, "*^") {
		expr := strings.ReplaceAll(regexp.QuoteMeta(pattern), `\*`, ".*")
		expr = strings.ReplaceAll(expr, `\^`, `(?:[^a-z0-9_.%-]|$)`)
		if wildcardHost {
			expr = `^[a-z]+://(?:[^/]*\.)?` + expr
		} else if r.anchored {
			expr = "^" + expr
		}
		if r.end {
			expr += "$"
		}
		re, err := regexp.Compile(expr)
		if err != nil {
			return
		}
		r.re = re
	}
	if host != "" {
		f.byHost[host] = append(f.byHost[host], r)
		return
	}
	key := ""
	for _, part := range strings.FieldsFunc(pattern, func(c rune) bool { return c == '*' || c == '^' }) {
		for i := 0; i+tokenSize <= len(part); i++ {
			k := part[i : i+tokenSize]
			if key == "" || len(f.byToken[k]) < len(f.byToken[key]) {
				key = k
			}
		}
	}
	f.byToken[key] = append(f.byToken[key], r)
}

// Index a required literal from a regex concatenation. Never use text
// from an optional branch or repetition. Restrict the key to ASCII digits
// and punctuation, which are unchanged by Unicode case folding.
func requiredToken(expr string) string {
	re, err := syntax.Parse(expr, syntax.Perl)
	if err != nil || re.Op != syntax.OpConcat {
		return ""
	}
	for _, part := range re.Sub {
		if part.Op != syntax.OpLiteral {
			continue
		}
		start := 0
		for i, c := range part.Rune {
			if c > 127 || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' {
				start = i + 1
				continue
			}
			if i-start+1 == tokenSize {
				return string(part.Rune[start : i+1])
			}
		}
	}
	return ""
}

func (r *networkRule) matches(address, host, origin string, kind uint16, site func(string) string) bool {
	if r.include != 0 && r.include&kind == 0 || r.exclude&kind != 0 {
		return false
	}
	switch {
	case r.re != nil:
		if !r.re.MatchString(address) {
			return false
		}
	case r.anchored && r.end:
		if address != r.pattern {
			return false
		}
	case r.anchored:
		if !strings.HasPrefix(address, r.pattern) {
			return false
		}
	case r.end:
		if !strings.HasSuffix(address, r.pattern) {
			return false
		}
	default:
		if !strings.Contains(address, r.pattern) {
			return false
		}
	}
	if r.party != 0 && (site == nil || (site(host) != site(origin)) != (r.party == 1)) {
		return false
	}
	if r.domains != "" {
		positive, matched := false, false
		for d := range strings.SplitSeq(r.domains, "|") {
			d, neg := strings.CutPrefix(d, "~")
			positive = positive || !neg
			if origin == d || strings.HasSuffix(origin, "."+d) {
				if neg {
					return false
				}
				matched = true
			}
		}
		if positive && !matched {
			return false
		}
	}
	return true
}

func (f *filters) matchURL(u *url.URL, origin string, kind uint16, site func(string) string) string {
	host := hostname(u)
	if host == "" {
		return ""
	}
	tail := u.EscapedPath()
	if tail == "" {
		tail = "/"
	}
	if u.RawQuery != "" || u.ForceQuery {
		tail += "?" + u.RawQuery
	}
	if port := u.Port(); port != "" {
		tail = ":" + port + tail
	}
	tail = strings.ToLower(tail)
	address := u.Scheme + "://" + host + tail
	blocked := ""
	check := func(rules []networkRule, target string) bool {
		for i := range rules {
			r := &rules[i]
			if r.matches(target, host, origin, kind, site) {
				if r.allow {
					return true
				}
				blocked = r.raw
			}
		}
		return false
	}
	for h := host; h != ""; h = parent(h) {
		if _, ok := f.domains[h]; ok && blocked == "" {
			// Keep the EasyList syntax so an inspector can distinguish this
			// from a plain hostname in the editable deny list.
			blocked = "||" + h + "^"
		}
		if check(f.byHost[h], tail) {
			return ""
		}
	}
	if check(f.byToken[""], address) {
		return ""
	}
	// Repeated tokens in long URLs must not trigger repeated full URL scans.
	seen := map[string]bool{}
	for i := 0; i+tokenSize <= len(address); i++ {
		key := address[i : i+tokenSize]
		rules := f.byToken[key]
		if len(rules) == 0 || seen[key] {
			continue
		}
		seen[key] = true
		if check(rules, address) {
			return ""
		}
	}
	return blocked
}
