package openconsentry

import (
	"context"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// A redirect is never followed, so the key never goes to another URL, and it
// is not retried.
func TestRedirectIsAnError(t *testing.T) {
	var elsewhere atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		elsewhere.Add(1)
		_, _ = w.Write([]byte(`{"decision":"allow"}`))
	}))
	defer other.Close()
	for _, h := range []*http.Client{nil, {}} {
		var calls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			http.Redirect(w, r, other.URL+r.URL.Path, http.StatusTemporaryRedirect)
		}))
		var opts []Option
		if h != nil {
			opts = append(opts, WithHTTPClient(h)) // a caller's client follows redirects by default
		}
		res, err := New(srv.URL, "oc_test_x", opts...).CheckGate(context.Background(), "signup", CheckInput{Customer: "u1"})
		srv.Close()
		var e *Error
		if res.Allowed(err) || !IsCode(err, "redirect") || !asError(err, &e) || e.Status != http.StatusTemporaryRedirect {
			t.Fatalf("want a redirect error, got %+v %v", res, err)
		}
		if calls.Load() != 1 || elsewhere.Load() != 0 {
			t.Fatalf("calls=%d elsewhere=%d", calls.Load(), elsewhere.Load())
		}
		if h != nil && h.CheckRedirect != nil {
			t.Fatal("the caller's client was changed")
		}
	}
}

func asError(err error, e **Error) bool {
	v, ok := err.(*Error)
	*e = v
	return ok
}

// Plain http is refused unless the host is loopback or the caller opts in;
// the refusal comes back from every call, so a check fails closed.
func TestBaseURLRules(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		url  string
		opts []Option
		code string
	}{
		{"http://consent.example.com", nil, "insecure_base_url"},
		{"ftp://consent.example.com", nil, "invalid_base_url"},
		{"consent.example.com", nil, "invalid_base_url"},
		{"https://", nil, "invalid_base_url"},
	} {
		res, err := New(tc.url, "oc_test_x", tc.opts...).CheckGate(ctx, "signup", CheckInput{Customer: "u1"})
		if res.Allowed(err) || !IsCode(err, tc.code) {
			t.Errorf("%s: want %s, got %v", tc.url, tc.code, err)
		}
	}
	for _, tc := range []struct {
		url  string
		opts []Option
	}{
		{"https://consent.example.com/", nil},
		{"http://localhost:8080", nil},
		{"http://127.0.0.1:8080", nil},
		{"http://[::1]:8080", nil},
		{"http://openconsentry:8080", []Option{WithAllowInsecureHTTP()}},
	} {
		if c := New(tc.url, "oc_test_x", tc.opts...); c.err != nil {
			t.Errorf("%s: refused: %v", tc.url, c.err)
		}
	}
}

// Every request names the SDK and its version.
func TestUserAgent(t *testing.T) {
	var ua string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ua = r.Header.Get("User-Agent")
		_, _ = w.Write([]byte(`{"documents":[]}`))
	}))
	defer srv.Close()
	if _, err := New(srv.URL, "oc_test_x").Documents(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	if ua != "openconsentry-go/"+Version {
		t.Fatalf("User-Agent %q", ua)
	}
}

// A connection dropped before the answer is retried; a TLS certificate error
// is not.
func TestRetryOnlyWithoutAnAnswer(t *testing.T) {
	ctx := context.Background()
	var calls atomic.Int32
	drop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			conn, _, _ := w.(http.Hijacker).Hijack()
			_ = conn.Close()
			return
		}
		_, _ = w.Write([]byte(`{"decision":"allow"}`))
	}))
	defer drop.Close()
	res, err := New(drop.URL, "oc_test_x").CheckGate(ctx, "signup", CheckInput{Customer: "u1"})
	if !res.Allowed(err) || calls.Load() != 2 {
		t.Fatalf("dropped connection: err=%v calls=%d", err, calls.Load())
	}

	var conns atomic.Int32
	tlsSrv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	tlsSrv.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		if s == http.StateNew {
			conns.Add(1)
		}
	}
	tlsSrv.Config.ErrorLog = log.New(io.Discard, "", 0) // the failed handshake
	tlsSrv.StartTLS()
	defer tlsSrv.Close()
	// The default client does not trust the test server's certificate.
	res, err = New(tlsSrv.URL, "oc_test_x").CheckGate(ctx, "signup", CheckInput{Customer: "u1"})
	if res.Allowed(err) || err == nil || conns.Load() != 1 {
		t.Fatalf("certificate error: err=%v connections=%d", err, conns.Load())
	}
}

// When the first DELETE got no answer, the retry's 404 means the first one
// erased the customer. A 404 on the first attempt is still an error.
func TestEraseRetryNotFound(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		if r.URL.Path == "/v1/customers/u1" && n == 1 {
			conn, _, _ := w.(http.Hijacker).Hijack()
			_ = conn.Close()
			return
		}
		if r.URL.Path == "/v1/customers/u3" && n == 4 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":{"code":"not_found","message":"customer not found"}}`))
	}))
	defer srv.Close()
	c := New(srv.URL, "oc_test_x")
	if err := c.EraseCustomer(context.Background(), "u1"); err != nil || calls.Load() != 2 {
		t.Fatalf("erase after a lost answer: err=%v calls=%d", err, calls.Load())
	}
	if err := c.EraseCustomer(context.Background(), "u2"); !IsCode(err, "not_found") {
		t.Fatalf("erase of an unknown customer: %v", err)
	}
	// The server answered 503, so the retry's 404 is a real one.
	if err := c.EraseCustomer(context.Background(), "u3"); !IsCode(err, "not_found") || calls.Load() != 5 {
		t.Fatalf("erase after a 503: err=%v calls=%d", err, calls.Load())
	}
}
