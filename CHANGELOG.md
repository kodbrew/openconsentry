# Changelog

Changes to the server. The SDKs keep their own changelogs under `sdk/`.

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
