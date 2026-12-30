// Package csp decides which scripts and requests a page's
// Content-Security-Policy allows.
package csp

import (
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"net/url"
	"slices"
	"strings"

	"github.com/elsebrowser/else/internal/lib/weburl"
)

// List is every policy of a page. Each of them has to allow a thing.
type List []policy

type policy map[string][]string

// Parse reads the values of Content-Security-Policy response fields.
func Parse(fields []string) List {
	var list List
	for _, text := range strings.Split(strings.Join(fields, ","), ",") {
		p := policy{}
		for directive := range strings.SplitSeq(text, ";") {
			words := strings.Fields(directive)
			if len(words) == 0 {
				continue
			}
			// Only the first directive of a name counts.
			if name := strings.ToLower(words[0]); p[name] == nil {
				p[name] = append([]string{}, words[1:]...)
			}
		}
		if len(p) > 0 {
			list = append(list, p)
		}
	}
	return list
}

// Upgrade applies when any enforced policy opts into secure fetches.
func (l List) Upgrade() weburl.Upgrade {
	for _, p := range l {
		if _, ok := p["upgrade-insecure-requests"]; ok {
			return true
		}
	}
	return false
}

// Blocked is why no script can run, or empty. Rules that can't be kept
// are a reason too.
func (l List) Blocked() string {
	for _, p := range l {
		sources, ok := p.sources("script-src-elem", "script-src", "default-src")
		if ok && !slices.ContainsFunc(sources, func(s string) bool { return !strings.EqualFold(s, "'none'") }) {
			return "the page's security policy doesn't allow scripts"
		}
		if flags, ok := p["sandbox"]; ok && !has(flags, "allow-scripts") {
			return "the page's security policy has a sandbox that doesn't allow scripts"
		}
	}
	return ""
}

// RequiresTrustedTypes applies to injection sinks, not parser scripts.
func (l List) RequiresTrustedTypes() bool {
	for _, p := range l {
		if has(p["require-trusted-types-for"], "'script'") {
			return true
		}
	}
	return false
}

// TrustedPolicy checks a case-sensitive policy name against every allowlist.
func (l List) TrustedPolicy(name string, duplicate bool) bool {
	return l.every(func(p policy) bool {
		names, restricted := p["trusted-types"]
		if !restricted {
			return true
		}
		if duplicate && !has(names, "'allow-duplicates'") {
			return false
		}
		return slices.Contains(names, "*") || (!strings.Contains(name, "'") && slices.Contains(names, name))
	})
}

// Inline is whether the code of a script element can run.
func (l List) Inline(nonce, code string) bool {
	return l.every(func(p policy) bool {
		sources, ok := p.sources("script-src-elem", "script-src", "default-src")
		return !ok || inline(sources) || matchesNonce(sources, nonce) || matchesHash(sources, code)
	})
}

// Handlers is whether the code of attributes such as onclick can run.
func (l List) Handlers() bool {
	return l.every(func(p policy) bool {
		sources, ok := p.sources("script-src-attr", "script-src", "default-src")
		return !ok || inline(sources)
	})
}

// Eval is whether scripts can run text as code.
func (l List) Eval() bool {
	return l.every(func(p policy) bool {
		sources, ok := p.sources("script-src", "default-src")
		return !ok || has(sources, "'unsafe-eval'")
	})
}

// Script is whether the script at u can run on a page of origin self. Created
// is for an element that a script made, not the page's own markup.
func (l List) Script(self, u *url.URL, nonce string, created bool) bool {
	return l.every(func(p policy) bool {
		sources, ok := p.sources("script-src-elem", "script-src", "default-src")
		if !ok || matchesNonce(sources, nonce) {
			return true
		}
		if has(sources, "'strict-dynamic'") {
			return created
		}
		return matchesURL(sources, self, u)
	})
}

// Worker is whether a page can start a worker from the script at u.
func (l List) Worker(self, u *url.URL) bool {
	return l.every(func(p policy) bool {
		sources, ok := p.sources("worker-src", "child-src", "script-src", "default-src")
		return !ok || has(sources, "'strict-dynamic'") || matchesURL(sources, self, u)
	})
}

// Request is whether a script at u can be asked for. The element that wants it
// isn't known, so a policy that could trust the element is left to Script.
func (l List) Request(self, u *url.URL) bool {
	return l.every(func(p policy) bool {
		sources, ok := p.sources("script-src-elem", "script-src", "default-src")
		return !ok || has(sources, "'strict-dynamic'") || trusts(sources) || matchesURL(sources, self, u)
	})
}

// Connect is whether scripts can fetch u.
func (l List) Connect(self, u *url.URL) bool {
	return l.every(func(p policy) bool {
		sources, ok := p.sources("connect-src", "default-src")
		return !ok || matchesURL(sources, self, u)
	})
}

// Load is whether a page can show a thing at u that isn't a script. The
// directives are those for its kind, the first that a policy has being the
// one that counts, such as "img-src" and then "default-src".
func (l List) Load(self, u *url.URL, directives ...string) bool {
	return l.every(func(p policy) bool {
		sources, ok := p.sources(directives...)
		return !ok || matchesURL(sources, self, u)
	})
}

func (l List) every(allows func(policy) bool) bool {
	return !slices.ContainsFunc(l, func(p policy) bool { return !allows(p) })
}

// sources are those of the first directive that there is.
func (p policy) sources(names ...string) ([]string, bool) {
	for _, name := range names {
		if sources, ok := p[name]; ok {
			return sources, true
		}
	}
	return nil, false
}

func has(words []string, word string) bool {
	return slices.ContainsFunc(words, func(s string) bool { return strings.EqualFold(s, word) })
}

// A nonce or hash turns 'unsafe-inline' off.
func inline(sources []string) bool {
	return has(sources, "'unsafe-inline'") && !has(sources, "'strict-dynamic'") && !trusts(sources)
}

func trusts(sources []string) bool {
	return slices.ContainsFunc(sources, func(s string) bool {
		s = strings.ToLower(s)
		return strings.HasPrefix(s, "'nonce-") || strings.HasPrefix(s, "'sha256-") || strings.HasPrefix(s, "'sha384-") || strings.HasPrefix(s, "'sha512-")
	})
}

func quoted(source, prefix string) (string, bool) {
	if len(source) <= len(prefix)+1 || !strings.EqualFold(source[:len(prefix)], prefix) || source[len(source)-1] != '\'' {
		return "", false
	}
	return source[len(prefix) : len(source)-1], true
}

func matchesNonce(sources []string, nonce string) bool {
	return nonce != "" && slices.ContainsFunc(sources, func(s string) bool {
		value, ok := quoted(s, "'nonce-")
		return ok && value == nonce
	})
}

func matchesHash(sources []string, code string) bool {
	return slices.ContainsFunc(sources, func(s string) bool {
		value, ok := quoted(s, "'")
		_, match := matchHash(value, []byte(code))
		return ok && match
	})
}

// matchHash reads a hash such as sha256-abc=. It returns its length in bits, or
// 0 if it isn't one, and whether it is the hash of some data.
func matchHash(hash string, data []byte) (bits int, ok bool) {
	kind, value, _ := strings.Cut(hash, "-")
	var sum []byte
	switch strings.ToLower(kind) {
	case "sha256":
		h := sha256.Sum256(data)
		sum = h[:]
	case "sha384":
		h := sha512.Sum384(data)
		sum = h[:]
	case "sha512":
		h := sha512.Sum512(data)
		sum = h[:]
	default:
		return 0, false
	}
	value = strings.NewReplacer("-", "+", "_", "/").Replace(value)
	return 8 * len(sum), value == base64.StdEncoding.EncodeToString(sum)
}

// Intact is whether data has one of the strongest hashes in an integrity
// attribute, or the attribute has none that we know.
func Intact(integrity string, data []byte) bool {
	strongest, intact := 0, true
	for _, hash := range strings.Fields(integrity) {
		hash, _, _ = strings.Cut(hash, "?") // its options
		bits, match := matchHash(hash, data)
		if bits > strongest {
			strongest, intact = bits, match
		} else if bits == strongest {
			intact = intact || match
		}
	}
	return intact
}

func matchesURL(sources []string, self, u *url.URL) bool {
	return u != nil && self != nil && slices.ContainsFunc(sources, func(s string) bool { return matches(s, self, u) })
}

func matches(source string, self, u *url.URL) bool {
	if strings.EqualFold(source, "'self'") {
		return weburl.SameOrigin(self, u)
	}
	if source == "*" {
		return u.Scheme == "https" || u.Scheme == self.Scheme
	}
	if strings.HasPrefix(source, "'") {
		return false
	}
	scheme, rest, ok := strings.Cut(source, "://")
	if !ok {
		if name, end := strings.CutSuffix(source, ":"); end {
			return upgrades(name, u.Scheme)
		}
		scheme, rest = self.Scheme, source
	}
	if !upgrades(scheme, u.Scheme) {
		return false
	}
	host, path, _ := strings.Cut(rest, "/")
	host, port, _ := strings.Cut(host, ":")
	name := u.Hostname()
	if suffix, wild := strings.CutPrefix(host, "*"); wild {
		if len(name) <= len(suffix) || !strings.HasPrefix(suffix, ".") || !strings.EqualFold(name[len(name)-len(suffix):], suffix) {
			return false
		}
	} else if host == "" || !strings.EqualFold(host, name) {
		return false
	}
	if port != "*" && defaultPort(port, u.Scheme) != defaultPort(u.Port(), u.Scheme) {
		return false
	}
	if path == "" {
		return true
	}
	path, err := url.PathUnescape("/" + path)
	if err != nil {
		return false
	}
	return u.Path == path || strings.HasSuffix(path, "/") && strings.HasPrefix(u.Path, path)
}

// upgrades is whether a scheme in a policy covers that of an address.
func upgrades(allowed, scheme string) bool {
	return strings.EqualFold(allowed, scheme) || strings.EqualFold(allowed, "http") && scheme == "https"
}

func defaultPort(port, scheme string) string {
	if port == "" || port == "80" && scheme == "https" {
		return map[string]string{"http": "80", "https": "443"}[scheme]
	}
	return port
}
