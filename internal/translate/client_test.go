package translate

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/kodbrew/openconsentry/internal/netguard"
)

// A direct connection from a provider host to an internal address is refused.
func TestClientRefusesInternalProvider(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{}`)) }))
	defer srv.Close()
	hc := newHTTPClient([]string{netguard.HostPort(srv.URL)}, true, nil)
	_, err := hc.Get(srv.URL)
	if !errors.Is(err, netguard.ErrInternal) {
		t.Fatalf("want the internal address refused, got %v", err)
	}
}

// With a proxy, the client dials the proxy, which may be on a private
// address, and the provider host is not dialled from here at all.
func TestClientReachesProviderThroughInternalProxy(t *testing.T) {
	var sawHost string
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawHost = r.URL.Host // absolute-form request, as a forward proxy receives it
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer proxy.Close()
	pu, _ := url.Parse(proxy.URL)
	hc := newHTTPClient([]string{"provider.example:80"}, true, http.ProxyURL(pu))
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, "http://provider.example/v2/x", nil)
	var out struct {
		OK bool `json:"ok"`
	}
	if err := doJSON(hc, req, &out); err != nil || !out.OK {
		t.Fatalf("through proxy: %v", err)
	}
	if sawHost != "provider.example" {
		t.Fatalf("proxy saw %q", sawHost)
	}
}

func TestClientDoesNotFollowRedirects(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		http.Redirect(w, r, "/elsewhere", http.StatusFound)
	}))
	defer srv.Close()
	hc := newHTTPClient(nil, false, nil)
	req, _ := http.NewRequest(http.MethodGet, srv.URL, nil)
	if err := doJSON(hc, req, &struct{}{}); err == nil {
		t.Fatal("redirect must fail")
	}
	if hits != 1 {
		t.Fatalf("redirect followed: %d requests", hits)
	}
}
