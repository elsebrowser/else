package client

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// LocalDestination identifies explicit local addresses before a request can
// hit a cache or reuse a connection. Ordinary names use a public-only dialer.
func LocalDestination(u *url.URL) bool {
	host := u.Hostname()
	ip, err := netip.ParseAddr(host)
	return strings.EqualFold(host, "localhost") || err == nil && !public(ip)
}

var nonPublic = []netip.Prefix{
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
	// Reserved for use inside a network: protocol assignments, benchmarks
	// between networks, the old site-local addresses and the old way of
	// writing an IPv4 address in IPv6.
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("fec0::/10"),
	netip.MustParsePrefix("::/96"),
}

func public(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}
	for _, prefix := range nonPublic {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}

// otherPorts are those of services that are not the web, such as mail. A
// page could otherwise have the browser speak to one for it. The list is the
// one that browsers share.
var otherPorts = []int{
	0, 1, 7, 9, 11, 13, 15, 17, 19, 20, 21, 22, 23, 25, 37, 42, 43, 53, 69, 77, 79, 87, 95, 101, 102, 103, 104, 109, 110,
	111, 113, 115, 117, 119, 123, 135, 137, 139, 143, 161, 179, 389, 427, 465, 512, 513, 514, 515, 526, 530, 531, 532,
	540, 548, 554, 556, 563, 587, 601, 636, 989, 990, 993, 995, 1719, 1720, 1723, 2049, 3659, 4045, 4190, 5060, 5061,
	6000, 6566, 6665, 6666, 6667, 6668, 6669, 6679, 6697, 10080,
}

// Apply the same authority checks to initial requests and every redirect,
// before consulting a cache or selecting a transport.
func destinationError(u *url.URL) string {
	if u == nil || u.Hostname() == "" || u.Opaque != "" {
		return "invalid destination"
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil {
			return "invalid destination port"
		}
		if slices.Contains(otherPorts, int(n)) {
			return "port is for another service"
		}
	}
	return ""
}

type dialFunc func(context.Context, string, string) (net.Conn, error)
type lookupFunc func(context.Context, string, string) ([]netip.Addr, error)

func publicDial(dial dialFunc, lookup lookupFunc) dialFunc {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		ctx, cancel := context.WithTimeout(ctx, ConnectTimeout)
		defer cancel()
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		ips, err := lookup(ctx, "ip", host)
		if err != nil {
			return nil, err
		}
		// Dial the checked literal so a second lookup cannot change the target.
		for _, ip := range ips {
			if public(ip) {
				conn, err := dial(ctx, network, net.JoinHostPort(ip.String(), port))
				if err == nil {
					return conn, nil
				}
			}
		}
		return nil, requestPolicy("no reachable public address")
	}
}

// Never reuse the connection pool for explicitly addressed local services
// when a navigation or redirect requires public addresses.
type navigationTransport struct {
	local    http.RoundTripper
	external func() *http.Transport
	timer    *pageTimer
}

func (t navigationTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if LocalDestination(r.URL) {
		return t.timer.unzip(t.local, r)
	}
	return t.timer.unzip(t.external(), r)
}
