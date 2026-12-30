package cache

import (
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Policy reports freshness, whether cookie variants can share the response,
// and whether to keep it. Stale responses need a validator.
func Policy(h http.Header, now time.Time) (until time.Time, shared, cacheable bool) {
	if len(h.Values("Content-Range")) > 0 {
		return time.Time{}, false, false
	}
	private, public := false, false
	for _, field := range strings.Split(strings.ToLower(strings.Join(h.Values("Vary"), ",")), ",") {
		switch strings.TrimSpace(field) {
		case "", "accept", "accept-encoding", "origin", "access-control-request-headers", "access-control-request-method":
		case "cookie":
			private = true
		default:
			return time.Time{}, false, false
		}
	}
	var maxAge string
	validate := false
	for _, part := range strings.Split(strings.Join(h.Values("Cache-Control"), ","), ",") {
		// Reject ambiguous quoted lists rather than treating a comma
		// inside an extension value as a new public directive.
		if strings.Contains(part, `\`) || strings.Count(part, `"`)%2 != 0 {
			return time.Time{}, false, false
		}
		name, val, _ := strings.Cut(strings.TrimSpace(part), "=")
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "private":
			private = true
		case "public":
			public = true
		case "no-store":
			return time.Time{}, false, false
		case "no-cache":
			validate = true
		case "max-age":
			if maxAge != "" {
				return time.Time{}, false, false
			}
			maxAge = strings.Trim(strings.TrimSpace(val), "\"")
			if maxAge == "" {
				return time.Time{}, false, false
			}
		}
	}
	date, err := http.ParseTime(h.Get("Date"))
	if err != nil {
		date = now
	}
	expires, _ := http.ParseTime(h.Get("Expires"))
	lifetime := expires.Sub(date)
	if maxAge != "" {
		seconds, err := strconv.ParseUint(maxAge, 10, 32)
		if err != nil {
			return time.Time{}, false, false
		}
		lifetime = time.Duration(seconds) * time.Second
	}
	age := max(time.Duration(0), now.Sub(date))
	if value := h.Get("Age"); value != "" {
		seconds, err := strconv.ParseUint(value, 10, 32)
		if err != nil {
			return time.Time{}, false, false
		}
		age = max(age, time.Duration(seconds)*time.Second)
	}
	shared = public && !private
	if validate || lifetime <= age {
		return time.Time{}, shared, h.Get("ETag") != "" || h.Get("Last-Modified") != ""
	}
	return now.Add(lifetime - age), shared, true
}
