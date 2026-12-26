// Package api serves the public REST API (/v1) used by application backends
// (secret API keys) and browsers (short-lived client tokens).
package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/kodbrew/openconsentry/internal/apperr"
	"github.com/kodbrew/openconsentry/internal/auth"
	"github.com/kodbrew/openconsentry/internal/consent"
	"github.com/kodbrew/openconsentry/internal/httpx"
	"github.com/kodbrew/openconsentry/internal/placeholder"
	"github.com/kodbrew/openconsentry/internal/store"
)

// Server is the public API.
type Server struct {
	Store          *store.Store
	Consent        *consent.Service
	Log            *slog.Logger
	ClientIP       httpx.ClientIPConfig
	ClientTokenTTL time.Duration
	// PublicURL is the documents' link base, OC_PUBLIC_DOCS_URL or else
	// OC_PUBLIC_URL (config.DocsURL), the only base of public_url. Without
	// either public_url is null: the origin an application called the API at is
	// often an internal address that end users cannot open.
	PublicURL string

	// KeyRate limits each credential (a server key, or a client token's
	// customer) and IPRate each client address; see limit.go. Off when zero.
	KeyRate, IPRate Rate

	// General budgets per credential and per client address.
	credentials, ips *buckets
	// Render budgets per server key and per client token's customer.
	renderKeys, renderClients *buckets
}

// publicBase is the origin public_url values start with, or "" for none.
func (s *Server) publicBase(*http.Request) string {
	return s.PublicURL
}

// gateJSON writes a gate result with its public_url values filled.
func (s *Server) gateJSON(w http.ResponseWriter, r *http.Request, res consent.GateResult) {
	res.SetPublicURLs(s.publicBase(r), scopeFrom(r.Context()).Workspace.Slug)
	httpx.JSON(w, 200, res)
}

// receiptJSON writes a receipt; the gate result in it gets its public_url values.
func (s *Server) receiptJSON(w http.ResponseWriter, r *http.Request, rec consent.Receipt) {
	if rec.Gate != nil {
		rec.Gate.SetPublicURLs(s.publicBase(r), scopeFrom(r.Context()).Workspace.Slug)
	}
	httpx.JSON(w, statusFor(rec), rec)
}

type ctxKey int

const (
	scopeKey ctxKey = iota
	customerKey
	keyScopesKey
)

func scopeFrom(ctx context.Context) consent.Scope { return ctx.Value(scopeKey).(consent.Scope) }

// limitedTo returns the scopes of the request's key when it is a limited
// key, and nil when it is a full one.
func limitedTo(ctx context.Context) []string {
	sc, _ := ctx.Value(keyScopesKey).([]string)
	return sc
}

// What a route asks of a limited key, besides the scopes in store.
const (
	// noScope closes a route to limited keys. It is the zero value, so a
	// route registered without a thought about them is closed.
	noScope = ""
	// anyScope opens a route to every limited key.
	anyScope = "*"
)

// Routes registers the API on mux.
func (s *Server) Routes(mux *http.ServeMux) {
	s.renderKeys = newBuckets(renderKeyRate, renderKeyBurst, limiterMaxKeys)
	s.renderClients = newBuckets(renderClientRate, renderClientBurst, limiterMaxKeys)
	s.credentials, s.ips = newLimit(s.KeyRate), newLimit(s.IPRate)
	// key: application keys only. scoped: also limited keys with the scope.
	key := func(h handler) http.Handler { return s.withKey(store.KeyApp, noScope, h) }
	scoped := func(scope string, h handler) http.Handler { return s.withKey(store.KeyApp, scope, h) }
	mux.Handle("GET /v1/health", s.perIP(http.HandlerFunc(s.health)))
	mux.Handle("POST /v1/import/events", s.withKey(store.KeyImport, noScope, s.importEvents))
	mux.Handle("GET /v1/documents", scoped(store.KeyScopeDocumentsList, s.listDocuments))
	mux.Handle("GET /v1/documents/{key}", key(s.getDocument))
	mux.Handle("GET /v1/documents/{key}/versions/{n}", key(s.getDocumentVersion))
	mux.Handle("POST /v1/documents/{key}/render", scoped(store.KeyScopeDocumentsRender, s.render))
	mux.Handle("GET /v1/workspace", scoped(anyScope, s.getWorkspace))
	mux.Handle("GET /v1/gates", key(s.listGates))
	mux.Handle("POST /v1/gates/{key}/check", key(s.checkGate))
	mux.Handle("POST /v1/consents", scoped(store.KeyScopeConsentsWrite, s.record))
	mux.Handle("POST /v1/consents/withdraw", key(s.withdraw))
	mux.Handle("GET /v1/customers/{id}", key(s.customerStatus))
	mux.Handle("PUT /v1/customers/{id}", key(s.updateCustomer))
	mux.Handle("DELETE /v1/customers/{id}", scoped(store.KeyScopeCustomersErase, s.eraseCustomer))
	mux.Handle("GET /v1/customers/{id}/events", scoped(store.KeyScopeEvidenceRead, s.customerEvents))
	mux.Handle("GET /v1/customers/{id}/export", key(s.customerExport))
	mux.Handle("GET /v1/evidence", scoped(store.KeyScopeEvidenceRead, s.listEvidence))
	mux.Handle("GET /v1/evidence/{event_id}", scoped(store.KeyScopeEvidenceRead, s.getEvidence))
	mux.Handle("POST /v1/evidence/extend", scoped(store.KeyScopeEvidenceExtend, s.extendEvidence))
	mux.Handle("POST /v1/client-tokens", key(s.createClientToken))

	cl := s.withClientToken
	mux.Handle("OPTIONS /v1/client/", s.perIP(http.HandlerFunc(s.preflight)))
	mux.Handle("POST /v1/client/gates/{key}/check", cl(s.clientCheck))
	mux.Handle("POST /v1/client/consents", cl(s.clientRecord))
	mux.Handle("POST /v1/client/consents/withdraw", cl(s.clientWithdraw))
	mux.Handle("GET /v1/client/status", cl(s.clientStatus))
	mux.Handle("GET /v1/client/documents/{key}", cl(s.clientDocument))
	mux.Handle("POST /v1/client/documents/{key}/render", cl(s.clientRender))

	mux.Handle("/v1/", s.perIP(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpx.Error(w, r, s.Log, apperr.NotFound("route"))
	})))
}

// health answers 200 when this instance can serve consent checks (its
// database is reachable) and 503 otherwise. It needs no key, so applications
// can use it in their own readiness checks.
func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	c, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	w.Header().Set("Cache-Control", "no-store")
	if err := s.Store.Pool.Ping(c); err != nil {
		httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable"})
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// importEvents brings in decisions recorded before OpenConsentry. Only an
// import key reaches it; the events are always stored as source "import".
func (s *Server) importEvents(w http.ResponseWriter, r *http.Request) error {
	var in consent.ImportInput
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	res, err := s.Consent.Import(r.Context(), scopeFrom(r.Context()), in)
	if err != nil {
		return err
	}
	status := http.StatusOK
	if res.Imported > 0 {
		status = http.StatusCreated
	}
	httpx.JSON(w, status, res)
	return nil
}

type handler func(w http.ResponseWriter, r *http.Request) error

func bearer(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
		return strings.TrimSpace(h[7:])
	}
	return ""
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request, h handler) {
	if err := h(w, r); err != nil {
		httpx.Error(w, r, s.Log, err)
	}
}

// withKey authenticates a secret key of the given purpose. An import key
// can do nothing but import, and an application key cannot import. The
// client address's limit is checked first and the key's right after the
// key is found. scope is what the route asks of a limited key (KeyScoped),
// which is refused here, before the handler, unless its list has it.
func (s *Server) withKey(purpose, scope string, h handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.admitIP(w, r) {
			return
		}
		tok := bearer(r)
		if !strings.HasPrefix(tok, "oc_live_") && !strings.HasPrefix(tok, "oc_test_") {
			httpx.Error(w, r, s.Log, apperr.Unauthorized("a secret API key is required (Authorization: Bearer oc_live_…)"))
			return
		}
		k, err := s.Store.APIKeyByHash(r.Context(), s.Store.Pool, auth.HashToken(tok))
		if err != nil {
			httpx.Error(w, r, s.Log, apperr.Unauthorized("invalid API key"))
			return
		}
		if !s.admitCredential(w, r, "key:"+k.ID.String(), "too many requests with this API key") {
			return
		}
		if k.Purpose == store.KeyScoped {
			if err := allowScoped(k, scope); err != nil {
				httpx.Error(w, r, s.Log, err)
				return
			}
		} else if k.Purpose != purpose {
			msg := "this key can only import past decisions (POST /v1/import/events)"
			if purpose == store.KeyImport {
				msg = "importing needs a key created for import"
			}
			httpx.Error(w, r, s.Log, apperr.Forbidden("%s", msg))
			return
		}
		ws, err := s.Store.WorkspaceByID(r.Context(), s.Store.Pool, k.WorkspaceID)
		if err != nil {
			httpx.Error(w, r, s.Log, err)
			return
		}
		_ = s.Store.TouchAPIKey(r.Context(), s.Store.Pool, k.ID)
		ctx := context.WithValue(r.Context(), scopeKey, consent.Scope{Workspace: ws, Mode: k.Mode, APIKeyID: k.ID})
		if k.Purpose == store.KeyScoped {
			ctx = context.WithValue(ctx, keyScopesKey, k.Scopes)
		}
		s.serve(w, r.WithContext(ctx), h)
	})
}

// allowScoped refuses a limited key on a route that asks for scope, unless
// the key has it.
func allowScoped(k store.APIKey, scope string) error {
	switch {
	case scope == noScope:
		return apperr.New(http.StatusForbidden, "insufficient_scope", "this route is closed to limited keys, whatever their scopes")
	case scope == anyScope || slices.Contains(k.Scopes, scope):
		return nil
	}
	return apperr.New(http.StatusForbidden, "insufficient_scope", "this route needs the %s scope", scope).With("required", scope)
}

func (s *Server) allowOrigin(w http.ResponseWriter, r *http.Request, ws store.Workspace) error {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return nil // not a browser cross-origin request
	}
	if !slices.Contains(ws.AllowedOrigins, strings.ToLower(origin)) {
		return apperr.Forbidden("origin %s is not allowed for this workspace", origin)
	}
	w.Header().Set("Access-Control-Allow-Origin", origin)
	w.Header().Add("Vary", "Origin")
	return nil
}

// preflight answers CORS preflight for client endpoints. The actual request
// is checked against the workspace's allowed origins.
func (s *Server) preflight(w http.ResponseWriter, r *http.Request) {
	if o := r.Header.Get("Origin"); o != "" {
		w.Header().Set("Access-Control-Allow-Origin", o)
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Idempotency-Key")
		w.Header().Set("Access-Control-Max-Age", "600")
		w.Header().Add("Vary", "Origin")
	}
	w.WriteHeader(http.StatusNoContent)
}

// withClientToken authenticates a client token. The client address's limit
// is checked first and the token's customer's right after the token is found.
func (s *Server) withClientToken(h handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.admitIP(w, r) {
			return
		}
		tok := bearer(r)
		if !strings.HasPrefix(tok, "oc_ct_") {
			httpx.Error(w, r, s.Log, apperr.Unauthorized("a client token is required"))
			return
		}
		ct, err := s.Store.ClientTokenByHash(r.Context(), s.Store.Pool, auth.HashToken(tok))
		if err != nil {
			httpx.Error(w, r, s.Log, apperr.Unauthorized("client token is invalid or expired"))
			return
		}
		if !s.admitCredential(w, r, "customer:"+ct.CustomerID.String(), "too many requests for this customer") {
			return
		}
		ws, err := s.Store.WorkspaceByID(r.Context(), s.Store.Pool, ct.WorkspaceID)
		if err != nil {
			httpx.Error(w, r, s.Log, err)
			return
		}
		if err := s.allowOrigin(w, r, ws); err != nil {
			httpx.Error(w, r, s.Log, err)
			return
		}
		cust, err := s.Store.CustomerByID(r.Context(), s.Store.Pool, ws.ID, ct.CustomerID)
		if err != nil {
			httpx.Error(w, r, s.Log, err)
			return
		}
		ctx := context.WithValue(r.Context(), scopeKey, consent.Scope{Workspace: ws, Mode: ct.Mode, IssuingKeyID: ct.APIKeyID})
		ctx = context.WithValue(ctx, customerKey, cust)
		s.serve(w, r.WithContext(ctx), h)
	})
}

// ---- documents ----

type publicDocument struct {
	Document   string    `json:"document"`
	DocumentID uuid.UUID `json:"document_id"`
	Name       string    `json:"name"`
	Kind       string    `json:"kind"`
	Category   string    `json:"category"`
	// PublicURL is the document's public page, or null when it is off.
	PublicURL   *string    `json:"public_url"`
	VersionID   uuid.UUID  `json:"version_id"`
	Version     int        `json:"version"`
	EffectiveAt *time.Time `json:"effective_at"`
	// PublishedAt is when the version was published (server clock); a
	// backdated version took effect more than a minute before it.
	PublishedAt *time.Time `json:"published_at"`
	Backdated   bool       `json:"backdated"`
	Language    string     `json:"language"`
	Languages   []string   `json:"languages"`
	Title       string     `json:"title"`
	BodyHTML    string     `json:"body_html,omitempty"`
	SHA256      string     `json:"sha256"`
	// Placeholders declares the version's placeholders; left out when it
	// has none. BodyHTML is then the template, not a text to show.
	Placeholders *placeholder.Declaration `json:"placeholders,omitempty"`
}

func (s *Server) publicDoc(r *http.Request, sc consent.Scope, d store.Document, v store.Version, lang string, body bool) (publicDocument, error) {
	ctx := r.Context()
	d.SetPublicURL(s.publicBase(r), sc.Workspace.Slug)
	cs, err := s.Store.Contents(ctx, s.Store.Pool, v.ID)
	if err != nil {
		return publicDocument{}, err
	}
	c, _ := store.PickContent(cs, consent.NormalizeLanguage(sc.Workspace, lang), sc.Workspace.DefaultLanguage)
	p := publicDocument{Document: d.Key, DocumentID: d.ID, Name: d.Name, Kind: d.Kind, Category: d.Category, PublicURL: d.PublicURL,
		VersionID: v.ID, Version: v.Number,
		EffectiveAt: v.EffectiveAt, PublishedAt: v.PublishedAt, Backdated: v.Backdated, Language: c.Language, Languages: v.Languages, Title: c.Title, SHA256: c.SHA256,
		Placeholders: v.Placeholders}
	if body {
		p.BodyHTML = c.BodyHTML
	}
	return p, nil
}

func (s *Server) listDocuments(w http.ResponseWriter, r *http.Request) error {
	sc := scopeFrom(r.Context())
	docs, err := s.Store.ListDocuments(r.Context(), s.Store.Pool, sc.Workspace.ID, false)
	if err != nil {
		return err
	}
	out := []publicDocument{}
	for _, d := range docs {
		if d.Current == nil {
			continue
		}
		p, err := s.publicDoc(r, sc, d.Document, *d.Current, r.URL.Query().Get("language"), false)
		if err != nil {
			return err
		}
		out = append(out, p)
	}
	httpx.JSON(w, 200, map[string]any{"documents": out})
	return nil
}

func (s *Server) getDocument(w http.ResponseWriter, r *http.Request) error {
	sc := scopeFrom(r.Context())
	d, err := s.Store.DocumentByKey(r.Context(), s.Store.Pool, sc.Workspace.ID, r.PathValue("key"))
	if err != nil {
		return err
	}
	v, err := s.Store.CurrentVersion(r.Context(), s.Store.Pool, d.ID)
	if err != nil {
		return err
	}
	p, err := s.publicDoc(r, sc, d, v, r.URL.Query().Get("language"), true)
	if err != nil {
		return err
	}
	httpx.JSON(w, 200, p)
	return nil
}

func (s *Server) getDocumentVersion(w http.ResponseWriter, r *http.Request) error {
	sc := scopeFrom(r.Context())
	n, err := strconv.Atoi(r.PathValue("n"))
	if err != nil {
		return apperr.NotFound("version")
	}
	d, err := s.Store.DocumentByKey(r.Context(), s.Store.Pool, sc.Workspace.ID, r.PathValue("key"))
	if err != nil {
		return err
	}
	v, err := s.Store.VersionByNumber(r.Context(), s.Store.Pool, d.ID, n)
	if err != nil {
		return err
	}
	if v.Status != "published" {
		return apperr.NotFound("version")
	}
	p, err := s.publicDoc(r, sc, d, v, r.URL.Query().Get("language"), true)
	if err != nil {
		return err
	}
	httpx.JSON(w, 200, p)
	return nil
}

func (s *Server) listGates(w http.ResponseWriter, r *http.Request) error {
	sc := scopeFrom(r.Context())
	gs, err := s.Store.ListGates(r.Context(), s.Store.Pool, sc.Workspace.ID)
	if err != nil {
		return err
	}
	type gd struct {
		Document string `json:"document"`
		Required bool   `json:"required"`
	}
	type g struct {
		Gate               string `json:"gate"`
		Name               string `json:"name"`
		RequireScrollToEnd bool   `json:"require_scroll_to_end"`
		Documents          []gd   `json:"documents"`
	}
	out := []g{}
	for _, x := range gs {
		item := g{Gate: x.Key, Name: x.Name, RequireScrollToEnd: x.RequireScrollToEnd, Documents: []gd{}}
		for _, d := range x.Documents {
			item.Documents = append(item.Documents, gd{d.DocumentKey, d.Required})
		}
		out = append(out, item)
	}
	httpx.JSON(w, 200, map[string]any{"gates": out, "theme": sc.Workspace.Appearance})
	return nil
}

// getWorkspace describes the key's workspace: its languages and the theme of
// the SDKs' consent screens.
func (s *Server) getWorkspace(w http.ResponseWriter, r *http.Request) error {
	sc := scopeFrom(r.Context())
	ws := sc.Workspace
	httpx.JSON(w, 200, map[string]any{
		"workspace": ws.Slug, "name": ws.Name, "default_language": ws.DefaultLanguage, "languages": ws.Languages,
		"theme": ws.Appearance,
		// The key's mode, and its scopes when it is a limited key.
		"mode": sc.Mode, "scopes": limitedTo(r.Context()),
	})
	return nil
}

// ---- gates and consents (server) ----

type checkBody struct {
	Customer string `json:"customer"`
	Language string `json:"language"`
}

func (s *Server) checkGate(w http.ResponseWriter, r *http.Request) error {
	var b checkBody
	if err := httpx.Decode(r, &b); err != nil {
		return err
	}
	res, err := s.Consent.CheckGate(r.Context(), scopeFrom(r.Context()), r.PathValue("key"), b.Customer, b.Language)
	if err != nil {
		return err
	}
	s.gateJSON(w, r, res)
	return nil
}

func (s *Server) record(w http.ResponseWriter, r *http.Request) error {
	var in consent.RecordInput
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	var err error
	if in.IdempotencyKey, err = idempotencyKey(r, in.IdempotencyKey); err != nil {
		return err
	}
	// A receipt for a gate carries the customer's standing on all of the
	// gate's documents, which consents:write does not open.
	if in.Gate != "" && limitedTo(r.Context()) != nil {
		return apperr.New(http.StatusForbidden, "insufficient_scope", "a limited key records decisions without a gate; leave gate out").
			With("field", "gate")
	}
	rec, err := s.Consent.Record(r.Context(), scopeFrom(r.Context()), in, "api")
	if err != nil {
		return err
	}
	if rec.Replayed && limitedTo(r.Context()) != nil {
		// The first request may have been another key's, and a replay is
		// matched without the IP and user agent: do not give them away.
		for i := range rec.Events {
			rec.Events[i].IP, rec.Events[i].UserAgent, rec.Events[i].NetworkKey = "", "", ""
		}
	}
	s.logRecorded(r, rec)
	s.receiptJSON(w, r, rec)
	return nil
}

func (s *Server) withdraw(w http.ResponseWriter, r *http.Request) error {
	var in consent.WithdrawInput
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	var err error
	if in.IdempotencyKey, err = idempotencyKey(r, in.IdempotencyKey); err != nil {
		return err
	}
	rec, err := s.Consent.Withdraw(r.Context(), scopeFrom(r.Context()), in, "api")
	if err != nil {
		return err
	}
	s.logRecorded(r, rec)
	s.receiptJSON(w, r, rec)
	return nil
}

func statusFor(rec consent.Receipt) int {
	if rec.Replayed {
		return http.StatusOK
	}
	return http.StatusCreated
}

func (s *Server) logRecorded(r *http.Request, rec consent.Receipt) {
	if rec.Replayed {
		return
	}
	for _, e := range rec.Events {
		s.Log.InfoContext(r.Context(), "consent recorded", "event", "consent."+e.Action, "workspace", scopeFrom(r.Context()).Workspace.Slug,
			"mode", string(e.Mode), "document", e.DocumentKey, "version", e.VersionNumber, "source", e.Source)
	}
}

func (s *Server) customerStatus(w http.ResponseWriter, r *http.Request) error {
	st, err := s.Consent.Status(r.Context(), scopeFrom(r.Context()), r.PathValue("id"))
	if err != nil {
		return err
	}
	httpx.JSON(w, 200, st)
	return nil
}

func (s *Server) updateCustomer(w http.ResponseWriter, r *http.Request) error {
	var p store.CustomerProfile
	if err := httpx.Decode(r, &p); err != nil {
		return err
	}
	sc := scopeFrom(r.Context())
	c, err := s.Store.UpdateCustomerProfile(r.Context(), s.Store.Pool, sc.Workspace.ID, sc.Mode, r.PathValue("id"), p)
	if err != nil {
		return err
	}
	httpx.JSON(w, 200, c)
	return nil
}

// eraseCustomer removes the customer's personal data (KVKK/GDPR erasure).
func (s *Server) eraseCustomer(w http.ResponseWriter, r *http.Request) error {
	sc := scopeFrom(r.Context())
	c, err := s.Store.CustomerByExternalID(r.Context(), s.Store.Pool, sc.Workspace.ID, sc.Mode, r.PathValue("id"))
	if err != nil {
		return err
	}
	if err := s.Consent.Erase(r.Context(), sc, c.ID, nil, "api"); err != nil {
		return err
	}
	s.Log.InfoContext(r.Context(), "customer erased", "event", "customer.erased", "workspace", sc.Workspace.Slug, "mode", string(sc.Mode))
	httpx.JSON(w, 200, map[string]any{"erased": true, "customer_id": c.ID})
	return nil
}

func (s *Server) customerEvents(w http.ResponseWriter, r *http.Request) error {
	sc := scopeFrom(r.Context())
	c, err := s.Store.CustomerByExternalID(r.Context(), s.Store.Pool, sc.Workspace.ID, sc.Mode, r.PathValue("id"))
	if err != nil {
		return err
	}
	evs, err := s.Store.CustomerEvents(r.Context(), s.Store.Pool, sc.Workspace.ID, c.ID)
	if err != nil {
		return err
	}
	if evs == nil {
		evs = []store.Event{}
	}
	var cust any = c
	if limitedTo(r.Context()) != nil {
		// evidence:read is about decisions, not the profile (display name, email).
		cust = map[string]any{"id": c.ID, "external_id": c.ExternalID, "mode": c.Mode}
	}
	httpx.JSON(w, 200, map[string]any{"customer": cust, "events": evs})
	return nil
}

func (s *Server) customerExport(w http.ResponseWriter, r *http.Request) error {
	sc := scopeFrom(r.Context())
	c, err := s.Store.CustomerByExternalID(r.Context(), s.Store.Pool, sc.Workspace.ID, sc.Mode, r.PathValue("id"))
	if err != nil {
		return err
	}
	exp, err := s.Consent.ExportCustomer(r.Context(), sc, c.ID)
	if err != nil {
		return err
	}
	if err := s.auditHeldRead(r, c.ID.String(), exp.HeldShown(), "export", nil); err != nil {
		return err
	}
	httpx.JSON(w, 200, exp)
	return nil
}

func (s *Server) createClientToken(w http.ResponseWriter, r *http.Request) error {
	var b struct {
		Customer string `json:"customer"`
	}
	if err := httpx.Decode(r, &b); err != nil {
		return err
	}
	sc := scopeFrom(r.Context())
	c, err := s.Store.EnsureCustomer(r.Context(), s.Store.Pool, sc.Workspace.ID, sc.Mode, b.Customer)
	if err != nil {
		return err
	}
	tok := auth.NewClientToken()
	exp, err := s.Store.CreateClientToken(r.Context(), s.Store.Pool, auth.HashToken(tok), c, sc.APIKeyID, s.ClientTokenTTL)
	if err != nil {
		return err
	}
	httpx.JSON(w, http.StatusCreated, map[string]any{"token": tok, "expires_at": exp, "customer": c.ExternalID, "mode": sc.Mode})
	return nil
}

// ---- client (browser) ----

func customerFrom(ctx context.Context) store.Customer { return ctx.Value(customerKey).(store.Customer) }

func (s *Server) network(r *http.Request) (string, string) {
	return httpx.ClientIP(r, s.ClientIP), r.UserAgent()
}

func (s *Server) clientCheck(w http.ResponseWriter, r *http.Request) error {
	var b struct {
		Language string `json:"language"`
	}
	if err := httpx.Decode(r, &b); err != nil {
		return err
	}
	res, err := s.Consent.CheckGate(r.Context(), scopeFrom(r.Context()), r.PathValue("key"), customerFrom(r.Context()).ExternalID, b.Language)
	if err != nil {
		return err
	}
	s.gateJSON(w, r, res)
	return nil
}

func (s *Server) clientRecord(w http.ResponseWriter, r *http.Request) error {
	var b struct {
		Gate           string                  `json:"gate"`
		Language       string                  `json:"language"`
		Decisions      []consent.DecisionInput `json:"decisions"`
		IdempotencyKey string                  `json:"idempotency_key"`
		Metadata       json.RawMessage         `json:"metadata"`
		Presentation   *consent.Presentation   `json:"presentation"`
	}
	if err := httpx.Decode(r, &b); err != nil {
		return err
	}
	var err error
	if b.IdempotencyKey, err = idempotencyKey(r, b.IdempotencyKey); err != nil {
		return err
	}
	ip, ua := s.network(r)
	rec, err := s.Consent.Record(r.Context(), scopeFrom(r.Context()), consent.RecordInput{
		Customer: customerFrom(r.Context()).ExternalID, Gate: b.Gate, Language: b.Language, Decisions: b.Decisions,
		IdempotencyKey: b.IdempotencyKey, IP: ip, UserAgent: ua, Metadata: b.Metadata, Presentation: b.Presentation,
	}, "client")
	if err != nil {
		return err
	}
	s.logRecorded(r, rec)
	s.receiptJSON(w, r, rec)
	return nil
}

func (s *Server) clientWithdraw(w http.ResponseWriter, r *http.Request) error {
	var b struct {
		Document       string          `json:"document"`
		IdempotencyKey string          `json:"idempotency_key"`
		Metadata       json.RawMessage `json:"metadata"`
	}
	if err := httpx.Decode(r, &b); err != nil {
		return err
	}
	var err error
	if b.IdempotencyKey, err = idempotencyKey(r, b.IdempotencyKey); err != nil {
		return err
	}
	ip, ua := s.network(r)
	rec, err := s.Consent.Withdraw(r.Context(), scopeFrom(r.Context()), consent.WithdrawInput{
		Customer: customerFrom(r.Context()).ExternalID, Document: b.Document, IdempotencyKey: b.IdempotencyKey,
		IP: ip, UserAgent: ua, Metadata: b.Metadata,
	}, "client")
	if err != nil {
		return err
	}
	s.logRecorded(r, rec)
	s.receiptJSON(w, r, rec)
	return nil
}

// clientDocument returns a document of the token's workspace for the app's
// own reader: GET /v1/client/documents/{key}?version=&language=.
func (s *Server) clientDocument(w http.ResponseWriter, r *http.Request) error {
	n := 0
	if v := r.URL.Query().Get("version"); v != "" {
		var err error
		if n, err = strconv.Atoi(v); err != nil || n < 1 {
			return apperr.Invalid("version must be a version number")
		}
	}
	doc, err := s.Consent.Document(r.Context(), scopeFrom(r.Context()), customerFrom(r.Context()), r.PathValue("key"),
		n, r.URL.Query().Get("language"))
	if err != nil {
		return err
	}
	doc.SetPublicURL(s.publicBase(r), scopeFrom(r.Context()).Workspace.Slug)
	httpx.JSON(w, 200, doc)
	return nil
}

func (s *Server) clientStatus(w http.ResponseWriter, r *http.Request) error {
	st, err := s.Consent.Status(r.Context(), scopeFrom(r.Context()), customerFrom(r.Context()).ExternalID)
	if err != nil {
		return err
	}
	httpx.JSON(w, 200, st)
	return nil
}

// idempotencyKey returns the request's idempotency key: idempotency_key in
// the body or the Idempotency-Key header. Both may be sent if they are the same.
func idempotencyKey(r *http.Request, body string) (string, error) {
	h := r.Header.Get("Idempotency-Key")
	switch {
	case h == "":
		return body, nil
	case body == "" || body == h:
		return h, nil
	}
	return "", apperr.Invalid("idempotency_key and the Idempotency-Key header differ")
}

// ---- renders ----

// render fills a version's placeholders for the application's server:
// POST /v1/documents/{key}/render.
func (s *Server) render(w http.ResponseWriter, r *http.Request) error {
	sc := scopeFrom(r.Context())
	if err := limit(w, s.renderKeys, sc.APIKeyID.String(), "too many renders"); err != nil {
		return err
	}
	var in consent.RenderInput
	if err := httpx.Decode(r, &in); err != nil {
		return err
	}
	res, err := s.Consent.Render(r.Context(), sc, r.PathValue("key"), in, r.Header.Get("Idempotency-Key"), nil)
	if err != nil {
		return err
	}
	s.renderJSON(w, r, res, "api")
	return nil
}

// clientRender fills a version's placeholders for a client token's customer:
// POST /v1/client/documents/{key}/render. Documents whose values come only
// from the server are refused.
func (s *Server) clientRender(w http.ResponseWriter, r *http.Request) error {
	sc, cust := scopeFrom(r.Context()), customerFrom(r.Context())
	if err := limit(w, s.renderClients, cust.ID.String(), "too many renders"); err != nil {
		return err
	}
	var b struct {
		Values   json.RawMessage `json:"values"`
		Language string          `json:"language"`
		Version  int             `json:"version"`
	}
	if err := httpx.Decode(r, &b); err != nil {
		return err
	}
	res, err := s.Consent.Render(r.Context(), sc, r.PathValue("key"),
		consent.RenderInput{Values: b.Values, Language: b.Language, Version: b.Version}, r.Header.Get("Idempotency-Key"), &cust)
	if e, ok := apperr.As(err); ok && e.Code == "rate_limited" {
		if secs, ok := e.Details["retry_after"].(int); ok {
			w.Header().Set("Retry-After", strconv.Itoa(secs))
		}
	}
	if err != nil {
		return err
	}
	s.renderJSON(w, r, res, "client")
	return nil
}

// renderJSON writes a render: 201 when it was made, 200 for a replay. The
// values and the text are never logged.
func (s *Server) renderJSON(w http.ResponseWriter, r *http.Request, res consent.RenderResult, source string) {
	status := http.StatusCreated
	if res.Replayed {
		status = http.StatusOK
	} else {
		s.Log.InfoContext(r.Context(), "document rendered", "event", "document.rendered", "workspace", scopeFrom(r.Context()).Workspace.Slug,
			"mode", string(scopeFrom(r.Context()).Mode), "document", res.Document, "version", res.Version, "language", res.Language,
			"source", source)
	}
	httpx.JSON(w, status, res)
}
