// Does:  Builds the probe transport, direct only to public addresses or through the environment's proxy, and the notices that describe it.
// Holds: Without allowPrivate every direct connection is judged on the socket address it connects to, never a lookup; only the proxy's is not.

package enrichment

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"syscall"
	"time"
)

var errNotPublic = errors.New("address not public")

// Why: An allow rule taken from the IANA IPv4 and IPv6 special-purpose address registries; every address it does not pass is refused.
var (
	nonPublicV4 = []netip.Prefix{
		netip.MustParsePrefix("0.0.0.0/8"),
		netip.MustParsePrefix("10.0.0.0/8"),
		netip.MustParsePrefix("100.64.0.0/10"),
		netip.MustParsePrefix("127.0.0.0/8"),
		netip.MustParsePrefix("169.254.0.0/16"),
		netip.MustParsePrefix("172.16.0.0/12"),
		netip.MustParsePrefix("192.0.0.0/24"),
		netip.MustParsePrefix("192.0.2.0/24"),
		netip.MustParsePrefix("192.88.99.0/24"),
		netip.MustParsePrefix("192.168.0.0/16"),
		netip.MustParsePrefix("198.18.0.0/15"),
		netip.MustParsePrefix("198.51.100.0/24"),
		netip.MustParsePrefix("203.0.113.0/24"),
		netip.MustParsePrefix("224.0.0.0/3"),
	}
	globalV6    = netip.MustParsePrefix("2000::/3")
	nonPublicV6 = []netip.Prefix{
		netip.MustParsePrefix("2001::/23"),
		netip.MustParsePrefix("2001:db8::/32"),
		netip.MustParsePrefix("2002::/16"),
		netip.MustParsePrefix("3fff::/20"),
	}
	nat64 = netip.MustParsePrefix("64:ff9b::/96")
)

func isPublic(addr netip.Addr) bool {
	addr = addr.Unmap()
	inPrefix := func(p netip.Prefix) bool { return p.Contains(addr) }
	switch {
	case addr.Is4():
		return !slices.ContainsFunc(nonPublicV4, inPrefix)
	case nat64.Contains(addr):
		// Why: The NAT64 well-known prefix carries an IPv4 address in its last 32 bits; judging that address lets an IPv6-only host probe.
		b := addr.As16()
		return isPublic(netip.AddrFrom4([4]byte(b[12:])))
	default:
		return globalV6.Contains(addr) && !slices.ContainsFunc(nonPublicV6, inPrefix)
	}
}

func refuseNonPublic(_, address string, _ syscall.RawConn) error {
	addrPort, err := netip.ParseAddrPort(address)
	if err != nil || !isPublic(addrPort.Addr()) {
		return errNotPublic
	}
	return nil
}

type proxyRouter struct {
	direct  *http.Transport
	proxied *http.Transport
}

func (r *proxyRouter) RoundTrip(req *http.Request) (*http.Response, error) {
	if proxyURL, err := http.ProxyFromEnvironment(req); err == nil && proxyURL == nil {
		return r.direct.RoundTrip(req)
	}
	return r.proxied.RoundTrip(req)
}

func newProbeTransport(allowPrivate bool) *proxyRouter {
	control := refuseNonPublic
	if allowPrivate {
		control = nil
	}
	proxied := newTransport(nil)
	proxied.Proxy = http.ProxyFromEnvironment
	return &proxyRouter{direct: newTransport(control), proxied: proxied}
}

// Why: The values of net/http's DefaultTransport; they also bound a dial and a TLS handshake, which outlive a request that timed out.
func newTransport(control func(network, address string, c syscall.RawConn) error) *http.Transport {
	dialer := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second, Control: control}
	return &http.Transport{
		DialContext:           dialer.DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          100,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}
}

func Notices(opts Options) []string {
	var notices []string
	if opts.AllowPrivate {
		notices = append(notices, "probes may reach private addresses (allow_private)")
	}
	// Why: A reserved name stands for any suspect, so only a NO_PROXY entry that matches every name keeps the proxy off probes.
	for _, scheme := range probeSchemes {
		req := &http.Request{URL: &url.URL{Scheme: scheme, Host: "probe.invalid"}}
		if proxyURL, err := http.ProxyFromEnvironment(req); err == nil && proxyURL != nil {
			notices = append(notices, "probes go through the proxy set in the environment; the address guard cannot see past it")
			if opts.Pages != nil {
				notices = append(notices, "pages read through the proxy are saved and what they hold becomes facts, alerts and exports")
			}
			return notices
		}
	}
	return notices
}
