// Package consent implements gate decisions and recording of consent decisions.
package consent

import (
	"bytes"
	"context"
	"crypto/hmac"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kodbrew/openconsentry/internal/apperr"
	"github.com/kodbrew/openconsentry/internal/placeholder"
	"github.com/kodbrew/openconsentry/internal/store"
)

// Service evaluates gates and records decisions.
type Service struct {
	Store *store.Store
}

// Scope is the authenticated workspace and mode of a request.
type Scope struct {
	Workspace store.Workspace
	Mode      store.Mode
	// APIKeyID is the server key behind the request (zero for client tokens).
	APIKeyID uuid.UUID
	// IssuingKeyID is, for a client token, the server key that issued it.
	IssuingKeyID uuid.UUID
}

// Decision values.
const (
	Allow           = "allow"
	ConsentRequired = "consent_required"
)

// Document statuses for a customer.
const (
	StatusAccepted  = "accepted"
	StatusMissing   = "missing"
	StatusOutdated  = "outdated"
	StatusDeclined  = "declined"
	StatusWithdrawn = "withdrawn"
)

// DocumentView is a document version as shown to an end user.
type DocumentView struct {
	Document   string    `json:"document"`
	DocumentID uuid.UUID `json:"document_id"`
	Name       string    `json:"name"`
	Kind       string    `json:"kind"`
	// Category is consent, contract or notice: whether the document may be
	// accepted through clickwrap.
	Category    string    `json:"category"`
	Required    bool      `json:"required"`
	Status      string    `json:"status"`
	VersionID   uuid.UUID `json:"version_id"`
	Version     int       `json:"version"`
	EffectiveAt time.Time `json:"effective_at"`
	// PublishedAt is when the version was published (server clock). It is
	// earlier than EffectiveAt for a scheduled version and later for a
	// backdated one: a text an earlier system showed, published here later.
	PublishedAt time.Time `json:"published_at"`
	Backdated   bool      `json:"backdated"`
	Language    string    `json:"language"`
	Title       string    `json:"title"`
	BodyHTML    string    `json:"body_html,omitempty"`
	SHA256      string    `json:"sha256"`
	// AcceptedVersion is the version the customer last accepted, if any.
	AcceptedVersion *int `json:"accepted_version,omitempty"`
	// PublicURL is the document's public page, or null when its public link
	// is off. Filled by the HTTP layer (SetPublicURLs), which knows the base.
	PublicURL *string `json:"public_url"`
	// Placeholders declares the version's {{name}} placeholders; left out
	// when it has none. BodyHTML is then the template, not a text to show:
	// only a server render fills it.
	Placeholders *placeholder.Declaration `json:"placeholders,omitempty"`
	publicSlug   *string
}

// SetPublicURL fills PublicURL from base (OC_PUBLIC_URL) and the workspace's
// slug. With no base it stays null.
func (v *DocumentView) SetPublicURL(base, workspaceSlug string) {
	v.PublicURL = nil
	if v.publicSlug != nil && base != "" {
		u := base + store.PublicPath(workspaceSlug, *v.publicSlug)
		v.PublicURL = &u
	}
}

// GateResult is the answer to a gate check.
type GateResult struct {
	Decision        string         `json:"decision"`
	Gate            string         `json:"gate"`
	Customer        string         `json:"customer"`
	Mode            store.Mode     `json:"mode"`
	Language        string         `json:"language"`
	Pending         []DocumentView `json:"pending"`
	OptionalPending []DocumentView `json:"optional_pending"`
	Documents       []DocumentView `json:"documents"`
	CheckedAt       time.Time      `json:"checked_at"`
	// Theme is the workspace's appearance for the SDKs' consent screens:
	// only the keys that are set, {} when none.
	Theme store.Appearance `json:"theme"`
	// RequireScrollToEnd is the gate's setting: the reader unlocks a
	// document's checkbox only at the end of its text. An app may override it.
	RequireScrollToEnd bool `json:"require_scroll_to_end"`
}

// SetPublicURLs fills public_url on every document of the result.
func (g *GateResult) SetPublicURLs(base, workspaceSlug string) {
	for _, l := range [][]DocumentView{g.Pending, g.OptionalPending, g.Documents} {
		for i := range l {
			l[i].SetPublicURL(base, workspaceSlug)
		}
	}
}

// resolvedDoc is a document with its current version and the content in the requested language.
type resolvedDoc struct {
	doc     store.Document
	version store.Version
	content store.Content
}

func (s *Service) resolve(ctx context.Context, q store.Q, ws store.Workspace, documentID uuid.UUID, lang string) (resolvedDoc, error) {
	return s.resolveAt(ctx, q, ws, documentID, lang, s.Store.Now())
}

// resolveAt is resolve for the version in effect at a given time.
func (s *Service) resolveAt(ctx context.Context, q store.Q, ws store.Workspace, documentID uuid.UUID, lang string, at time.Time) (resolvedDoc, error) {
	d, err := s.Store.DocumentByID(ctx, q, ws.ID, documentID)
	if err != nil {
		return resolvedDoc{}, err
	}
	v, err := s.Store.CurrentVersionAt(ctx, q, d.ID, at)
	if err != nil {
		if apperr.Is(err, "not_found") {
			return resolvedDoc{doc: d}, apperr.New(http.StatusConflict, "document_unpublished", "document %q has no version in effect", d.Key).
				With("document", d.Key)
		}
		return resolvedDoc{}, err
	}
	cs, err := s.Store.Contents(ctx, q, v.ID)
	if err != nil {
		return resolvedDoc{}, err
	}
	c, ok := store.PickContent(cs, lang, ws.DefaultLanguage)
	if !ok {
		return resolvedDoc{}, apperr.New(http.StatusConflict, "document_unpublished", "document %q has no content", d.Key)
	}
	return resolvedDoc{doc: d, version: v, content: c}, nil
}

func view(r resolvedDoc, required bool, status string, withBody bool) DocumentView {
	v := DocumentView{
		Document: r.doc.Key, DocumentID: r.doc.ID, Name: r.doc.Name, Kind: r.doc.Kind, Category: r.doc.Category,
		Required: required, Status: status, publicSlug: r.doc.PublicSlugIfOn(),
		VersionID: r.version.ID, Version: r.version.Number, EffectiveAt: *r.version.EffectiveAt,
		PublishedAt: *r.version.PublishedAt, Backdated: r.version.Backdated,
		Language: r.content.Language, Title: r.content.Title, SHA256: r.content.SHA256,
		Placeholders: r.version.Placeholders,
	}
	if withBody {
		v.BodyHTML = r.content.BodyHTML
	}
	return v
}

// NormalizeLanguage returns lang if the workspace supports it, else the default language.
func NormalizeLanguage(ws store.Workspace, lang string) string {
	lang = strings.ToLower(strings.TrimSpace(lang))
	if len(lang) > 2 {
		lang = lang[:2] // "tr-TR" -> "tr"
	}
	for _, l := range ws.Languages {
		if l == lang {
			return l
		}
	}
	return ws.DefaultLanguage
}

// CheckGate evaluates a gate for a customer. It fails closed: any error is returned, never "allow".
func (s *Service) CheckGate(ctx context.Context, sc Scope, gateKey, externalID, lang string) (GateResult, error) {
	var res GateResult
	err := s.Store.Tx(ctx, func(tx pgx.Tx) error {
		var err error
		res, err = s.checkGate(ctx, tx, sc, gateKey, externalID, lang)
		return err
	})
	return res, err
}

// CheckGateTx evaluates a gate inside the caller's transaction.
func (s *Service) CheckGateTx(ctx context.Context, q store.Q, sc Scope, gateKey, externalID, lang string) (GateResult, error) {
	return s.checkGate(ctx, q, sc, gateKey, externalID, lang)
}

func (s *Service) checkGate(ctx context.Context, q store.Q, sc Scope, gateKey, externalID, lang string) (GateResult, error) {
	g, err := s.Store.GateByKey(ctx, q, sc.Workspace.ID, gateKey)
	if err != nil {
		return GateResult{}, err
	}
	// A gate without documents asks for nothing. Letting everyone through would
	// hide the mistake, so it fails closed like a gate whose text is missing.
	if len(g.Documents) == 0 {
		return GateResult{}, apperr.New(http.StatusConflict, "gate_misconfigured", "gate %q has no documents", g.Key)
	}
	cust, err := s.Store.EnsureCustomer(ctx, q, sc.Workspace.ID, sc.Mode, externalID)
	if err != nil {
		return GateResult{}, err
	}
	lang = NormalizeLanguage(sc.Workspace, lang)
	res := GateResult{
		Gate: g.Key, Customer: cust.ExternalID, Mode: sc.Mode, Language: lang, CheckedAt: s.Store.Now(),
		Pending: []DocumentView{}, OptionalPending: []DocumentView{}, Documents: []DocumentView{},
		Theme: sc.Workspace.Appearance, RequireScrollToEnd: g.RequireScrollToEnd,
	}
	for _, gd := range g.Documents {
		r, err := s.resolve(ctx, q, sc.Workspace, gd.DocumentID, lang)
		if err != nil {
			if apperr.Is(err, "document_unpublished") {
				if gd.Required {
					return GateResult{}, apperr.New(http.StatusConflict, "gate_misconfigured",
						"gate %q requires document %q which has no version in effect", g.Key, gd.DocumentKey).
						With("document", gd.DocumentKey)
				}
				continue // an unpublished optional document is simply not offered
			}
			return GateResult{}, err
		}
		action, versionID, _, err := s.Store.LatestDecision(ctx, q, cust.ID, gd.DocumentID)
		if err != nil {
			return GateResult{}, err
		}
		status := statusOf(action, versionID, r.version.ID)
		dv := view(r, gd.Required, status, false)
		if action == "accepted" {
			n := 0
			if v, err := s.Store.VersionByID(ctx, q, gd.DocumentID, versionID); err == nil {
				n = v.Number
				dv.AcceptedVersion = &n
			}
		}
		res.Documents = append(res.Documents, dv)
		if status == StatusAccepted {
			continue
		}
		pv := view(r, gd.Required, status, true)
		pv.AcceptedVersion = dv.AcceptedVersion
		if gd.Required {
			res.Pending = append(res.Pending, pv)
		} else if status == StatusMissing || status == StatusOutdated {
			// Optional: offer once per version. A decline or withdrawal is respected until a new version.
			res.OptionalPending = append(res.OptionalPending, pv)
		}
	}
	res.Decision = Allow
	if len(res.Pending) > 0 {
		res.Decision = ConsentRequired
	}
	return res, nil
}

// statusOf is a customer's status for a document whose version in effect is
// current, from their latest decision (action and version).
func statusOf(action string, versionID, current uuid.UUID) string {
	switch {
	case action == "accepted" && versionID == current:
		return StatusAccepted
	case action == "accepted":
		return StatusOutdated
	case action == "declined" && versionID == current:
		return StatusDeclined
	case action == "withdrawn":
		return StatusWithdrawn
	}
	return StatusMissing // nothing yet, or declined an older version: ask about the new one
}

// VersionInfo is one version of a document that has taken effect.
type VersionInfo struct {
	Version     int       `json:"version"`
	EffectiveAt time.Time `json:"effective_at"`
	Languages   []string  `json:"languages"`
}

// ClientDocument is a document as an app reads it for its own reader: the
// version asked for (or the one in effect) with its text, and every version
// that has taken effect, newest first.
type ClientDocument struct {
	DocumentView
	Versions []VersionInfo `json:"versions"`
	// Theme is the workspace's appearance, as on a gate check.
	Theme store.Appearance `json:"theme"`
}

// Document reads a document of the scope's workspace for a customer: the
// version in effect now, or version n (> 0) if it has taken effect, in lang
// or the default language. Archived documents, drafts and scheduled versions
// are not found. Status and AcceptedVersion describe the customer's decision
// about the version in effect; Required is false, since no gate is involved.
func (s *Service) Document(ctx context.Context, sc Scope, cust store.Customer, key string, n int, lang string) (ClientDocument, error) {
	var out ClientDocument
	err := s.Store.Snapshot(ctx, func(tx pgx.Tx) error {
		d, err := s.Store.DocumentByKey(ctx, tx, sc.Workspace.ID, key)
		if err != nil {
			return err
		}
		if d.ArchivedAt != nil {
			return apperr.NotFound("document")
		}
		vs, err := s.Store.EffectiveVersions(ctx, tx, d.ID, s.Store.Now())
		if err != nil {
			return err
		}
		if len(vs) == 0 {
			return apperr.NotFound("document")
		}
		shown := vs[0]
		if n != 0 {
			found := false
			for _, v := range vs {
				if v.Number == n {
					shown, found = v, true
				}
			}
			if !found {
				return apperr.NotFound("version")
			}
		}
		cs, err := s.Store.Contents(ctx, tx, shown.ID)
		if err != nil {
			return err
		}
		c, ok := store.PickContent(cs, NormalizeLanguage(sc.Workspace, lang), sc.Workspace.DefaultLanguage)
		if !ok {
			return apperr.NotFound("document")
		}
		action, versionID, _, err := s.Store.LatestDecision(ctx, tx, cust.ID, d.ID)
		if err != nil {
			return err
		}
		out.DocumentView = view(resolvedDoc{doc: d, version: shown, content: c}, false, statusOf(action, versionID, vs[0].ID), true)
		if action == "accepted" {
			if v, err := s.Store.VersionByID(ctx, tx, d.ID, versionID); err == nil {
				out.AcceptedVersion = &v.Number
			}
		}
		out.Theme = sc.Workspace.Appearance
		out.Versions = make([]VersionInfo, len(vs))
		for i, v := range vs {
			out.Versions[i] = VersionInfo{Version: v.Number, EffectiveAt: *v.EffectiveAt, Languages: v.Languages}
		}
		return nil
	})
	return out, err
}

// DecisionInput is one decision in a record request.
type DecisionInput struct {
	Document  string    `json:"document"`
	VersionID uuid.UUID `json:"version_id"`
	SHA256    string    `json:"sha256"`
	Action    string    `json:"action"` // accept | decline
	// RenderID names the server render shown, for a version with
	// placeholders. version_id and sha256 may then be left out; when sent,
	// they must be the render's (sha256: its rendered_sha256). omitempty
	// keeps the idempotency fingerprint of requests without it as it was.
	RenderID string `json:"render_id,omitempty"`
}

// RecordInput records decisions for one customer.
type RecordInput struct {
	Customer       string          `json:"customer"`
	Gate           string          `json:"gate"`
	Language       string          `json:"language"`
	Decisions      []DecisionInput `json:"decisions"`
	IdempotencyKey string          `json:"idempotency_key"`
	IP             string          `json:"ip"`
	UserAgent      string          `json:"user_agent"`
	Metadata       json.RawMessage `json:"metadata"`
	// Presentation says how the app presented the decisions. Optional:
	// without it nothing about the presentation is stored. (omitempty keeps
	// the idempotency fingerprint of requests without it as it was.)
	Presentation *Presentation `json:"presentation,omitempty"`
}

// Presentation is how the app presented the decisions of one request.
type Presentation struct {
	// Method is explicit (the customer decided about the documents
	// themselves) or clickwrap (they accepted them with the button that
	// completes an action, such as "Buy").
	Method string `json:"method"`
	// ActionLabel is the button's label as the customer saw it, at most 80
	// characters. Required for clickwrap.
	ActionLabel string `json:"action_label"`
	// Surface names where the button was, such as "paywall": at most 40 of
	// a-z, 0-9, _ and -.
	Surface string `json:"surface"`
	// OpenedDocuments lists the keys of the documents the customer opened;
	// each must be one of the request's decisions.
	OpenedDocuments []string `json:"opened_documents"`
	// ScrolledDocuments lists the keys of the opened documents whose end the
	// customer reached in the reader. Optional: when it is left out, the
	// events say nothing about scrolling; an empty list means none. (A
	// pointer, so that [] and a missing list stay apart, also in the
	// idempotency fingerprint.)
	ScrolledDocuments *[]string `json:"scrolled_documents,omitempty"`
	// ScrollRequired is the rule that applied on the screen: whether the
	// customer had to reach the end before accepting. Optional. The server
	// records it; the app decides and enforces it.
	ScrollRequired *bool `json:"scroll_required,omitempty"`
}

var surfaceRe = regexp.MustCompile(`^[a-z0-9_-]{0,40}$`)

// check validates a presentation against the request's decisions and returns
// the sets of opened and scrolled documents; scrolled is nil when the request
// did not list scrolled_documents.
func (p *Presentation) check(decisions []DecisionInput) (opened, scrolled map[string]bool, err error) {
	switch p.Method {
	case store.PresentationExplicit, store.PresentationClickwrap:
	default:
		return nil, nil, apperr.Invalid("presentation.method must be explicit or clickwrap")
	}
	if !storableText(p.ActionLabel) || utf8.RuneCountInString(p.ActionLabel) > 80 ||
		strings.IndexFunc(p.ActionLabel, unicode.IsControl) >= 0 || strings.TrimSpace(p.ActionLabel) != p.ActionLabel {
		return nil, nil, apperr.Invalid("presentation.action_label must be at most 80 characters of text, without control characters or surrounding spaces")
	}
	if p.Method == store.PresentationClickwrap && p.ActionLabel == "" {
		return nil, nil, apperr.Invalid("presentation.action_label is required for clickwrap: the label of the button the customer pressed")
	}
	if !surfaceRe.MatchString(p.Surface) {
		return nil, nil, apperr.Invalid("presentation.surface must be at most 40 of a-z, 0-9, _ and -")
	}
	inRequest := map[string]bool{}
	for _, d := range decisions {
		inRequest[d.Document] = true
	}
	opened = map[string]bool{}
	for _, k := range p.OpenedDocuments {
		if !inRequest[k] {
			return nil, nil, apperr.Invalid("presentation.opened_documents may name only documents of this request's decisions").With("document", k)
		}
		opened[k] = true
	}
	if p.ScrolledDocuments != nil {
		scrolled = map[string]bool{}
		for _, k := range *p.ScrolledDocuments {
			if !opened[k] {
				return nil, nil, apperr.Invalid("presentation.scrolled_documents may name only documents in opened_documents").With("document", k)
			}
			scrolled[k] = true
		}
	}
	if p.Method == store.PresentationClickwrap {
		for _, d := range decisions {
			if d.Action != "accept" {
				return nil, nil, apperr.Invalid("clickwrap records acceptances only; ask about %q separately to record a decline", d.Document).
					With("document", d.Document)
			}
		}
	}
	return opened, scrolled, nil
}

// Receipt is the result of recording.
type Receipt struct {
	Events   []store.Event `json:"events"`
	Replayed bool          `json:"replayed"`
	Gate     *GateResult   `json:"gate,omitempty"`
}

// requestHash fingerprints what a request asks for, so a reused idempotency key with
// a different request is refused. IP and user agent are context, not content: a retry
// from another network is still the same request. Keyed with the customer's salt so
// the stored fingerprint cannot be matched against guessed inputs after erasure.
func requestHash(c store.Customer, source string, in any) []byte {
	b, _ := json.Marshal(struct {
		Source string
		In     any
	}{source, in})
	return store.PersonalHash(c.Salt, string(b))
}

func validateMetadata(raw json.RawMessage) (string, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return "{}", nil
	}
	if len(raw) > 4096 {
		return "", apperr.Invalid("metadata must be at most 4 KB")
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return "", apperr.Invalid("metadata must be a JSON object")
	}
	b, _ := json.Marshal(m) // compact, sorted keys
	return string(b), nil
}

// clipText makes free text safe to store: invalid UTF-8 sequences and NUL
// characters, which PostgreSQL text cannot hold, become U+FFFD, and the text
// is cut to at most n characters (never inside a character).
func clipText(s string, n int) string {
	s = strings.ReplaceAll(strings.ToValidUTF8(s, "\uFFFD"), "\x00", "\uFFFD")
	i := 0
	for j := range s {
		if i == n {
			return s[:j]
		}
		i++
	}
	return s
}

// storableText reports whether s can be stored as PostgreSQL text as it is:
// valid UTF-8 without NUL characters.
func storableText(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsRune(s, 0)
}

// Record stores accept/decline decisions after verifying each one targets the current version and hash.
// source is "api" or "client".
func (s *Service) Record(ctx context.Context, sc Scope, in RecordInput, source string) (Receipt, error) {
	if err := store.ValidExternalID(in.Customer); err != nil {
		return Receipt{}, err
	}
	if len(in.Decisions) == 0 || len(in.Decisions) > 20 {
		return Receipt{}, apperr.Invalid("between 1 and 20 decisions are required")
	}
	if in.IdempotencyKey == "" || len(in.IdempotencyKey) > 200 {
		return Receipt{}, apperr.Invalid("idempotency_key is required (max 200 characters)")
	}
	if in.Gate != "" && !store.ValidKey(in.Gate) {
		return Receipt{}, apperr.Invalid("gate is not a valid key")
	}
	md, err := validateMetadata(in.Metadata)
	if err != nil {
		return Receipt{}, err
	}
	seenDoc := map[string]bool{}
	for _, d := range in.Decisions {
		if d.Action != "accept" && d.Action != "decline" {
			return Receipt{}, apperr.Invalid("action must be accept or decline")
		}
		if seenDoc[d.Document] {
			return Receipt{}, apperr.Invalid("document %q appears twice", d.Document)
		}
		seenDoc[d.Document] = true
	}
	var opened, scrolled map[string]bool
	if in.Presentation != nil {
		if opened, scrolled, err = in.Presentation.check(in.Decisions); err != nil {
			return Receipt{}, err
		}
	}
	lang := NormalizeLanguage(sc.Workspace, in.Language)
	fp := in
	fp.IP, fp.UserAgent = "", ""
	var rec Receipt
	err = s.Store.Tx(ctx, func(tx pgx.Tx) error {
		// The upsert row-locks the customer, ordering this against a concurrent erasure.
		cust, err := s.Store.EnsureCustomer(ctx, tx, sc.Workspace.ID, sc.Mode, in.Customer)
		if err != nil {
			return err
		}
		kh, rh := store.RequestKey(cust, in.IdempotencyKey), requestHash(cust, source, fp)
		if err := s.Store.LockIdempotencyKey(ctx, tx, cust.ID, kh); err != nil {
			return err
		}
		prev, err := s.Store.LookupRequest(ctx, tx, cust.ID, kh)
		if err != nil {
			return err
		}
		if prev != nil {
			if !hmac.Equal(prev.RequestHash, rh) {
				return apperr.Conflict("idempotency_mismatch", "this idempotency_key was used with a different request")
			}
			evs, err := s.Store.EventsByIDs(ctx, tx, sc.Workspace.ID, prev.EventIDs)
			if err != nil {
				return err
			}
			rec = Receipt{Events: evs, Replayed: true}
			return nil
		}
		// A decision recorded at a gate must be about one of its documents, so
		// the evidence never names a gate that did not show the text. The gate
		// row is share-locked (after the customer, before the documents), so a
		// concurrent gate edit is ordered before or after this check.
		var inGate map[uuid.UUID]bool
		if in.Gate != "" {
			g, err := s.Store.ShareLockGateByKey(ctx, tx, sc.Workspace.ID, in.Gate)
			if err != nil {
				return err
			}
			inGate = map[uuid.UUID]bool{}
			for _, gd := range g.Documents {
				inGate[gd.DocumentID] = true
			}
		}
		docs := make([]store.Document, len(in.Decisions))
		for i, d := range in.Decisions {
			doc, err := s.Store.DocumentByKey(ctx, tx, sc.Workspace.ID, d.Document)
			if err != nil {
				return err
			}
			if inGate != nil && !inGate[doc.ID] {
				return apperr.Invalid("document %q is not part of gate %q", doc.Key, in.Gate).With("document", doc.Key)
			}
			docs[i] = doc
		}
		// Lock the documents, in id order, so a concurrent publication or
		// settings change is ordered before or after this check. The
		// settings the checks below use are read under the lock.
		locked := make([]uuid.UUID, len(docs))
		for i, doc := range docs {
			locked[i] = doc.ID
		}
		sort.Slice(locked, func(a, b int) bool { return bytes.Compare(locked[a][:], locked[b][:]) < 0 })
		type docSettings struct {
			category   string
			serverOnly bool
		}
		settings := map[uuid.UUID]docSettings{}
		for _, id := range locked {
			var x docSettings
			if err := tx.QueryRow(ctx, `SELECT category, coalesce(values_from_server_only, category = 'contract')
				FROM documents WHERE id = $1 FOR SHARE`, id).Scan(&x.category, &x.serverOnly); err != nil {
				return err
			}
			settings[id] = x
		}
		for i := range docs {
			x := settings[docs[i].ID]
			docs[i].Category, docs[i].ValuesFromServerOnly = x.category, x.serverOnly
		}
		// Consent is never accepted with clickwrap: only contracts and
		// notices may be.
		if p := in.Presentation; p != nil && p.Method == store.PresentationClickwrap {
			var explicit []string
			for _, doc := range docs {
				if doc.Category != store.CategoryContract && doc.Category != store.CategoryNotice {
					explicit = append(explicit, doc.Key)
				}
			}
			if len(explicit) > 0 {
				return apperr.New(http.StatusUnprocessableEntity, "consent_requires_explicit",
					"%s cannot be accepted with clickwrap: consent needs its own explicit decision", strings.Join(explicit, ", ")).
					With("documents", explicit)
			}
		}
		renders, err := s.lockRenders(ctx, tx, sc, in.Decisions)
		if err != nil {
			return err
		}
		// One time, taken after the locks, picks the versions in effect and
		// is the events' recorded_at, so the evidence always names the
		// version in effect when recorded.
		at := s.Store.Now()
		var news []store.NewEvent
		for i, d := range in.Decisions {
			doc := docs[i]
			r, err := s.resolveAt(ctx, tx, sc.Workspace, doc.ID, lang, at)
			if err != nil {
				return err
			}
			var use *store.RenderUse
			if d.RenderID != "" {
				if r, use, err = s.bindRender(ctx, tx, doc, r, d, renders[d.RenderID], cust, at); err != nil {
					return err
				}
			} else if d.VersionID != r.version.ID {
				return apperr.Conflict("version_mismatch", "document %q has a newer version; show it again", doc.Key).
					With("document", doc.Key).With("current_version_id", r.version.ID)
			}
			if use == nil && !strings.EqualFold(d.SHA256, r.content.SHA256) {
				return apperr.Conflict("version_mismatch", "the text of %q does not match what is in effect; show it again", doc.Key).
					With("document", doc.Key).With("current_version_id", r.version.ID)
			}
			if use == nil && !r.version.Placeholders.Empty() {
				return errRenderRequired(doc.Key)
			}
			sum, _ := hex.DecodeString(r.content.SHA256)
			action := "accepted"
			if d.Action == "decline" {
				action = "declined"
			}
			ne := store.NewEvent{
				Customer: cust, DocumentID: doc.ID, DocumentKey: doc.Key, DocumentName: doc.Name, VersionID: r.version.ID, VersionNumber: r.version.Number,
				Language: r.content.Language, SHA256: sum, Action: action, GateKey: in.Gate, Source: source,
				IP: clipText(in.IP, 64), UserAgent: clipText(in.UserAgent, 512), Metadata: md, Render: use,
			}
			if p := in.Presentation; p != nil {
				ne.Presentation = &store.Presentation{Method: p.Method, ActionLabel: p.ActionLabel, Surface: p.Surface,
					DocumentOpened: opened[doc.Key], ScrollRequired: p.ScrollRequired}
				if scrolled != nil {
					v := scrolled[doc.Key]
					ne.Presentation.DocumentScrolledToEnd = &v
				}
			}
			news = append(news, ne)
		}
		evs, err := s.Store.AppendEventsAt(ctx, tx, sc.Workspace.ID, sc.Mode, at, news)
		if err != nil {
			return err
		}
		ids := make([]uuid.UUID, len(evs))
		for i, e := range evs {
			ids[i] = e.ID
		}
		if err := s.Store.SaveRequest(ctx, tx, cust, kh, rh, ids); err != nil {
			return err
		}
		rec = Receipt{Events: evs}
		return nil
	})
	if err != nil {
		return Receipt{}, err
	}
	if in.Gate != "" {
		if g, err := s.CheckGate(ctx, sc, in.Gate, in.Customer, lang); err == nil {
			rec.Gate = &g
		}
	}
	return rec, nil
}

// errRenderRequired refuses a decision about a version with placeholders
// that names no server render: the evidence must hold the text as filled in
// and shown, which only a render records.
func errRenderRequired(document string) error {
	return apperr.New(http.StatusBadRequest, "render_required",
		"document %q has placeholders: render it on the server and record the decision with its render", document).
		With("document", document)
}

// WithdrawInput withdraws a customer's acceptance of a document.
type WithdrawInput struct {
	Customer       string          `json:"customer"`
	Document       string          `json:"document"`
	IdempotencyKey string          `json:"idempotency_key"`
	IP             string          `json:"ip"`
	UserAgent      string          `json:"user_agent"`
	Metadata       json.RawMessage `json:"metadata"`
}

// Withdraw appends a withdrawal for the version the customer last accepted.
func (s *Service) Withdraw(ctx context.Context, sc Scope, in WithdrawInput, source string) (Receipt, error) {
	if err := store.ValidExternalID(in.Customer); err != nil {
		return Receipt{}, err
	}
	if in.IdempotencyKey == "" || len(in.IdempotencyKey) > 200 {
		return Receipt{}, apperr.Invalid("idempotency_key is required (max 200 characters)")
	}
	md, err := validateMetadata(in.Metadata)
	if err != nil {
		return Receipt{}, err
	}
	fp := in
	fp.IP, fp.UserAgent = "", ""
	var rec Receipt
	err = s.Store.Tx(ctx, func(tx pgx.Tx) error {
		// Row lock: a concurrent erasure either completes first or waits for this append.
		cust, err := s.Store.LockCustomerByExternalID(ctx, tx, sc.Workspace.ID, sc.Mode, in.Customer)
		if err != nil {
			return err
		}
		kh, rh := store.RequestKey(cust, in.IdempotencyKey), requestHash(cust, source, fp)
		if err := s.Store.LockIdempotencyKey(ctx, tx, cust.ID, kh); err != nil {
			return err
		}
		prev, err := s.Store.LookupRequest(ctx, tx, cust.ID, kh)
		if err != nil {
			return err
		}
		if prev != nil {
			if !hmac.Equal(prev.RequestHash, rh) {
				return apperr.Conflict("idempotency_mismatch", "this idempotency_key was used with a different request")
			}
			evs, err := s.Store.EventsByIDs(ctx, tx, sc.Workspace.ID, prev.EventIDs)
			rec = Receipt{Events: evs, Replayed: true}
			return err
		}
		doc, err := s.Store.DocumentByKey(ctx, tx, sc.Workspace.ID, in.Document)
		if err != nil {
			return err
		}
		// Lock the document as Record does, so a backdated publication's "nothing recorded here yet" check is ordered
		// before or after this withdrawal.
		if _, err := tx.Exec(ctx, `SELECT 1 FROM documents WHERE id = $1 FOR SHARE`, doc.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `SELECT 1 FROM customer_documents WHERE customer_id = $1 AND document_id = $2 FOR UPDATE`, cust.ID, doc.ID); err != nil {
			return err
		}
		action, versionID, eventID, err := s.Store.LatestDecision(ctx, tx, cust.ID, doc.ID)
		if err != nil {
			return err
		}
		if action != "accepted" {
			return apperr.Conflict("nothing_to_withdraw", "the customer has no standing acceptance of %q", doc.Key)
		}
		accepted, err := s.Store.EventByID(ctx, tx, sc.Workspace.ID, eventID)
		if err != nil {
			return err
		}
		sum, _ := hex.DecodeString(accepted.SHA256)
		evs, err := s.Store.AppendEvents(ctx, tx, sc.Workspace.ID, sc.Mode, []store.NewEvent{{
			Customer: cust, DocumentID: doc.ID, DocumentKey: doc.Key, DocumentName: doc.Name, VersionID: versionID, VersionNumber: accepted.VersionNumber,
			Language: accepted.Language, SHA256: sum, Action: "withdrawn", Source: source,
			IP: clipText(in.IP, 64), UserAgent: clipText(in.UserAgent, 512), Metadata: md,
		}})
		if err != nil {
			return err
		}
		if err := s.Store.SaveRequest(ctx, tx, cust, kh, rh, []uuid.UUID{evs[0].ID}); err != nil {
			return err
		}
		rec = Receipt{Events: evs}
		return nil
	})
	return rec, err
}

// CustomerStatus is a customer's state across all documents.
type CustomerStatus struct {
	Customer  store.Customer        `json:"customer"`
	Documents []store.DocumentState `json:"documents"`
}

// Status returns a customer's per-document state.
func (s *Service) Status(ctx context.Context, sc Scope, externalID string) (CustomerStatus, error) {
	c, err := s.Store.CustomerByExternalID(ctx, s.Store.Pool, sc.Workspace.ID, sc.Mode, externalID)
	if err != nil {
		return CustomerStatus{}, err
	}
	docs, err := s.Store.CustomerDocuments(ctx, s.Store.Pool, sc.Workspace.ID, c.ID)
	return CustomerStatus{Customer: c, Documents: docs}, err
}

// Erase removes a customer's personal data. Evidence of decisions remains but can no longer be linked to them.
func (s *Service) Erase(ctx context.Context, sc Scope, customerID uuid.UUID, actor *uuid.UUID, via string) error {
	return s.Store.Tx(ctx, func(tx pgx.Tx) error { return s.EraseTx(ctx, tx, sc, customerID, actor, via) })
}

// EraseTx is Erase inside the caller's transaction, so the panel can check the
// caller's rights under lock in the same transaction.
func (s *Service) EraseTx(ctx context.Context, tx pgx.Tx, sc Scope, customerID uuid.UUID, actor *uuid.UUID, via string) error {
	c, err := s.Store.CustomerByID(ctx, tx, sc.Workspace.ID, customerID)
	if err != nil {
		return err
	}
	held, err := s.Store.EraseCustomer(ctx, tx, sc.Workspace.ID, c.ID)
	if err != nil {
		return err
	}
	by := store.Actor{UserID: actor, Via: store.ViaSystem}
	if via == store.ViaPanel || via == store.ViaAPI {
		by.Via = via
	}
	return s.Store.Audit(ctx, tx, &sc.Workspace.ID, by, "customer.erased", c.ID.String(), map[string]any{"mode": c.Mode, "via": via,
		"evidence_held": held})
}
