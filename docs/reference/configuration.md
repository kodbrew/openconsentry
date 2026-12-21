# Configuration

OpenConsentry reads its configuration from environment variables. Any variable `X` can instead be read from a file named in `X_FILE`, for example `OC_DATABASE_URL_FILE=/run/secrets/oc_db`. That keeps secrets out of the environment and out of `docker inspect`.

The server refuses to start when a value is invalid and lists every problem in one message.

## Core

| Variable | Default | |
|---|---|---|
| `OC_DATABASE_URL` | required | PostgreSQL URL, for example `postgres://oc_app:…@db:5432/openconsentry?sslmode=require`. Use the runtime role here ([deployment](deployment.md#database-roles)). |
| `OC_PUBLIC_URL` | none | The address people open the panel at, as an origin only (scheme and host, no path). Required with OIDC, for the exact redirect URI. When set, password links and the documents' [public links](../system/documents.md#public-links) use it. Without it the panel works at whatever address the browser uses: by IP, by name, or behind a proxy. Set it if you use public links: `public_url` is built from it (or from `OC_PUBLIC_DOCS_URL` when that is set), and is `null` when neither is set. |
| `OC_PUBLIC_DOCS_URL` | none | A separate address for the documents' [public pages](../system/documents.md#public-links), for example `https://legal.example.com`: an origin only, `https` (`http` only for `localhost` or a loopback IP), on a different host from `OC_PUBLIC_URL`. When set, every public link (`public_url`, the panel's link, the links inside the page) uses it, and on that host only `/doc/…`, `/healthz` and `/readyz` answer; everything else, the panel and both APIs included, is 404. While it is set, a request whose host does not parse cleanly gets 400. The host is the request's `Host`, or `X-Forwarded-Host` from an address in `OC_TRUSTED_PROXIES`. The pages also keep working on the panel's address, so links made earlier do not break. See [A separate host for legal pages](../self-hosting/production.md#a-separate-host-for-legal-pages). |
| `OC_LISTEN_ADDR` | `:8080` | Listen address. |
| `OC_LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error`. Logs are JSON on stdout. |
| `OC_AUTO_MIGRATE` | `false` | Apply migrations at startup. Without it, `serve` refuses to start while migrations are pending; run `openconsentry migrate` (with the owner role) first. |
| `OC_SHUTDOWN_DELAY` | `5s` | On SIGTERM, `/readyz` answers 503 for this long before the listener closes, so the proxy stops sending new requests. In-flight requests then get up to 20 s to finish. Ctrl-C skips the delay. |

## Erasure and import

| Variable | Default | |
|---|---|---|
| `OC_TOMBSTONE_KEY` | required by `serve` | At least 32 characters of random data, for example from `openssl rand -hex 32`. Prefer `OC_TOMBSTONE_KEY_FILE`. |

When a customer is erased, each source id of their [imported decisions](../guide/import) leaves a tombstone: an HMAC-SHA256 of the system name and the id, keyed with a per-workspace key derived from `OC_TOMBSTONE_KEY`. Importing the same decision again is then refused with `import_erased`, so an erased person can't come back through a re-run import. A tombstone contains nothing about the customer. The same key, under another label, keys the lookup that lets your server find evidence an [evidence retention](../system/privacy.md#evidence-retention) keeps after an erasure.

- **Keep the key out of the database.** It is read only from the environment or a file and is never written to the database, so a database dump alone can't be used to guess ids against the tombstones. Store it with your other secrets, not in the database's backups.
- **Never change it by accident.** On its first start the server stores a fingerprint of the key in the database: an HMAC-SHA256 of a fixed label, keyed with it, which can't be turned back into the key. On every start it compares the key with that fingerprint and refuses to start when they differ, because with another key every existing tombstone is unrecognizable and ids of customers erased before the change could be imported again.
- **Changing it on purpose.** Stop the servers, set the new key, and run `openconsentry tombstone-key replace --confirm` (with the new key in its environment). It stores the new key's fingerprint, prints how many tombstones it no longer recognizes, and writes `tombstone_key.replaced` to the audit log, which also counts the evidence lookups it no longer recognizes (that evidence stays, but `GET /v1/evidence` can no longer find it by customer id). Before importing again, check your import files against the erasure requests you have answered.
- **Without it the server does not start.** `serve` refuses to start when the key is missing, shorter than 32 characters, or plainly not random: fewer than 10 different characters, or a shorter pattern repeated. Erasure and import never run without tombstones. (`migrate`, `user` and `verify` don't need it.)

## Panel sign-in

| Variable | Default | |
|---|---|---|
| `OC_AUTH_LOCAL` | `true` | Email and password accounts. At least one sign-in method must be on. |
| `OC_SESSION_TTL` | `12h` | Idle lifetime of a panel session. |

### Panel origin and cookies

The panel needs no configured address. It takes the scheme and host the browser used, or `X-Forwarded-Proto` and `X-Forwarded-Host` from a trusted proxy, and:

- rejects changes whose `Origin` header names another origin;
- binds each session to that origin, so a session cookie presented at another host name finds no session;
- sets the session cookie host-only and `HttpOnly`; over https it is `__Host-oc_session` with `Secure`, over plain http it is `oc_session`.

Over plain http the password crosses the network unencrypted. Use http only on localhost or a private network; anywhere else, put the panel behind https.

### OIDC (Authentik, Keycloak, Google, …)

OIDC is on when `OC_OIDC_ISSUER` is set. Register the redirect URI `${OC_PUBLIC_URL}/auth/oidc/callback` with your provider.

| Variable | Default | |
|---|---|---|
| `OC_OIDC_ISSUER` | | Issuer URL. Discovery is read from `/.well-known/openid-configuration`. |
| `OC_OIDC_CLIENT_ID` | | Required with an issuer. |
| `OC_OIDC_CLIENT_SECRET` | | Required with an issuer. Prefer `OC_OIDC_CLIENT_SECRET_FILE`. |
| `OC_OIDC_SCOPES` | `openid email profile` | Add `groups` if your provider needs it to send the groups claim. |
| `OC_OIDC_GROUPS_CLAIM` | `groups` | Claim holding the user's groups. |
| `OC_OIDC_ADMIN_GROUP` | | When set, members of this group are instance superadmins and nobody else is. It is checked at every sign-in. |
| `OC_OIDC_AUTO_CREATE` | `false` | Create an account (with no workspaces) for unknown identities that have a verified email. |
| `OC_OIDC_LINK_EXISTING` | `false` | Allow an identity to claim an account that already has a password or has signed in. Linking removes the password. |
| `OC_OIDC_BUTTON_LABEL` | `Single sign-on` | Text of the sign-in button. |

With Authentik, create an OAuth2/OpenID provider (confidential client, signing key set) and an application for it. The issuer is then `https://auth.example.com/application/o/<slug>/`.

To use OIDC only, set `OC_AUTH_LOCAL=false`. The panel's first-run setup screen creates a password account, so it is not offered then: the first superadmin comes from `OC_OIDC_ADMIN_GROUP`, or you create it on the setup screen before you turn password sign-in off. With password sign-in off, no admin group and no administrator yet, nobody could ever become one: the server says so at start with an ERROR (`auth.no_admin_possible`). See [Connecting Authentik](../self-hosting/authentik#first-admin).

## Client IP and proxies

The server records the client's IP with each decision and limits sign-in attempts and [API requests](#api-rate-limits) per IP. Behind a proxy it must know which forwarded header to trust.

::: warning Set this behind every proxy
Without `OC_TRUSTED_PROXIES`, every request seems to come from the proxy: all decisions record the proxy's address, and the sign-in limit per IP counts everyone together, so a few wrong passwords lock all users out for a while. The API's limit per address then also counts all API traffic together. Never set it to `0.0.0.0/0` or `::/0`: then any client can choose the IP that is recorded.
:::

| Variable | Default | |
|---|---|---|
| `OC_TRUSTED_PROXIES` | none | Comma-separated addresses or CIDRs of your proxies, for example `10.0.0.0/8`. Forwarded headers are read only from these: the client IP header, and `X-Forwarded-Proto` and `X-Forwarded-Host` for the panel's origin. |
| `OC_CLIENT_IP_HEADER` | `x-forwarded-for` | `x-forwarded-for`, `cf-connecting-ip`, `x-real-ip` or `true-client-ip`. |

For `x-forwarded-for`, the client is the right-most address that is not a trusted proxy. All `X-Forwarded-For` header lines are read together, in order, as one list. A single-value header (`cf-connecting-ip` and the others) that arrives more than once is ignored, and the connection's address is used.

## API

| Variable | Default | |
|---|---|---|
| `OC_CLIENT_TOKEN_TTL` | `15m` | Lifetime of browser client tokens (`oc_ct_…`). |

### API rate limits

Every request to the public API (`/v1/…`) is limited twice, per server instance:

1. **Per client address**, before the credential is looked at: requests that fail authentication count too, so floods and key guessing are throttled before any database work. The address is the connection's, or the forwarded one from an address in [`OC_TRUSTED_PROXIES`](#client-ip-and-proxies); forwarded headers are never trusted otherwise. An IPv6 address counts by its /64.
2. **Per credential**, right after it is found: a server key (application or import), or a client token's customer (all of that customer's tokens together).

Each is a token bucket: `PER_SEC` requests a second on average, with bursts of up to `BURST`.

| Variable | Default | |
|---|---|---|
| `OC_RATE_KEY_PER_SEC` | `200` | Requests a second per credential. A number, `0` or more; decimals are allowed. |
| `OC_RATE_KEY_BURST` | `2000` | Burst per credential. A whole number, `0` or more. |
| `OC_RATE_IP_PER_SEC` | `400` | Requests a second per client address. |
| `OC_RATE_IP_BURST` | `4000` | Burst per client address. |

`0` in either value of a pair turns that limit off. Any other value that is not a number, negative, or (for a burst) not whole stops the server at startup.

The defaults are far above what a backend sends. A checkout or sign-in typically makes 2 to 4 calls (gate check, record, client token, status), so one key at 200 a second sustains 50 or more checkouts a second, and a burst of 2,000 absorbs a spike of 500 at once. An address gets twice that, because one backend's outgoing address, or a NAT shared by many browsers, can carry several keys and customers. Exceeding them takes a loop or a flood.

Over a limit the answer is 429 `rate_limited` with `Retry-After` (see [the API reference](api.md#rate-limits)), and the server logs one `api.rate_limited` line naming the limit (`ip` or `key`) and the route group (`server` or `client`), never the address or the key. [Renders](api.md#rendering-placeholders) have their own, tighter limits on top.

Not covered: `/healthz`, `/readyz`, the panel and its management API (`/api/…`, which have their own limits) and the public document pages (`/doc/…`).

The buckets live in each instance's memory. With N replicas a client whose requests are spread across them gets up to N times these limits; if you need exact limits across replicas, limit at your edge proxy as well.

Per-workspace settings live in the panel, not in the environment: languages, allowed browser origins, and how long raw IP addresses and user agents are kept (`network_retention_days`).

## Machine translation

Editors can have document text translated by DeepL or an OpenAI-compatible API. Translation is off until at least one provider has a key, and even then only in workspaces an instance admin allows it for (**Instance administration → AI translation**). See [documents](../system/documents.md#machine-translation) for what is sent.

| Variable | Default | |
|---|---|---|
| `OC_TRANSLATE_DEEPL_KEY` | | DeepL API key. Prefer `OC_TRANSLATE_DEEPL_KEY_FILE`. |
| `OC_TRANSLATE_DEEPL_URL` | `https://api.deepl.com`, or `https://api-free.deepl.com` when the key ends in `:fx` | DeepL API base. |
| `OC_TRANSLATE_OPENAI_KEY` | | OpenAI API key. Prefer `OC_TRANSLATE_OPENAI_KEY_FILE`. |
| `OC_TRANSLATE_OPENAI_URL` | `https://api.openai.com/v1` | API base of OpenAI or a compatible service that implements the Responses API (`POST {base}/responses`) with JSON schema output. |
| `OC_TRANSLATE_OPENAI_MODEL` | `gpt-6.1-terra` | Model used for translation. |
| `OC_TRANSLATE_ALLOW_INSECURE_URL` | `false` | **Development only.** Allows `http` and internal addresses for the two URLs above, for a local fake. Never set it in production. |

Keys are never logged, shown in the panel or returned by any endpoint; the panel only learns which providers exist.

The URLs of providers that have a key must use `https` and must not point to a loopback, private, link-local, shared (100.64.0.0/10) or unspecified address. The server checks literal addresses and resolves host names once at startup, and refuses to start if any address is internal. A name that cannot be resolved at startup is accepted (traffic may leave only through a proxy); every direct connection is checked again when it is made, so a later DNS change cannot point a provider inside your network. A connection to your `HTTPS_PROXY` is not checked, since proxies often sit on a private address. Redirects from a provider are never followed.

**DeepL** gets the HTML with `tag_handling=html`. Languages are matched against DeepL's language list (`/v3/languages`, cached for a day): when the list is available, a pair it does not support is refused before any text is sent. English is translated into British English (`en-GB`), Portuguese into European Portuguese (`pt-PT`) and Chinese into simplified Chinese (`zh-Hans`). DeepL limits the size of one request; very long documents may need a smaller text.

**OpenAI** gets fixed instructions (translate faithfully, keep every tag and attribute, return only the result) and the text, through the Responses API with `store: false`.

A translation call may take up to two minutes. If a reverse proxy sits in front of OpenConsentry, give `/api/v1/workspaces/*/documents/*/translate` (and, until the next minor version, the old path `/api/w/*/documents/*/translate`) a read timeout of at least that.

## Tracing and outbound traffic

| Variable | |
|---|---|
| `OTEL_EXPORTER_OTLP_ENDPOINT` or `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT` | Turns on OTLP/HTTP trace export. Without them, no traces are sent (off by default). |
| `OTEL_EXPORTER_OTLP_HEADERS`, `OTEL_EXPORTER_OTLP_TIMEOUT`, `OTEL_EXPORTER_OTLP_CERTIFICATE`, … | The standard OTLP exporter variables, read by the OpenTelemetry Go SDK. |
| `OTEL_SERVICE_NAME` | Defaults to `openconsentry`. |
| `OTEL_RESOURCE_ATTRIBUTES` | Extra resource attributes, for example `deployment.environment=prod`. |
| `OTEL_TRACES_EXPORTER=none` | Turns tracing off even when an endpoint is set. |
| `HTTPS_PROXY`, `NO_PROXY` | The only outbound calls are to your OIDC provider (discovery, token, keys), the trace endpoint and the machine translation providers that have a key. All honor the standard proxy variables. |

Health and readiness probes are not traced or logged.

Tracing uses the upstream OpenTelemetry Go SDK only, configured entirely through the standard `OTEL_*` variables. Traces are the only signal exported: there are no OTLP metrics or logs, so `OTEL_METRICS_EXPORTER` and `OTEL_LOGS_EXPORTER` have no effect. Logs are JSON lines on stdout (Go `slog`), with `trace_id` and `span_id` when a request is traced; collect them with your log shipper.
