package httpx

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestClientIP(t *testing.T) {
	proxy := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	cases := []struct {
		name, peer, xff, cf, header string
		xff2                        string // a second X-Forwarded-For line
		cf2                         string // a second CF-Connecting-IP line
		trusted                     []netip.Prefix
		want                        string
	}{
		{"no proxies: spoofed XFF ignored", "198.51.100.9:5000", "1.2.3.4", "", "x-forwarded-for", "", "", nil, "198.51.100.9"},
		{"untrusted peer: spoofed CF ignored", "198.51.100.9:5000", "", "1.2.3.4", "cf-connecting-ip", "", "", proxy, "198.51.100.9"},
		{"trusted proxy: right-most untrusted hop", "10.0.0.2:5000", "6.6.6.6, 203.0.113.5, 10.0.0.7", "", "x-forwarded-for", "", "", proxy, "203.0.113.5"},
		{"trusted proxy: all hops trusted", "10.0.0.2:5000", "10.1.1.1", "", "x-forwarded-for", "", "", proxy, "10.1.1.1"},
		{"trusted proxy: garbage hop stops the walk", "10.0.0.2:5000", "203.0.113.5, nonsense", "", "x-forwarded-for", "", "", proxy, "10.0.0.2"},
		{"trusted proxy: CF header", "10.0.0.2:5000", "6.6.6.6", "203.0.113.8", "cf-connecting-ip", "", "", proxy, "203.0.113.8"},
		{"trusted proxy: missing CF header", "10.0.0.2:5000", "6.6.6.6", "", "cf-connecting-ip", "", "", proxy, "10.0.0.2"},
		{"trusted proxy: hop appended as a second line", "10.0.0.2:5000", "6.6.6.6", "", "x-forwarded-for", "203.0.113.5", "", proxy, "203.0.113.5"},
		{"trusted proxy: spoofed first line, untrusted hop in second", "10.0.0.2:5000", "203.0.113.9", "", "x-forwarded-for", "198.51.100.3, 10.0.0.7", "", proxy, "198.51.100.3"},
		{"trusted proxy: CF header sent twice is ignored", "10.0.0.2:5000", "", "1.2.3.4", "cf-connecting-ip", "", "203.0.113.8", proxy, "10.0.0.2"},
		{"trusted proxy: malformed CF header", "10.0.0.2:5000", "", "203.0.113.8, 6.6.6.6", "cf-connecting-ip", "", "", proxy, "10.0.0.2"},
		{"trusted proxy: IPv6 client", "10.0.0.2:5000", "2001:db8::1, 2001:db8::5", "", "x-forwarded-for", "", "", proxy, "2001:db8::5"},
		{"trusted proxy: hop with a port stops the walk", "10.0.0.2:5000", "203.0.113.5:443", "", "x-forwarded-for", "", "", proxy, "10.0.0.2"},
		{"ipv4-mapped peer", "[::ffff:198.51.100.9]:1", "", "", "", "", "", nil, "198.51.100.9"},
	}
	for _, c := range cases {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.peer
		if c.xff != "" {
			r.Header.Set("X-Forwarded-For", c.xff)
		}
		if c.xff2 != "" {
			r.Header.Add("X-Forwarded-For", c.xff2)
		}
		if c.cf != "" {
			r.Header.Set("CF-Connecting-IP", c.cf)
		}
		if c.cf2 != "" {
			r.Header.Add("CF-Connecting-IP", c.cf2)
		}
		if got := ClientIP(r, ClientIPConfig{Trusted: c.trusted, Header: c.header}); got != c.want {
			t.Errorf("%s: got %s want %s", c.name, got, c.want)
		}
	}
}

// Without OC_TRUSTED_PROXIES the first forwarded client address is worth one warning, with neither address in it.
func TestWarnUntrustedProxy(t *testing.T) {
	run := func(trusted []netip.Prefix, headers ...string) string {
		var log bytes.Buffer
		served := 0
		h := WarnUntrustedProxy(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { served++ }), trusted, slog.New(slog.NewJSONHandler(&log, nil)))
		for _, name := range headers {
			r := httptest.NewRequest("GET", "/", nil)
			r.RemoteAddr = "10.0.0.2:5000"
			if name != "" {
				r.Header.Set(name, "203.0.113.5")
			}
			h.ServeHTTP(httptest.NewRecorder(), r)
		}
		if served != len(headers) {
			t.Fatalf("served %d of %d requests", served, len(headers))
		}
		return log.String()
	}
	got := run(nil, "", "CF-Connecting-IP", "X-Forwarded-For")
	if strings.Count(got, "proxy.untrusted") != 1 || !strings.Contains(got, `"header":"cf-connecting-ip"`) ||
		strings.Contains(got, "203.0.113.5") || strings.Contains(got, "10.0.0.2") {
		t.Errorf("want one warning without addresses, got %q", got)
	}
	if got := run(nil, "", ""); got != "" {
		t.Errorf("no forwarded header: %q", got)
	}
	if got := run([]netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}, "X-Forwarded-For"); got != "" {
		t.Errorf("trusted proxies set: %q", got)
	}
}
