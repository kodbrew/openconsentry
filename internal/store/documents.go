package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/kodbrew/openconsentry/internal/apperr"
	"github.com/kodbrew/openconsentry/internal/htmlsafe"
	"github.com/kodbrew/openconsentry/internal/placeholder"
)

var keyRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9_-]{0,62}[a-z0-9])?$`)

// ValidKey reports whether k is a valid document or gate key.
func ValidKey(k string) bool { return keyRe.MatchString(k) }

// Document is a legal text with versions.
type Document struct {
	ID          uuid.UUID `json:"id"`
	WorkspaceID uuid.UUID `json:"workspace_id"`
	Key         string    `json:"key"`
	Name        string    `json:"name"`
	Kind        string    `json:"kind"`
	Description string    `json:"description"`
	// Category is consent, contract or notice; see the Category constants.
	Category string `json:"category"`
	// CategoryConfirmedAt is when an administrator last saved the category;
	// nil while the document still has the default it was migrated with.
	CategoryConfirmedAt *time.Time `json:"category_confirmed_at"`
	CreatedAt           time.Time  `json:"created_at"`
	ArchivedAt          *time.Time `json:"archived_at"`
	// PublicSlug is the document's part of its public page address,
	// /doc/{workspace slug}/{public slug}; nil until the page is first turned
	// on. It is kept while the page is off.
	PublicSlug *string `json:"public_slug"`
	// PublicEnabled turns the public page on and off.
	PublicEnabled bool `json:"public_enabled"`
	// ValuesFromServerOnly says that placeholder values of this document come
	// only from a render a server key made for the customer: a client token
	// cannot render it. Unless set, it is on for contracts and off otherwise.
	ValuesFromServerOnly bool `json:"values_from_server_only"`
	// EvidenceRetention is how long the evidence of a decision on a version
	// with placeholders is kept after its customer is erased. Each decision
	// freezes it when it is recorded; a change applies to later decisions.
	EvidenceRetention EvidenceRetention `json:"evidence_retention"`
	// PublicURL is the absolute address of the public page, or null when it
	// is off. The store leaves it empty: whoever answers a request fills it
	// with SetPublicURL, since the address depends on where the server is.
	PublicURL *string `json:"public_url"`
}

// PublicPath is the path of a public document page.
func PublicPath(workspaceSlug, publicSlug string) string {
	return "/doc/" + workspaceSlug + "/" + publicSlug
}

// PublicSlugIfOn is the public slug while the public page is on, else nil.
func (d Document) PublicSlugIfOn() *string {
	if !d.PublicEnabled || d.PublicSlug == nil {
		return nil
	}
	return d.PublicSlug
}

// SetPublicURL fills PublicURL from base, OC_PUBLIC_URL without a trailing
// slash, and the document's workspace slug. With no base it stays null: a
// link for end users is never built from the address a caller happened to use.
func (d *Document) SetPublicURL(base, workspaceSlug string) {
	d.PublicURL = nil
	if slug := d.PublicSlugIfOn(); slug != nil && base != "" {
		u := base + PublicPath(workspaceSlug, *slug)
		d.PublicURL = &u
	}
}

// Document categories.
const (
	// CategoryConsent is explicit consent (KVKK açık rıza, marketing). It is
	// never accepted through clickwrap.
	CategoryConsent = "consent"
	// CategoryContract is a contract such as terms of use or a sales contract.
	// It may be accepted through clickwrap.
	CategoryContract = "contract"
	// CategoryNotice is a notice such as a privacy notice: acknowledged, not
	// consented to. It may be shown through clickwrap.
	CategoryNotice = "notice"
)

// ValidCategory reports whether c is a known document category.
func ValidCategory(c string) bool {
	return c == CategoryConsent || c == CategoryContract || c == CategoryNotice
}

const docCols = `id, workspace_id, key, name, kind, description, category, category_confirmed_at, created_at, archived_at, public_slug, public_enabled,
	coalesce(values_from_server_only, category = 'contract'), evidence_retention_years, coalesce(evidence_retention_basis, '')`

func docDest(d *Document) []any {
	return []any{&d.ID, &d.WorkspaceID, &d.Key, &d.Name, &d.Kind, &d.Description, &d.Category, &d.CategoryConfirmedAt,
		&d.CreatedAt, &d.ArchivedAt, &d.PublicSlug, &d.PublicEnabled, &d.ValuesFromServerOnly,
		&d.EvidenceRetention.Years, &d.EvidenceRetention.Basis}
}

func scanDoc(r pgx.Row) (Document, error) {
	var d Document
	err := r.Scan(docDest(&d)...)
	return d, err
}

// Version is a document version without its contents.
type Version struct {
	ID            uuid.UUID  `json:"id"`
	DocumentID    uuid.UUID  `json:"document_id"`
	Number        int        `json:"number"`
	Status        string     `json:"status"`
	ChangeSummary string     `json:"change_summary"`
	Revision      int        `json:"revision"`
	EffectiveAt   *time.Time `json:"effective_at"`
	PublishedAt   *time.Time `json:"published_at"`
	PublishedBy   string     `json:"published_by"`
	UpdatedBy     string     `json:"updated_by"`
	CreatedAt     time.Time  `json:"created_at"`
	UpdatedAt     time.Time  `json:"updated_at"`
	Languages     []string   `json:"languages"`
	// Backdated is true when the version took effect earlier than it was
	// published (beyond BackdateGrace): a text an earlier system showed.
	Backdated bool `json:"backdated"`
	// Placeholders declares the {{name}} placeholders of the version's
	// texts; nil (left out of JSON) when it has none.
	Placeholders *placeholder.Declaration `json:"placeholders,omitempty"`
}

const versionCols = `v.id, v.document_id, v.number, v.status, v.change_summary, v.revision, v.effective_at,
	v.published_at, coalesce(pu.email, 'token: ' || pt.name, ''), coalesce(uu.email, 'token: ' || ut.name, ''), v.created_at, v.updated_at,
	coalesce((SELECT array_agg(language ORDER BY language) FROM version_contents c WHERE c.version_id = v.id), '{}'),
	v.placeholders`

const versionFrom = ` FROM document_versions v
	LEFT JOIN users pu ON pu.id = v.published_by
	LEFT JOIN users uu ON uu.id = v.updated_by
	LEFT JOIN mgmt_tokens pt ON pt.id = v.published_by_token
	LEFT JOIN mgmt_tokens ut ON ut.id = v.updated_by_token `

func scanVersion(r pgx.Row) (Version, error) {
	var v Version
	var ph []byte
	err := r.Scan(&v.ID, &v.DocumentID, &v.Number, &v.Status, &v.ChangeSummary, &v.Revision, &v.EffectiveAt,
		&v.PublishedAt, &v.PublishedBy, &v.UpdatedBy, &v.CreatedAt, &v.UpdatedAt, &v.Languages, &ph)
	v.Backdated = IsBackdated(v.EffectiveAt, v.PublishedAt)
	if err == nil {
		v.Placeholders, err = decodePlaceholders(ph)
	}
	return v, err
}

// decodePlaceholders reads a stored declaration; {} (none) is nil.
func decodePlaceholders(b []byte) (*placeholder.Declaration, error) {
	var d placeholder.Declaration
	if err := json.Unmarshal(b, &d); err != nil {
		return nil, err
	}
	if d.Empty() {
		return nil, nil
	}
	return &d, nil
}

// encodePlaceholders is the stored form of a declaration: {} for none.
func encodePlaceholders(d *placeholder.Declaration) ([]byte, error) {
	if d.Empty() {
		return []byte("{}"), nil
	}
	return json.Marshal(d)
}

// Content is one language of a version.
type Content struct {
	Language string `json:"language"`
	Title    string `json:"title"`
	BodyHTML string `json:"body_html"`
	SHA256   string `json:"sha256,omitempty"`
}

// HashHTML returns the hex SHA-256 of the exact UTF-8 bytes of html.
func HashHTML(html string) []byte {
	h := sha256.Sum256([]byte(html))
	return h[:]
}

// DocumentInput holds editable document metadata.
type DocumentInput struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Description string `json:"description"`
	// Category, when given, sets the category and confirms it. Absent keeps
	// the current one (consent for a new document), unconfirmed if it was.
	Category *string `json:"category,omitempty"`
	// ValuesFromServerOnly, when given, sets whether placeholder values come
	// only from server renders. Absent keeps the setting (for a new
	// document: the category's default).
	ValuesFromServerOnly *bool `json:"values_from_server_only,omitempty"`
	// EvidenceRetention, when given, sets how long the evidence of later
	// decisions is kept after an erasure. Absent keeps the setting (for a
	// new document: 10 years).
	EvidenceRetention *EvidenceRetention `json:"evidence_retention,omitempty"`
}

func (in *DocumentInput) normalize() error {
	in.Key = strings.TrimSpace(strings.ToLower(in.Key))
	in.Name = strings.TrimSpace(in.Name)
	in.Kind = strings.TrimSpace(in.Kind)
	in.Description = strings.TrimSpace(in.Description)
	if !ValidKey(in.Key) {
		return apperr.Invalid("key must be lowercase letters, digits, dashes or underscores")
	}
	if in.Name == "" || len(in.Name) > 160 {
		return apperr.Invalid("name is required (max 160 characters)")
	}
	if len(in.Kind) > 60 || len(in.Description) > 1000 {
		return apperr.Invalid("kind or description is too long")
	}
	if in.Category != nil && !ValidCategory(*in.Category) {
		return apperr.Invalid("category must be consent, contract or notice")
	}
	if in.EvidenceRetention != nil {
		return in.EvidenceRetention.normalize()
	}
	return nil
}

// retention is the evidence retention to store, or nils to keep it.
func (in *DocumentInput) retention() (*int, *string) {
	if in.EvidenceRetention == nil {
		return nil, nil
	}
	return &in.EvidenceRetention.Years, &in.EvidenceRetention.Basis
}

// CreateDocument creates a document and an empty first draft in the default language.
func (s *Store) CreateDocument(ctx context.Context, q Q, ws Workspace, in DocumentInput, by *Actor) (Document, error) {
	if err := in.normalize(); err != nil {
		return Document{}, err
	}
	years, basis := in.retention()
	d, err := scanDoc(q.QueryRow(ctx, `INSERT INTO documents (workspace_id, key, name, kind, description, category, category_confirmed_at,
		values_from_server_only, evidence_retention_years, evidence_retention_basis)
		VALUES ($1, $2, $3, $4, $5, coalesce($6::text, 'consent'), CASE WHEN $6::text IS NULL THEN NULL ELSE now() END, $7,
			coalesce($8::integer, $10), CASE WHEN $8::integer IS NULL THEN $11 ELSE nullif($9::text, '') END) RETURNING `+docCols,
		ws.ID, in.Key, in.Name, in.Kind, in.Description, in.Category, in.ValuesFromServerOnly, years, basis,
		DefaultEvidenceRetentionYears, DefaultEvidenceRetentionBasis))
	if isUnique(err) {
		return d, apperr.Conflict("key_taken", "a document with this key already exists")
	}
	if err != nil {
		return d, err
	}
	var vid uuid.UUID
	if err := q.QueryRow(ctx, `INSERT INTO document_versions (workspace_id, document_id, number, status, created_by, updated_by,
		created_by_token, updated_by_token) VALUES ($1, $2, 1, 'draft', $3, $3, $4, $4) RETURNING id`,
		ws.ID, d.ID, by.user(), by.token()).Scan(&vid); err != nil {
		return d, err
	}
	_, err = q.Exec(ctx, `INSERT INTO version_contents (version_id, language, title, body_html) VALUES ($1, $2, $3, '')`,
		vid, ws.DefaultLanguage, in.Name)
	return d, err
}

// UpdateDocument changes name, kind and description, and the category when
// given (which also confirms it). The key is immutable.
func (s *Store) UpdateDocument(ctx context.Context, q Q, workspaceID, id uuid.UUID, in DocumentInput) (Document, error) {
	cur, err := s.DocumentByID(ctx, q, workspaceID, id)
	if err != nil {
		return cur, err
	}
	in.Key = cur.Key
	if err := in.normalize(); err != nil {
		return cur, err
	}
	years, basis := in.retention()
	d, err := scanDoc(q.QueryRow(ctx, `UPDATE documents SET name = $3, kind = $4, description = $5,
		category = coalesce($6::text, category),
		category_confirmed_at = CASE WHEN $6::text IS NULL THEN category_confirmed_at ELSE now() END,
		values_from_server_only = coalesce($7::boolean, values_from_server_only),
		evidence_retention_years = coalesce($8::integer, evidence_retention_years),
		evidence_retention_basis = CASE WHEN $8::integer IS NULL THEN evidence_retention_basis ELSE nullif($9::text, '') END
		WHERE workspace_id = $1 AND id = $2 RETURNING `+docCols, workspaceID, id, in.Name, in.Kind, in.Description, in.Category,
		in.ValuesFromServerOnly, years, basis))
	return d, notFound(err, "document")
}

// SetDocumentArchived archives or restores a document. A document used by a gate cannot be archived.
func (s *Store) SetDocumentArchived(ctx context.Context, q Q, workspaceID, id uuid.UUID, archived bool) error {
	if archived {
		var used bool
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM gate_documents WHERE document_id = $1)`, id).Scan(&used); err != nil {
			return err
		}
		if used {
			return apperr.Conflict("document_in_use", "remove the document from all gates before archiving it")
		}
	}
	tag, err := q.Exec(ctx, `UPDATE documents SET archived_at = CASE WHEN $3 THEN now() ELSE NULL END
		WHERE workspace_id = $1 AND id = $2`, workspaceID, id, archived)
	if err == nil && tag.RowsAffected() == 0 {
		return apperr.NotFound("document")
	}
	return err
}

// DocumentByID loads a document of a workspace.
func (s *Store) DocumentByID(ctx context.Context, q Q, workspaceID, id uuid.UUID) (Document, error) {
	d, err := scanDoc(q.QueryRow(ctx, `SELECT `+docCols+` FROM documents WHERE workspace_id = $1 AND id = $2`, workspaceID, id))
	return d, notFound(err, "document")
}

// LockDocumentRow loads a document of a workspace and locks its row until the
// transaction ends, archived or not.
func (s *Store) LockDocumentRow(ctx context.Context, q Q, workspaceID, id uuid.UUID) (Document, error) {
	d, err := scanDoc(q.QueryRow(ctx, `SELECT `+docCols+` FROM documents WHERE workspace_id = $1 AND id = $2 FOR UPDATE`, workspaceID, id))
	return d, notFound(err, "document")
}

// ValidPublicSlug reports whether slug can be a document's public slug: the
// same shape as a workspace slug.
func ValidPublicSlug(slug string) bool { return slugRe.MatchString(slug) }

// SlugFromKey turns a document key into a public slug: underscores become
// dashes, runs of dashes one, at most 40 characters.
func SlugFromKey(key string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(key) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		case !dash && b.Len() > 0:
			b.WriteByte('-')
			dash = true
		}
	}
	out := b.String()
	if len(out) > 40 {
		out = out[:40]
	}
	out = strings.Trim(out, "-")
	if out == "" {
		out = "document"
	}
	return out
}

// PublicLinkChange is a change to a document's public page: turn it on or
// off, change its slug, or both. Nil fields stay as they are.
type PublicLinkChange struct {
	Enabled *bool   `json:"enabled"`
	Slug    *string `json:"slug"`
}

// SetPublicLink turns a document's public page on or off and sets its slug.
// Turning it on for the first time gives it a slug made from the document's
// key (with -2, -3 … when another document of the workspace has it). A new
// slug replaces the old one, whose address stops working at once. It returns
// the document as it was before and as it is now.
func (s *Store) SetPublicLink(ctx context.Context, q Q, workspaceID, id uuid.UUID, ch PublicLinkChange) (before, after Document, err error) {
	if ch.Enabled == nil && ch.Slug == nil {
		return before, after, apperr.Invalid(`send "enabled", "slug" or both`)
	}
	before, err = s.LockDocumentRow(ctx, q, workspaceID, id)
	if err != nil {
		return before, after, err
	}
	enabled, slug := before.PublicEnabled, before.PublicSlug
	if ch.Enabled != nil {
		enabled = *ch.Enabled
	}
	if ch.Slug != nil {
		v := strings.TrimSpace(*ch.Slug)
		if !ValidPublicSlug(v) {
			return before, after, apperr.Invalid("slug must be 1-40 lowercase letters, digits or dashes, "+
				"starting and ending with a letter or digit").With("field", "slug")
		}
		slug = &v
	}
	if enabled && before.ArchivedAt != nil {
		return before, after, apperr.Conflict("document_archived", "the document is archived")
	}
	if enabled && slug == nil {
		v, err := s.freePublicSlug(ctx, q, workspaceID, SlugFromKey(before.Key))
		if err != nil {
			return before, after, err
		}
		slug = &v
	}
	after, err = scanDoc(q.QueryRow(ctx, `UPDATE documents SET public_enabled = $3, public_slug = $4
		WHERE workspace_id = $1 AND id = $2 RETURNING `+docCols, workspaceID, id, enabled, slug))
	if isUnique(err) {
		return before, after, apperr.Conflict("slug_taken", "another document of this workspace has this public slug").With("field", "slug")
	}
	return before, after, notFound(err, "document")
}

// freePublicSlug returns base, or base-2, base-3 … if another document of
// the workspace already has it.
func (s *Store) freePublicSlug(ctx context.Context, q Q, workspaceID uuid.UUID, base string) (string, error) {
	for n := 1; ; n++ {
		cand := base
		if n > 1 {
			suffix := "-" + strconv.Itoa(n)
			cand = strings.TrimRight(base[:min(len(base), 40-len(suffix))], "-") + suffix
		}
		var taken bool
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM documents WHERE workspace_id = $1 AND public_slug = $2)`,
			workspaceID, cand).Scan(&taken); err != nil {
			return "", err
		}
		if !taken {
			return cand, nil
		}
	}
}

// DocumentByPublicSlug loads the document of a workspace with the given
// public slug, whether its page is on or not.
func (s *Store) DocumentByPublicSlug(ctx context.Context, q Q, workspaceID uuid.UUID, slug string) (Document, error) {
	d, err := scanDoc(q.QueryRow(ctx, `SELECT `+docCols+` FROM documents WHERE workspace_id = $1 AND public_slug = $2`,
		workspaceID, slug))
	return d, notFound(err, "document")
}

// EffectiveVersions returns the published versions of a document that are in
// effect at the given time (the current one and those it replaced), newest
// first. Scheduled versions and drafts are left out.
func (s *Store) EffectiveVersions(ctx context.Context, q Q, documentID uuid.UUID, at time.Time) ([]Version, error) {
	rows, err := q.Query(ctx, `SELECT `+versionCols+versionFrom+`
		WHERE v.document_id = $1 AND v.status = 'published' AND v.effective_at <= $2 ORDER BY v.number DESC`, documentID, at)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Version, error) { return scanVersion(r) })
}

// DocumentByKey loads a document of a workspace by key.
func (s *Store) DocumentByKey(ctx context.Context, q Q, workspaceID uuid.UUID, key string) (Document, error) {
	d, err := scanDoc(q.QueryRow(ctx, `SELECT `+docCols+` FROM documents WHERE workspace_id = $1 AND key = $2`, workspaceID, key))
	return d, notFound(err, "document")
}

// DocumentSummary is a list row.
type DocumentSummary struct {
	Document
	Current        *Version `json:"current"`
	Draft          *Version `json:"draft"`
	Scheduled      *Version `json:"scheduled"`
	GateCount      int      `json:"gate_count"`
	AcceptedLatest int      `json:"accepted_latest"`
}

// ListDocuments returns the documents of a workspace with their current, draft and scheduled versions.
func (s *Store) ListDocuments(ctx context.Context, q Q, workspaceID uuid.UUID, includeArchived bool) ([]DocumentSummary, error) {
	rows, err := q.Query(ctx, `SELECT `+docCols+`,
		(SELECT count(*) FROM gate_documents g WHERE g.document_id = documents.id)
		FROM documents WHERE workspace_id = $1 AND ($2 OR archived_at IS NULL) ORDER BY name`, workspaceID, includeArchived)
	if err != nil {
		return nil, err
	}
	docs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (DocumentSummary, error) {
		var d DocumentSummary
		err := r.Scan(append(docDest(&d.Document), &d.GateCount)...)
		return d, err
	})
	if err != nil {
		return nil, err
	}
	for i := range docs {
		vs, err := s.ListVersions(ctx, q, docs[i].ID)
		if err != nil {
			return nil, err
		}
		docs[i].Current, docs[i].Draft, docs[i].Scheduled = s.classify(vs)
	}
	return docs, nil
}

// classify picks the current, draft and next scheduled version from versions sorted by number desc.
func (s *Store) classify(vs []Version) (cur, draft, scheduled *Version) {
	now := s.Now()
	for i := range vs {
		v := &vs[i]
		switch {
		case v.Status == "draft":
			draft = v
		case v.EffectiveAt.After(now):
			scheduled = v
		case cur == nil:
			cur = v
		}
	}
	return
}

// ListVersions returns all versions of a document, newest first.
func (s *Store) ListVersions(ctx context.Context, q Q, documentID uuid.UUID) ([]Version, error) {
	rows, err := q.Query(ctx, `SELECT `+versionCols+versionFrom+` WHERE v.document_id = $1 ORDER BY v.number DESC`, documentID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Version, error) { return scanVersion(r) })
}

// VersionByNumber loads one version of a document.
func (s *Store) VersionByNumber(ctx context.Context, q Q, documentID uuid.UUID, number int) (Version, error) {
	v, err := scanVersion(q.QueryRow(ctx, `SELECT `+versionCols+versionFrom+` WHERE v.document_id = $1 AND v.number = $2`, documentID, number))
	return v, notFound(err, "version")
}

// VersionByID loads one version of a document.
func (s *Store) VersionByID(ctx context.Context, q Q, documentID, id uuid.UUID) (Version, error) {
	v, err := scanVersion(q.QueryRow(ctx, `SELECT `+versionCols+versionFrom+` WHERE v.document_id = $1 AND v.id = $2`, documentID, id))
	return v, notFound(err, "version")
}

// CurrentVersion returns the latest published version that is in effect, or not_found.
func (s *Store) CurrentVersion(ctx context.Context, q Q, documentID uuid.UUID) (Version, error) {
	return s.CurrentVersionAt(ctx, q, documentID, s.Now())
}

// CurrentVersionAt returns the latest published version that was in effect at
// the given time, or not_found.
func (s *Store) CurrentVersionAt(ctx context.Context, q Q, documentID uuid.UUID, at time.Time) (Version, error) {
	v, err := scanVersion(q.QueryRow(ctx, `SELECT `+versionCols+versionFrom+`
		WHERE v.document_id = $1 AND v.status = 'published' AND v.effective_at <= $2
		ORDER BY v.number DESC LIMIT 1`, documentID, at))
	return v, notFound(err, "published version")
}

// Contents returns all languages of a version.
func (s *Store) Contents(ctx context.Context, q Q, versionID uuid.UUID) ([]Content, error) {
	rows, err := q.Query(ctx, `SELECT language, title, body_html, coalesce(encode(sha256, 'hex'), '')
		FROM version_contents WHERE version_id = $1 ORDER BY language`, versionID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Content, error) {
		var c Content
		err := r.Scan(&c.Language, &c.Title, &c.BodyHTML, &c.SHA256)
		return c, err
	})
}

// PickContent selects lang, else the fallback language, else the first content.
func PickContent(cs []Content, lang, fallback string) (Content, bool) {
	for _, want := range []string{lang, fallback} {
		for _, c := range cs {
			if c.Language == want {
				return c, true
			}
		}
	}
	if len(cs) > 0 {
		return cs[0], true
	}
	return Content{}, false
}

// StartDraft returns the document's draft, creating one from the latest published version if needed.
func (s *Store) StartDraft(ctx context.Context, q Q, workspaceID, documentID uuid.UUID, by *Actor) (Version, error) {
	v, _, err := s.OpenDraft(ctx, q, workspaceID, documentID, by)
	return v, err
}

// OpenDraft is StartDraft that also reports whether it created the draft.
func (s *Store) OpenDraft(ctx context.Context, q Q, workspaceID, documentID uuid.UUID, by *Actor) (Version, bool, error) {
	if _, err := s.lockDocument(ctx, q, workspaceID, documentID); err != nil {
		return Version{}, false, err
	}
	vs, err := s.ListVersions(ctx, q, documentID)
	if err != nil {
		return Version{}, false, err
	}
	for _, v := range vs {
		if v.Status == "draft" {
			return v, false, nil
		}
	}
	next := 1
	if len(vs) > 0 {
		next = vs[0].Number + 1
	}
	var vid uuid.UUID
	if err := q.QueryRow(ctx, `INSERT INTO document_versions (workspace_id, document_id, number, status, created_by, updated_by,
		created_by_token, updated_by_token) VALUES ($1, $2, $3, 'draft', $4, $4, $5, $5) RETURNING id`,
		workspaceID, documentID, next, by.user(), by.token()).Scan(&vid); err != nil {
		return Version{}, false, err
	}
	if len(vs) > 0 {
		if _, err := q.Exec(ctx, `INSERT INTO version_contents (version_id, language, title, body_html)
			SELECT $1, language, title, body_html FROM version_contents WHERE version_id = $2`, vid, vs[0].ID); err != nil {
			return Version{}, false, err
		}
		// The new draft starts with the placeholders of the version it copies.
		if _, err := q.Exec(ctx, `UPDATE document_versions SET placeholders = (SELECT placeholders FROM document_versions
			WHERE id = $2) WHERE id = $1`, vid, vs[0].ID); err != nil {
			return Version{}, false, err
		}
	}
	v, err := s.VersionByID(ctx, q, documentID, vid)
	return v, err == nil, err
}

func (s *Store) lockDocument(ctx context.Context, q Q, workspaceID, documentID uuid.UUID) (Document, error) {
	d, err := scanDoc(q.QueryRow(ctx, `SELECT `+docCols+` FROM documents WHERE workspace_id = $1 AND id = $2 FOR UPDATE`, workspaceID, documentID))
	if err != nil {
		return d, notFound(err, "document")
	}
	if d.ArchivedAt != nil {
		return d, apperr.Conflict("document_archived", "the document is archived")
	}
	return d, nil
}

// DraftInput replaces a draft's contents.
type DraftInput struct {
	Revision      int       `json:"revision"`
	ChangeSummary string    `json:"change_summary"`
	Contents      []Content `json:"contents"`
	// Placeholders replaces the draft's declaration. Absent (or null) keeps
	// it; {"format_version": 1, "items": []} removes every placeholder.
	Placeholders *placeholder.Declaration `json:"placeholders,omitempty"`
}

// SaveDraft replaces the draft contents if the revision matches.
func (s *Store) SaveDraft(ctx context.Context, q Q, ws Workspace, documentID uuid.UUID, in DraftInput, by *Actor) (Version, error) {
	if _, err := s.lockDocument(ctx, q, ws.ID, documentID); err != nil {
		return Version{}, err
	}
	var vid uuid.UUID
	var rev int
	var curPH []byte
	err := q.QueryRow(ctx, `SELECT id, revision, placeholders FROM document_versions WHERE document_id = $1 AND status = 'draft'`,
		documentID).Scan(&vid, &rev, &curPH)
	if err != nil {
		return Version{}, notFound(err, "draft")
	}
	if in.Revision != rev {
		return Version{}, apperr.Conflict("stale_revision", "the draft was changed by someone else; reload it").With("revision", rev)
	}
	decl := in.Placeholders
	if decl != nil {
		if err := decl.Normalize(); err != nil {
			return Version{}, err
		}
		if err := decl.CheckLabelLanguages(ws.Languages); err != nil {
			return Version{}, err
		}
	} else if decl, err = decodePlaceholders(curPH); err != nil {
		return Version{}, err
	}
	ph, err := encodePlaceholders(decl)
	if err != nil {
		return Version{}, err
	}
	if len(strings.TrimSpace(in.ChangeSummary)) > 1000 {
		return Version{}, apperr.Invalid("change summary is too long")
	}
	allowed := map[string]bool{}
	for _, l := range ws.Languages {
		allowed[l] = true
	}
	seen := map[string]bool{}
	if len(in.Contents) == 0 {
		return Version{}, apperr.Invalid("at least one language is required")
	}
	if _, err := q.Exec(ctx, `DELETE FROM version_contents WHERE version_id = $1`, vid); err != nil {
		return Version{}, err
	}
	for _, c := range in.Contents {
		c.Language = strings.ToLower(strings.TrimSpace(c.Language))
		c.Title = strings.TrimSpace(c.Title)
		if !allowed[c.Language] {
			return Version{}, apperr.Invalid("language %q is not enabled for this workspace", c.Language)
		}
		if seen[c.Language] {
			return Version{}, apperr.Invalid("language %q appears twice", c.Language)
		}
		seen[c.Language] = true
		if c.Title == "" || len(c.Title) > 300 {
			return Version{}, apperr.Invalid("title is required for %s (max 300 characters)", c.Language)
		}
		body := htmlsafe.Sanitize(c.BodyHTML)
		if len(body) > 2_000_000 {
			return Version{}, apperr.Invalid("document text is too long")
		}
		if _, err := placeholder.Check(decl, c.Language, c.Title, body); err != nil {
			return Version{}, err
		}
		if _, err := q.Exec(ctx, `INSERT INTO version_contents (version_id, language, title, body_html) VALUES ($1, $2, $3, $4)`,
			vid, c.Language, c.Title, body); err != nil {
			return Version{}, err
		}
	}
	if _, err := q.Exec(ctx, `UPDATE document_versions SET revision = revision + 1, change_summary = $2,
		updated_by = $3, updated_by_token = $4, updated_at = now(), placeholders = $5 WHERE id = $1`,
		vid, strings.TrimSpace(in.ChangeSummary), by.user(), by.token(), ph); err != nil {
		return Version{}, err
	}
	return s.VersionByID(ctx, q, documentID, vid)
}

// DiscardDraft deletes the draft. The first draft of a never-published document cannot be discarded.
func (s *Store) DiscardDraft(ctx context.Context, q Q, workspaceID, documentID uuid.UUID) error {
	if _, err := s.lockDocument(ctx, q, workspaceID, documentID); err != nil {
		return err
	}
	var published bool
	if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM document_versions WHERE document_id = $1 AND status = 'published')`, documentID).Scan(&published); err != nil {
		return err
	}
	if !published {
		return apperr.Conflict("no_published_version", "this is the only version; archive the document instead")
	}
	tag, err := q.Exec(ctx, `DELETE FROM document_versions WHERE document_id = $1 AND status = 'draft'`, documentID)
	if err == nil && tag.RowsAffected() == 0 {
		return apperr.NotFound("draft")
	}
	return err
}

// PublishInput publishes a draft.
type PublishInput struct {
	Revision    int        `json:"revision"`
	EffectiveAt *time.Time `json:"effective_at"`
}

// BackdateGrace is how far before its publication a version may take effect
// without counting as backdated: clocks of app servers and the database can
// differ slightly, and a form submitted "now" arrives a little later.
const BackdateGrace = time.Minute

// EarliestEffective is the earliest effective time a version may have, a
// sanity bound against mistyped years.
var EarliestEffective = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)

// MaxScheduleYears is how many years ahead of its publication a version may
// take effect, a sanity bound against mistyped years.
const MaxScheduleYears = 10

// IsBackdated reports whether a version took effect earlier than it was
// published, beyond BackdateGrace.
func IsBackdated(effectiveAt, publishedAt *time.Time) bool {
	return effectiveAt != nil && publishedAt != nil && effectiveAt.Before(publishedAt.Add(-BackdateGrace))
}

// PublishDraft freezes the draft as a published version.
//
// Times come from the database clock of this transaction: published_at is
// always its now(), and an effective time within BackdateGrace of it, or none,
// becomes now() as well. The document_versions trigger enforces the same rules,
// so they hold for any code that writes to the database.
func (s *Store) PublishDraft(ctx context.Context, q Q, ws Workspace, documentID uuid.UUID, in PublishInput, by *Actor) (Version, error) {
	// A long wait for the document lock fails instead of publishing much
	// later than the times checked below.
	if _, err := q.Exec(ctx, `SELECT set_config('lock_timeout', $1, true)`,
		strconv.FormatInt(s.PublishLockTimeout.Milliseconds(), 10)+"ms"); err != nil {
		return Version{}, err
	}
	if _, err := s.lockDocument(ctx, q, ws.ID, documentID); err != nil {
		if isLockTimeout(err) {
			return Version{}, apperr.Conflict("document_busy", "the document is being changed by someone else; try again")
		}
		return Version{}, err
	}
	var vid uuid.UUID
	var rev int
	var ph []byte
	if err := q.QueryRow(ctx, `SELECT id, revision, placeholders FROM document_versions WHERE document_id = $1 AND status = 'draft'`,
		documentID).Scan(&vid, &rev, &ph); err != nil {
		return Version{}, notFound(err, "draft")
	}
	decl, err := decodePlaceholders(ph)
	if err != nil {
		return Version{}, err
	}
	if in.Revision != rev {
		return Version{}, apperr.Conflict("stale_revision", "the draft was changed after you reviewed it; review it again").With("revision", rev)
	}
	// The database clock now, under the lock: not the transaction's start.
	var now time.Time
	if err := q.QueryRow(ctx, `SELECT clock_timestamp()`).Scan(&now); err != nil {
		return Version{}, err
	}
	now = now.UTC()
	eff := now
	immediate := true // takes effect at its publication time, set by the database
	backdated := false
	if in.EffectiveAt != nil {
		eff = in.EffectiveAt.UTC().Truncate(time.Microsecond)
		if eff.Before(EarliestEffective) {
			// A sanity bound against mistyped years (0201 for 2021).
			return Version{}, apperr.New(http.StatusBadRequest, "effective_at_out_of_range",
				"the effective date cannot be before %s; check the year", EarliestEffective.Format("2006-01-02")).
				With("earliest", EarliestEffective)
		}
		if latest := now.AddDate(MaxScheduleYears, 0, 0); eff.After(latest) {
			return Version{}, apperr.New(http.StatusBadRequest, "effective_at_out_of_range",
				"the effective date cannot be more than %d years ahead; check the year", MaxScheduleYears).With("latest", latest)
		}
		if eff.Before(now.Add(-BackdateGrace)) {
			backdated = true
			immediate = false
		} else if eff.Before(now) {
			eff = now
		} else {
			immediate = false
		}
	}
	if backdated {
		// A past effective time is for the texts an earlier system showed,
		// so that their imported decisions can be dated when they happened.
		// Once a decision about the document has been recorded here, its
		// history in OpenConsentry is fixed: nothing may take effect before
		// now. Recording locks the document too, so this check is ordered.
		var recorded bool
		if err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM consent_events
			WHERE version_id IN (SELECT id FROM document_versions WHERE document_id = $1) AND source <> 'import')`,
			documentID).Scan(&recorded); err != nil {
			return Version{}, err
		}
		if recorded {
			return Version{}, apperr.Conflict("backdate_not_allowed",
				"decisions about this document have been recorded here, so a new version cannot take effect in the past")
		}
	}
	var lastEff *time.Time
	if err := q.QueryRow(ctx, `SELECT max(effective_at) FROM document_versions WHERE document_id = $1 AND status = 'published'`, documentID).Scan(&lastEff); err != nil {
		return Version{}, err
	}
	if lastEff != nil && !eff.After(*lastEff) {
		return Version{}, apperr.Conflict("effective_order", "a newer version must take effect after %s", lastEff.UTC().Format(time.RFC3339)).
			With("earliest", lastEff)
	}
	// Imported decisions name the version that was in effect when they
	// happened; a new version cannot take effect at or before one of them,
	// or they would point at the wrong text. Imports lock the document too.
	var lastImported *time.Time
	if err := q.QueryRow(ctx, `SELECT max(occurred_at) FROM consent_events
		WHERE version_id IN (SELECT id FROM document_versions WHERE document_id = $1) AND source = 'import'`,
		documentID).Scan(&lastImported); err != nil {
		return Version{}, err
	}
	if lastImported != nil && !eff.After(*lastImported) {
		return Version{}, apperr.Conflict("backdate_before_imports",
			"decisions imported for earlier versions happened until %s, so a new version must take effect after that",
			lastImported.UTC().Format(time.RFC3339)).With("earliest", lastImported)
	}
	contents, err := s.Contents(ctx, q, vid)
	if err != nil {
		return Version{}, err
	}
	// Every language uses exactly the declared placeholders, well formed.
	for _, c := range contents {
		used, err := placeholder.Check(decl, c.Language, c.Title, c.BodyHTML)
		if err != nil {
			return Version{}, err
		}
		if err := placeholder.CheckLanguage(decl, c.Language, used); err != nil {
			return Version{}, err
		}
	}
	hasDefault := false
	for _, c := range contents {
		if c.Language == ws.DefaultLanguage {
			hasDefault = true
		}
		if htmlsafe.IsBlank(c.BodyHTML) {
			return Version{}, apperr.Invalid("the %s text is empty", c.Language).With("language", c.Language)
		}
		if _, err := q.Exec(ctx, `UPDATE version_contents SET sha256 = $3 WHERE version_id = $1 AND language = $2`,
			vid, c.Language, HashHTML(c.BodyHTML)); err != nil {
			return Version{}, err
		}
	}
	if !hasDefault {
		return Version{}, apperr.Invalid("the default language (%s) is required", ws.DefaultLanguage)
	}
	// The trigger sets published_at to the database clock, and effective_at
	// to the same value when none is given.
	var effArg *time.Time
	if !immediate {
		effArg = &eff
	}
	if _, err := q.Exec(ctx, `UPDATE document_versions SET status = 'published', effective_at = $2, published_at = clock_timestamp(),
		published_by = $3, published_by_token = $4, updated_at = now() WHERE id = $1`, vid, effArg, by.user(), by.token()); err != nil {
		return Version{}, err
	}
	return s.VersionByID(ctx, q, documentID, vid)
}

// HexSHA formats a hash.
func HexSHA(b []byte) string { return hex.EncodeToString(b) }

// SortLanguages orders languages with the default first.
func SortLanguages(langs []string, def string) []string {
	out := append([]string(nil), langs...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i] == def {
			return true
		}
		if out[j] == def {
			return false
		}
		return out[i] < out[j]
	})
	return out
}
