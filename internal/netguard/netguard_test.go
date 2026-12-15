package netguard

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

func stubResolve(t *testing.T, m map[string]string) {
	t.Helper()
	old := Resolve
	Resolve = func(_ context.Context, host string) ([]netip.Addr, error) {
		a, ok := m[host]
		if !ok {
			return nil, errors.New("no such host")
		}
		return []netip.Addr{netip.MustParseAddr(a)}, nil
	}
	t.Cleanup(func() { Resolve = old })
}

func TestCheckURL(t *testing.T) {
	stubResolve(t, map[string]string{"api.example.com": "93.184.216.34", "inside.example.com": "10.1.2.3"})
	bad := []string{
		"http://api.example.com",
		"https://127.0.0.1",
		"https://10.0.0.8/v1",
		"https://172.16.4.1",
		"https://192.168.1.1",
		"https://169.254.169.254",
		"https://100.64.0.1",
		"https://0.0.0.0",
		"https://[::1]",
		"https://[fe80::1]",
		"https://[::ffff:10.0.0.1]",
		"https://localhost",
		"https://api.localhost",
		"https://inside.example.com",
		"https://user:pw@api.example.com",
		"api.example.com",
	}
	for _, u := range bad {
		if err := CheckURL(u); err == nil {
			t.Errorf("%s: accepted", u)
		}
	}
	good := []string{"https://api.example.com", "https://api.example.com/v1", "https://93.184.216.34", "https://unresolvable.example.com"}
	for _, u := range good {
		if err := CheckURL(u); err != nil {
			t.Errorf("%s: %v", u, err)
		}
	}
}

func TestDialerRefusesInternalTargetsOnly(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	addr := srv.Listener.Addr().String()
	dial := Dialer([]string{addr})
	if _, err := dial(context.Background(), "tcp", addr); !errors.Is(err, ErrInternal) {
		t.Fatalf("guarded dial to loopback: %v", err)
	}
	// Any other address (a proxy) is dialled without the check.
	other := Dialer([]string{"api.example.com:443"})
	c, err := other(context.Background(), "tcp", addr)
	if err != nil {
		t.Fatalf("unguarded dial: %v", err)
	}
	c.Close()
	if got := HostPort("https://api.example.com/v1"); got != net.JoinHostPort("api.example.com", "443") {
		t.Fatal(got)
	}
}

func TestIsInternalReservedRanges(t *testing.T) {
	for _, s := range []string{
		"192.0.0.8", "240.0.0.1", "255.255.255.255", "198.18.0.1", "100.64.1.1", "0.1.2.3",
		"::7f00:1", "64:ff9b::7f00:1", "64:ff9b:1::1", "2002:7f00:1::", "2001::1", "fd00::1",
	} {
		if !IsInternal(netip.MustParseAddr(s)) {
			t.Errorf("%s should be internal", s)
		}
	}
	for _, s := range []string{"8.8.8.8", "2a00:1450:4001::1"} {
		if IsInternal(netip.MustParseAddr(s)) {
			t.Errorf("%s should be public", s)
		}
	}
}
