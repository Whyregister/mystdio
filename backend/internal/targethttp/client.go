// Package targethttp applies the same outbound policy to icon downloads and service probes.
package targethttp

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

var ErrBlockedTarget = errors.New("outbound target is blocked")

var alwaysBlocked = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("255.255.255.255/32"),
	netip.MustParsePrefix("100.100.100.200/32"), // Alibaba Cloud metadata
	netip.MustParsePrefix("168.63.129.16/32"),   // Azure platform virtual IP
	netip.MustParsePrefix("fd00:ec2::254/128"),  // AWS IPv6 metadata
	netip.MustParsePrefix("fd20:ce::254/128"),   // Google Cloud IPv6 metadata
}

// ParseURL validates an HTTP destination's syntax without resolving its hostname.
func ParseURL(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || !validURL(u) {
		return nil, errors.New("expected a valid http or https URL")
	}
	return u, nil
}

func validURL(u *url.URL) bool {
	if u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.Opaque != "" {
		return false
	}
	if port := u.Port(); port != "" {
		value, err := strconv.ParseUint(port, 10, 16)
		return err == nil && value > 0
	}
	return true
}

// NewClient resolves each new connection once and only dials vetted numeric addresses.
func NewClient(timeout time.Duration) *http.Client {
	value := strings.TrimSpace(os.Getenv("ALLOW_PRIVATE_TARGETS"))
	allowPrivate, _ := strconv.ParseBool(strings.ToLower(value))
	allowPrivate = allowPrivate || value == ""
	return newClient(timeout, allowPrivate, net.DefaultResolver)
}

// NewPrivateClient permits LAN targets for an operator-configured service
// while still blocking metadata addresses and other disallowed targets.
func NewPrivateClient(timeout time.Duration) *http.Client {
	return newClient(timeout, true, net.DefaultResolver)
}

// NewPublicClient always blocks private targets, regardless of ALLOW_PRIVATE_TARGETS.
func NewPublicClient(timeout time.Duration) *http.Client {
	return newClient(timeout, false, net.DefaultResolver)
}

type resolver interface {
	LookupNetIP(context.Context, string, string) ([]netip.Addr, error)
}

func newClient(timeout time.Duration, allowPrivate bool, dns resolver) *http.Client {
	dialer := net.Dialer{Timeout: 2 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		// An HTTP proxy could resolve the hostname or make the connection outside this policy.
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			ctx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			ips, err := resolveTarget(ctx, dns, host, allowPrivate)
			if err != nil {
				return nil, err
			}
			for _, ip := range ips {
				conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.Unmap().String(), port))
				if dialErr == nil {
					return conn, nil
				}
				err = dialErr
			}
			return nil, err
		},
		ForceAttemptHTTP2:      true,
		MaxIdleConns:           64,
		IdleConnTimeout:        90 * time.Second,
		TLSHandshakeTimeout:    5 * time.Second,
		MaxResponseHeaderBytes: 1 << 20,
	}
	return &http.Client{
		Transport: checkedTransport{transport, allowPrivate},
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if err := checkURL(req.URL, allowPrivate); err != nil {
				return err
			}
			if len(via) >= 10 {
				return errors.New("stopped after 10 redirects")
			}
			return nil
		},
	}
}

type checkedTransport struct {
	*http.Transport
	allowPrivate bool
}

func (t checkedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if err := checkURL(req.URL, t.allowPrivate); err != nil {
		return nil, err
	}
	return t.Transport.RoundTrip(req)
}

func checkURL(u *url.URL, allowPrivate bool) error {
	if !validURL(u) || u.User != nil {
		return ErrBlockedTarget
	}
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil && !allowedIP(ip, allowPrivate) {
		return ErrBlockedTarget
	}
	return nil
}

func resolveTarget(ctx context.Context, dns resolver, host string, allowPrivate bool) ([]netip.Addr, error) {
	ip, err := netip.ParseAddr(host)
	ips := []netip.Addr{ip}
	if err != nil {
		ips, err = dns.LookupNetIP(ctx, "ip", host)
		if err != nil {
			return nil, err
		}
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("no addresses for %q", host)
	}
	for _, ip := range ips {
		if !allowedIP(ip, allowPrivate) {
			return nil, ErrBlockedTarget
		}
	}
	return ips, nil
}

func allowedIP(ip netip.Addr, allowPrivate bool) bool {
	if !ip.IsValid() || ip.Zone() != "" {
		return false
	}
	ip = ip.Unmap()
	if ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() {
		return false
	}
	for _, prefix := range alwaysBlocked {
		if prefix.Contains(ip) {
			return false
		}
	}
	return allowPrivate || IsPublicIP(ip)
}

// IsPublicIP also excludes shared carrier and other non-public address space.
func IsPublicIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if ip.Zone() != "" || !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}
	for _, prefix := range publicOnlyBlocked {
		if prefix.Contains(ip) {
			return false
		}
	}
	for _, prefix := range alwaysBlocked {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}

var publicOnlyBlocked = []netip.Prefix{
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("2001::/32"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"),
}
