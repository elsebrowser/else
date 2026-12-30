package policy

import (
	_ "embed"
	"net/url"
	"strings"
	"sync"
)

// The EasyList authors, CC BY-SA 3.0. See LICENSE-EasyList.
//
//go:embed easylist.txt
var networkSnapshot string

//go:embed selectors.txt
var selectorSnapshot string

// Separate lazy indexes let the linker drop the unused snapshot in each helper.
type index struct {
	once  sync.Once
	rules *filters
}

var networkIndex, cosmeticIndex index

func networkRules() *filters {
	networkIndex.once.Do(func() { networkIndex.rules = compile(networkSnapshot, "") })
	return networkIndex.rules
}

func cosmeticRules() *filters {
	cosmeticIndex.once.Do(func() { cosmeticIndex.rules = compile(selectorSnapshot, cosmetic) })
	return cosmeticIndex.rules
}

type filters struct {
	domains           map[string]struct{}
	byHost            map[string][]networkRule
	byToken           map[string][]networkRule
	generic           []string
	sites             map[string][]string
	exceptions        map[string][]string
	noGeneric         map[string]bool
	genericExceptions *filters
}

func compile(raw, extra string) *filters {
	f := &filters{
		domains:    make(map[string]struct{}, strings.Count(raw, "^\n")),
		byHost:     make(map[string][]networkRule),
		byToken:    make(map[string][]networkRule),
		sites:      make(map[string][]string),
		exceptions: make(map[string][]string),
		noGeneric:  make(map[string]bool),
	}
	for _, list := range []string{raw, extra} {
		for line := range strings.Lines(list) {
			s := strings.TrimSpace(line)
			if s == "" || s[0] == '!' || s[0] == '[' {
				continue
			}
			if host, ok := strings.CutPrefix(s, "||"); ok && strings.HasSuffix(host, "^") && !strings.ContainsAny(host[:len(host)-1], "*/^$|:") {
				f.domains[strings.ToLower(host[:len(host)-1])] = struct{}{}
				continue
			}
			if domains, sel, ok := strings.Cut(s, "#@#"); ok {
				for d := range strings.SplitSeq(domains, ",") {
					f.exceptions[d] = append(f.exceptions[d], sel)
				}
			} else if domains, sel, ok := strings.Cut(s, "##"); ok {
				if domains == "" {
					f.generic = append(f.generic, sel)
					continue
				}
				positive := false
				for d := range strings.SplitSeq(domains, ",") {
					if excluded, ok := strings.CutPrefix(d, "~"); ok {
						f.exceptions[excluded] = append(f.exceptions[excluded], sel)
					} else {
						positive = true
						f.sites[d] = append(f.sites[d], sel)
					}
				}
				if !positive {
					f.generic = append(f.generic, sel)
				}
			} else if !strings.Contains(s, "#?#") && !strings.Contains(s, "#$#") {
				f.addNetwork(s)
			}
		}
	}
	return f
}

func hostname(u *url.URL) string {
	if u == nil {
		return ""
	}
	return strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
}

func parent(host string) string { _, rest, _ := strings.Cut(host, "."); return rest }

// GenericSelectors is shared read-only by renderers.
func GenericSelectors() []string { return cosmeticRules().generic }

func CosmeticRules(u *url.URL) (specific []string, except map[string]bool, generic bool) {
	f := cosmeticRules()
	host := hostname(u)
	specific, except, generic = f.cosmetics(host)
	if generic && host != "" && f.genericExceptions != nil && f.genericExceptions.matchURL(u, host, 0, nil) != "" {
		generic = false
	}
	return
}

func (f *filters) cosmetics(host string) (specific []string, except map[string]bool, generic bool) {
	generic = true
	for h := host; h != ""; h = parent(h) {
		if f.noGeneric[h] {
			generic = false
		}
		for _, s := range f.exceptions[h] {
			if except == nil {
				except = make(map[string]bool)
			}
			except[s] = true
		}
	}
	for h := host; h != ""; h = parent(h) {
		for _, s := range f.sites[h] {
			if !except[s] {
				specific = append(specific, s)
			}
		}
	}
	return
}
