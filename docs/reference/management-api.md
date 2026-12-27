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

A token cannot create tokens, so it cannot rotate one either (see [Rotating a token](#rotating-a-token)). A token can revoke itself: `DELETE /api/v1/tokens/{its id}` (or `DELETE /api/v1/workspaces/{ws}/tokens/{its id}` for a workspace token). `GET /api/v1/tokens/self` tells a token what it is.

### Creating the first token

On the server, with the same configuration as `serve`:

```sh
openconsentry token create --instance --name provisioner --scopes workspaces:write,documents:write,documents:publish,gates:write,keys:write,read
openconsentry token list                      # instance tokens; --workspace SLUG for a workspace's
openconsentry token revoke --id <token id>
openconsentry token rotate <token id> [--overlap 7d] [--name N] [--expires-in 90d]
```

`token create` prints the token once on standard output. `--expires-in 90d` sets an expiry; there is none by default. Every change is written to the audit log with `via: cli`. These four work on the database, not through the API; the other management commands of the binary call the API with a token (see [Command line](#command-line)).

In the panel: instance tokens with `POST /api/v1/tokens` (instance administrators), workspace tokens with `POST /api/v1/workspaces/{ws}/tokens` (workspace admins). Body: `{"name": "…", "scopes": ["…"], "expires_at": "2027-01-01T00:00:00Z"}` (`expires_at` is optional). The answer holds the token under `secret`, once. `GET` on the same paths lists the tokens with who created them, how (`created_via`) and when each was last used.

### From the panel

- **Workspace tokens:** *Tokens* in the workspace menu, for workspace admins.
- **Instance tokens:** *Instance administration*, under *Instance tokens*, for instance administrators. A token whose creator is no longer an instance administrator (or whose account is disabled) is marked there.

The list shows each token's name, prefix, scopes, who created it (a person, or *CLI*), when it was created and last used, when it expires and whether it is active, expired or revoked.

**New token** asks for a name, the scopes and an expiry. A role preset (viewer, editor, publisher, admin; on instance tokens also *instance admin*) fills the scope checkboxes, which you can then change. Only the scopes you may grant are offered: `workspaces:write` appears on instance tokens only. The expiry is optional and has no default; choosing *no expiry* shows a reminder to revoke the token when its job is gone.

The token is shown once, with a copy button, and is gone when the dialog closes. **Revoke** asks for confirmation first.

When a member is removed (*Team*, *Remove from workspace*), the dialog lists the tokens and API keys they created that still work, each with a revoke button. The *Activity* log names a token as `token: name (prefix)` and marks every entry with how it came (`panel`, `token`, `cli`, `api`, `system`).

### Rotating a token

Rotating replaces a token with a new one without downtime: the job switches to the new secret while the old one still works.

- In the panel: **Rotate** on an active token, in *Tokens* (workspace tokens, workspace admins) or *Instance tokens* (instance administrators).
- On the server: `openconsentry token rotate <token id> [--overlap 7d] [--name N] [--expires-in 90d]`. It prints the new token once.
- Through the API, with the panel session only: `POST /api/v1/tokens/{id}/rotate` (instance tokens) and `POST /api/v1/workspaces/{ws}/tokens/{id}/rotate` (workspace tokens). The body is optional: `{"overlap": "7d", "name": "…", "expires_at": "…"}`. The answer holds the new token under `token` and `secret` (shown once), the old one under `rotated_from`, and `workspaces_moved`.

In one transaction, a rotation:

1. creates a new token of the same kind, workspace and scopes, named `<old name> (rotated)` unless you give a name. It keeps the old token's lifetime: if the old token was created to expire after, say, 90 days, the new one expires 90 days after the rotation (counted from the old token's original expiry, not the end of the overlap); if the old token had no expiry, neither has the new one. Give `expires_at` (or `--expires-in` on the command line) to set another expiry;
2. moves every workspace the old instance token owns to the new token;
3. links the old token to the new one (`rotated_to`, `rotated_at`) and sets its `expires_at` to the end of the **overlap**: 7 days by default, at most 90 days (`72h`, `30d`, …; `0` ends it at once). An earlier expiry the old token already had is kept;
4. writes the audit entry `mgmt_token.rotated` with the old and new token ids and prefixes, the overlap and how many workspaces moved.

During the overlap the old token keeps working as before: an old instance token still reaches the workspaces it handed over (as long as its successor is active, see below), and a workspace it creates belongs to the new token, so nothing is left behind when the old token ends. After the overlap, or once you revoke the old token, it gets `401` and reaches nothing.

Rules:

- Who may rotate is who may create that kind of token: instance administrators for instance tokens, workspace admins for workspace tokens (within their role's scopes, `403 scope_escalation`). A token cannot rotate any token, not even itself (`403 cookie_only`).
- Only an active token can be rotated (`409 token_inactive` for a revoked or expired one), and only once (`409 already_rotated`, with `details.rotated_to`): rotate its successor instead.
- Access is borrowed only through active successors. If the token an old one was rotated to is revoked or expires (say the new token leaked and you revoked it), the old token no longer reaches anything through it, even within its own overlap, and creating a workspace with it answers `409 rotation_successor_inactive`. The same holds further down a chain: with A → B → C, revoking B also cuts A off from C's workspaces. A successor rotated again with a shorter overlap therefore ends its predecessors' borrowed access when that overlap ends.
- An old token reaches its successors' workspaces through at most three rotations. A token four or more rotations old reaches none of them, and creating a workspace with it answers `409 rotation_chain_too_long`.
- Rotation routes are create routes: they take an `Idempotency-Key` and a replay answers `409 secret_not_replayable`. They count toward the limit of 20 keys and tokens an hour.

The panel lists an old token as *Rotating* with "Rotated → *new name*, expires *date*" until it expires.

### Lifetime and people leaving

These are deliberate decisions:

- **No mandatory expiry.** `expires_at` is optional and has no default. A token used after it expires gets `401 token_expired`.
- **A token is a service identity, like a `/v1` key.** It keeps working when the person who created it leaves the workspace, is demoted or loses instance administration.

What keeps this in check:

- Every token is listed with its creator and its last use (`last_used_at`, written at most once a minute).
- Workspace admins revoke any token of their workspace, instance administrators any instance token. When a member is about to be removed, `GET /api/v1/workspaces/{ws}/members/{user}/created` lists the tokens they created, next to their keys and the accounts they invited.
- Creating, rotating and revoking a token are audited (`mgmt_token.created`, `mgmt_token.rotated`, `mgmt_token.revoked`), and so is everything a token does.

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
| `settings:write` | admin | `PATCH …/settings` (languages, allowed origins, network data retention; only the fields sent change, `null` clears) |
| `audit:read` | admin | `GET …/audit` |
| `workspaces:write` | instance administrator; instance tokens only | Creating workspaces, `PATCH /api/v1/workspaces/{ws}`, archiving and restoring |

**`keys:write` reaches customer data through `/v1`.** A token with it can create an application key, and an application key reads and erases customer data on `/v1` (`GET /v1/customers/{id}`, `…/export`, `DELETE …`). Treat `keys:write` like access to that data, and give it only to the provisioning job that hands keys to applications. To hand out less, create a [limited key](./api.md#limited-keys) by sending `scopes`, for example `{"name": "checkout", "mode": "live", "scopes": ["documents:render", "consents:write"]}`. That narrows the key, not the token: the token can still create a full one. Tokens can create application and limited keys; an import key (`"purpose": "import"`) needs a person in the panel.

### Closed to tokens

These answer `403 cookie_only` to every token, whatever its scopes: users and members (including the member list), password links, customers and events, and creating and rotating tokens. The panel still uses them with the session cookie.

Answers to tokens also leave out personal data: the overview has no recent events, versions show no person's email (work done by a token shows as `token: <name>`), keys and tokens show no person's id, and audit entries show no email addresses and no targets of member, user or customer entries.

Workspace slugs are not secret: creating a workspace with a slug that is taken answers `409 slug_taken`, so a token with `workspaces:write` can tell which slugs exist. Slugs appear in public document links anyway; do not put anything confidential in them.

## Errors

The shape is the same as everywhere: `{"error": {"code", "message", "details"}}`.

| Status | Code | When |
|---|---|---|
| 400 | `placeholder_declaration_invalid` | A draft's `placeholders` declaration breaks its rules; `details.field` points at the field. See [Placeholders](../system/documents.md#placeholders) |
| 401 | `wrong_credential` | A `/v1` key or client token, or a token on an old panel path (`/api/w/…`, `/api/admin/…`) |
| 401 | `token_invalid` | Unknown, malformed or revoked token |
| 401 | `token_expired` | The token's `expires_at` has passed |
| 403 | `insufficient_scope` | The token lacks the route's scope; `details.required` names it |
| 403 | `scope_escalation` | A panel user asked for a scope beyond their role |
| 403 | `cookie_only` | The route is closed to tokens |
| 404 | `not_found` | Also for a workspace the token cannot reach |
| 409 | `workspace_archived` | A write to an archived workspace |
| 409 | `already_rotated`, `token_inactive` | Rotating a token that was already rotated, or is revoked or expired |
| 409 | `rotation_chain_too_long`, `rotation_successor_inactive` | A workspace created by a token more than three rotations old, or one whose successor is revoked or expired |
| 409 | `idempotency_mismatch`, `idempotency_result_unknown`, `secret_not_replayable` | See below |
| 413 | `body_too_large` | See limits |
| 422 | `placeholder_malformed`, `placeholder_language_mismatch` | A draft's text breaks the placeholder rules on save or publish; `details` has `reason`, `language` and `name` |
| 429 | `rate_limited` | With `Retry-After` |

Rights are checked when the request arrives and again inside the write's own database transaction, so a token revoked while a request is running cannot complete it.

## Idempotency

The create routes accept an `Idempotency-Key` header (up to 200 characters): `POST /api/v1/workspaces`, `POST …/documents`, `POST …/gates`, `POST …/keys`, and the token creation and rotation routes. A key belongs to its caller (token or user) and lives for 24 hours.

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

## Command line

The `openconsentry` binary also calls the management API of a running server over HTTP, so the flow above needs no `curl` and no `jq`. These commands need no database access: run them from any machine that can reach the server.

They read two environment variables, and nothing else:

| Variable | Value |
|---|---|
| `OC_API_URL` | The server's address, for example `https://consent.example.com` (a trailing `/api/v1` is accepted) |
| `OC_MGMT_TOKEN` | A management token, `oc_mgmt_…` |

The token is never taken as a command-line flag, because flags end up in the shell history and in the process list. The commands never print it, not even in error messages.

`OC_API_URL` must use `https`. Plain `http` is accepted only for `localhost`, `127.0.0.1` and `::1`, the same rule as the SDKs; `--allow-http` (on every command) accepts it for another host, for example inside a private network. Redirects are not followed, and every request times out after 60 seconds.

Answers are printed as JSON on standard output: indented on a terminal, as received when piped (to `jq`, for example). An error answer is printed as its status, `code`, `message` and `details` on standard error, and the command exits with status 1:

```text
error: createDocument: 403 Forbidden: insufficient_scope: this route needs the documents:write scope (required="documents:write"); the token lacks this scope: create a token with it
```

### Two kinds of commands

| Commands | Work on | Need |
|---|---|---|
| `serve`, `migrate`, `verify`, `user password-link`, `token create\|list\|revoke`, `tombstone-key`, `healthcheck` | The server's database, directly | The server's configuration (`OC_DATABASE_URL` …); run them on the server |
| `api`, `whoami`, `ws`, `doc`, `draft`, `gate`, `key`, `audit` | A running server, through `/api/v1` | `OC_API_URL` and `OC_MGMT_TOKEN` |

`token` stays a database command: it makes the first token before any token exists, and a token cannot create tokens.

### Any operation: `openconsentry api`

`openconsentry api <operationId>` sends any operation of the [OpenAPI document](#openapi-document) that a token may call. The document is built into the binary, so the command always matches the server it was released with.

```sh
openconsentry api --list                                  # operationIds, methods, paths and scopes
openconsentry api getSettings --ws shop
openconsentry api getDocumentVersion --ws shop --id "$DOC" --param n=2
openconsentry api listDocuments --ws shop --query archived=1
openconsentry api updateSettings --ws shop --body @settings.json
openconsentry api setDocumentPublicLink --ws shop --id "$DOC" --body '{"enabled":true}'
echo '{"ai_translation":false}' | openconsentry api updateWorkspace --ws shop --body -
```

- `--ws` fills `{ws}`, `--id` fills `{id}`, and `--param name=value` any other path parameter.
- `--query name=value` adds a query parameter the document names; others are refused.
- `--body` takes `@file.json`, `-` for standard input, or the JSON itself.
- The create operations get an `Idempotency-Key` (a random UUID) automatically, so a request the network sends twice creates one resource. Other operations get none.
- Operations closed to tokens (members, users, customers, events, creating tokens) and the public `getOpenAPISpec` are refused before anything is sent.

### Short commands

For the common steps. Each sends the operations named here and nothing else:

| Command | Operations | Scope |
|---|---|---|
| `whoami` | `getTokenSelf` | any token |
| `ws create --slug S --name N [--default-language en] [--languages en,tr]` | `createWorkspace` | `workspaces:write` |
| `ws list` | `listWorkspaces` | `read` |
| `ws archive --ws S [--restore]` | `archiveWorkspace` | `workspaces:write` |
| `doc create --ws S --key K --name N [--kind] [--description] [--category]` | `createDocument` | `documents:write` |
| `doc list --ws S [--archived]` | `listDocuments` | `read` |
| `draft save --ws S --doc ID --lang tr --html-file F [--title T] [--summary S]` | `startDraft`, `getDocumentVersion`, `saveDraft` | `documents:write`, `read` |
| `draft publish --ws S --doc ID [--effective-at T]` | `getDocument`, `publishDraft` | `read`, `documents:publish` |
| `gate apply --ws S --file gate.json` | `listGates`, then `createGate` or `updateGate` | `read`, `gates:write` |
| `key create --ws S --mode live\|test [--name N] [--scopes A,B]` | `createKey` | `keys:write` |
| `key revoke --ws S --id ID` | `revokeKey` | `keys:write` |
| `audit list --ws S [--before ENTRY_ID]` | `listAudit` | `audit:read` |

- `draft save` handles the revision for you: it opens the draft (or takes the open one), reads its texts and revision, replaces the one language and saves. The other languages and their titles stay as they are. `--title` is needed only for a language the draft does not have yet. A `409 stale_revision` means someone saved the draft in between; run the command again.
- `draft publish` publishes the open draft at its current revision. `--effective-at` (RFC 3339) schedules it, or backdates it when in the past.
- `gate apply` takes the body of `POST …/gates` (`key`, `name`, `description`, `documents`, `require_scroll_to_end`). When a gate with that `key` exists it replaces it, otherwise it creates it, so the same file can be applied again.
- `key create` prints the key's `secret` once. `--scopes documents:render,consents:write` makes a [limited key](./api.md#limited-keys); without the flag it is a full application key.

The provisioning example above, with the command line:

```sh
export OC_API_URL=https://consent.example.com
export OC_MGMT_TOKEN=…   # from a secret store, not typed on the command line

openconsentry whoami
openconsentry ws create --slug shop --name Shop --default-language en
DOC=$(openconsentry doc create --ws shop --key terms --name "Terms of use" | jq -r .id)
openconsentry draft save --ws shop --doc "$DOC" --lang en --title Terms --html-file terms.en.html
openconsentry draft publish --ws shop --doc "$DOC"
openconsentry gate apply --ws shop --file signup-gate.json
openconsentry key create --ws shop --mode live --name "shop backend" | jq -r .secret
```

with `signup-gate.json`:

```json
{ "key": "signup", "name": "Sign-up", "documents": [{ "document_id": "…", "required": true }] }
```
