package mgmtclient

import (
	"bytes"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"

	"go.yaml.in/yaml/v3"

	"github.com/kodbrew/openconsentry/api/openapi"
)

// Values of x-oc-scope that are not a token scope.
const (
	ScopeCookieOnly = "cookie_only"
	ScopePublic     = "public"
)

// Operation is one operation of the embedded OpenAPI document.
type Operation struct {
	ID      string
	Method  string // upper case
	Path    string // template, for example /api/v1/workspaces/{ws}/documents/{id}
	Summary string
	// Scope is x-oc-scope: a token scope, "self", "any", "cookie_only" or "public".
	Scope string
	// PathParams are the names in Path, in order.
	PathParams []string
	// QueryParams are the query parameters the document names.
	QueryParams []string
	// Create marks an operation that takes an Idempotency-Key.
	Create bool
	// HasBody is true when the operation takes a request body;
	// BodyRequired when it must have one.
	HasBody, BodyRequired bool
	// Token is true when a management token may call the operation.
	Token bool
}

// TokenCallable reports why a token cannot call the operation, or nil.
func (op Operation) TokenCallable() error {
	switch {
	case op.Scope == ScopePublic:
		return fmt.Errorf("%s needs no token: fetch %s %s without one, for example with curl", op.ID, op.Method, op.Path)
	case op.Scope == ScopeCookieOnly || !op.Token:
		return fmt.Errorf("%s (%s %s) is closed to management tokens: only a person signed in to the panel can do it", op.ID, op.Method, op.Path)
	}
	return nil
}

type rawParam struct {
	Ref      string `yaml:"$ref"`
	Name     string `yaml:"name"`
	In       string `yaml:"in"`
	Required bool   `yaml:"required"`
}

type rawOp struct {
	OperationID string                   `yaml:"operationId"`
	Summary     string                   `yaml:"summary"`
	Security    []map[string][]string    `yaml:"security"`
	Scope       string                   `yaml:"x-oc-scope"`
	Parameters  []rawParam               `yaml:"parameters"`
	RequestBody *struct{ Required bool } `yaml:"requestBody"`
}

type rawDoc struct {
	Paths      map[string]map[string]rawOp `yaml:"paths"`
	Components struct {
		Parameters map[string]rawParam `yaml:"parameters"`
	} `yaml:"components"`
}

var pathParam = regexp.MustCompile(`\{([^}]+)\}`)

var (
	specOnce sync.Once
	specOps  []Operation
	specErr  error
)

// Operations returns the operations of the embedded document
// (api/openapi/management.yaml), sorted by path and method.
func Operations() ([]Operation, error) {
	specOnce.Do(func() { specOps, specErr = parseSpec(openapi.Management) })
	return specOps, specErr
}

// Lookup finds an operation by its operationId.
func Lookup(id string) (Operation, error) {
	ops, err := Operations()
	if err != nil {
		return Operation{}, err
	}
	for _, op := range ops {
		if op.ID == id {
			return op, nil
		}
	}
	return Operation{}, fmt.Errorf("unknown operation %q; `openconsentry api --list` lists them", id)
}

func parseSpec(raw []byte) ([]Operation, error) {
	var doc rawDoc
	if err := yaml.NewDecoder(bytes.NewReader(raw)).Decode(&doc); err != nil {
		return nil, fmt.Errorf("embedded OpenAPI document: %w", err)
	}
	var ops []Operation
	for path, methods := range doc.Paths {
		for method, ro := range methods {
			op := Operation{ID: ro.OperationID, Method: strings.ToUpper(method), Path: path, Summary: ro.Summary,
				Scope: ro.Scope}
			for _, m := range pathParam.FindAllStringSubmatch(path, -1) {
				op.PathParams = append(op.PathParams, m[1])
			}
			for _, p := range ro.Parameters {
				if p.Ref != "" {
					name := strings.TrimPrefix(p.Ref, "#/components/parameters/")
					rp, ok := doc.Components.Parameters[name]
					if !ok {
						return nil, fmt.Errorf("embedded OpenAPI document: %s %s: unknown parameter %s", op.Method, path, p.Ref)
					}
					p = rp
				}
				switch {
				case p.In == "header" && p.Name == "Idempotency-Key":
					op.Create = true
				case p.In == "query":
					op.QueryParams = append(op.QueryParams, p.Name)
				}
			}
			if ro.RequestBody != nil {
				op.HasBody, op.BodyRequired = true, ro.RequestBody.Required
			}
			for _, req := range ro.Security {
				if _, ok := req["mgmtToken"]; ok {
					op.Token = true
				}
			}
			ops = append(ops, op)
		}
	}
	sort.Slice(ops, func(i, j int) bool {
		if ops[i].Path != ops[j].Path {
			return ops[i].Path < ops[j].Path
		}
		return ops[i].Method < ops[j].Method
	})
	return ops, nil
}

// FillPath puts the path parameters into the operation's path, escaped. It
// fails when one is missing or when params names one the path does not have.
func (op Operation) FillPath(params map[string]string) (string, error) {
	known := map[string]bool{}
	for _, n := range op.PathParams {
		known[n] = true
		if params[n] == "" {
			return "", fmt.Errorf("%s needs the path parameter %q (%s)", op.ID, n, paramHint(n))
		}
	}
	for n, v := range params {
		if !known[n] && v != "" {
			return "", fmt.Errorf("%s has no path parameter %q; its path is %s", op.ID, n, op.Path)
		}
	}
	return pathParam.ReplaceAllStringFunc(op.Path, func(m string) string {
		return url.PathEscape(params[m[1:len(m)-1]])
	}), nil
}

func paramHint(name string) string {
	switch name {
	case "ws":
		return "--ws SLUG"
	case "id":
		return "--id ID"
	}
	return "--param " + name + "=VALUE"
}
