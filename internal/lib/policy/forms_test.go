package policy

import (
	"net/url"
	"testing"
)

func TestFormActions(t *testing.T) {
	origin, _ := url.Parse("https://site.example.org/")
	for _, tc := range []struct {
		policy, target string
		allow          bool
	}{
		{"default-src 'none'", "/post", true},
		{"form-action", "/post", false},
		{"form-action 'none'; form-action *", "/post", false},
		{"form-action 'self', form-action 'none'", "/post", false},
		{"form-action *", "https://other.invalid", false},
		{"Form-Action 'self'", "/post", true},
		{"form-action https:", "/post", true},
		{"form-action site.example.org/post", "/post?q=1", true},
		{"form-action site.example.org/post", "/post/evil", false},
		{"form-action https://*.example.org:*/safe/", "/safe/post", true},
		{"form-action https://*.example.org:*/safe/", "/unsafe/post", false},
		{"form-action https://site.example.org:1234", "/post", false},
		{"form-action 'unknown'", "/post", false},
	} {
		var rules FormActions
		rules.Add(tc.policy)
		dest, _ := origin.Parse(tc.target)
		if rules.Allows(origin, dest) != tc.allow {
			t.Errorf("%s %s", tc.policy, tc.target)
		}
	}
}
