package server_test

import (
	"encoding/json"
	"net/http"
	"strconv"
	"testing"

	"github.com/kodbrew/openconsentry/internal/config"
)

// limitedCall is apiCall that also returns Retry-After.
func limitedCall(t *testing.T, base, key, method, path string) (int, string, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest(method, base+path, nil)
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, resp.Header.Get("Retry-After"), out
}

func wantLimited(t *testing.T, what string, st int, retry string, g map[string]any) {
	t.Helper()
	if n, err := strconv.Atoi(retry); st != http.StatusTooManyRequests || errCode(g) != "rate_limited" || err != nil || n < 1 {
		t.Fatalf("%s: %d %q %v", what, st, retry, g)
	}
}

// Each server key and each client token's customer has its own budget. The
// address limit is off (0) here, so the many requests from one address pass.
func TestV1CredentialLimit(t *testing.T) {
	s := newShop(t, func(c *config.Config) { c.RateKey = config.Rate{PerSec: 0.001, Burst: 4} })
	url := s.e.srv.URL
	ct1, ct2 := s.clientToken("c1"), s.clientToken("c1") // 2 of the key's 4
	for i := 0; i < 2; i++ {
		if st, _, g := limitedCall(t, url, s.key, "GET", "/v1/workspace"); st != 200 {
			t.Fatalf("request %d: %d %v", i, st, g)
		}
	}
	st, retry, g := limitedCall(t, url, s.key, "GET", "/v1/workspace")
	wantLimited(t, "key over its limit", st, retry, g)

	// Another key is not affected.
	var other struct {
		Secret string `json:"secret"`
	}
	s.admin.must("POST", "/api/v1/workspaces/shop/keys", map[string]any{"name": "other", "mode": "live"}, &other)
	if st, _, g := limitedCall(t, url, other.Secret, "GET", "/v1/workspace"); st != 200 {
		t.Fatalf("another key: %d %v", st, g)
	}

	// A client token's customer: both of c1's tokens share one budget.
	for i := 0; i < 4; i++ {
		if st, _, g := limitedCall(t, url, ct1, "GET", "/v1/client/status"); st != 200 {
			t.Fatalf("client request %d: %d %v", i, st, g)
		}
	}
	st, retry, g = limitedCall(t, url, ct2, "GET", "/v1/client/status")
	wantLimited(t, "customer over its limit", st, retry, g)
	// Another customer is not affected.
	_, tok := apiCall(t, url, other.Secret, "POST", "/v1/client-tokens", map[string]any{"customer": "c2"}, nil)
	if st, _, g := limitedCall(t, url, tok["token"].(string), "GET", "/v1/client/status"); st != 200 {
		t.Fatalf("another customer: %d %v", st, g)
	}
}

// The address limit covers /v1, also before authentication, and nothing
// else: the panel, its management API, the probes and the public pages.
func TestV1AddressLimit(t *testing.T) {
	s := newShop(t, func(c *config.Config) { c.RateIP = config.Rate{PerSec: 0.001, Burst: 3} })
	url := s.e.srv.URL
	if st, _, g := limitedCall(t, url, "oc_live_"+"wrong", "GET", "/v1/workspace"); st != 401 {
		t.Fatalf("bad key: %d %v", st, g)
	}
	for i := 0; i < 2; i++ {
		if st, _, g := limitedCall(t, url, s.key, "GET", "/v1/workspace"); st != 200 {
			t.Fatalf("request %d: %d %v", i, st, g)
		}
	}
	st, retry, g := limitedCall(t, url, s.key, "GET", "/v1/workspace")
	wantLimited(t, "address over its limit", st, retry, g)
	st, retry, g = limitedCall(t, url, "", "GET", "/v1/health")
	wantLimited(t, "health over the address limit", st, retry, g)

	s.admin.must("GET", "/api/v1/workspaces/shop/customers", nil, nil)
	for _, p := range []string{"/healthz", "/readyz"} {
		if st, _, _ := limitedCall(t, url, "", "GET", p); st != 200 {
			t.Fatalf("%s: %d", p, st)
		}
	}
	if st, _, _ := limitedCall(t, url, "", "GET", "/doc/shop/nothing"); st == http.StatusTooManyRequests {
		t.Fatal("public pages are limited")
	}
}
