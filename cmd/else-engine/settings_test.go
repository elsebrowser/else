package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/elsebrowser/else/internal/lib/ipc"
)

func TestSettingsPage(t *testing.T) {
	tab := newTab(t)
	r := request{Type: "load", Generation: 1, URL: "else:settings", Width: 390, Scale: 1, Native: true, WebStyles: map[string]string{"": "body {display:none!important}"}, Settings: &ipc.Settings{RememberHistory: true, StyleMode: "markdown"}}
	checkSection := func(section string) {
		r.Settings.Section = section
		t.Helper()
		f, _, err := tab.render(r)
		if err != nil || f.URL != "else:settings" || f.Title != "Settings" {
			t.Fatalf("settings: %q %q %v", f.URL, f.Title, err)
		}
		var text strings.Builder
		for _, run := range f.Runs {
			text.WriteString(run.Text)
		}
		state := r.Settings
		heading := map[string]string{"general": "General", "reading": "Reading", "security": "Security", "developer": "Developer"}[section]
		if !strings.Contains(text.String(), heading) {
			t.Errorf("missing %s in %q", heading, text.String())
		}
		stats := state.LibraryStats
		if section != "security" {
			stats = nil
		}
		if strings.Contains(text.String(), "JavaScriptcache") != (stats != nil) {
			t.Errorf("library totals visibility: %q", text.String())
		}
		if stats != nil {
			want := []string{"12.3KB", "Requestsavoided3", "Downloads9", "Revalidated4"}
			if stats.Verified != 0 || stats.Blocked != 0 {
				want = append(want, fmt.Sprintf("Releasehashesverified%d", stats.Verified), fmt.Sprintf("Hashmismatchesblocked%d", stats.Blocked))
			} else if strings.Contains(text.String(), "Releasehashesverified") || strings.Contains(text.String(), "Hashmismatchesblocked") {
				t.Error("unexpected hash counts without any checks")
			}
			for _, s := range want {
				if !strings.Contains(text.String(), s) {
					t.Errorf("missing %s in %q", s, text.String())
				}
			}
		}
		checked := map[string]bool{"allowJavaScript": !r.DisableJavaScript, "saveSessions": state.SaveSessions, "restore": state.Restore, "rememberHistory": state.RememberHistory, "blocking": !r.DisableDomainBlocking, "crossSiteBlocking": !r.DisableCrossSiteBlocking, "trustedFontsOnly": r.TrustedFontsOnly, "blockInlineHandlers": r.ScriptRestrictions.InlineHandlers, "blockDynamicCode": r.ScriptRestrictions.DynamicCode, "traceAPIs": state.TraceAPIs}
		disabled := map[string]bool{"allowJavaScript": state.JavaScriptLocked, "restore": !state.SaveSessions, "forgetSession": !state.CanForget, "clearHistory": !state.CanClearHistory}
		names := []string{"general", "reading", "security", "cookies", "developer"}
		switch section {
		case "general":
			names = append(names, "saveSessions", "restore", "forgetSession", "rememberHistory", "clearHistory", "feedRefresh", "clearCache", "clearData")
		case "security":
			names = append(names, "allowJavaScript", "blockInlineHandlers", "blockDynamicCode", "blocking", "denyRules", "challengeHosts", "applyRules", "resetRules", "trustedFontsOnly", "crossSiteBlocking")
		case "developer":
			names = append(names, "userAgent", "applyAgent", "resetAgent", "traceAPIs")
		case "reading":
			names = append(names, "styleAll", "styleSite", "styleMarkdown")
			switch state.StyleMode {
			case "site":
				if len(state.StyleSites) > 0 {
					names = append(names, "savedStyles", "styleEdit", "styleNew")
				}
				names = append(names, "styleAddress", "styleGoogle")
			case "all":
				names = append(names, "styleLinks")
			}
			names = append(names, "styleCSS", "styleSave", "styleReset")
		}
		if len(f.Controls) != len(names) {
			t.Fatalf("controls: %+v", f.Controls)
		}
		for i, c := range f.Controls {
			if c.Name == "feedRefresh" && (c.Kind != "select" || len(c.Options) != 4 || c.Selected != state.FeedRefresh) {
				t.Errorf("refresh control: %+v", c)
			}
			if c.Name == "styleAddress" && c.Value != state.StyleSite {
				t.Errorf("site: %q", c.Value)
			}
			if c.Name == "styleCSS" {
				if state.StyleCSS == nil && state.StyleMode == "markdown" && !strings.Contains(c.Value, "max-width: 720px") || state.StyleCSS != nil && c.Value != *state.StyleCSS {
					t.Errorf("stylesheet: %q", c.Value)
				}
			}
			if c.Name == "denyRules" {
				if state.DenyRules == nil {
					if !strings.Contains(c.Value, "doubleclick.net") || !strings.Contains(c.Value, "facebook.com/tr") {
						t.Error(c.Value)
					}
				} else if c.Value != strings.Join(state.DenyRules, "\n") {
					t.Errorf("deny rules: %q", c.Value)
				}
			}
			if c.Name == "challengeHosts" {
				want := "challenges.cloudflare.com\nct.captcha-delivery.com\ngeo.captcha-delivery.com\nstatic.captcha-delivery.com"
				if state.ChallengeHosts != nil {
					want = strings.Join(state.ChallengeHosts, "\n")
				}
				if c.Value != want {
					t.Errorf("hosts %q, want %q", c.Value, want)
				}
			}
			if c.Name == "userAgent" && c.Value != state.UserAgent {
				t.Errorf("override %q, want %q", c.Value, state.UserAgent)
			}
			if c.Kind == "checkbox" && c.Name != "blocking" && c.Name != "traceAPIs" {
				// Long label can wrap on narrow screens.
				first, _, _ := strings.Cut(c.Label, " ")
				aligned := false
				for _, run := range f.Runs {
					if run.Text != first {
						continue
					}
					delta := (run.Bounds.Min.Y + run.Bounds.Max.Y) - (c.Bounds.Min.Y + c.Bounds.Max.Y)
					if delta >= -4 && delta <= 4 && run.Bounds.Min.X > c.Bounds.Max.X {
						aligned = true
						break
					}
				}
				if !aligned {
					t.Errorf("checkbox %q is not centered beside its label", c.Label)
				}
			}
			if c.Name != names[i] || c.Checked != checked[c.Name] || c.Disabled != disabled[c.Name] || c.Bounds.Empty() || c.Bounds.Max.X > r.Width {
				t.Errorf("control: %+v", c)
			}
		}
	}
	check := func() {
		t.Helper()
		for _, section := range []string{"general", "reading", "security", "developer"} {
			checkSection(section)
			r.Generation++
			r.Type = "reload"
		}
	}
	check()
	r.Generation++
	r.Type = "reload"
	r.DisableDomainBlocking = true
	r.DisableJavaScript = true
	r.DisableCrossSiteBlocking = true
	r.TrustedFontsOnly = true
	r.ScriptRestrictions.InlineHandlers = true
	r.ScriptRestrictions.DynamicCode = true
	r.Settings = &ipc.Settings{StyleMode: "markdown", StyleCSS: new("body { color: green } /* </textarea><button> */"), ChallengeHosts: []string{"verify.example.org"}, DenyRules: []string{"track.example.org/path/*"}, LibraryStats: &ipc.LibraryStats{Downloaded: 9, Revalidated: 4, Verified: 7, Reused: 3, Blocked: 2, SavedBytes: 12345}, UserAgent: `Example/1.0 "><button>Test</button>`, FeedRefresh: 3, TraceAPIs: true, SaveSessions: true, Restore: true, CanForget: true, CanClearHistory: true}
	check()
	r.Generation++
	r.Type = "load"
	r.URL = "else:welcome"
	if _, _, err := tab.render(r); err != nil {
		t.Fatal(err)
	}
	r.Generation++
	r.Type = "back"
	r.Settings.JavaScriptLocked = true
	r.Settings.RememberHistory = true
	r.Settings.DenyRules = []string{}
	r.Settings.ChallengeHosts = []string{}
	check()
	r.Type = "reload"
	r.Generation++
	r.Settings.LibraryStats.Verified = 0
	check()
	r.Generation++
	r.Settings.LibraryStats.Blocked = 0
	check()
	r.Generation++
	r.Settings.StyleMode = "all"
	check()
	r.Generation++
	r.Settings.StyleMode = "site"
	r.Settings.StyleSite = "www.google.com/search"
	r.Settings.StyleSites = []string{"example.org", r.Settings.StyleSite}
	check()
}

func TestWebPageCannotEnableSettingsButtons(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<button type="button" name="clearData">Clear browsing data…</button>`)
	}))
	defer server.Close()
	f, _, err := newTab(t).render(request{Type: "load", Generation: 1, URL: server.URL + "/else:settings", Width: 390, Scale: 1, Native: true, DisableJavaScript: true})
	if err != nil || len(f.Controls) != 1 || !f.Controls[0].Disabled {
		t.Fatalf("web controls: %+v, %v", f.Controls, err)
	}
}

func TestSettingsCookies(t *testing.T) {
	cookies := &ipc.CookiePage{
		Allowed: true, Next: true, Query: `"><button type="button" name="clearData">bad</button>`,
		Rows: []ipc.CookieRow{{ID: "sample", Site: "example.invalid", Name: "login", Storage: "Saved", Path: "/<input>", HTTPOnly: true, Strict: true}},
	}
	r := request{Type: "load", Generation: 1, URL: "else:settings", Width: 360, Scale: 1, Native: true, Settings: &ipc.Settings{Cookies: cookies}}
	tab := newTab(t)
	f, _, err := tab.render(r)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{"general", "reading", "security", "cookies", "developer", "allowCookies", "clearCookies", "cookieOptOut", "cookieQuery", "filterCookies", "resetCookies", "refreshCookies", "previousCookies", "nextCookies", "removeCookie-sample"}
	if len(f.Controls) != len(names) {
		t.Fatalf("unexpected controls: %+v", f.Controls)
	}
	for i, c := range f.Controls {
		if c.Name != names[i] || c.Bounds.Empty() || c.Bounds.Max.X > r.Width || c.Disabled != (c.Name == "previousCookies") {
			t.Errorf("control: %+v", c)
		}
	}
	if !f.Controls[5].Checked || f.Controls[7].Checked || f.Controls[8].Value != cookies.Query {
		t.Fatal("lost cookie settings")
	}
	var text strings.Builder
	for _, run := range f.Runs {
		text.WriteString(run.Text)
	}
	for _, part := range []string{"example.invalid", "login", "/<input>", "HttpOnly", "Strict"} {
		if !strings.Contains(text.String(), part) {
			t.Errorf("missing %q in %q", part, text.String())
		}
	}
	r.Generation++
	r.Type = "reload"
	cookies.Allowed = false
	r.CookieOptOut = true
	f, _, err = tab.render(r)
	if err != nil || len(f.Controls) != 8 || !f.Controls[7].Checked || f.Controls[5].Checked || !f.Controls[6].Disabled {
		t.Fatalf("disabled cookies: %+v, %v", f.Controls, err)
	}
}

func TestSiteScriptSettings(t *testing.T) {
	tab := newTab(t)
	sites := map[string]bool{"docs.example.org": true, "ads.example.org": false}
	r := request{Type: "load", Generation: 1, URL: "else:settings", Native: true, Width: 390, Scale: 1, DisableJavaScript: true, Settings: &ipc.Settings{Section: "security", JavaScriptSites: sites}}
	f, _, err := tab.render(r)
	if err != nil {
		t.Fatal(err)
	}
	var actions []string
	for _, c := range f.Controls {
		if c.Name == "clearScriptSites" || strings.HasPrefix(c.Name, "removeScriptSite-") {
			if c.Disabled || c.Bounds.Empty() || c.Bounds.Max.X > r.Width {
				t.Fatalf("unusable exception control: %+v", c)
			}
			actions = append(actions, c.Name)
		}
	}
	if strings.Join(actions, ",") != "removeScriptSite-ads.example.org,removeScriptSite-docs.example.org,clearScriptSites" {
		t.Fatalf("unexpected actions: %v", actions)
	}
}
