# Access and security

## Panel accounts

People sign in to the panel with:
- **Email and password.** Passwords are hashed with argon2id. Sign-in attempts are limited per network and per account, and unknown emails are limited exactly like real ones, so the limit reveals nothing.
- **Single sign-on (OIDC)**, with Authentik, Keycloak, Google or any OpenID Connect provider. See [Connecting Authentik](../self-hosting/authentik) and [Other OIDC providers](../self-hosting/oidc).
- **Both.**

New people get a one-time link, valid for 7 days, to choose a password or to sign in with SSO for the first time. The token sits in the part of the URL after `#`, so it never reaches server or proxy logs.

### Roles

Roles are per workspace; one person can be an admin in one workspace and a viewer in another.

| Role | Can |
|---|---|
| **Viewer** | Read documents, gates, customers and evidence |
| **Editor** | + create documents, write drafts |
| **Publisher** | + publish versions, edit gates and the consent screens' appearance, verify the chain |
| **Admin** | + manage members, API keys and settings; erase customers; read the audit log |

An instance **superadmin** creates workspaces and manages all accounts. With SSO, `OC_OIDC_ADMIN_GROUP` makes a group in your identity provider the source of truth for superadmins.

### Sessions

- **Cookies:** sessions are cookies with `HttpOnly`, `SameSite=Lax`, and `Secure` over HTTPS. They expire after `OC_SESSION_TTL` of inactivity (12 h by default).
- **CSRF:** every change needs a CSRF token and the exact origin.
- **Instant effect:** when anything about an account changes, every existing session of that account stops working at once. This covers a password change, linking SSO, disabling the account, removal from a workspace, and a role change.

**Rights are checked twice.** They are checked once when the request arrives, and again inside the database transaction that makes the change. So a person removed a moment ago cannot finish a change they started.

### Audit log

Every change made in the panel is logged with who and when: documents, versions, gates (and their scroll setting, `gate.scroll_setting_changed`), keys, members, settings, the appearance of the consent screens (`workspace.appearance_changed`, with the keys that changed), erasures, and the machine translation permission. Imports are logged too, and so is every machine translation (provider and languages, never the text), even when the person lost their role while the provider was working. Account events are logged as well: the first administrator created on the setup screen (`user.created` with `via: first_run`, the client IP and the user agent), a password set from a link (`user.setup_completed`, in the workspace whose admin issued the link), a password change (`user.password_changed`), and a change of instance administrator rights (`user.superadmin_changed`, from the panel or from the single sign-on admin group). Admins see the workspace's entries under **Team**.

Each entry records its actor (a person, a [management token](#management-tokens) or the system) and how the change came, as `via`: `panel` (a person in the panel), `token` (a management token), `cli` (the server's command line, such as `openconsentry token create`), `api` (a `/v1` key) or `system`. Work done by a token is written to the token, never to the person who created it.

## API keys

| Kind | Looks like | Can |
|---|---|---|
| **Application** | `oc_live_…` / `oc_test_…` | Check gates, record and withdraw decisions, read and erase customers, read documents, issue client tokens |
| **Limited** | `oc_live_…` / `oc_test_…` | Only what its [scopes](../reference/api.md#limited-keys) list, for example fill in documents and record decisions, but not read or erase customers |
| **Import** | `oc_live_…` / `oc_test_…` | Only `POST /v1/import/events` |

- **Reach:** a key belongs to one workspace and one mode.
- **Least privilege:** give a server that faces the internet a limited key. If it leaks, whoever holds it cannot read evidence or erase customers. A limited key's scopes are fixed when it is created.
- **Storage:** it is shown once when created; only its hash is stored. Last use is recorded.
- **Revoking:** revoking is immediate, and also kills the client tokens the key issued.
- **When an admin leaves:** the remove-member dialog lists the keys that person created, so they can be rotated.

## Client tokens

A client token (`oc_ct_…`) lets a browser or mobile app act for **one customer**, for 15 minutes (`OC_CLIENT_TOKEN_TTL`). Your backend creates it for the signed-in user with an application key. It can only:
- check a gate;
- record and withdraw decisions;
- read that customer's status.

It can't name a different customer, read documents in bulk, export or erase.

**Browsers** are limited to the workspace's **allowed origins**: requests from any other site are refused, and CORS only answers allowed origins. **Mobile apps** send no origin, so for them the token alone is the limit.

## Management tokens

A management token (`oc_mgmt_…`) lets a script or a provisioning job use the management API under `/api/v1`, the API the panel itself uses, without a person signing in. It never works on `/v1`, and `/v1` keys never work on `/api/v1`.

- **Two kinds:** a **workspace token** reaches its own workspace. An **instance token** reaches only the workspaces it created itself, not the others on the instance.
- **Created by:** workspace admins (workspace tokens) and superadmins (instance tokens) in the panel, or the server's command line (`openconsentry token create`), which is how the first instance token is made. A token cannot create tokens.
- **Scopes:** a token holds an explicit list of scopes, never a role: `read`, `documents:write`, `documents:publish`, `gates:write`, `appearance:write`, `evidence:verify`, `keys:write`, `settings:write`, `audit:read`, and `workspaces:write` for instance tokens. A person can grant only the scopes of their own role. `keys:write` reaches customer data through the application keys it creates; give it only to the job that hands keys to applications.
- **Closed to tokens:** members, user accounts, password links, customers and events, and creating tokens. Answers to tokens leave out people's emails and ids.
- **Storage:** shown once when created; only its hash is stored. Its last use is recorded.
- **Lifetime:** an expiry is optional. A token keeps working when its creator leaves; the list shows who created each token, and the remove-member dialog lists the tokens that person created, so they can be revoked.

See [Management API](../reference/management-api) for the scope table, errors and limits.

## Network

- **Client IP:** forwarded headers are trusted only from the proxies you list in `OC_TRUSTED_PROXIES`. Otherwise the connection's address is used, so a client can't fake its IP.
- **Security headers:** responses carry a strict content security policy for the panel, `X-Content-Type-Options`, `Referrer-Policy` and `frame-ancestors 'none'`.
- **Outbound calls:** the server calls only your OIDC provider, your trace collector if set, and the machine translation providers that have a key. It honours `HTTPS_PROXY`. Translation provider addresses must be public `https` addresses: this is checked at startup and again for every direct connection, and redirects are not followed.

## Known limits

- **Accounts created by a workspace admin outlive that admin.** Removing the admin doesn't remove those accounts. Review members when an admin leaves.
- **API keys and management tokens outlive their creator.** They keep working after the person who created them leaves, until revoked.
- **The per-account sign-in limit can be abused.** The limit (10 attempts in 10 minutes) also blocks the right password, so someone who knows an email can keep that account's password sign-in blocked. SSO is unaffected.
