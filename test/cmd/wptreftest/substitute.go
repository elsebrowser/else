package main

import (
	"crypto/rand"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// hosts are the names that WPT's server answers to. The second is another
// site, for pages that need a frame or a picture from elsewhere.
var hosts = []string{"web-platform.test", "not-web-platform.test"}

// remoteOrigin is what get-host-info.sub.js calls the HTTP remote origin.
const remoteOrigin = "https://www1.web-platform.test"

var ports = map[string]string{"https][0": "443", "https][1": "8443", "http][0": "80", "http][1": "8000"}

var (
	template     = regexp.MustCompile(`\{\{[^{}]+\}\}`)
	uuidTemplate = regexp.MustCompile(`\{\{uuid\(\)\}\}`)
	hostTemplate = regexp.MustCompile(`\{\{(?:host|location\[(?:server|host)\]|domains\[(\w*)\]|hosts\[(\w*)\]\[(\w*)\])\}\}`)
	portTemplate = regexp.MustCompile(`\{\{ports\[(https?\]\[[01])\]\}\}`)
	// The engine only loads HTTPS, so what is written as HTTP is moved to it.
	addressTemplate = regexp.MustCompile(`(?:https?:)?//([\w.-]+):\{\{(?:ports\[https?\]\[([01])\]|location\[port\])\}\}`)
)

// substitute fills in what WPT's server does in a file with .sub. in its name.
// What it leaves needs the server itself.
func substitute(name, body string) string {
	// Each invocation has its own key, including multiple loads on one page.
	body = uuidTemplate.ReplaceAllStringFunc(body, func(string) string {
		var id [16]byte
		rand.Read(id[:])
		id[6] = id[6]&15 | 64
		id[8] = id[8]&63 | 128
		return fmt.Sprintf("%x-%x-%x-%x-%x", id[:4], id[4:6], id[6:8], id[8:10], id[10:])
	})
	body = hostTemplate.ReplaceAllStringFunc(body, func(s string) string {
		m := hostTemplate.FindStringSubmatch(s)
		host, sub := hosts[0], m[1]+m[3]
		if m[2] == "alt" {
			host = hosts[1]
		} else if m[2] != "" {
			return s
		}
		if sub != "" {
			host = sub + "." + host
		}
		return host
	})
	body = addressTemplate.ReplaceAllStringFunc(body, func(s string) string {
		m := addressTemplate.FindStringSubmatch(s)
		if m[2] == "1" {
			return "https://" + m[1] + ":8443"
		}
		return "https://" + m[1]
	})
	if name == "common/get-host-info.sub.js" {
		// It puts its addresses together itself.
		body = strings.ReplaceAll(body, "'http://", "'https://")
	}
	body = portTemplate.ReplaceAllStringFunc(body, func(s string) string {
		return ports[portTemplate.FindStringSubmatch(s)[1]]
	})
	return strings.NewReplacer("{{location[path]}}", "/"+name, "{{location[port]}}", "443", "{{location[scheme]}}", "https").Replace(body)
}

// served reports whether an address is one that the checkout answers for.
func served(u *url.URL) bool {
	return u != nil && u.Scheme == "https" && slices.Contains([]string{"", "443", "8443"}, u.Port()) && slices.ContainsFunc(hosts, func(host string) bool {
		return u.Hostname() == host || strings.HasSuffix(u.Hostname(), "."+host)
	})
}
