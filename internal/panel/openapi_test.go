package panel

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/kodbrew/openconsentry/api/openapi"
)

// The parts of api/openapi/management.yaml the route table decides.
type specParam struct {
	Ref  string `yaml:"$ref"`
	Name string `yaml:"name"`
	In   string `yaml:"in"`
}

type specOp struct {
	OperationID string `yaml:"operationId"`
	Summary     string `yaml:"summary"`
	// A pointer, so a missing security list is told apart from "security: []".
	Security   *[]map[string][]string `yaml:"security"`
	Scope      string                 `yaml:"x-oc-scope"`
	MinRole    string                 `yaml:"x-oc-min-role"`
	Parameters []specParam            `yaml:"parameters"`
}

type specDoc struct {
	OpenAPI    string                       `yaml:"openapi"`
	Paths      map[string]map[string]specOp `yaml:"paths"`
	Components struct {
		Parameters      map[string]specParam `yaml:"parameters"`
		SecuritySchemes map[string]struct {
			Type   string `yaml:"type"`
			Scheme string `yaml:"scheme"`
			In     string `yaml:"in"`
		} `yaml:"securitySchemes"`
	} `yaml:"components"`
}

// Names of the security schemes in the document.
const (
	secToken  = "mgmtToken"
	secCookie = "cookieSession"
)

// specRoute is what the document must say about one route.
type specRoute struct {
	security    []string // scheme names, each its own requirement
	scope, role string
	idempotent  bool
}

// wantSpec derives the document's operations from the route table, plus the
// document's own public route.
func wantSpec() map[string]specRoute {
	want := map[string]specRoute{
		OpenAPIPattern: {security: []string{}, scope: "public", role: "none"},
	}
	for _, rt := range ManagementRoutes() {
		w := specRoute{security: []string{}, scope: rt.Scope, role: rt.MinRole, idempotent: rt.Create}
		if rt.Auth&AuthToken != 0 {
			w.security = append(w.security, secToken)
		}
		if rt.Auth&AuthCookie != 0 {
			w.security = append(w.security, secCookie)
		}
		if rt.CookieOnly() {
			w.scope = "cookie_only"
		}
		if w.role == "" {
			w.role = "none"
		}
		want[rt.Pattern()] = w
	}
	return want
}

func loadSpec(t *testing.T) specDoc {
	t.Helper()
	var doc specDoc
	dec := yaml.NewDecoder(bytes.NewReader(openapi.Management))
	if err := dec.Decode(&doc); err != nil {
		t.Fatalf("api/openapi/management.yaml: %v", err)
	}
	if doc.OpenAPI != "3.1.0" {
		t.Fatalf("openapi %q, want 3.1.0", doc.OpenAPI)
	}
	return doc
}

var httpMethods = map[string]bool{"get": true, "put": true, "post": true, "delete": true, "options": true,
	"head": true, "patch": true, "trace": true}

var camelCase = regexp.MustCompile(`^[a-z][a-zA-Z0-9]*$`)

// TestManagementRoutesMatchOpenAPI ties api/openapi/management.yaml to the
// route table: the same {METHOD path} set (aliases left out), and for every
// operation the same security, x-oc-scope and x-oc-min-role, an
// Idempotency-Key parameter on create routes only, and a unique operationId.
func TestManagementRoutesMatchOpenAPI(t *testing.T) {
	doc := loadSpec(t)
	want := wantSpec()

	// The schemes the security lists name.
	if s := doc.Components.SecuritySchemes[secToken]; s.Type != "http" || s.Scheme != "bearer" {
		t.Errorf("security scheme %s: %+v, want http bearer", secToken, s)
	}
	if s := doc.Components.SecuritySchemes[secCookie]; s.Type != "apiKey" || s.In != "cookie" {
		t.Errorf("security scheme %s: %+v, want an apiKey in a cookie", secCookie, s)
	}

	var got, wantKeys []string
	for k := range want {
		wantKeys = append(wantKeys, k)
	}
	ids := map[string]string{}
	for path, ops := range doc.Paths {
		for method, op := range ops {
			if !httpMethods[method] {
				t.Errorf("%s: %q is not an operation; keep path-level fields out of this document", path, method)
				continue
			}
			key := strings.ToUpper(method) + " " + path
			got = append(got, key)
			w, ok := want[key]
			if !ok {
				continue // reported by the set comparison below
			}

			if op.OperationID == "" || !camelCase.MatchString(op.OperationID) {
				t.Errorf("%s: operationId %q, want camelCase", key, op.OperationID)
			} else if other, dup := ids[op.OperationID]; dup {
				t.Errorf("%s: operationId %q is also used by %s", key, op.OperationID, other)
			}
			ids[op.OperationID] = key
			if op.Summary == "" {
				t.Errorf("%s: no summary", key)
			}

			if op.Security == nil {
				t.Errorf("%s: no security list; say it, also when it is empty", key)
			} else {
				var schemes []string
				for _, req := range *op.Security {
					if len(req) != 1 {
						t.Errorf("%s: security requirement %v, want one scheme per requirement", key, req)
					}
					for name, scopes := range req {
						if len(scopes) != 0 {
							t.Errorf("%s: security %s lists scopes %v; scopes go in x-oc-scope", key, name, scopes)
						}
						schemes = append(schemes, name)
					}
				}
				sort.Strings(schemes)
				ws := slices.Sorted(slices.Values(w.security))
				if !slices.Equal(schemes, ws) {
					t.Errorf("%s: security %v, the route table says %v", key, schemes, ws)
				}
			}
			if op.Scope != w.scope {
				t.Errorf("%s: x-oc-scope %q, the route table says %q", key, op.Scope, w.scope)
			}
			if op.MinRole != w.role {
				t.Errorf("%s: x-oc-min-role %q, the route table says %q", key, op.MinRole, w.role)
			}

			idem := 0
			for _, p := range op.Parameters {
				if p.Ref != "" {
					name, found := strings.CutPrefix(p.Ref, "#/components/parameters/")
					resolved, ok := doc.Components.Parameters[name]
					if !found || !ok {
						t.Errorf("%s: parameter %s does not resolve", key, p.Ref)
						continue
					}
					p = resolved
				}
				if strings.EqualFold(p.Name, "Idempotency-Key") {
					idem++
					if p.In != "header" {
						t.Errorf("%s: Idempotency-Key in %q, want header", key, p.In)
					}
				}
			}
			switch {
			case w.idempotent && idem != 1:
				t.Errorf("%s: a create route needs one Idempotency-Key parameter, has %d", key, idem)
			case !w.idempotent && idem != 0:
				t.Errorf("%s: Idempotency-Key on a route that is not a create route", key)
			}
		}
	}

	sort.Strings(got)
	sort.Strings(wantKeys)
	if !slices.Equal(got, wantKeys) {
		for _, k := range wantKeys {
			if !slices.Contains(got, k) {
				t.Errorf("%s: in the route table, missing from api/openapi/management.yaml", k)
			}
		}
		for _, k := range got {
			if _, ok := want[k]; !ok {
				t.Errorf("%s: in api/openapi/management.yaml, not in the route table", k)
			}
		}
	}

	// Every operation the document describes reaches its own pattern through
	// the real mux: nothing shadows it.
	mux := newTestMux(t)
	for k := range want {
		method, path, _ := strings.Cut(k, " ")
		if _, p := mux.Handler(httptest.NewRequest(method, fill(path), nil)); p != k {
			t.Errorf("%s: a request for %s reaches pattern %q", k, fill(path), p)
		}
	}
}

// TestOpenAPIServed: the document is public, served as YAML, byte for byte the
// embedded file, whatever credential the request carries.
func TestOpenAPIServed(t *testing.T) {
	mux := newTestMux(t)
	for _, auth := range []string{"", "Bearer oc_mgmt_xxxxxxxx", "Basic eDp4"} {
		req := httptest.NewRequest(http.MethodGet, APIPrefix+"/openapi.yaml", nil)
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("Authorization %q: status %d: %s", auth, rec.Code, rec.Body)
			continue
		}
		if ct := rec.Header().Get("Content-Type"); ct != "application/yaml" {
			t.Errorf("Content-Type %q", ct)
		}
		if !bytes.Equal(rec.Body.Bytes(), openapi.Management) {
			t.Errorf("Authorization %q: the body is not the embedded document", auth)
		}
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, APIPrefix+"/openapi.yaml", nil))
	if rec.Code == http.StatusOK {
		t.Errorf("POST answers the document")
	}
}
