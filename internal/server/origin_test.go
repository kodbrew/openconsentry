package server_test

import (
	"bytes"
	"net/http"
	"net/netip"
	"strings"
	"testing"

	"github.com/kodbrew/openconsentry/internal/config"
)

// rawLogin posts a password sign-in with the given Origin and extra headers and returns the response.
func rawLogin(t *testing.T, e *env, origin string, headers map[string]string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest("POST", e.srv.URL+"/api/auth/login",
		bytes.NewReader([]byte(`{"email":"root@example.org","password":"correct horse battery"}`)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", origin)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	return resp
}

func sessionCookie(resp *http.Response) *http.Cookie {
	for _, c := range resp.Cookies() {
		if strings.HasSuffix(c.Name, "oc_session") && c.Value != "" {
			return c
		}
	}
	return nil
}

// The panel works at whatever address the browser used, with no OC_PUBLIC_URL.
func TestPanelUsesTheRequestOrigin(t *testing.T) {
	e := newEnvWith(t, func(c *config.Config) { c.PublicURL = "" })
	e.user("root@example.org", "correct horse battery", true)

	if r := rawLogin(t, e, "http://evil.example", nil); r.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-origin sign-in: %d", r.StatusCode)
	}
	resp := rawLogin(t, e, e.srv.URL, nil)
	c := sessionCookie(resp)
	if resp.StatusCode != 200 || c == nil {
		t.Fatalf("sign-in by IP: %d", resp.StatusCode)
	}
	if c.Name != "oc_session" || c.Secure || !c.HttpOnly || c.Domain != "" || c.Path != "/" {
		t.Fatalf("cookie over http: %+v", c)
	}

	me := func(host string) int {
		req, _ := http.NewRequest("GET", e.srv.URL+"/api/me", nil)
		if host != "" {
			req.Host = host
		}
		req.AddCookie(c)
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		return r.StatusCode
	}
	if st := me(""); st != 200 {
		t.Fatalf("session at its own origin: %d", st)
	}
	// The same cookie at another host name (DNS rebinding) finds no session.
	if st := me("rebound.example"); st != http.StatusUnauthorized {
		t.Fatalf("session at a rebound host: %d", st)
	}
}

// Forwarded headers count only from a trusted proxy.
func TestForwardedOriginNeedsATrustedProxy(t *testing.T) {
	fwd := map[string]string{"X-Forwarded-Proto": "https", "X-Forwarded-Host": "consent.example.com"}

	e := newEnvWith(t, func(c *config.Config) { c.PublicURL = "" })
	e.user("root@example.org", "correct horse battery", true)
	if r := rawLogin(t, e, "https://consent.example.com", fwd); r.StatusCode != http.StatusForbidden {
		t.Fatalf("forwarded headers from an untrusted peer: %d", r.StatusCode)
	}

	e = newEnvWith(t, func(c *config.Config) {
		c.PublicURL = ""
		c.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32"), netip.MustParsePrefix("::1/128")}
	})
	e.user("root@example.org", "correct horse battery", true)
	resp := rawLogin(t, e, "https://consent.example.com", fwd)
	c := sessionCookie(resp)
	if resp.StatusCode != 200 || c == nil || c.Name != "__Host-oc_session" || !c.Secure {
		t.Fatalf("sign-in through a trusted proxy: %d %+v", resp.StatusCode, c)
	}
}
