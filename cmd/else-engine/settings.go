package main

import (
	"bytes"
	_ "embed"
	"fmt"
	"html/template"
	"slices"
	"strings"
	"sync"

	"github.com/elsebrowser/else/internal/browser/reader"
	"github.com/elsebrowser/else/internal/lib/content"
	"github.com/elsebrowser/else/internal/lib/ipc"
	"github.com/elsebrowser/else/internal/lib/policy"
	"github.com/elsebrowser/else/internal/lib/weburl"
)

//go:embed sidebar.css
var sidebarCSS string

func sidebarStyles(page string) string {
	return builtinStyles(strings.Replace(page, "<style>", "<style>"+sidebarCSS, 1))
}

//go:embed settings.html
var settingsHTML string

var settingsTemplate = sync.OnceValue(func() *template.Template {
	return template.Must(template.New("settings").Funcs(template.FuncMap{"downloadSize": downloadSize}).Parse(sidebarStyles(settingsHTML)))
})

func downloadSize(n int64) string {
	if n < 1000 {
		return fmt.Sprintf("%d B", n)
	}
	size := float64(n) / 1000
	for _, unit := range []string{"KB", "MB", "GB", "TB"} {
		if size < 1000 || unit == "TB" {
			return fmt.Sprintf("%.1f %s", size, unit)
		}
		size /= 1000
	}
	return ""
}

func settingsPage(r *request) ([]byte, error) {
	state := ipc.Settings{RememberHistory: true}
	if r.Settings != nil {
		state = *r.Settings
	}
	if state.Cookies != nil {
		state.Section = "cookies"
	} else if state.Section == "" {
		state.Section = "general"
	}
	if state.StyleMode == "" {
		state.StyleMode = "all"
	}
	if state.StyleCSS == nil {
		state.StyleCSS = new(string)
		if state.StyleMode == "markdown" {
			state.StyleCSS = new(reader.DefaultCSS())
		}
	}
	rules := policy.AdditionalRules()
	if state.DenyRules != nil {
		rules = strings.Join(state.DenyRules, "\n")
	}
	var page bytes.Buffer
	err := settingsTemplate().Execute(&page, struct {
		ipc.Settings
		SavedSite        bool
		CookieOptOut     bool
		AllowJavaScript  bool
		TrustedFontsOnly bool
		content.ScriptRestrictions
		Blocking          bool
		CrossSiteBlocking bool
		Hosts             string
		Rules             string
	}{state, slices.Contains(state.StyleSites, state.StyleSite), r.CookieOptOut, !r.DisableJavaScript, r.TrustedFontsOnly, r.ScriptRestrictions, !r.DisableDomainBlocking, !r.DisableCrossSiteBlocking, strings.Join(weburl.ChallengeHosts(state.ChallengeHosts).Effective(), "\n"), rules})
	return page.Bytes(), err
}
