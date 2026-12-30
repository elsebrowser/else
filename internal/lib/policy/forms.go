package policy

import (
	"net/url"
	"strings"

	"github.com/elsebrowser/else/internal/lib/weburl"
)

// FormActions is the intersection of enforced CSP form-action directives.
// No default-src fallback applies. A page can only narrow the browser's
// rules for form actions and redirects.
type FormActions [][]string

func (rules *FormActions) Add(value string) {
	for policy := range strings.SplitSeq(value, ",") {
		for part := range strings.SplitSeq(policy, ";") {
			fields := strings.Fields(part)
			if len(fields) > 0 && strings.EqualFold(fields[0], "form-action") {
				*rules = append(*rules, fields[1:])
				break // The first instance in each policy wins.
			}
		}
	}
}

func (rules FormActions) Allows(origin, target *url.URL) bool {
	return weburl.SameOrigin(origin, target) && rules.AllowsRedirect(origin, target)
}

// AllowsRedirect checks CSP after the client has checked the method and site.
// 'self' refers to the original document throughout the redirect chain.
func (rules FormActions) AllowsRedirect(origin, target *url.URL) bool {
	for _, sources := range rules {
		matched := false
		for _, source := range sources {
			if matches(source, origin, target) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

func matches(source string, origin, target *url.URL) bool {
	if strings.EqualFold(source, "'self'") {
		return weburl.SameOrigin(origin, target)
	}
	if source == "*" || strings.EqualFold(source, target.Scheme+":") {
		return true
	}
	if strings.HasPrefix(source, "'") || strings.ContainsAny(source, "?#@") {
		return false
	}
	if !strings.Contains(source, "://") {
		source = target.Scheme + "://" + source
	}
	scheme, rest, _ := strings.Cut(source, "://")
	authority, path, hasPath := strings.Cut(rest, "/")
	if strings.HasSuffix(authority, ":*") {
		authority = strings.TrimSuffix(authority, ":*")
		if target.Port() != "" {
			authority += ":" + target.Port()
		}
	}
	u, err := url.Parse(scheme + "://" + authority)
	if err != nil || u.Hostname() == "" {
		return false
	}
	if suffix, ok := strings.CutPrefix(u.Hostname(), "*."); ok && strings.HasSuffix(strings.ToLower(target.Hostname()), "."+strings.ToLower(suffix)) {
		u.Host = strings.Replace(u.Host, "*."+suffix, target.Hostname(), 1)
	}
	if !weburl.SameOrigin(u, target) {
		return false
	}
	// Apply path restrictions on every hop, including redirects.
	if !hasPath || path == "" {
		return true
	}
	want, got := "/"+path, target.EscapedPath()
	if strings.HasSuffix(want, "/") {
		return strings.HasPrefix(got, want)
	}
	return got == want
}
