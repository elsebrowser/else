package engine

import (
	"encoding/json"
	"errors"
	"net/url"
	"sort"
	"strings"

	"github.com/elsebrowser/else/internal/lib/weburl"
)

type specifiers map[string]string
type importMap struct {
	upgrade weburl.Upgrade
	imports specifiers
	scopes  map[string]specifiers
}

func urlLike(spec string) bool {
	if strings.HasPrefix(spec, "/") || strings.HasPrefix(spec, "./") || strings.HasPrefix(spec, "../") {
		return true
	}
	u, err := url.Parse(spec)
	return err == nil && u.IsAbs()
}

// Normalize URL keys relative to the map, not the eventual importing module.
// An invalid address blocks that key instead of falling back to the network.
func (s specifiers) merge(base *url.URL, entries map[string]any, upgrade weburl.Upgrade) {
	for key, value := range entries {
		if key == "" {
			continue
		}
		if urlLike(key) {
			u := upgrade.Resolve(base, key)
			if u == nil {
				continue
			}
			key = u.String()
		}
		if _, exists := s[key]; exists {
			continue
		}
		s[key] = ""
		if raw, ok := value.(string); ok && urlLike(raw) {
			if u := upgrade.Resolve(base, raw); u != nil && u.User == nil && (!strings.HasSuffix(key, "/") || strings.HasSuffix(u.String(), "/")) {
				s[key] = u.String()
			}
		}
	}
}

func (m *importMap) add(base *url.URL, data string) error {
	var src *struct {
		Imports map[string]any
		Scopes  map[string]map[string]any
	}
	if err := json.Unmarshal([]byte(data), &src); err != nil || src == nil {
		return errors.New("invalid import map")
	}
	if m.imports == nil {
		m.imports = specifiers{}
		m.scopes = map[string]specifiers{}
	}
	m.imports.merge(base, src.Imports, m.upgrade)
	for key, entries := range src.Scopes {
		if scope := m.upgrade.Resolve(base, key); scope != nil {
			prefix := scope.String()
			if m.scopes[prefix] == nil {
				m.scopes[prefix] = specifiers{}
			}
			m.scopes[prefix].merge(base, entries, m.upgrade)
		}
	}
	return nil
}

func (s specifiers) match(spec string) (string, bool) {
	if target, ok := s[spec]; ok {
		return target, true
	}
	best := ""
	for key := range s {
		if len(key) > len(best) && strings.HasSuffix(key, "/") && strings.HasPrefix(spec, key) {
			best = key
		}
	}
	if best == "" {
		return "", false
	}
	prefix := s[best]
	base, err := url.Parse(prefix)
	suffix := spec[len(best):]
	if err != nil || prefix == "" || strings.Contains(suffix, "\\") {
		return "", true
	}
	// Reject encoded dot segments as well as literal traversal outside the package.
	for part := range strings.SplitSeq(suffix, "/") {
		decoded, err := url.PathUnescape(part)
		if err != nil || decoded != part && (decoded == "." || decoded == "..") {
			return "", true
		}
	}
	u := weburl.Resolve(base, suffix)
	if u == nil || !strings.HasPrefix(u.String(), prefix) {
		return "", true
	}
	return u.String(), true
}

func (m *importMap) resolve(base *url.URL, spec string) (string, error) {
	var fallback string
	if urlLike(spec) {
		u := m.upgrade.Resolve(base, spec)
		if u == nil || u.User != nil {
			return "", errors.New("invalid module URL")
		}
		spec = u.String()
		fallback = spec
	}
	var scopes []string
	for scope := range m.scopes {
		if base.String() == scope || strings.HasSuffix(scope, "/") && strings.HasPrefix(base.String(), scope) {
			scopes = append(scopes, scope)
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(scopes)))
	for _, scope := range append(scopes, "") {
		entries := m.imports
		if scope != "" {
			entries = m.scopes[scope]
		}
		if target, ok := entries.match(spec); ok {
			if target == "" {
				return "", errors.New("blocked by import map")
			}
			return target, nil
		}
	}
	if fallback == "" {
		return "", errors.New("unresolved module specifier")
	}
	return fallback, nil
}
