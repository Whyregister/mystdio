package targethttp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestTargetIPPolicy(t *testing.T) {
	for _, addr := range []string{
		"0.0.0.0", "0.15.0.2", "::", "169.254.1.2", "fe80::abcd", "224.0.0.1", "ff02::1",
		"::ffff:169.254.1.2", "255.255.255.255", "100.100.100.200", "168.63.129.16", "fd00:ec2::254", "fd20:ce::254",
	} {
		if allowedIP(netip.MustParseAddr(addr), true) || allowedIP(netip.MustParseAddr(addr), false) {
			t.Errorf("%s must always be blocked", addr)
		}
	}
	for _, addr := range []string{"127.5.0.1", "::1", "10.1.2.3", "172.31.1.2", "192.168.1.2", "fd12::1", "::ffff:127.0.0.1"} {
		if !allowedIP(netip.MustParseAddr(addr), true) || allowedIP(netip.MustParseAddr(addr), false) {
			t.Errorf("%s should be permitted only when private targets are enabled", addr)
		}
	}
	for _, addr := range []string{"8.8.8.8", "2606:4700::1111"} {
		if !allowedIP(netip.MustParseAddr(addr), false) {
			t.Errorf("public address %s was blocked", addr)
		}
	}
}

type fixedDNS map[string][]netip.Addr

func (d fixedDNS) LookupNetIP(_ context.Context, network, host string) ([]netip.Addr, error) {
	if ips, ok := d[host]; ok && network == "ip" {
		return ips, nil
	}
	return nil, errors.New("unexpected DNS lookup")
}

func TestDialAndRedirectCheckResolvedAddresses(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Host, "service.test:") {
			t.Errorf("HTTP Host changed when dialing a numeric IP: %s", r.Host)
		}
		switch r.URL.Path {
		case "/":
			http.Redirect(w, r, "/ok", http.StatusFound)
		case "/ok":
			w.WriteHeader(http.StatusNoContent)
		case "/blocked-dns":
			http.Redirect(w, r, "http://"+strings.Replace(r.Host, "service.test", "blocked.test", 1), http.StatusFound)
		case "/wrong-scheme":
			http.Redirect(w, r, "file:///invalid", http.StatusFound)
		}
	}))
	defer server.Close()
	target := strings.Replace(server.URL, "127.0.0.1", "service.test", 1)
	dns := fixedDNS{
		"service.test": {netip.MustParseAddr("127.0.0.1")},
		"blocked.test": {netip.MustParseAddr("127.0.0.1"), netip.MustParseAddr("169.254.1.2")},
	}
	client := newClient(2*time.Second, true, dns)
	defer client.CloseIdleConnections()
	resp, err := client.Get(target)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("allowed redirect returned %d", resp.StatusCode)
	}
	for _, path := range []string{"/blocked-dns", "/wrong-scheme"} {
		if _, err := client.Get(target + path); !errors.Is(err, ErrBlockedTarget) {
			t.Errorf("%s returned %v, want ErrBlockedTarget", path, err)
		}
	}
	if _, err := newClient(2*time.Second, false, dns).Get(target); !errors.Is(err, ErrBlockedTarget) {
		t.Errorf("private DNS answer returned %v, want ErrBlockedTarget", err)
	}
}

func TestPrivateTargetsDefaultToEnabled(t *testing.T) {
	t.Setenv("ALLOW_PRIVATE_TARGETS", "")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	client := NewClient(time.Second)
	defer client.CloseIdleConnections()
	resp, err := client.Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("default configuration returned HTTP %d", resp.StatusCode)
	}
}
