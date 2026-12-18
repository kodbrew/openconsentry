# Changelog

Changes to the server. The SDKs keep their own changelogs under `sdk/`.

## Unreleased

### Added

- Placeholders in document texts (`{{price}}`), first part. A version declares them in `placeholders` (`format_version` 1; types `text`, `integer`, `money`, `date` and `enum`; `required`, `personal`, `example`; at most 30), saved with the draft through `PUT …/documents/{id}/draft` and frozen when the version is published. Texts of a version that declares placeholders are checked on save and on publish (texts without a declaration are not checked): `422 placeholder_malformed` for an undeclared, unclosed, split or misplaced placeholder, `422 placeholder_language_mismatch` when a language does not use every declared one. A bad declaration is `400 placeholder_declaration_invalid`. See [Placeholders](docs/system/documents.md#placeholders).
- `GET /v1/documents/{key}`, `GET /v1/client/documents/{key}`, gate checks and the management API's version answers carry `placeholders` for a version that has them; `body_html` is then the template.
- The server's render package (`internal/placeholder`): it checks values, formats them for English and Turkish from fixed tables, escapes them and fills the text in one pass. The render request that uses it comes in a later release.
- Machine translation sends placeholders as markers the provider leaves alone and puts them back.
- Migration 0006: `document_versions.placeholders`.
- Panel: variables in the editor. **Insert variable** in the toolbar puts a variable in the text as a chip that formatting cannot split; it is saved as `{{name}}`, and typed or pasted `{{name}}` becomes a chip too. A **Variables** side panel declares a draft's variables (type, required, personal data, the type's rules, Turkish and English option labels, an example value), checks them before saving and shows a refusal from the server at the variable and field it is about. A published version's variables are read-only. See [In the panel](docs/system/documents.md#in-the-panel).
- Panel: the customer view of a version with variables is filled in with the example values by the server's renderer, through `POST /api/panel/workspaces/{ws}/placeholder-preview` (session cookie only, writes nothing, rate limited per person). Its legend lists each value as the server formatted it; personal data in it is marked as a sample.
- The public document page and the panel's version view show each variable as a `[label]` in the page's language, or `[name]` without one, never raw braces.
- Placeholders: an optional `labels` per item, by language (the workspace's languages, up to 60 characters), naming the variable for readers. The declaration stays `format_version` 1 and declarations without labels stay valid.

### Changed

- A decision about a version with placeholders, recorded or imported, is refused with `400 render_required` until server rendering arrives. Documents without placeholders record exactly as before: the same canonical form and hashes.
- A version with placeholders can be published, but decisions about it cannot be recorded until server rendering lands. Do not publish such versions to documents in use before then.

## 0.2.0 (2026-12-18)

### Added

- Management tokens (`oc_mgmt_…`) for the management API under `/api/v1`: workspace tokens and instance tokens with explicit scopes, created in the panel API or with `openconsentry token create|list|revoke`. See [Management API](docs/reference/management-api.md).
- Panel: a *Tokens* page for workspace management tokens and an *Instance tokens* list in instance administration (role presets, scopes, optional expiry, the token shown once, revoke); the member removal dialog lists the person's tokens; the activity log shows token actors and how each change came.
- `Idempotency-Key` on the management API's create routes (workspaces, documents, gates, keys, tokens).
- An OpenAPI 3.1 document of the management API, `api/openapi/management.yaml`, served at `GET /api/v1/openapi.yaml` without authentication. A test keeps it equal to the server's route table (paths, methods, security, scopes, roles, `Idempotency-Key`), and CI lints it with Redocly CLI.
- Command-line client for the management API: `openconsentry api <operationId>` sends any operation a token may call, driven by the OpenAPI document built into the binary (`openconsentry api --list` lists them), and short commands cover the common steps (`whoami`, `ws create|list|archive`, `doc create|list`, `draft save|publish`, `gate apply`, `key create|revoke`, `audit list`). They read `OC_API_URL` and `OC_MGMT_TOKEN` from the environment only, require `https` except for loopback hosts (or `--allow-http`), and add an `Idempotency-Key` to creates. See [Management API](docs/reference/management-api.md#command-line).
- Rotating management tokens without downtime: `POST /api/v1/tokens/{id}/rotate` and `POST /api/v1/workspaces/{ws}/tokens/{id}/rotate` (panel session only), `openconsentry token rotate ID [--overlap 7d] [--name N]`, and a *Rotate* action in the panel's token lists. The new token gets the same kind, workspace and scopes and takes over the old instance token's workspaces. The old token keeps working, and keeps reaching those workspaces, for an overlap (7 days by default, at most 90, `0` for none), and is listed as *Rotating*. The new token keeps the old one's lifetime unless `expires_at` (`--expires-in`) says otherwise. Access borrowed through a rotation lasts only while the successor is active. Audited as `mgmt_token.rotated`. See [Management API](docs/reference/management-api.md#rotating-a-token).
- Migration 0005: `mgmt_tokens.rotated_to` and `rotated_at`.
- The audit log records who acted (person, token or system) and how (`panel`, `token`, `cli`, `api`, `system`).
- Migration 0004: `mgmt_tokens`, `mgmt_requests`, and token columns on the audit log, workspaces, keys and document versions.

### Changed

- `/v1` refuses management tokens and `/api/v1` refuses `/v1` keys and client tokens, with `401 wrong_credential`.
- Bodies sent with a token are limited to 64 KiB, except draft text, translation and preview.
- Creating keys and tokens is limited to 20 an hour per creator.
