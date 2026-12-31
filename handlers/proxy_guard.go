package handlers

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"syscall"
	"time"
)

// errMetadataBlocked is returned from the dialer when the proxy would connect
// to a cloud metadata / link-local address and PROXY_ALLOW_METADATA is not true.
var errMetadataBlocked = errors.New("proxy target is a cloud metadata or link-local address")

// Cloud metadata endpoints that aren't link-local.
var metadataAddrs = []netip.Addr{
	netip.MustParseAddr("100.100.100.200"), // Alibaba Cloud
	netip.MustParseAddr("fd00:ec2::254"),   // AWS IPv6
}

var metadataHostnames = map[string]bool{
	"metadata.google.internal": true,
	"metadata":                 true,
}

func metadataAllowed() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("PROXY_ALLOW_METADATA")), "true")
}

// isMetadataIP reports whether ip is link-local (169.254.0.0/16, fe80::/10) or a
// known cloud metadata address. RFC1918 / cluster IPs are fine.
func isMetadataIP(ip netip.Addr) bool {
	if !ip.IsValid() {
		return false
	}
	ip = ip.Unmap().WithZone("")
	if ip.IsLinkLocalUnicast() {
		return true
	}
	for _, m := range metadataAddrs {
		if ip == m {
			return true
		}
	}
	return false
}

func isMetadataHostname(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(host, "."))
	return metadataHostnames[h]
}

// checkDialAddress runs after DNS resolution, right before connect, so it sees
// the IP actually being dialled (covers DNS rebinding and redirects).
func checkDialAddress(network, address string, _ syscall.RawConn) error {
	if metadataAllowed() {
		return nil
	}
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		host = address
	}
	if ip, err := netip.ParseAddr(host); err == nil && isMetadataIP(ip) {
		return errMetadataBlocked
	}
	return nil
}

func proxyDialContext(ctx context.Context, network, address string) (net.Conn, error) {
	// hostname check before resolving; the resolved IP is checked in Control
	if !metadataAllowed() {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			host = address
		}
		if isMetadataHostname(host) {
			return nil, errMetadataBlocked
		}
	}
	d := &net.Dialer{
		Timeout:   30 * time.Second,
		KeepAlive: 30 * time.Second,
		Control:   checkDialAddress,
	}
	return d.DialContext(ctx, network, address)
}

// newProxyTransport clones the default transport and swaps in the guarded dialer.
func newProxyTransport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.DialContext = proxyDialContext
	// don't let an env proxy do the fetch for us and skip the dial check
	t.Proxy = nil
	return t
}
