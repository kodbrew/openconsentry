package panel

import (
	"net/http"
	"strconv"

	"github.com/kodbrew/openconsentry/api/openapi"
)

// OpenAPIPattern is the ServeMux pattern of the management API's OpenAPI
// document. It is the one route under APIPrefix outside the route table: it
// is public and takes no authenticator, so it has no scope or role.
const OpenAPIPattern = http.MethodGet + " " + APIPrefix + "/openapi.yaml"

// serveOpenAPI answers api/openapi/management.yaml, embedded in the binary.
// It describes the API only, so it needs no session or token; an
// Authorization header is ignored.
func serveOpenAPI(w http.ResponseWriter, _ *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "application/yaml")
	h.Set("Content-Length", strconv.Itoa(len(openapi.Management)))
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(openapi.Management)
}
