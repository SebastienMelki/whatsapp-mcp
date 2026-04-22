package webhook

import (
	"context"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestIsBlockedIP covers every bullet in the 04-05 plan: loopback, RFC1918,
// link-local (v4+v6), unspecified, CGNAT (100.64/10), cloud metadata
// (169.254.169.254, fd00:ec2::254), and public-IP negatives. No network I/O.
func TestIsBlockedIP(t *testing.T) {
	tests := []struct {
		name string
		ip   string
		want bool
	}{
		// loopback
		{"ipv4 loopback 127.0.0.1", "127.0.0.1", true},
		{"ipv4 loopback 127.5.5.5", "127.5.5.5", true},
		{"ipv6 loopback ::1", "::1", true},
		// RFC1918
		{"rfc1918 10.0.0.1", "10.0.0.1", true},
		{"rfc1918 172.16.0.1", "172.16.0.1", true},
		{"rfc1918 192.168.1.1", "192.168.1.1", true},
		// IPv6 ULA (IsPrivate)
		{"ipv6 ula fc00::1", "fc00::1", true},
		// link-local
		{"ipv4 link-local 169.254.1.1", "169.254.1.1", true},
		{"ipv6 link-local fe80::1", "fe80::1", true},
		// unspecified
		{"ipv4 unspecified 0.0.0.0", "0.0.0.0", true},
		{"ipv6 unspecified ::", "::", true},
		// CGNAT 100.64.0.0/10
		{"cgnat low 100.64.0.1", "100.64.0.1", true},
		{"cgnat high 100.127.255.254", "100.127.255.254", true},
		{"cgnat mid 100.100.1.1", "100.100.1.1", true},
		{"below cgnat 100.63.255.255 public", "100.63.255.255", false},
		{"above cgnat 100.128.0.1 public", "100.128.0.1", false},
		// cloud metadata
		{"aws/gcp metadata v4", "169.254.169.254", true},
		{"aws metadata v6", "fd00:ec2::254", true},
		// public negatives
		{"public 8.8.8.8", "8.8.8.8", false},
		{"public 1.1.1.1", "1.1.1.1", false},
		{"public v6 google dns", "2001:4860:4860::8888", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ip := net.ParseIP(tc.ip)
			require.NotNil(t, ip, "ParseIP(%q) returned nil", tc.ip)
			got := isBlockedIP(ip)
			assert.Equal(t, tc.want, got)
		})
	}
}

// TestNewSafeHTTPClient_BlocksRebinding proves DNS rebinding is defeated at
// the transport: even if a resolver returns a mix of public + private IPs,
// the dial must refuse.
func TestNewSafeHTTPClient_BlocksRebinding(t *testing.T) {
	// Stub resolver returns a private IP (as a rebound attacker would).
	resolver := func(ctx context.Context, host string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("10.0.0.1")}, nil
	}
	client := newSafeHTTPClient(2*time.Second, false, resolver)

	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://evil.example.com/", nil)
	require.NoError(t, err)

	resp, err := client.Do(req)
	if resp != nil {
		_ = resp.Body.Close()
	}
	require.Error(t, err)
	assert.Contains(t, err.Error(), "refusing to dial",
		"expected refusing-to-dial error, got: %v", err)
	assert.Contains(t, err.Error(), "10.0.0.1")
}

// TestNewSafeHTTPClient_BlocksRebinding_MixedIPs — any blocked IP in the
// resolved set blocks the dial (resolve-once-dial-IP defeats rebinding).
func TestNewSafeHTTPClient_BlocksRebinding_MixedIPs(t *testing.T) {
	resolver := func(ctx context.Context, host string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("8.8.8.8"), net.ParseIP("127.0.0.1")}, nil
	}
	client := newSafeHTTPClient(2*time.Second, false, resolver)

	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://evil.example.com/", nil)
	require.NoError(t, err)

	resp, err := client.Do(req)
	if resp != nil {
		_ = resp.Body.Close()
	}
	require.Error(t, err)
	assert.Contains(t, err.Error(), "refusing to dial")
}

// TestNewSafeHTTPClient_AllowPrivate — escape hatch: with allowPrivate=true,
// DialContext does NOT emit the refusing-to-dial error (the dial may still
// fail with connection-refused, but not from the blocklist).
func TestNewSafeHTTPClient_AllowPrivate(t *testing.T) {
	resolver := func(ctx context.Context, host string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("127.0.0.1")}, nil
	}
	client := newSafeHTTPClient(500*time.Millisecond, true, resolver)

	// Use a closed port on loopback so dial fails quickly.
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://private.example.com:1/", nil)
	require.NoError(t, err)

	resp, err := client.Do(req)
	if resp != nil {
		_ = resp.Body.Close()
	}
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "refusing to dial",
		"allowPrivate=true must bypass the blocklist; got: %v", err)
}

// TestNewSafeHTTPClient_MetadataIP — cloud metadata endpoint is rejected.
func TestNewSafeHTTPClient_MetadataIP(t *testing.T) {
	resolver := func(ctx context.Context, host string) ([]net.IP, error) {
		return []net.IP{net.ParseIP("169.254.169.254")}, nil
	}
	client := newSafeHTTPClient(2*time.Second, false, resolver)

	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://metadata.example.com/", nil)
	require.NoError(t, err)

	resp, err := client.Do(req)
	if resp != nil {
		_ = resp.Body.Close()
	}
	require.Error(t, err)
	assert.Contains(t, err.Error(), "refusing to dial")
	assert.Contains(t, err.Error(), "169.254.169.254")
}

// TestNewSafeHTTPClient_NilResolver_UsesDefault — nil resolver wires in the
// default net.DefaultResolver.LookupIP path. Smoke test: construction succeeds
// and the client has a Transport. We dial against loopback which, with
// allowPrivate=false, must fail with refusing-to-dial (proves the default
// resolver is wired and the DialContext runs).
func TestNewSafeHTTPClient_NilResolver_UsesDefault(t *testing.T) {
	client := newSafeHTTPClient(1*time.Second, false, nil)
	require.NotNil(t, client)
	require.NotNil(t, client.Transport)

	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://127.0.0.1:1/", nil)
	require.NoError(t, err)

	resp, err := client.Do(req)
	if resp != nil {
		_ = resp.Body.Close()
	}
	require.Error(t, err)
	// Default resolver will resolve 127.0.0.1 → [127.0.0.1] which is loopback
	// and thus blocked. This is exactly the behavior we want to prove.
	assert.True(t,
		strings.Contains(err.Error(), "refusing to dial"),
		"expected refusing-to-dial via default resolver, got: %v", err)
}
