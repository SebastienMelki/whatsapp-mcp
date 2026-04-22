package webhook

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"
)

// ipResolver resolves a hostname to a set of IPs. Tests inject a stub by
// passing a function value to newSafeHTTPClient — there is NO package-level
// resolver variable. This keeps tests -race safe and avoids t.Cleanup
// ordering hazards.
type ipResolver func(ctx context.Context, host string) ([]net.IP, error)

// blockedMetadataIPs enumerates cloud-provider metadata endpoints that are
// not covered by link-local/RFC1918/CGNAT heuristics.
var blockedMetadataIPs = []net.IP{
	net.ParseIP("169.254.169.254"), // AWS/GCP/Azure/OpenStack IMDS v4
	net.ParseIP("fd00:ec2::254"),   // AWS IMDS v6
}

// isBlockedIP returns true if the given IP falls into any category the
// webhook delivery layer must refuse to dial:
//
//   - loopback (127.0.0.0/8, ::1)
//   - RFC1918 private ranges + IPv6 ULA (fc00::/7)
//   - link-local (169.254.0.0/16 v4, fe80::/10 v6)
//   - unspecified (0.0.0.0, ::)
//   - CGNAT 100.64.0.0/10
//   - cloud metadata endpoints (see blockedMetadataIPs)
func isBlockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() {
		return true
	}
	if ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
		return true
	}
	// CGNAT 100.64.0.0/10 — not covered by IsPrivate.
	if ip4 := ip.To4(); ip4 != nil {
		if ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
			return true
		}
	}
	for _, meta := range blockedMetadataIPs {
		if meta != nil && ip.Equal(meta) {
			return true
		}
	}
	return false
}

// newSafeHTTPClient returns an *http.Client whose Transport.DialContext
// resolves the target hostname ONCE, validates every returned IP against
// isBlockedIP, and then dials the validated IP directly. This defeats DNS
// rebinding: the attacker cannot flip a validated hostname to an internal
// IP between validation and dial because validation and dial operate on
// the same resolved address set.
//
// TLS SNI + certificate validation continue to work because we do NOT
// mutate req.URL.Host — the transport receives the original host for TLS
// while the dialer connects to the validated IP (Pitfall 3 compliance).
//
// resolver is injected to make tests deterministic without touching
// package state. Passing nil uses net.DefaultResolver.LookupIP.
//
// When allowPrivate is true, the blocklist is bypassed entirely — intended
// for local development only. NewWebhookManager logs a WARN at startup when
// the escape hatch is enabled.
func newSafeHTTPClient(timeout time.Duration, allowPrivate bool, resolver ipResolver) *http.Client {
	if resolver == nil {
		resolver = func(ctx context.Context, host string) ([]net.IP, error) {
			return net.DefaultResolver.LookupIP(ctx, "ip", host)
		}
	}

	dialer := &net.Dialer{
		Timeout:   timeout,
		KeepAlive: 30 * time.Second,
	}

	dialContext := func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, fmt.Errorf("invalid dial address %q: %w", addr, err)
		}

		// If the host is already an IP literal, skip resolution (but still
		// validate).
		var ips []net.IP
		if literal := net.ParseIP(host); literal != nil {
			ips = []net.IP{literal}
		} else {
			resolved, rerr := resolver(ctx, host)
			if rerr != nil {
				return nil, fmt.Errorf("resolve %s: %w", host, rerr)
			}
			ips = resolved
		}

		if len(ips) == 0 {
			return nil, fmt.Errorf("no IPs resolved for host %s", host)
		}

		if !allowPrivate {
			for _, ip := range ips {
				if isBlockedIP(ip) {
					return nil, fmt.Errorf("refusing to dial blocked address %s (resolved from %s)", ip.String(), host)
				}
			}
		}

		// Dial each resolved IP in order until one succeeds.
		var dialErrs []error
		for _, ip := range ips {
			ipAddr := net.JoinHostPort(ip.String(), port)
			conn, derr := dialer.DialContext(ctx, network, ipAddr)
			if derr == nil {
				return conn, nil
			}
			dialErrs = append(dialErrs, fmt.Errorf("%s: %w", ipAddr, derr))
		}
		return nil, fmt.Errorf("all resolved IPs for %s failed to dial: %w", host, errors.Join(dialErrs...))
	}

	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			DialContext:         dialContext,
			MaxIdleConns:        100,
			MaxIdleConnsPerHost: 10,
			IdleConnTimeout:     90 * time.Second,
		},
	}
}
