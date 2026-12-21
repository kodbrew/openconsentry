package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kodbrew/openconsentry/internal/httpx"
	"github.com/kodbrew/openconsentry/internal/obs"
)

// limitedAPI is the /v1 API with the given address limit and no database:
// only requests refused before any lookup may reach it. log collects the
// server's log lines.
type limitedAPI struct {
	t   *testing.T
	s   *Server
	mux *http.ServeMux
	log *bytes.Buffer
}

func newLimitedAPI(t *testing.T, ip Rate, cip httpx.ClientIPConfig) *limitedAPI {
	t.Helper()
	var buf bytes.Buffer
	s := &Server{Log: obs.NewLogger(&buf, "info"), ClientIP: cip, IPRate: ip, KeyRate: Rate{PerSec: 1, Burst: 1}}
	mux := http.NewServeMux()
	s.Routes(mux)
	if s.ips != nil {
		// A stopped clock: no token comes back during the test.
		now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
		s.ips.now = func() time.Time { return now }
	}
	return &limitedAPI{t: t, s: s, mux: mux, log: &buf}
}

type answer struct {
	status int
	retry  string
	code   string
	body   map[string]any
}

// call sends a request from peer (host:port) with token and extra headers.
func (a *limitedAPI) call(method, path, peer, token string, headers ...string) answer {
	a.t.Helper()
	r := httptest.NewRequest(method, path, nil)
	r.RemoteAddr = peer
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		r.Header.Add(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	a.mux.ServeHTTP(w, r)
	var body map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	ans := answer{status: w.Code, retry: w.Header().Get("Retry-After"), body: body}
	if e, ok := body["error"].(map[string]any); ok {
		ans.code, _ = e["code"].(string)
	}
	return ans
}

// events returns the api.rate_limited log lines.
func (a *limitedAPI) events() []map[string]any {
	var out []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(a.log.String()), "\n") {
		var m map[string]any
		if json.Unmarshal([]byte(l), &m) == nil && m["event"] == "api.rate_limited" {
			out = append(out, m)
		}
	}
	return out
}

// Requests that fail authentication spend the address's budget, and over it
// the answer is 429 rate_limited with Retry-After before the key is looked at.
func TestIPLimitCountsUnauthenticated(t *testing.T) {
	a := newLimitedAPI(t, Rate{PerSec: 0.5, Burst: 3}, httpx.ClientIPConfig{})
	for i, tok := range []string{"", "nope", "oc_mgmt_x"} {
		if got := a.call("GET", "/v1/workspace", "198.51.100.7:4000", tok); got.status != 401 {
			t.Fatalf("request %d: %+v", i, got)
		}
	}
	got := a.call("GET", "/v1/workspace", "198.51.100.7:4000", "nope")
	if got.status != 429 || got.code != "rate_limited" || got.retry != "2" {
		t.Fatalf("over the address limit: %+v", got)
	}
	details, _ := got.body["error"].(map[string]any)["details"].(map[string]any)
	if details["retry_after"] != float64(2) {
		t.Fatalf("details: %v", got.body)
	}
	// Every /v1 route counts against the address: the client routes, the
	// health check, preflights and unknown paths.
	for _, p := range [][2]string{{"GET", "/v1/client/status"}, {"GET", "/v1/health"}, {"OPTIONS", "/v1/client/consents"},
		{"GET", "/v1/nothing"}, {"POST", "/v1/import/events"}} {
		if got := a.call(p[0], p[1], "198.51.100.7:4001", "oc_ct_x"); got.status != 429 || got.retry == "" {
			t.Fatalf("%s %s: %+v", p[0], p[1], got)
		}
	}
	// Another address has its own budget.
	if got := a.call("GET", "/v1/workspace", "198.51.100.8:4000", "nope"); got.status != 401 {
		t.Fatalf("another address: %+v", got)
	}

	// Each refusal is one log line naming the limit and the route group, and
	// never the address or the credential.
	ev := a.events()
	if len(ev) != 6 {
		t.Fatalf("%d api.rate_limited lines: %s", len(ev), a.log)
	}
	groups := map[string]int{}
	for _, e := range ev {
		if e["limit"] != "ip" || e["level"] != "info" {
			t.Fatalf("line: %v", e)
		}
		groups[e["route_group"].(string)]++
	}
	if groups["server"] != 4 || groups["client"] != 2 {
		t.Fatalf("route groups: %v", groups)
	}
	if strings.Contains(a.log.String(), "198.51.100") || strings.Contains(a.log.String(), "oc_ct_x") {
		t.Fatalf("the log names an address or a credential: %s", a.log)
	}
}

// Behind a trusted proxy each client has its own budget; a forwarded header
// from any other peer is ignored.
func TestIPLimitUsesTrustedProxy(t *testing.T) {
	cip := httpx.ClientIPConfig{Trusted: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}, Header: "x-forwarded-for"}
	a := newLimitedAPI(t, Rate{PerSec: 1, Burst: 2}, cip)
	proxy := "10.1.2.3:5000"
	for i := 0; i < 2; i++ {
		if got := a.call("GET", "/v1/gates", proxy, "nope", "X-Forwarded-For", "203.0.113.5"); got.status != 401 {
			t.Fatalf("request %d: %+v", i, got)
		}
	}
	if got := a.call("GET", "/v1/gates", proxy, "nope", "X-Forwarded-For", "203.0.113.5"); got.status != 429 {
		t.Fatalf("client over its limit: %+v", got)
	}
	// Another client behind the same proxy is not affected.
	if got := a.call("GET", "/v1/gates", proxy, "nope", "X-Forwarded-For", "203.0.113.6"); got.status != 401 {
		t.Fatalf("another client behind the proxy: %+v", got)
	}
	// A client can't escape by prepending addresses: the right-most untrusted hop counts.
	if got := a.call("GET", "/v1/gates", proxy, "nope", "X-Forwarded-For", "192.0.2.1, 203.0.113.5"); got.status != 429 {
		t.Fatalf("spoofed hop: %+v", got)
	}
	// An untrusted peer's forwarded header is ignored: the peer's address counts.
	for i, xff := range []string{"192.0.2.10", "192.0.2.11", "192.0.2.12"} {
		got := a.call("GET", "/v1/gates", "198.51.100.9:6000", "nope", "X-Forwarded-For", xff)
		if want := map[bool]int{true: 401, false: 429}[i < 2]; got.status != want {
			t.Fatalf("untrusted peer, request %d: %+v", i, got)
		}
	}
}

// A limit with 0 is off.
func TestIPLimitOff(t *testing.T) {
	for _, r := range []Rate{{}, {PerSec: 0, Burst: 10}, {PerSec: 10, Burst: 0}} {
		a := newLimitedAPI(t, r, httpx.ClientIPConfig{})
		for i := 0; i < 50; i++ {
			if got := a.call("GET", "/v1/workspace", "198.51.100.7:4000", "nope"); got.status != 401 {
				t.Fatalf("%+v, request %d: %+v", r, i, got)
			}
		}
		if len(a.events()) != 0 {
			t.Fatalf("%+v: refusals logged", r)
		}
	}
}

// The address check comes before authentication, so a refusal never reaches
// the database; Retry-After is whole seconds and at least 1.
func TestIPLimitRetryAfter(t *testing.T) {
	a := newLimitedAPI(t, Rate{PerSec: 40, Burst: 1}, httpx.ClientIPConfig{})
	a.call("GET", "/v1/workspace", "198.51.100.7:4000", "nope")
	got := a.call("GET", "/v1/workspace", "198.51.100.7:4000", "oc_live_"+strings.Repeat("a", 40))
	if got.status != 429 {
		t.Fatalf("%+v", got)
	}
	if n, err := strconv.Atoi(got.retry); err != nil || n != 1 {
		t.Fatalf("Retry-After %q", got.retry)
	}
}
