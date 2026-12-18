// Package openconsentry is a Go client for the OpenConsentry consent API.
//
// The server decides whether a customer may continue. Ask a gate before the
// protected step and continue only when the answer is allow:
//
//	oc := openconsentry.New("https://consent.example.com", os.Getenv("OPENCONSENTRY_KEY"))
//	res, err := oc.CheckGate(ctx, "signup", openconsentry.CheckInput{Customer: userID})
//	if !res.Allowed(err) {
//		// show res.Pending, then call Record with the customer's decisions
//	}
//
// Errors, timeouts and unexpected answers all count as "not allowed".
package openconsentry

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Decisions a gate can return.
const (
	DecisionAllow           = "allow"
	DecisionConsentRequired = "consent_required"
)

// Actions a customer can take on a document.
const (
	Accept  = "accept"
	Decline = "decline"
)

// Document categories. Only contracts and notices may be accepted through
// clickwrap; consent always needs an explicit decision.
const (
	CategoryConsent  = "consent"
	CategoryContract = "contract"
	CategoryNotice   = "notice"
)

// Presentation methods (Presentation.Method).
const (
	PresentationExplicit  = "explicit"
	PresentationClickwrap = "clickwrap"
)

// Client talks to one OpenConsentry server with one secret API key. The key
// decides the workspace and mode (live or test). Never ship it to a browser or
// mobile app; use CreateClientToken for those.
type Client struct {
	baseURL string
	key     string
	http    *http.Client
}

// Option configures a Client.
type Option func(*Client)

// WithHTTPClient replaces the default HTTP client (5 second timeout per attempt;
// a failed attempt is retried once).
func WithHTTPClient(h *http.Client) Option { return func(c *Client) { c.http = h } }

// New returns a client for baseURL (for example https://consent.example.com)
// using a secret key (oc_live_… or oc_test_…).
func New(baseURL, key string, opts ...Option) *Client {
	c := &Client{baseURL: strings.TrimRight(baseURL, "/"), key: key, http: &http.Client{Timeout: 5 * time.Second}}
	for _, o := range opts {
		o(c)
	}
	return c
}

// Error is an error answer from the server.
type Error struct {
	Status  int            `json:"-"`
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Details map[string]any `json:"details,omitempty"`
}

func (e *Error) Error() string {
	return fmt.Sprintf("openconsentry: %d %s: %s", e.Status, e.Code, e.Message)
}

// IsCode reports whether err is a server error with the given code, such as
// "not_found" or "version_mismatch".
func IsCode(err error, code string) bool {
	var e *Error
	return errors.As(err, &e) && e.Code == code
}

// Document is a document version as shown to a customer.
type Document struct {
	Document   string `json:"document"`
	DocumentID string `json:"document_id"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	// Category is CategoryConsent, CategoryContract or CategoryNotice.
	Category    string     `json:"category"`
	Required    bool       `json:"required"`
	Status      string     `json:"status"` // missing, outdated, accepted, declined, withdrawn
	VersionID   string     `json:"version_id"`
	Version     int        `json:"version"`
	EffectiveAt *time.Time `json:"effective_at"`
	// PublishedAt is when the version was published, by the server clock.
	PublishedAt *time.Time `json:"published_at"`
	// Backdated is true when EffectiveAt is more than a minute before
	// PublishedAt: the text of an earlier system, published here later.
	Backdated bool     `json:"backdated"`
	Language  string   `json:"language"`
	Languages []string `json:"languages,omitempty"`
	Title     string   `json:"title"`
	BodyHTML  string   `json:"body_html,omitempty"`
	SHA256    string   `json:"sha256"`
	// AcceptedVersion is the version the customer last accepted, if any.
	AcceptedVersion *int `json:"accepted_version,omitempty"`
	// PublicURL is the document's public page, or nil while its public link
	// is off or the server has no OC_PUBLIC_URL.
	PublicURL *string `json:"public_url"`
}

// GateResult is the server's answer for a gate.
type GateResult struct {
	Decision        string     `json:"decision"`
	Gate            string     `json:"gate"`
	Customer        string     `json:"customer"`
	Mode            string     `json:"mode"`
	Language        string     `json:"language"`
	Pending         []Document `json:"pending"`
	OptionalPending []Document `json:"optional_pending"`
	Documents       []Document `json:"documents"`
	CheckedAt       time.Time  `json:"checked_at"`
	// Theme is the workspace's appearance for consent screens: only the
	// values set in the panel.
	Theme Theme `json:"theme"`
	// RequireScrollToEnd is the gate's setting: a document's checkbox
	// unlocks only once the customer reached the end of its text. Your
	// screen may override it; send the rule you applied as
	// Presentation.ScrollRequired.
	RequireScrollToEnd bool `json:"require_scroll_to_end"`
}

// Theme is a workspace's appearance for consent screens. Only the values set
// in the panel are filled; the rest are zero.
type Theme struct {
	Light *ThemeColors `json:"light,omitempty"`
	Dark  *ThemeColors `json:"dark,omitempty"`
	// CornerRadius is in dp, pt or px: 0 to 24.
	CornerRadius *float64 `json:"corner_radius,omitempty"`
	// FontFamily names a font the app already has.
	FontFamily string `json:"font_family,omitempty"`
}

// ThemeColors are the colour tokens of one mode, each "#RRGGBB" or empty
// when not set.
type ThemeColors struct {
	Accent           string `json:"accent,omitempty"`
	AccentForeground string `json:"accent_foreground,omitempty"`
	Background       string `json:"background,omitempty"`
	Surface          string `json:"surface,omitempty"`
	Text             string `json:"text,omitempty"`
	SecondaryText    string `json:"secondary_text,omitempty"`
	Border           string `json:"border,omitempty"`
	Error            string `json:"error,omitempty"`
}

// Allowed reports whether the customer may continue. It is false unless the
// check succeeded and the server answered allow, so callers fail closed:
//
//	res, err := oc.CheckGate(ctx, "checkout", in)
//	if !res.Allowed(err) { … }
func (r *GateResult) Allowed(err error) bool {
	return err == nil && r != nil && r.Decision == DecisionAllow
}

// CheckInput identifies the customer for a gate check.
type CheckInput struct {
	Customer string `json:"customer"`           // your own user id
	Language string `json:"language,omitempty"` // e.g. "tr" or "en-GB"; default: the workspace default
}

// CheckGate asks whether the customer may pass the gate.
func (c *Client) CheckGate(ctx context.Context, gate string, in CheckInput) (*GateResult, error) {
	var out GateResult
	if err := c.do(ctx, http.MethodPost, "/v1/gates/"+url.PathEscape(gate)+"/check", in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Decision is a customer's answer to one document version. Copy VersionID and
// SHA256 from the Document you showed; the server rejects a decision on text
// the customer did not see. For a document with placeholders, set RenderID to
// the Render you showed instead (see AcceptingRender).
type Decision struct {
	Document  string `json:"document"`
	VersionID string `json:"version_id,omitempty"`
	SHA256    string `json:"sha256,omitempty"`
	Action    string `json:"action"` // Accept or Decline
	// RenderID names the server render shown. VersionID and SHA256 may then
	// be left out; if set, they must be the render's (SHA256 is then its
	// RenderedSHA256).
	RenderID string `json:"render_id,omitempty"`
}

// Accepting returns an accept decision for a shown document.
func Accepting(d Document) Decision {
	return Decision{Document: d.Document, VersionID: d.VersionID, SHA256: d.SHA256, Action: Accept}
}

// Declining returns a decline decision for a shown document.
func Declining(d Document) Decision {
	return Decision{Document: d.Document, VersionID: d.VersionID, SHA256: d.SHA256, Action: Decline}
}

// AcceptingRender returns an accept decision for a shown render.
func AcceptingRender(r *Render) Decision {
	return Decision{Document: r.Document, RenderID: r.RenderID, Action: Accept}
}

// DecliningRender returns a decline decision for a shown render.
func DecliningRender(r *Render) Decision {
	return Decision{Document: r.Document, RenderID: r.RenderID, Action: Decline}
}

// Money is the value of a money placeholder: an amount in minor units (kuruş,
// cents) and an ISO 4217 currency code.
type Money struct {
	Minor    int64  `json:"minor"`
	Currency string `json:"currency"`
}

// RenderOptions are the optional parts of a render request.
type RenderOptions struct {
	// Customer binds the render to a customer: a decision with it must be
	// theirs. Documents whose values come only from the server (contracts,
	// by default) need it.
	Customer string
	// Version is a version number that has taken effect; 0 is the version in
	// effect now.
	Version int
	// IdempotencyKey makes retries safe: the same key with the same request
	// returns the same render while it can be used. Generated when empty.
	IdempotencyKey string
}

// Render is a document version filled in by the server. Show HTML exactly as
// it is, byte for byte, then record the decision with AcceptingRender or
// DecliningRender before ExpiresAt. A render is good for one decision.
type Render struct {
	RenderID       string    `json:"render_id"`
	HTML           string    `json:"html"`
	RenderedSHA256 string    `json:"rendered_sha256"` // hex SHA-256 of HTML's UTF-8 bytes
	Document       string    `json:"document"`
	VersionID      string    `json:"version_id"`
	Version        int       `json:"version"`
	Language       string    `json:"language"` // the content's language, after the fallback
	ExpiresAt      time.Time `json:"expires_at"`
}

// Render fills the placeholders of a document's version with values (a map
// or struct that encodes to a JSON object; use Money for money values) in
// language, or the workspace default when that language has no text.
func (c *Client) Render(ctx context.Context, key string, values any, language string, opts *RenderOptions) (*Render, error) {
	var o RenderOptions
	if opts != nil {
		o = *opts
	}
	if o.IdempotencyKey == "" {
		o.IdempotencyKey = newKey()
	}
	if values == nil {
		values = map[string]any{}
	}
	body := struct {
		Values   any    `json:"values"`
		Language string `json:"language,omitempty"`
		Version  int    `json:"version,omitempty"`
		Customer string `json:"customer,omitempty"`
	}{values, language, o.Version, o.Customer}
	var out Render
	if err := c.doWith(ctx, http.MethodPost, "/v1/documents/"+url.PathEscape(key)+"/render", body, &out,
		map[string]string{"Idempotency-Key": o.IdempotencyKey}); err != nil {
		return nil, err
	}
	return &out, nil
}

// RecordInput records a customer's decisions.
type RecordInput struct {
	Customer  string     `json:"customer"`
	Gate      string     `json:"gate,omitempty"`
	Language  string     `json:"language,omitempty"`
	Decisions []Decision `json:"decisions"`
	// IdempotencyKey makes retries safe: the same key with the same body
	// returns the first receipt. Generated when empty.
	IdempotencyKey string `json:"idempotency_key"`
	// IP and UserAgent of the customer's request, kept as evidence.
	IP        string          `json:"ip,omitempty"`
	UserAgent string          `json:"user_agent,omitempty"`
	Metadata  json.RawMessage `json:"metadata,omitempty"`
	// Presentation says how the decisions were asked for and is stored with
	// each event as evidence. Optional: without it nothing about the
	// presentation is stored.
	Presentation *Presentation `json:"presentation,omitempty"`
}

// Presentation is how your application presented the decisions of one
// Record call. With PresentationClickwrap every decision must be Accept and
// every document a contract or notice; otherwise the server answers 422
// consent_requires_explicit and records nothing.
type Presentation struct {
	// Method is PresentationExplicit (the customer decided about each
	// document) or PresentationClickwrap (they pressed the button that
	// completes an action, such as "Buy").
	Method string `json:"method"`
	// ActionLabel is the button's words exactly as shown, at most 80
	// characters. Required for clickwrap.
	ActionLabel string `json:"action_label"`
	// Surface names where the decision was made, such as "paywall": at
	// most 40 of a-z, 0-9, _ and -.
	Surface string `json:"surface"`
	// OpenedDocuments lists the keys of the documents the customer opened;
	// each must be one of the request's decisions. Sent as [] when nil.
	OpenedDocuments []string `json:"opened_documents"`
	// ScrolledDocuments lists the keys of the opened documents whose end
	// the customer reached in the reader. Leave it nil when your screen does
	// not track scrolling; a pointer to an empty slice means none was read
	// to the end.
	ScrolledDocuments *[]string `json:"scrolled_documents,omitempty"`
	// ScrollRequired is whether the screen required reading to the end
	// before accepting (the gate's RequireScrollToEnd or your override).
	// Optional; the server records it and does not enforce it.
	ScrollRequired *bool `json:"scroll_required,omitempty"`
}

// Event is one recorded decision in the evidence chain.
type Event struct {
	ID           string          `json:"id"`
	Seq          int64           `json:"seq"`
	Mode         string          `json:"mode"`
	Customer     string          `json:"customer"`
	Document     string          `json:"document"`
	VersionID    string          `json:"version_id"`
	Version      int             `json:"version"`
	Language     string          `json:"language"`
	SHA256       string          `json:"sha256"`
	Action       string          `json:"action"` // accepted, declined, withdrawn
	Gate         string          `json:"gate"`
	Source       string          `json:"source"`
	IP           string          `json:"ip"`
	UserAgent    string          `json:"user_agent"`
	Metadata     json.RawMessage `json:"metadata"`
	OccurredAt   time.Time       `json:"occurred_at"`
	RecordedAt   time.Time       `json:"recorded_at"`
	PrevHash     string          `json:"prev_hash"`
	Hash         string          `json:"hash"`
	Canonical    string          `json:"canonical"`
	DocumentName string          `json:"document_name"`
	GateName     string          `json:"gate_name"`
	// RenderedHash and ValuesHash are set on decisions recorded with a render.
	RenderedHash string `json:"rendered_hash,omitempty"`
	ValuesHash   string `json:"values_hash,omitempty"`
	// HMACs of the personal fields, which the chain covers instead of the
	// values themselves.
	SubjectHash  string `json:"subject_hash"`
	IPHash       string `json:"ip_hash"`
	UAHash       string `json:"ua_hash"`
	MetadataHash string `json:"metadata_hash"`
	// NetworkErasedAt and PersonalErasedAt are when the network data (IP,
	// user agent) and the other personal data were erased; nil until then.
	NetworkErasedAt  *time.Time `json:"network_erased_at"`
	PersonalErasedAt *time.Time `json:"personal_erased_at"`
	// For imported decisions (Source "import"): the source system, the HMAC
	// of the system and the source id that the chain holds, and the source
	// id itself, which is empty once the customer is erased.
	ImportSystem string `json:"import_system,omitempty"`
	ImportRef    string `json:"import_ref,omitempty"`
	ImportID     string `json:"import_id,omitempty"`
	// Set only on decisions recorded with a Presentation. DocumentOpened
	// says whether this event's document was among OpenedDocuments;
	// DocumentScrolledToEnd is set only when the request listed
	// ScrolledDocuments, and ScrollRequired only when it was sent.
	PresentationMethod    string `json:"presentation_method,omitempty"`
	ActionLabel           string `json:"action_label,omitempty"`
	Surface               string `json:"surface,omitempty"`
	DocumentOpened        *bool  `json:"document_opened,omitempty"`
	DocumentScrolledToEnd *bool  `json:"document_scrolled_to_end,omitempty"`
	ScrollRequired        *bool  `json:"scroll_required,omitempty"`
	// PresentationText says the same in one sentence, for display; it is
	// not evidence.
	PresentationText string `json:"presentation_text,omitempty"`
}

// Receipt is the result of recording decisions.
type Receipt struct {
	Events   []Event     `json:"events"`
	Replayed bool        `json:"replayed"` // true when an earlier identical request was returned
	Gate     *GateResult `json:"gate,omitempty"`
}

// Record stores the customer's decisions as evidence. When Gate is set, the
// receipt also carries the gate's answer after the decisions.
func (c *Client) Record(ctx context.Context, in RecordInput) (*Receipt, error) {
	if in.IdempotencyKey == "" {
		in.IdempotencyKey = newKey()
	}
	if p := in.Presentation; p != nil && p.OpenedDocuments == nil {
		cp := *p
		cp.OpenedDocuments = []string{}
		in.Presentation = &cp
	}
	var out Receipt
	if err := c.do(ctx, http.MethodPost, "/v1/consents", in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// WithdrawInput withdraws a customer's acceptance of a document.
type WithdrawInput struct {
	Customer       string          `json:"customer"`
	Document       string          `json:"document"`
	IdempotencyKey string          `json:"idempotency_key"`
	IP             string          `json:"ip,omitempty"`
	UserAgent      string          `json:"user_agent,omitempty"`
	Metadata       json.RawMessage `json:"metadata,omitempty"`
}

// Withdraw records that the customer withdrew their acceptance.
func (c *Client) Withdraw(ctx context.Context, in WithdrawInput) (*Receipt, error) {
	if in.IdempotencyKey == "" {
		in.IdempotencyKey = newKey()
	}
	var out Receipt
	if err := c.do(ctx, http.MethodPost, "/v1/consents/withdraw", in, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Customer is a person in your application, known by your own id.
type Customer struct {
	ID          string     `json:"id"`
	Mode        string     `json:"mode"`
	ExternalID  string     `json:"external_id"`
	DisplayName string     `json:"display_name"`
	Email       string     `json:"email"`
	ErasedAt    *time.Time `json:"erased_at"`
	CreatedAt   time.Time  `json:"created_at"`
	LastSeenAt  time.Time  `json:"last_seen_at"`
}

// DocumentState is a customer's latest decision on one document.
type DocumentState struct {
	DocumentID     string     `json:"document_id"`
	DocumentKey    string     `json:"document_key"`
	DocumentName   string     `json:"document_name"`
	Action         string     `json:"action"` // accepted, declined, withdrawn, or "" when never decided
	VersionID      *string    `json:"version_id"`
	VersionNumber  *int       `json:"version_number"`
	CurrentVersion *int       `json:"current_version"`
	IsCurrent      bool       `json:"is_current"` // accepted the version in effect now
	DecidedAt      *time.Time `json:"decided_at"`
}

// CustomerStatus is which version of each document a customer accepted.
type CustomerStatus struct {
	Customer  Customer        `json:"customer"`
	Documents []DocumentState `json:"documents"`
}

// Customer returns the customer's state for every document.
func (c *Client) Customer(ctx context.Context, id string) (*CustomerStatus, error) {
	var out CustomerStatus
	if err := c.do(ctx, http.MethodGet, "/v1/customers/"+url.PathEscape(id), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Profile is optional display data shown in the panel. Nil fields are left as they are.
type Profile struct {
	DisplayName *string `json:"display_name,omitempty"`
	Email       *string `json:"email,omitempty"`
}

// UpdateCustomer creates the customer if needed and sets their profile.
func (c *Client) UpdateCustomer(ctx context.Context, id string, p Profile) (*Customer, error) {
	var out Customer
	if err := c.do(ctx, http.MethodPut, "/v1/customers/"+url.PathEscape(id), p, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// EraseCustomer removes the customer's personal data. Their decisions stay in
// the evidence chain but can no longer be linked to them. It cannot be undone.
func (c *Client) EraseCustomer(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/v1/customers/"+url.PathEscape(id), nil, nil)
}

// CustomerEvents returns every decision the customer made, oldest first.
func (c *Client) CustomerEvents(ctx context.Context, id string) ([]Event, error) {
	var out struct {
		Events []Event `json:"events"`
	}
	if err := c.do(ctx, http.MethodGet, "/v1/customers/"+url.PathEscape(id)+"/events", nil, &out); err != nil {
		return nil, err
	}
	return out.Events, nil
}

// ExportCustomer returns the customer's evidence bundle as JSON, including
// the chain verification, for a data-subject request or an audit.
func (c *Client) ExportCustomer(ctx context.Context, id string) (json.RawMessage, error) {
	var out json.RawMessage
	if err := c.do(ctx, http.MethodGet, "/v1/customers/"+url.PathEscape(id)+"/export", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// ImportEvent is one decision recorded by a previous system.
type ImportEvent struct {
	ID         string          `json:"id"` // the decision's id in the source system
	Customer   string          `json:"customer"`
	Document   string          `json:"document"`
	Version    int             `json:"version"` // a published version number
	Action     string          `json:"action"`  // accepted | declined | withdrawn
	OccurredAt time.Time       `json:"occurred_at"`
	Language   string          `json:"language,omitempty"`
	Gate       string          `json:"gate,omitempty"`
	IP         string          `json:"ip,omitempty"`
	UserAgent  string          `json:"user_agent,omitempty"`
	Metadata   json.RawMessage `json:"metadata,omitempty"`
}

// ImportResult reports each event's outcome in request order.
type ImportResult struct {
	Imported int `json:"imported"`
	Existing int `json:"existing"`
	Events   []struct {
		ID      string `json:"id"`
		Status  string `json:"status"` // imported | existing
		EventID string `json:"event_id"`
		Seq     int64  `json:"seq"`
	} `json:"events"`
}

// ImportEvents imports past decisions. It needs a key created for import.
// At most 1000 events per call; re-sending the same ids stores nothing new.
func (c *Client) ImportEvents(ctx context.Context, system string, events []ImportEvent) (*ImportResult, error) {
	var out ImportResult
	body := struct {
		System string        `json:"system"`
		Events []ImportEvent `json:"events"`
	}{system, events}
	if err := c.do(ctx, http.MethodPost, "/v1/import/events", body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ClientToken lets a browser or mobile app check gates and record decisions
// for one customer, for a short time, without the secret key.
type ClientToken struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
	Customer  string    `json:"customer"`
	Mode      string    `json:"mode"`
}

// CreateClientToken issues a short-lived token for the customer. Pass it to
// the browser SDK; it works only from the workspace's allowed origins.
func (c *Client) CreateClientToken(ctx context.Context, customer string) (*ClientToken, error) {
	var out ClientToken
	if err := c.do(ctx, http.MethodPost, "/v1/client-tokens", map[string]string{"customer": customer}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Documents lists the documents in effect, without their text.
func (c *Client) Documents(ctx context.Context, language string) ([]Document, error) {
	var out struct {
		Documents []Document `json:"documents"`
	}
	if err := c.do(ctx, http.MethodGet, "/v1/documents"+langQuery(language), nil, &out); err != nil {
		return nil, err
	}
	return out.Documents, nil
}

// Document returns the version of a document in effect, with its text.
func (c *Client) Document(ctx context.Context, key, language string) (*Document, error) {
	var out Document
	if err := c.do(ctx, http.MethodGet, "/v1/documents/"+url.PathEscape(key)+langQuery(language), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DocumentVersion returns a specific published version, with its text.
func (c *Client) DocumentVersion(ctx context.Context, key string, version int, language string) (*Document, error) {
	var out Document
	p := fmt.Sprintf("/v1/documents/%s/versions/%d", url.PathEscape(key), version)
	if err := c.do(ctx, http.MethodGet, p+langQuery(language), nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func langQuery(l string) string {
	if l == "" {
		return ""
	}
	return "?language=" + url.QueryEscape(l)
}

// do sends a request and retries it once after a dropped connection, a
// timeout or an unavailable server. Writes carry an idempotency key, so a
// retry never records twice.
func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	return c.doWith(ctx, method, path, body, out, nil)
}

// doWith is do with extra request headers.
func (c *Client) doWith(ctx context.Context, method, path string, body, out any, headers map[string]string) error {
	var payload []byte
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		payload = b
	}
	err := c.once(ctx, method, path, payload, out, headers)
	if err == nil || !retryable(err) || ctx.Err() != nil {
		return err
	}
	return c.once(ctx, method, path, payload, out, headers)
}

func retryable(err error) bool {
	var e *Error
	if errors.As(err, &e) {
		return e.Status == http.StatusBadGateway || e.Status == http.StatusServiceUnavailable || e.Status == http.StatusGatewayTimeout
	}
	var de *decodeError
	return !errors.As(err, &de)
}

type decodeError struct{ err error }

func (e *decodeError) Error() string { return e.err.Error() }
func (e *decodeError) Unwrap() error { return e.err }

func (c *Client) once(ctx context.Context, method, path string, payload []byte, out any, headers map[string]string) error {
	var rd io.Reader
	if payload != nil {
		rd = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("Accept", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if rd != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		var eb struct {
			Error Error `json:"error"`
		}
		_ = json.Unmarshal(raw, &eb)
		eb.Error.Status = resp.StatusCode
		if eb.Error.Code == "" {
			eb.Error.Code = "http_error"
			eb.Error.Message = http.StatusText(resp.StatusCode)
		}
		return &eb.Error
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return &decodeError{fmt.Errorf("openconsentry: decode %s %s: %w", method, path, err)}
	}
	return nil
}

func newKey() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
