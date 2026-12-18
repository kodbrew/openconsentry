# Management API

The management API is what the panel itself uses, under `/api/v1`. Besides the panel's session cookie it accepts **management tokens**, so scripts and provisioning jobs can create workspaces, write and publish documents, set up gates and hand out application keys without a person signing in.

It is separate from the [consent API](./api) (`/v1`): a `/v1` key never works here, and a management token never works on `/v1`.

## OpenAPI document

Every route, with its request and response bodies, the token scope it needs (`x-oc-scope`) and the lowest panel role allowed (`x-oc-min-role`), is described in an OpenAPI 3.1 document: [`api/openapi/management.yaml`](https://github.com/kodbrew/openconsentry/blob/master/api/openapi/management.yaml). A running server also serves it, without authentication, at `GET /api/v1/openapi.yaml`:

```sh
curl -O https://consent.example.com/api/v1/openapi.yaml
```

The document is written by hand and checked against the server's route table on every build, so a route, a scope or a role cannot change in one without the other.

## Tokens

A management token looks like `oc_mgmt_` followed by 43 characters (256 random bits). It is shown once, when it is created. The server keeps only its SHA-256 hash, as for `/v1` keys. A token is never deleted, only revoked, so the audit log keeps pointing at it.

Send it in the `Authorization` header:

```sh
curl -H "Authorization: Bearer $OC_MGMT_TOKEN" https://consent.example.com/api/v1/workspaces
```

Never put a token in a URL or a query string; the server does not read it there.

There are two kinds:

| Kind | Reaches | Created by |
|---|---|---|
| Workspace token | Its own workspace only | A workspace admin, in the panel; at most the scopes of their role |
| Instance token | Only the workspaces **it created itself** (`POST /api/v1/workspaces`); none other, not even those made in the panel | An instance administrator, in the panel, or the server's command line |

A workspace that a token creates gets no member. Instance administrators see and manage it in the panel like any other.

A token cannot create tokens. A token can revoke itself: `DELETE /api/v1/tokens/{its id}` (or `DELETE /api/v1/workspaces/{ws}/tokens/{its id}` for a workspace token). `GET /api/v1/tokens/self` tells a token what it is.

### Creating the first token

On the server, with the same configuration as `serve`:

```sh
openconsentry token create --instance --name provisioner --scopes workspaces:write,documents:write,documents:publish,gates:write,keys:write,read
openconsentry token list                      # instance tokens; --workspace SLUG for a workspace's
openconsentry token revoke --id <token id>
```

`token create` prints the token once on standard output. `--expires-in 90d` sets an expiry; there is none by default. Every change is written to the audit log with `via: cli`.

In the panel: instance tokens with `POST /api/v1/tokens` (instance administrators), workspace tokens with `POST /api/v1/workspaces/{ws}/tokens` (workspace admins). Body: `{"name": "…", "scopes": ["…"], "expires_at": "2027-01-01T00:00:00Z"}` (`expires_at` is optional). The answer holds the token under `secret`, once. `GET` on the same paths lists the tokens with who created them, how (`created_via`) and when each was last used.

### From the panel

- **Workspace tokens:** *Tokens* in the workspace menu, for workspace admins.
- **Instance tokens:** *Instance administration*, under *Instance tokens*, for instance administrators. A token whose creator is no longer an instance administrator (or whose account is disabled) is marked there.

The list shows each token's name, prefix, scopes, who created it (a person, or *CLI*), when it was created and last used, when it expires and whether it is active, expired or revoked.

**New token** asks for a name, the scopes and an expiry. A role preset (viewer, editor, publisher, admin; on instance tokens also *instance admin*) fills the scope checkboxes, which you can then change. Only the scopes you may grant are offered: `workspaces:write` appears on instance tokens only. The expiry is optional and has no default; choosing *no expiry* shows a reminder to revoke the token when its job is gone.

The token is shown once, with a copy button, and is gone when the dialog closes. **Revoke** asks for confirmation first.

When a member is removed (*Team*, *Remove from workspace*), the dialog lists the tokens and API keys they created that still work, each with a revoke button. The *Activity* log names a token as `token: name (prefix)` and marks every entry with how it came (`panel`, `token`, `cli`, `api`, `system`).

### Lifetime and people leaving

These are deliberate decisions:

- **No mandatory expiry.** `expires_at` is optional and has no default. A token used after it expires gets `401 token_expired`.
- **A token is a service identity, like a `/v1` key.** It keeps working when the person who created it leaves the workspace, is demoted or loses instance administration.

What keeps this in check:

- Every token is listed with its creator and its last use (`last_used_at`, written at most once a minute).
- Workspace admins revoke any token of their workspace, instance administrators any instance token. When a member is about to be removed, `GET /api/v1/workspaces/{ws}/members/{user}/created` lists the tokens they created, next to their keys and the accounts they invited.
- Creating and revoking a token are audited (`mgmt_token.created`, `mgmt_token.revoked`), and so is everything a token does.

## Scopes

A token holds an explicit list of scopes, never a role, so a scope added in a later version does not widen existing tokens.

| Scope | Panel role with the same rights | Allows |
|---|---|---|
| `read` | viewer | Reading workspaces, settings, appearance, documents, versions and gates; gate preview without a customer |
| `documents:write` | editor | Creating and editing documents, drafts, translation, preview |
| `documents:publish` | publisher | Publishing (also scheduled), archiving and restoring documents, public links, document categories |
| `gates:write` | publisher | Creating, changing and deleting gates |
| `appearance:write` | publisher | `PUT …/appearance` |
| `evidence:verify` | publisher | `POST …/verify` |
| `keys:write` | admin | Listing, creating and revoking `/v1` application keys |
| `settings:write` | admin | `PATCH …/settings` (languages, allowed origins, network data retention) |
| `audit:read` | admin | `GET …/audit` |
| `workspaces:write` | instance administrator; instance tokens only | Creating workspaces, `PATCH /api/v1/workspaces/{ws}`, archiving and restoring |

**`keys:write` reaches customer data through `/v1`.** A token with it can create an application key, and an application key reads and erases customer data on `/v1` (`GET /v1/customers/{id}`, `…/export`, `DELETE …`). Treat `keys:write` like access to that data, and give it only to the provisioning job that hands keys to applications. Tokens can create application keys only; an import key (`"purpose": "import"`) needs a person in the panel.

### Closed to tokens

These answer `403 cookie_only` to every token, whatever its scopes: users and members (including the member list), password links, customers and events, and creating tokens. The panel still uses them with the session cookie.

Answers to tokens also leave out personal data: the overview has no recent events, versions show no person's email (work done by a token shows as `token: <name>`), keys and tokens show no person's id, and audit entries show no email addresses and no targets of member, user or customer entries.

Workspace slugs are not secret: creating a workspace with a slug that is taken answers `409 slug_taken`, so a token with `workspaces:write` can tell which slugs exist. Slugs appear in public document links anyway; do not put anything confidential in them.

## Errors

The shape is the same as everywhere: `{"error": {"code", "message", "details"}}`.

| Status | Code | When |
|---|---|---|
| 401 | `wrong_credential` | A `/v1` key or client token, or a token on an old panel path (`/api/w/…`, `/api/admin/…`) |
| 401 | `token_invalid` | Unknown, malformed or revoked token |
| 401 | `token_expired` | The token's `expires_at` has passed |
| 403 | `insufficient_scope` | The token lacks the route's scope; `details.required` names it |
| 403 | `scope_escalation` | A panel user asked for a scope beyond their role |
| 403 | `cookie_only` | The route is closed to tokens |
| 404 | `not_found` | Also for a workspace the token cannot reach |
| 409 | `workspace_archived` | A write to an archived workspace |
| 409 | `idempotency_mismatch`, `idempotency_result_unknown`, `secret_not_replayable` | See below |
| 413 | `body_too_large` | See limits |
| 429 | `rate_limited` | With `Retry-After` |

Rights are checked when the request arrives and again inside the write's own database transaction, so a token revoked while a request is running cannot complete it.

## Idempotency

The create routes accept an `Idempotency-Key` header (up to 200 characters): `POST /api/v1/workspaces`, `POST …/documents`, `POST …/gates`, `POST …/keys`, and the token creation routes. A key belongs to its caller (token or user) and lives for 24 hours.

- The same key with the same request returns the first answer again, with `Idempotent-Replayed: true`. Parallel requests with one key run once.
- The same key with another request: `409 idempotency_mismatch`.
- A failed request is not kept; the key can be used again.
- An answer that carried a secret (a key or token) is stored without it. Its replay is `409 secret_not_replayable` with the id of what was created (`details.id`): revoke it and create a new one.
- `409 idempotency_result_unknown`: the request ran but its answer was not stored. Check the resource with a `GET` before trying again.

## Limits

- Bodies: 64 KiB for writes, except draft text, translation and preview, which keep 4 MiB.
- Per token: 300 requests and 60 writes a minute.
- Unknown tokens: after 30 from one address (IPv6 by /64) in 10 minutes, further unknown tokens from it get 429 until the oldest failures leave the window. Valid tokens from that address keep working, so guessing cannot lock out other clients behind the same proxy or egress.
- Behind a reverse proxy, set `OC_TRUSTED_PROXIES` (and `OC_CLIENT_IP_HEADER` if the proxy sends the client address in another header, such as `CF-Connecting-IP`). Without it every request seems to come from the proxy and all clients share one address for these limits. See [Configuration](./configuration#client-ip-and-proxies).
- Creating keys and tokens: 20 an hour per creator (token or person), counted in the database, so exact across replicas. The command line has no quota.

The per-minute limits, like the other limits of the server, are kept per instance: with N replicas a client gets up to N times them. See [Deployment](./deployment).

## Audit

Every change through the management API writes an audit entry. Each entry records its actor (`user`, `token` or `system`) and `via`: `panel`, `token`, `cli`, `api` (a `/v1` key) or `system`. Documents, versions, keys and workspaces made by a token record the token, never a person.

## Example: provisioning an application

```sh
API=https://consent.example.com/api/v1
AUTH="Authorization: Bearer $OC_MGMT_TOKEN"

curl -sf -H "$AUTH" -H "Idempotency-Key: ws-shop" -X POST $API/workspaces \
  -d '{"slug":"shop","name":"Shop","default_language":"en"}'
DOC=$(curl -sf -H "$AUTH" -H "Idempotency-Key: doc-terms" -X POST $API/workspaces/shop/documents \
  -d '{"key":"terms","name":"Terms of use"}' | jq -r .id)
REV=$(curl -sf -H "$AUTH" $API/workspaces/shop/documents/$DOC | jq '.versions[0].revision')
REV=$(curl -sf -H "$AUTH" -X PUT $API/workspaces/shop/documents/$DOC/draft \
  -d "{\"revision\":$REV,\"contents\":[{\"language\":\"en\",\"title\":\"Terms\",\"body_html\":\"<p>…</p>\"}]}" | jq .version.revision)
curl -sf -H "$AUTH" -X POST $API/workspaces/shop/documents/$DOC/draft/publish -d "{\"revision\":$REV}"
curl -sf -H "$AUTH" -H "Idempotency-Key: gate-signup" -X POST $API/workspaces/shop/gates \
  -d "{\"key\":\"signup\",\"name\":\"Sign-up\",\"documents\":[{\"document_id\":\"$DOC\",\"required\":true}]}"
curl -sf -H "$AUTH" -X POST $API/workspaces/shop/keys -d '{"name":"shop backend","mode":"live"}' | jq -r .secret
```

The key creation has no `Idempotency-Key` here on purpose: a replay could not return the secret anyway.
