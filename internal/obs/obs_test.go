package obs

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHTTPLogsRouteNotPath(t *testing.T) {
	var buf bytes.Buffer
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/customers/{id}", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(404) })
	h := HTTP(mux, NewLogger(&buf, "info"), "/healthz")
	req := httptest.NewRequest("GET", "/v1/customers/alice@example.com?q=secret", nil)
	req.Header.Set("User-Agent", "agent-xyz")
	h.ServeHTTP(httptest.NewRecorder(), req)
	out := buf.String()
	if !strings.Contains(out, `"http.route":"/v1/customers/{id}"`) || !strings.Contains(out, `"http.status":404`) {
		t.Fatalf("route/status missing: %s", out)
	}
	for _, leak := range []string{"alice", "secret", "agent-xyz", "192.0.2"} {
		if strings.Contains(out, leak) {
			t.Fatalf("log leaks %q: %s", leak, out)
		}
	}
}
