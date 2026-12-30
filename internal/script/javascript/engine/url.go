package engine

import (
	"context"
	_ "embed"
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	"github.com/hajimehoshi/ekuma"
	"golang.org/x/net/idna"
)

//go:embed url.js
var urlAPI string

var defaultPorts = map[string]uint64{"https": 443, "http": 80, "wss": 443, "ws": 80, "ftp": 21}

var formEscape = strings.NewReplacer("%2A", "*", "~", "%7E")
var stripURLWhitespace = strings.NewReplacer("\n", "", "\r", "", "\t", "")

func installURLs(ctx context.Context, vm *ekuma.Realm) error {
	parse := vm.FuncOf("parseURL", func(_ context.Context, _ ekuma.Value, a []ekuma.Value) (any, error) {
		var base *url.URL
		if len(a) > 1 {
			base = parseWebURL(a[1].String(), nil)
			if base == nil {
				return nil, nil
			}
		}
		raw := a[0].String()
		u := parseWebURL(raw, base)
		if u == nil {
			return nil, nil
		}
		parts := location(u)
		if u.Opaque != "" {
			parts["pathname"] = u.Opaque
		}
		if _, special := defaultPorts[u.Scheme]; !special {
			parts["origin"] = "null"
		}
		if strings.HasPrefix(u.Host, "[") {
			parts["hostname"] = "[" + u.Hostname() + "]"
		}
		parts["username"], parts["password"], _ = strings.Cut(u.User.String(), ":")
		if u.ForceQuery {
			parts["search"] = "?"
		}
		if strings.Contains(raw, "#") && u.Fragment == "" {
			parts["href"] += "#"
			parts["hash"] = "#"
		}
		result := make(map[string]any, len(parts))
		for k, v := range parts {
			result[k] = v
		}
		return result, nil
	})
	form := vm.FuncOf("formString", func(_ context.Context, _ ekuma.Value, a []ekuma.Value) (any, error) {
		s := a[0].String()
		if a[1].Bool() {
			return formEscape.Replace(url.QueryEscape(s)), nil
		}
		// Form decoding tolerates malformed percent escapes.
		var b strings.Builder
		for i := 0; i < len(s); i++ {
			switch s[i] {
			case '+':
				b.WriteByte(' ')
			case '%':
				if i+2 < len(s) {
					if v, err := strconv.ParseUint(s[i+1:i+3], 16, 8); err == nil {
						b.WriteByte(byte(v))
						i += 2
						continue
					}
				}
				b.WriteByte('%')
			default:
				b.WriteByte(s[i])
			}
		}
		text, _, _ := decodeUTF8([]byte(b.String()), false, false)
		return text, nil
	})
	if err := vm.Global().Set(ctx, "parseURL", parse); err != nil {
		return err
	}
	if err := vm.Global().Set(ctx, "formString", form); err != nil {
		return err
	}
	return builtin(ctx, vm, "url.js", urlAPI)
}

// Parsing for script-visible URL objects only. Browser request policy still
// resolves and checks each resource separately in the host.
func parseWebURL(raw string, base *url.URL) *url.URL {
	raw = strings.TrimFunc(raw, func(r rune) bool { return r <= 32 })
	raw = stripURLWhitespace.Replace(raw)
	ref, err := url.Parse(raw)
	if err != nil {
		return nil
	}
	if base != nil && !ref.IsAbs() {
		if base.Opaque != "" && !strings.HasPrefix(raw, "#") {
			return nil
		}
		ref = base.ResolveReference(ref)
	}
	if !ref.IsAbs() {
		return nil
	}
	defaultPort, special := defaultPorts[ref.Scheme]
	if special && ref.Hostname() == "" {
		return nil
	}
	if ref.Host != "" {
		host := ref.Hostname()
		if strings.HasPrefix(ref.Host, "[") {
			addr, err := netip.ParseAddr(host)
			if err != nil || !addr.Is6() || addr.Zone() != "" {
				return nil
			}
			host = "[" + addr.String() + "]"
		} else {
			host, err = idna.Lookup.ToASCII(host)
			if err != nil || host == "" {
				return nil
			}
		}
		port := ref.Port()
		if port != "" {
			n, err := strconv.ParseUint(port, 10, 16)
			if err != nil {
				return nil
			}
			if !special || n != defaultPort {
				host += ":" + strconv.FormatUint(n, 10)
			}
		}
		ref.Host = host
		if special && ref.Path == "" {
			ref.Path = "/"
		}
		// ResolveReference normalises literal dot segments in absolute URLs too.
		if strings.Contains(ref.EscapedPath(), "%") {
			segments := strings.Split(ref.EscapedPath(), "/")
			for i, segment := range segments {
				switch strings.ToLower(segment) {
				case "%2e":
					segments[i] = "."
				case "%2e.", ".%2e", "%2e%2e":
					segments[i] = ".."
				}
			}
			ref.RawPath = strings.Join(segments, "/")
		}
		ref = (&url.URL{}).ResolveReference(ref)
	}
	if strings.HasSuffix(ref.Opaque, " ") {
		ref.Opaque = strings.TrimSuffix(ref.Opaque, " ") + "%20"
	}
	var query strings.Builder
	const hex = "0123456789ABCDEF"
	for i := 0; i < len(ref.RawQuery); i++ {
		c := ref.RawQuery[i]
		if c <= 32 || c >= 127 || strings.IndexByte("\"<>", c) >= 0 || special && c == '\'' {
			query.WriteByte('%')
			query.WriteByte(hex[c>>4])
			query.WriteByte(hex[c&15])
		} else {
			query.WriteByte(c)
		}
	}
	ref.RawQuery = query.String()
	return ref
}
