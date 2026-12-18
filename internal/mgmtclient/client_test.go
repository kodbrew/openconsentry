package mgmtclient

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// A low-entropy fake; never a real token.
const fakeToken = "oc_mgmt_xxxxxxxxxxxxxxxxxxxxxxxx"

func TestClientSendsBearerAndIdempotencyKeyOnCreatesOnly(t *testing.T) {
	var got []*http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Clone(context.Background()))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	c, err := New(srv.URL+"/api/v1/", fakeToken, Options{UserAgent: "test/1"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := c.Do(ctx, Request{Method: "POST", Path: "/api/v1/workspaces", Body: []byte(`{}`), Create: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Do(ctx, Request{Method: "POST", Path: "/api/v1/workspaces", Body: []byte(`{}`), Create: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Do(ctx, Request{Method: "PUT", Path: "/api/v1/workspaces/a%2Fb/gates/1", Body: []byte(`{}`)}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Do(ctx, Request{Method: "GET", Path: "/api/v1/workspaces"}); err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 {
		t.Fatalf("%d requests", len(got))
	}
	for i, r := range got {
		if a := r.Header.Get("Authorization"); a != "Bearer "+fakeToken {
			t.Errorf("request %d: Authorization %q", i, a)
		}
		if r.URL.Query().Has("token") || strings.Contains(r.URL.String(), fakeToken) {
			t.Errorf("request %d: token in the URL", i)
		}
		if ua := r.Header.Get("User-Agent"); ua != "test/1" {
			t.Errorf("request %d: User-Agent %q", i, ua)
		}
	}
	k1, k2 := got[0].Header.Get("Idempotency-Key"), got[1].Header.Get("Idempotency-Key")
	if _, err := uuid.Parse(k1); err != nil {
		t.Errorf("create: Idempotency-Key %q is not a UUID", k1)
	}
	if k1 == k2 {
		t.Errorf("two creates share the Idempotency-Key %q", k1)
	}
	if got[0].Header.Get("Content-Type") != "application/json" {
		t.Errorf("Content-Type %q", got[0].Header.Get("Content-Type"))
	}
	for _, r := range got[2:] {
		if k := r.Header.Get("Idempotency-Key"); k != "" {
			t.Errorf("%s %s: Idempotency-Key %q on a request that is not a create", r.Method, r.URL.Path, k)
		}
	}
	// The base URL's trailing /api/v1 is dropped; escaped path segments stay escaped.
	if p := got[2].URL.EscapedPath(); p != "/api/v1/workspaces/a%2Fb/gates/1" {
		t.Errorf("path %q", p)
	}
	if got[3].Header.Get("Content-Type") != "" {
		t.Errorf("GET with a Content-Type")
	}
}

func TestClientParsesErrors(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		body    string
		code    string
		message []string
	}{
		{"scope", 403, `{"error":{"code":"insufficient_scope","message":"the token lacks a scope","details":{"required":"documents:write"}}}`,
			"insufficient_scope", []string{"403", "insufficient_scope", "the token lacks a scope", `required="documents:write"`, "create a token"}},
		{"expired", 401, `{"error":{"code":"token_expired","message":"the token has expired"}}`,
			"token_expired", []string{"401", "token_expired", EnvToken}},
		{"stale", 409, `{"error":{"code":"stale_revision","message":"reload it","details":{"revision":4}}}`,
			"stale_revision", []string{"409", "stale_revision", "revision=4"}},
		{"proxy", 502, `<html>bad gateway</html>`, "", []string{"502", "unexpected answer", "bad gateway"}},
		{"echo", 400, `{"error":{"code":"invalid","message":"got Bearer ` + fakeToken + `","details":{"header":"` + fakeToken + `"}}}`,
			"invalid", []string{"400", "[token]"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			c, err := New(srv.URL, fakeToken, Options{})
			if err != nil {
				t.Fatal(err)
			}
			_, err = c.Do(context.Background(), Request{Method: "GET", Path: "/api/v1/workspaces"})
			var ae *APIError
			if !errors.As(err, &ae) {
				t.Fatalf("error %v, want an *APIError", err)
			}
			if ae.Status != tc.status || ae.Code != tc.code {
				t.Errorf("status %d code %q, want %d %q", ae.Status, ae.Code, tc.status, tc.code)
			}
			for _, m := range tc.message {
				if !strings.Contains(err.Error(), m) {
					t.Errorf("message %q lacks %q", err.Error(), m)
				}
			}
			if strings.Contains(err.Error(), fakeToken) {
				t.Errorf("message %q holds the token", err.Error())
			}
		})
	}
}

func TestClientDoesNotFollowRedirects(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		http.Redirect(w, r, "/elsewhere", http.StatusFound)
	}))
	defer srv.Close()
	c, _ := New(srv.URL, fakeToken, Options{})
	_, err := c.Do(context.Background(), Request{Method: "GET", Path: "/api/v1/workspaces"})
	if err == nil || !strings.Contains(err.Error(), "redirect") || hits != 1 {
		t.Fatalf("err %v after %d requests", err, hits)
	}
}

func TestClientHTTPSRule(t *testing.T) {
	cases := []struct {
		url       string
		allowHTTP bool
		ok        bool
	}{
		{"https://consent.example.com", false, true},
		{"https://consent.example.com/api/v1", false, true},
		{"http://localhost:8080", false, true},
		{"http://127.0.0.1:8080", false, true},
		{"http://[::1]:8080", false, true},
		{"http://consent.example.com", false, false},
		{"http://10.0.2.2:8080", false, false},
		{"http://127.0.0.1.example.com", false, false},
		{"http://localhost.example.com", false, false},
		{"http://consent.example.com", true, true},
		{"ftp://consent.example.com", true, false},
		{"consent.example.com", false, false},
		{"https://user:pw@consent.example.com", false, false},
	}
	for _, tc := range cases {
		_, err := New(tc.url, fakeToken, Options{AllowHTTP: tc.allowHTTP})
		if (err == nil) != tc.ok {
			t.Errorf("%s (allowHTTP %v): err %v, want ok %v", tc.url, tc.allowHTTP, err, tc.ok)
		}
		if err != nil && strings.Contains(err.Error(), fakeToken) {
			t.Errorf("%s: error holds the token", tc.url)
		}
	}
}

func TestFromEnv(t *testing.T) {
	env := map[string]string{}
	get := func(k string) string { return env[k] }
	if _, err := FromEnv(get, Options{}); err == nil || !strings.Contains(err.Error(), EnvURL) {
		t.Errorf("no URL: %v", err)
	}
	env[EnvURL] = "https://consent.example.com"
	if _, err := FromEnv(get, Options{}); err == nil || !strings.Contains(err.Error(), EnvToken) {
		t.Errorf("no token: %v", err)
	}
	env[EnvToken] = fakeToken
	if _, err := FromEnv(get, Options{}); err != nil {
		t.Error(err)
	}
}

func TestClientTimeout(t *testing.T) {
	block := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-block }))
	defer srv.Close()
	defer close(block)
	c, _ := New(srv.URL, fakeToken, Options{Timeout: 50_000_000})
	_, err := c.Do(context.Background(), Request{Method: "GET", Path: "/api/v1/workspaces"})
	if err == nil {
		t.Fatal("no timeout")
	}
	if strings.Contains(err.Error(), fakeToken) {
		t.Errorf("error holds the token: %v", err)
	}
}

func TestSpecOperations(t *testing.T) {
	ops, err := Operations()
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]Operation{}
	for _, op := range ops {
		byID[op.ID] = op
	}
	if op := byID["createDocument"]; !op.Create || op.Method != "POST" || !op.BodyRequired || !op.Token ||
		op.Scope != "documents:write" || strings.Join(op.PathParams, ",") != "ws" {
		t.Errorf("createDocument: %+v", op)
	}
	if op := byID["getDocumentVersion"]; strings.Join(op.PathParams, ",") != "ws,id,n" || op.Create {
		t.Errorf("getDocumentVersion: %+v", op)
	}
	if op := byID["listCustomers"]; op.Token || op.TokenCallable() == nil {
		t.Errorf("listCustomers is token-callable: %+v", op)
	}
	if op := byID["getOpenAPISpec"]; op.TokenCallable() == nil {
		t.Errorf("getOpenAPISpec is token-callable: %+v", op)
	}
	if op := byID["listDocuments"]; strings.Join(op.QueryParams, ",") != "archived" {
		t.Errorf("listDocuments query: %v", op.QueryParams)
	}
	p, err := byID["getDocumentVersion"].FillPath(map[string]string{"ws": "shop", "id": "a b", "n": "2"})
	if err != nil || p != "/api/v1/workspaces/shop/documents/a%20b/versions/2" {
		t.Errorf("FillPath: %q %v", p, err)
	}
	if _, err := byID["getDocument"].FillPath(map[string]string{"ws": "shop"}); err == nil {
		t.Error("FillPath without id")
	}
	if _, err := byID["listGates"].FillPath(map[string]string{"ws": "shop", "id": "x"}); err == nil {
		t.Error("FillPath with an id the path does not have")
	}
}
