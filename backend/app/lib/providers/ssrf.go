package providers

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
)

var blockedPrefixes = mustPrefixes(
	"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16",
	"172.16.0.0/12", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "192.168.0.0/16",
	"198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/4", "240.0.0.0/4",
	"::/128", "::1/128", "64:ff9b:1::/48", "100::/64", "2001:db8::/32", "fc00::/7", "fe80::/10", "ff00::/8",
)

func mustPrefixes(s ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(s))
	for i, v := range s {
		out[i] = netip.MustParsePrefix(v)
	}
	return out
}

// isBlockedIP reports whether an address must never be contacted: loopback,
// private, link-local (cloud metadata), CGNAT, multicast, reserved, and IPv6
// forms that embed such IPv4 addresses (mapped, NAT64, 6to4, Teredo-like).
func isBlockedIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || ip.IsUnspecified() || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsInterfaceLocalMulticast() {
		return true
	}
	for _, p := range blockedPrefixes {
		if p.Contains(ip) {
			return true
		}
	}
	if ip.Is6() {
		b := ip.As16()
		// NAT64 64:ff9b::/96 and 6to4 2002::/16 embed an IPv4 address.
		if netip.MustParsePrefix("64:ff9b::/96").Contains(ip) {
			return isBlockedIP(netip.AddrFrom4([4]byte{b[12], b[13], b[14], b[15]}))
		}
		if b[0] == 0x20 && b[1] == 0x02 {
			return isBlockedIP(netip.AddrFrom4([4]byte{b[2], b[3], b[4], b[5]}))
		}
	}
	return false
}

// looksNumericHost detects decimal/octal/hex/short IPv4 spellings such as
// 2130706433, 0177.0.0.1, 0x7f.1 that resolvers may expand to an IP.
func looksNumericHost(h string) bool {
	if h == "" {
		return false
	}
	for _, part := range strings.Split(h, ".") {
		if part == "" {
			return false
		}
		p := strings.ToLower(part)
		if strings.HasPrefix(p, "0x") {
			p = p[2:]
			if p == "" {
				return true
			}
			for _, c := range p {
				if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
					return false
				}
			}
			continue
		}
		for _, c := range p {
			if c < '0' || c > '9' {
				return false
			}
		}
	}
	return true
}

// hostAllow is an exact/suffix host allowlist ("*.example.com" matches subdomains).
type hostAllow struct{ exact, suffix []string }

func newHostAllow(hosts ...string) hostAllow {
	var h hostAllow
	for _, s := range hosts {
		s = strings.ToLower(strings.TrimSpace(s))
		if s == "" {
			continue
		}
		if strings.HasPrefix(s, "*.") {
			h.suffix = append(h.suffix, s[1:])
		} else {
			h.exact = append(h.exact, s)
		}
	}
	return h
}

func (h hostAllow) allows(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	for _, e := range h.exact {
		if host == e {
			return true
		}
	}
	for _, s := range h.suffix {
		if strings.HasSuffix(host, s) && len(host) > len(s) {
			return true
		}
	}
	return false
}

// validateURL enforces https, no userinfo, allowlisted host, and rejects IP
// literals in blocked ranges and numeric host spellings.
func validateURL(u *url.URL, allow hostAllow, allowPrivate bool) error {
	if u.Scheme != "https" {
		return newErr(ErrBlocked, "", "egress", "only https is allowed")
	}
	if u.User != nil {
		return newErr(ErrBlocked, "", "egress", "userinfo in url is not allowed")
	}
	host := u.Hostname()
	if host == "" {
		return newErr(ErrBlocked, "", "egress", "empty host")
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if !allowPrivate && isBlockedIP(ip) {
			return newErr(ErrBlocked, "", "egress", "destination address is not allowed")
		}
	} else if looksNumericHost(host) && !allowPrivate {
		return newErr(ErrBlocked, "", "egress", "numeric host forms are not allowed")
	}
	if !allow.allows(host) {
		return newErr(ErrBlocked, "", "egress", "host not in allowlist: "+host)
	}
	return nil
}

// ssrfDialer resolves a host once, rejects the connection if any resolved
// address is blocked, then dials the vetted IP literal directly. Resolving and
// connecting with the same answer defeats DNS rebinding.
type ssrfDialer struct {
	lookup       func(ctx context.Context, host string) ([]netip.Addr, error)
	dial         func(ctx context.Context, network, addr string) (net.Conn, error)
	allowPrivate bool
}

func newSSRFDialer(allowPrivate bool) *ssrfDialer {
	nd := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	if !allowPrivate {
		// Defence in depth: re-check the concrete peer address at connect time.
		nd.Control = func(_, address string, _ syscall.RawConn) error {
			ap, err := netip.ParseAddrPort(address)
			if err != nil {
				return errors.New("egress: bad address")
			}
			if isBlockedIP(ap.Addr()) {
				return errors.New("egress: blocked address")
			}
			return nil
		}
	}
	return &ssrfDialer{
		allowPrivate: allowPrivate,
		dial:         nd.DialContext,
		lookup: func(ctx context.Context, host string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		},
	}
}

func (d *ssrfDialer) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, newErr(ErrBlocked, "", "egress", "bad address")
	}
	var ips []netip.Addr
	if ip, perr := netip.ParseAddr(host); perr == nil {
		ips = []netip.Addr{ip}
	} else {
		if looksNumericHost(host) && !d.allowPrivate {
			return nil, newErr(ErrBlocked, "", "egress", "numeric host forms are not allowed")
		}
		ips, err = d.lookup(ctx, host)
		if err != nil {
			return nil, fmt.Errorf("dns lookup failed: %w", err)
		}
	}
	if len(ips) == 0 {
		return nil, errors.New("dns lookup returned no addresses")
	}
	if !d.allowPrivate {
		for _, ip := range ips {
			if isBlockedIP(ip) {
				return nil, newErr(ErrBlocked, "", "egress", "destination resolves to a blocked address")
			}
		}
	}
	var last error
	for _, ip := range ips {
		c, derr := d.dial(ctx, network, net.JoinHostPort(ip.String(), port))
		if derr == nil {
			return c, nil
		}
		last = derr
	}
	return nil, last
}

func newTransport(d *ssrfDialer, tlsCfg *tls.Config) *http.Transport {
	if tlsCfg == nil {
		tlsCfg = &tls.Config{MinVersion: tls.VersionTLS12}
	} else {
		tlsCfg = tlsCfg.Clone()
		if tlsCfg.MinVersion == 0 {
			tlsCfg.MinVersion = tls.VersionTLS12
		}
	}
	return &http.Transport{
		Proxy:                  nil, // never honour ambient proxy env: egress is allowlisted
		DialContext:            d.DialContext,
		TLSClientConfig:        tlsCfg,
		ForceAttemptHTTP2:      true,
		MaxIdleConns:           20,
		MaxIdleConnsPerHost:    4,
		IdleConnTimeout:        60 * time.Second,
		TLSHandshakeTimeout:    10 * time.Second,
		ResponseHeaderTimeout:  30 * time.Second,
		MaxResponseHeaderBytes: 64 << 10,
	}
}

// sameHostRedirect only follows redirects that stay on the original host over https.
func sameHostRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 3 {
		return newErr(ErrBlocked, "", "egress", "too many redirects")
	}
	first := via[0].URL
	if req.URL.Scheme != "https" || !strings.EqualFold(req.URL.Host, first.Host) {
		return newErr(ErrBlocked, "", "egress", "redirect to another host blocked")
	}
	return nil
}
