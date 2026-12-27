# Changelog

Changes to the server. The SDKs keep their own changelogs under `sdk/`.

## 0.5.0 (2026-12-27)

### Before you upgrade

- **Check your API keys if you created any in the panel.** In every version up to and including 0.4.0, the **New key** window could create a key without being asked to: choosing the mode or the type after typing the name created the key at once, with the choice that was set before. Look through **Developers** for keys nobody meant to create, and revoke the ones you do not use. The same happened in **New token** and **Rotate** (under **Tokens**) when choosing the expiry or the overlap. This version fixes it.
- Migration 0009 adds the column `scopes` to `api_keys` and changes its checks. Do not run it during a database backup: it needs a short lock on `api_keys`, and gives up after 5 seconds instead of holding up requests; run it again then. With `OC_AUTO_MIGRATE` on, the server exits in that case, and each restart tries again. It adds no table, so a runtime role that already has `SELECT, INSERT, UPDATE` on `api_keys` needs no new grant.
- Create limited keys only once every server runs this version. An older server refuses them with 403 (it never treats one as a full key), so after a rollback they do not work until you upgrade again.

### Added

- [Limited keys](docs/reference/api.md#limited-keys) for `/v1`: an API key that can do only what its scopes list (`documents:list`, `documents:render`, `consents:write`, `evidence:read`, `evidence:extend`, `customers:erase`). Give one to a server that faces the internet, so that a leaked key cannot read evidence or erase customers. Everything a scope does not open is refused with 403 `insufficient_scope`, also routes added later, and `consents:write` does not accept `gate`. The scopes are fixed when the key is created. `customers:erase` erases only customers of the key's own workspace and mode. Create them in the panel (**Developers**), with `scopes` on `POST …/keys`, or with `openconsentry key create --scopes`. Existing keys work as before.
- `GET /v1/evidence/{event_id}`: the evidence of one decision by its event id, also after the customer was erased while the document's retention keeps it.
- `GET /v1/workspace` also returns the key's `mode` and `scopes` (`null` for a full key).
- API keys in the management API carry `scopes`, and `purpose` can be `scoped`.

### Fixed

- Panel: choosing one of a row of options (such as **Live**, or a key's type) no longer sends the form it is in. Up to 0.4.0 this could create an API key or a token, or rotate a token, before the form was finished; see "Before you upgrade".

## 0.4.0 (2026-12-25)

### Before you upgrade

- Behind a reverse proxy, load balancer or CDN, set `OC_TRUSTED_PROXIES` (and `OC_CLIENT_IP_HEADER` if it sends the address in another header). Without it the server sees only the proxy, so **all visitors count as one client**: they share the new limit per address (400 requests a second, bursts of 4,000), a few wrong passwords lock everyone out of the sign-in for a while, and decisions record the proxy's address. See [Client IP and proxies](docs/reference/configuration.md#client-ip-and-proxies) and [Check the client address](docs/self-hosting/production.md#check-the-client-address).

### Added

- A general rate limit on the public API (`/v1`), per server instance. Every request first counts against its client address (an IPv6 address by its /64; forwarded only from `OC_TRUSTED_PROXIES`), before its credential is looked up, so requests that fail authentication count too; then against its credential, a server key or a client token's customer. Defaults: 400 requests a second with bursts of 4,000 per address, 200 a second with bursts of 2,000 per credential; set with `OC_RATE_IP_PER_SEC`, `OC_RATE_IP_BURST`, `OC_RATE_KEY_PER_SEC` and `OC_RATE_KEY_BURST` (`0` turns a limit off; the server refuses to start with an invalid value). Over a limit the answer is `429 rate_limited` with `Retry-After`, and the server logs `api.rate_limited` with `limit` and `route_group`. `/healthz`, `/readyz`, the panel and its management API, and the public document pages are not covered. The render limits stay as they are, on top. See [API rate limits](docs/reference/configuration.md#api-rate-limits).
- A one-time warning in the log, `proxy.untrusted`, when requests arrive with a forwarded client address and `OC_TRUSTED_PROXIES` is not set.

### Changed

- Panel: every page works on a phone. Table rows become labelled cards on a narrow screen, with every column; long names, addresses and hashes wrap instead of being cut; buttons, links and menu items are at least 40 px high on touch screens; fields no longer make iOS zoom in; dialogs and menus fit the screen, and on a very low one, such as a phone on its side with its keyboard open, the whole dialog scrolls. A document has a **Details** button that leads to its versions, variables and gates below the text.
- Panel: on a laptop, long names and addresses wrap, so a table shows the state of each row without scrolling sideways. The state is now the column after the name in the lists of evidence, gates and tokens and in the overview's latest decisions.
- Panel: the list of people shows when each account was created at every width; before, only a phone did.
- Panel: the variables card shows each variable by its label in the panel's language, with its key under it; a variable without labels is shown by its key.
- `Retry-After` of a rate limited render is the wait rounded up to whole seconds; before, a wait of exactly N seconds was announced as N + 1.

### Fixed

- Panel: in test mode, the header, the editor's toolbar and the document's bar no longer slide under the test mode band when the page scrolls, and the toolbar stays below the document's bar at every width, also when the bar takes two lines.
- Panel: a sign-in through single sign-on that fails says so instead of showing `auth.ssoFailed`.
- Panel: a list on the admin page, the team's audit log and the appearance settings show the error when they cannot be loaded; before, they looked as if they were still loading. When a list that is already on the screen cannot be read again, or its next page cannot be loaded, its rows stay and the error stands beside them.
- Panel: the document editor stays open when the document cannot be read again after a save; before, an error took its place and text typed since the save was lost.
- Panel: numbers are grouped the same way everywhere (`1,800,000`, in Turkish `1.800.000`), and one of something is written as one ("1 draft", "1 word added").
- Panel: the list that adds a document to a gate shows what it is for instead of an empty box, and a form that was refused scrolls to its error.

## 0.3.0 (2026-12-20)

### Added

- `OC_PUBLIC_DOCS_URL`: the documents' public pages on their own host, for example `https://legal.example.com`. When set, `public_url` and the panel's public link use it, and that host answers only `/doc/…`, `/healthz` and `/readyz` (the panel and the APIs are 404 there; a host that does not parse cleanly gets 400 while the setting is on). The pages keep working on the main host. An `https` origin on a different host from `OC_PUBLIC_URL` (`http` only for localhost); the server refuses to start otherwise. See [A separate host for legal pages](docs/self-hosting/production.md#a-separate-host-for-legal-pages).

- Placeholders in document texts (`{{price}}`), first part. A version declares them in `placeholders` (`format_version` 1; types `text`, `integer`, `money`, `date` and `enum`; `required`, `personal`, `example`; at most 30), saved with the draft through `PUT …/documents/{id}/draft` and frozen when the version is published. Texts of a version that declares placeholders are checked on save and on publish (texts without a declaration are not checked): `422 placeholder_malformed` for an undeclared, unclosed, split or misplaced placeholder, `422 placeholder_language_mismatch` when a language does not use every declared one. A bad declaration is `400 placeholder_declaration_invalid`. See [Placeholders](docs/system/documents.md#placeholders).
- `GET /v1/documents/{key}`, `GET /v1/client/documents/{key}`, gate checks and the management API's version answers carry `placeholders` for a version that has them; `body_html` is then the template.
- The server's render package (`internal/placeholder`): it checks values, formats them for English and Turkish from fixed tables, escapes them and fills the text in one pass. The render request that uses it comes in a later release.
- Machine translation sends placeholders as markers the provider leaves alone and puts them back.
- Migration 0006: `document_versions.placeholders`.
- Server rendering of placeholders, second part. `POST /v1/documents/{key}/render` (server key) and `POST /v1/client/documents/{key}/render` (client token) fill a version in with `values` in the content's language (with the document reads' fallback), store the result and return `{render_id, html, rendered_sha256, document, version_id, version, language, expires_at}`. The `html` is shown byte for byte. A render is usable for 24 hours by one decision; `Idempotency-Key` returns the same render while it can be used. The server route can bind a render to a `customer`. Renders are rate limited per server key and per client token's customer (`429 rate_limited` with `Retry-After`). See [Rendering placeholders](docs/reference/api.md#rendering-placeholders).
- Recording with a render: a decision names `render_id` (`version_id` and `sha256` optional, and must then be the render's). The stored text, values, version and language are copied into the decision's evidence row (`event_evidence`) in the recording transaction; nothing is filled in a second time. New codes: `404 render_not_found`, `410 render_expired`, `409 render_used`, `409 render_customer_mismatch`, `403 values_server_only`; `400 placeholder_unknown` for a render on a version without placeholders or a render request for one.
- Chain fields `rendered_hash` and `values_hash` (HMAC-SHA256 with a random per-event key, kept in the evidence row) on decisions recorded with a render. Verification and the customer export's check recompute them from the evidence row and report `evidence_checked`; they also refuse a decision on a version with placeholders that has no render. See [Filled-in texts](docs/system/evidence.md#filled-in-texts).
- A document setting `values_from_server_only` (on by default for contracts): the document's values then come only from a server key's render for the customer, and client tokens cannot render it. Changing it needs the publisher role or `documents:publish`; audited as `document.values_source_changed`.
- An hourly job deletes renders 72 hours after they expired, used or not (`job=render_purge`).
- `POST /v1/consents`, `/v1/client/consents` and the withdraw routes accept the idempotency key in an `Idempotency-Key` header as well.
- Go SDK: `Render(ctx, key, values, language, opts)`, `Money`, `AcceptingRender`, `DecliningRender`, and `RenderID` on decisions.
- Go SDK catches up with `/v1`: `RecordInput.Presentation` (method, action label, surface, opened and scrolled documents, `scroll_required`) so a Go backend can record clickwrap evidence; `Document.Category` and `PublicURL`; `GateResult.Theme` and `RequireScrollToEnd`; and the event's presentation, import, hash and erase-time fields. The node SDK now sends `scrolled_documents` and `scroll_required` (it dropped them before) and types `theme`, `require_scroll_to_end` and the same event fields.
- Migration 0007: `document_renders`, `event_evidence` (changed only by erasure, guarded by a trigger), `consent_events.rendered_hash` and `values_hash`, `documents.values_from_server_only`.
- Panel: variables in the editor. **Insert variable** in the toolbar puts a variable in the text as a chip that formatting cannot split; it is saved as `{{name}}`, and typed or pasted `{{name}}` becomes a chip too. A **Variables** side panel declares a draft's variables (type, required, personal data, the type's rules, Turkish and English option labels, an example value), checks them before saving and shows a refusal from the server at the variable and field it is about. A published version's variables are read-only. See [In the panel](docs/system/documents.md#in-the-panel).
- Panel: the customer view of a version with variables is filled in with the example values by the server's renderer, through `POST /api/panel/workspaces/{ws}/placeholder-preview` (session cookie only, writes nothing, rate limited per person). Its legend lists each value as the server formatted it; personal data in it is marked as a sample.
- The public document page and the panel's version view show each variable as a `[label]` in the page's language, or `[name]` without one, never raw braces.
- Placeholders: an optional `labels` per item, by language (the workspace's languages, up to 60 characters), naming the variable for readers. The declaration stays `format_version` 1 and declarations without labels stay valid.
- Legal retention of the evidence of filled-in texts. A document setting `evidence_retention` (`"none"` or `{"years": 1-100, "basis": "…"}` with a required basis, default 10 years with the basis "Evidence of the decision", also for existing documents; admins or `settings:write` only, audited as `document.evidence_retention_changed`) is frozen on each decision recorded with a render as `retain_until` and the basis. Erasing a customer keeps the text, values and render key of evidence whose `retain_until` has not passed (`customer_erased_at` is set, with a keyed lookup of the customer id derived from `OC_TOMBSTONE_KEY`) and deletes everything else as before; the audit entry counts it as `evidence_held`. An hourly job (`job=evidence_retention`) erases kept evidence once `retain_until` passes. See [Evidence retention](docs/system/privacy.md#evidence-retention).
- `GET /v1/evidence?customer=<id>` finds a customer id's stored evidence, also after the customer was erased, newest first with `limit` and `before`. `POST /v1/evidence/extend` (`event_ids`, `retain_until`) makes holds longer, never shorter: `404 evidence_not_found`, `409 evidence_erased`, `409 evidence_hold_ended`; audited as `evidence.extended`. See [Evidence](docs/reference/api.md#evidence).
- The customer export's evidence entries carry `retain_until`, `retention_basis` and `customer_erased_at`. In a panel export of an erased customer by anyone but an admin, held evidence is `withheld` (no text, values or key). Every read of an erased customer's held evidence (panel or API export, `GET /v1/evidence`) is audited as `evidence.read`.
- Panel: the document's **Edit details** dialog sets the evidence retention (admins).
- Migration 0008: `documents.evidence_retention_years` and `evidence_retention_basis`; `event_evidence.retain_until`, `hold_basis`, `customer_erased_at`, `subject_lookup`; the evidence trigger also allows extending a hold and keeping held evidence through an erasure, and refuses erasing it before `retain_until`. **Upgrading:** stop every server running an unreleased build with migration 0007 before applying 0008; such a server's erasure of a customer with held evidence is refused.

### Fixed

- `PATCH …/settings` changes only the fields it is sent. Before, a field left out was reset: allowed origins were wiped, the default language became `en`, languages collapsed and network data retention went back to forever. `null` still clears allowed origins and sets retention to keep forever; `slug` is ignored as before.

### Changed

- A decision about a version with placeholders needs a server render (`400 render_required` without one); importing one is refused with `400 render_required`. Documents without placeholders record exactly as before: the same canonical form and hashes.
- Erasing a customer also deletes their renders and the text, values and render key of their decisions' evidence rows, except evidence a document's evidence retention keeps (see Added).
- `ChainReport` has `evidence_checked`.
- The customer export has `evidence`: for each decision recorded with a render, the stored filled-in text, its values, the event's `render_key` (hex) and `erased_at`, read from the evidence row (never filled in again), and a verification step that recomputes `rendered_hash` and `values_hash` from them. The export's own check recomputes them the same way.
- The hourly job also clears the text and values of unused renders once they expire, keeping the row as a marker until it is deleted, and erases the renders and evidence of customers erased in the last 7 days (for a customer erased by an older server during a rolling upgrade).
- A customer's client tokens can hold at most 50 unused, unexpired renders and make at most 200 renders in any 24 hours; over either cap a client render is `429 rate_limited` with `Retry-After`. Server renders do not count.

### Upgrading

- Migration 0007 adds the tables `document_renders` and `event_evidence`. After migrating, re-run the grants for the runtime role ([Upgrades](docs/self-hosting/operations.md#upgrades)), including the new `REVOKE DELETE, TRUNCATE ON event_evidence FROM oc_app;`. Without the grants, rendering, recording a decision with a render, erasing a customer, verifying a chain and exporting a customer all fail, because each of them reads or writes these tables.
- The migration adds its checks on `consent_events.rendered_hash` and `values_hash` as `NOT VALID`, so it does not scan the events table while holding its lock. Existing events have NULL there, which passes them, and new events are checked. To mark them validated, run `ALTER TABLE consent_events VALIDATE CONSTRAINT …` later, once for each of `consent_events_rendered_hash_length`, `consent_events_values_hash_length` and `consent_events_render_hashes`; it does not block recording.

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
