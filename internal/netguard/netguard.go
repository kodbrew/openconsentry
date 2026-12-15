// Package netguard keeps outbound calls to third-party services away from
// internal addresses.
//
// A provider base URL is checked once at startup (CheckURL) and every direct
// connection to that provider is checked again when it is dialled (Dialer), so
// a later DNS change cannot point the URL inside the network. Connections to
// an HTTPS_PROXY are not checked: such a proxy often lives on a private
// address, and it makes the onward connection itself.
package netguard

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
)

var (
	cgnat     = netip.MustParsePrefix("100.64.0.0/10")
	thisNet   = netip.MustParsePrefix("0.0.0.0/8")
	benchmark = netip.MustParsePrefix("198.18.0.0/15")
)

// IsInternal reports whether a is loopback, private, link-local, unspecified,
// multicast or otherwise not a public unicast address.
func IsInternal(a netip.Addr) bool {
	a = a.Unmap()
	return !a.IsValid() || a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() ||
		a.IsInterfaceLocalMulticast() || a.IsMulticast() || a.IsUnspecified() ||
		cgnat.Contains(a) || thisNet.Contains(a) || benchmark.Contains(a)
}

// Resolve looks up a host name. Tests replace it.
var Resolve = func(ctx context.Context, host string) ([]netip.Addr, error) {
	return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
}

// CheckURL requires an https URL whose host is not internal. A literal IP is
// checked directly; a name is resolved once and refused if any address is
// internal. When the name cannot be resolved here (for example when all
// traffic leaves through a proxy that does its own resolution) the URL is
// accepted: direct connections are checked again when they are dialled.
func CheckURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return errors.New("must be an absolute URL")
	}
	if u.Scheme != "https" {
		return errors.New("must use https")
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("must not contain credentials, a query or a fragment")
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return errors.New("must not point to this machine")
	}
	if a, err := netip.ParseAddr(host); err == nil {
		if IsInternal(a) {
			return errors.New("must not point to an internal address")
		}
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	addrs, err := Resolve(ctx, host)
	if err != nil {
		return nil
	}
	for _, a := range addrs {
		if IsInternal(a) {
			return fmt.Errorf("must not resolve to an internal address (%s does)", host)
		}
	}
	return nil
}

// ErrInternal is returned when a dial to a provider reaches an internal address.
var ErrInternal = errors.New("connection to an internal address refused")

// Dialer returns a DialContext function. Dials to any address in guarded
// (host:port, as the transport passes it) are refused when the resolved IP is
// internal; every other dial, such as the one to the configured proxy, goes
// through unchecked.
func Dialer(guarded []string) func(ctx context.Context, network, addr string) (net.Conn, error) {
	set := map[string]bool{}
	for _, g := range guarded {
		set[strings.ToLower(g)] = true
	}
	plain := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
	checked := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) error {
			ap, err := netip.ParseAddrPort(address)
			if err != nil || IsInternal(ap.Addr()) {
				return ErrInternal
			}
			return nil
		}}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		if set[strings.ToLower(addr)] {
			return checked.DialContext(ctx, network, addr)
		}
		return plain.DialContext(ctx, network, addr)
	}
}

// HostPort returns the host:port a transport dials for a base URL.
func HostPort(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	port := u.Port()
	if port == "" {
		port = "443"
		if u.Scheme == "http" {
			port = "80"
		}
	}
	return net.JoinHostPort(u.Hostname(), port)
}
