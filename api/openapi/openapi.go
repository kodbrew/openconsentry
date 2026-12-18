// Package openapi holds the OpenAPI document of the management API under
// /api/v1. The document is written by hand; the route table in
// internal/panel/routes.go is the source of truth, and
// TestManagementRoutesMatchOpenAPI keeps the two equal.
package openapi

import _ "embed"

// Management is api/openapi/management.yaml, an OpenAPI 3.1 document.
//
//go:embed management.yaml
var Management []byte
