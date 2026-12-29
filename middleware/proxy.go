package middleware

import (
	"net/http"
	"net/netip"
	"slices"
	"strings"

	log "github.com/OppressionBreedsResistance/gophish-ng/logger"
)

// Loopback are the addresses of proxies on the same computer.
var Loopback = []string{"127.0.0.0/8", "::1"}

// Cloudflare are the addresses its proxies connect from, as listed on
// https://www.cloudflare.com/ips/
var Cloudflare = []string{
	"173.245.48.0/20", "103.21.244.0/22", "103.22.200.0/22", "103.31.4.0/22",
	"141.101.64.0/18", "108.162.192.0/18", "190.93.240.0/20", "188.114.96.0/20",
	"197.234.240.0/22", "198.41.128.0/17", "162.158.0.0/15", "104.16.0.0/13",
	"104.24.0.0/14", "172.64.0.0/13", "131.0.72.0/22",
	"2400:cb00::/32", "2606:4700::/32", "2803:f800::/32", "2405:b500::/32",
	"2405:8100::/32", "2a06:98c0::/29", "2c0f:f248::/32",
}

// Proxies are the addresses whose X-Forwarded-For, X-Real-IP and
// X-Forwarded-Host headers are believed. Anybody can send these headers.
type Proxies []netip.Prefix

// TrustedProxies joins lists of addresses and networks such as 10.0.0.0/8.
func TrustedProxies(lists ...[]string) Proxies {
	trusted := Proxies{}
	for _, entry := range slices.Concat(lists...) {
		network, err := netip.ParsePrefix(entry)
		if err != nil {
			address := parseAddress(entry)
			if !address.IsValid() {
				log.Errorf("ignoring trusted_proxies entry: %q is not an address or network", entry)
				continue
			}
			network = netip.PrefixFrom(address, address.BitLen())
		}
		trusted = append(trusted, network)
	}
	return trusted
}

func (p Proxies) contain(address netip.Addr) bool {
	return slices.ContainsFunc(p, func(network netip.Prefix) bool { return network.Contains(address) })
}

// parseAddress reads an IP address with or without a port. The result is not
// valid if it isn't one.
func parseAddress(s string) netip.Addr {
	s = strings.TrimSpace(s)
	address, err := netip.ParseAddr(s)
	if err != nil {
		withPort, _ := netip.ParseAddrPort(s)
		address = withPort.Addr()
	}
	return address.Unmap().WithZone("")
}

// Handler makes requests that came through a trusted proxy look like the ones
// the visitor sent: with their address and the host name they used.
func (p Proxies) Handler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		peer := parseAddress(r.RemoteAddr)
		if p.contain(peer) {
			if visitor := p.visitor(r, peer); visitor != peer {
				r.RemoteAddr = visitor.String()
			}
			if host := r.Header.Get("X-Forwarded-Host"); host != "" {
				r.Host = host
			}
		}
		next.ServeHTTP(w, r)
	})
}

// visitor follows the proxies back from the nearest one. Each adds the address
// it was contacted from to the end of X-Forwarded-For, so everything before the
// first address that isn't a trusted proxy may be made up.
func (p Proxies) visitor(r *http.Request, peer netip.Addr) netip.Addr {
	headers := r.Header.Values("X-Forwarded-For")
	if len(headers) == 0 {
		headers = r.Header.Values("X-Real-IP")
	}
	visitor := peer
	hops := strings.Split(strings.Join(headers, ","), ",")
	for _, hop := range slices.Backward(hops) {
		address := parseAddress(hop)
		if !address.IsValid() || !p.contain(visitor) {
			break
		}
		visitor = address
	}
	return visitor
}
