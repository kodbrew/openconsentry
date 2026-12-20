package httpx

import "testing"

func TestNormalizeHost(t *testing.T) {
	for in, want := range map[string]string{
		"legal.example.com": "legal.example.com", "Legal.Example.COM:443": "legal.example.com",
		"legal.example.com.": "legal.example.com", "legal.example.com.:8443": "legal.example.com",
		"127.0.0.1:8080": "127.0.0.1", "[::1]:8080": "::1", "[::1]": "::1", "localhost": "localhost", "oc_app": "oc_app",
	} {
		if got, ok := NormalizeHost(in); !ok || got != want {
			t.Errorf("%q: %q %v, want %q", in, got, ok, want)
		}
	}
	for _, bad := range []string{"", ".", "legal.example.com..", "legal.example.com%2e", "legal.example.com:443:1",
		"legal.example.com:", "legal.example.com:x", "legal.example.com:99999", "::1", "[::1", "[fe80::1%25eth0]",
		"legal..example.com", ".legal.example.com", "legal example.com", "user@legal.example.com", "[1.2.3.4]"} {
		if got, ok := NormalizeHost(bad); ok {
			t.Errorf("%q must be refused, got %q", bad, got)
		}
	}
}
