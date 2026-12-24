# Running in production

A worked setup for running OpenConsentry with Docker Compose, PostgreSQL and Caddy for TLS. It is for whoever deploys and operates the server. The reasoning (replicas, drain, probes, database roles) is in [Deployment](../reference/deployment); this page is the copy-and-adapt version.

::: warning It sits in the critical path
Gates fail closed. If OpenConsentry or its database is down, the steps it protects stop. The single-host Compose file below is a good start and a good staging setup. For production run at least two replicas on different hosts and a highly available PostgreSQL, as described in [Deployment](../reference/deployment#it-sits-in-the-critical-path).
:::

## The image

Each release is published to GitHub Container Registry for `linux/amd64` and `linux/arm64`, signed with cosign. Pin a version; there is no `latest` tag:

```sh
docker pull ghcr.io/kodbrew/openconsentry:0.1.0
```

Check that the image was built by this repository's release workflow before you run it. This needs cosign v3 or later; v2 cannot read the signature format and reports "no signatures found".

```sh
cosign verify ghcr.io/kodbrew/openconsentry:0.1.0 \
  --certificate-identity-regexp '^https://github.com/kodbrew/openconsentry/.github/workflows/release-image.yml@refs/tags/v' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

To build it yourself instead:

```sh
git clone https://github.com/kodbrew/openconsentry
cd openconsentry
docker build -t openconsentry:0.1.0 --build-arg VERSION=0.1.0 .
```

Or `make image`. The image is a static binary on `distroless/static`, runs as a non-root user, listens on 8080 and has no shell. Its built-in health check probes `/readyz`. If you build it yourself, push it to your own registry when you run more than one host.

## Layout

```
openconsentry/
  compose.yaml
  Caddyfile
  initdb/01-roles.sh
  secrets/
    pg_superuser_password
    oc_owner_password
    oc_app_password
    oc_database_url          # runtime role URL
    oc_owner_database_url    # owner role URL, used only to migrate (never mounted in a service)
    oc_tombstone_key         # server secret for erasure tombstones; generate once, never change
```

Create the secret files with strong random values and `chmod 600` them. Keep them out of git. Every OpenConsentry variable `X` can be read from a file with `X_FILE`, so secrets never appear in the environment or in `docker inspect`.

```sh
mkdir -p secrets && cd secrets
for n in pg_superuser_password oc_owner_password oc_app_password; do openssl rand -hex 24 > $n; done
openssl rand -hex 32 > oc_tombstone_key
printf 'postgres://oc_app:%s@postgres:5432/openconsentry?sslmode=disable' "$(cat oc_app_password)" > oc_database_url
printf 'postgres://oc_owner:%s@postgres:5432/openconsentry?sslmode=disable' "$(cat oc_owner_password)" > oc_owner_database_url
chmod 600 *
```

`sslmode=disable` is acceptable only because PostgreSQL is reachable on the private Compose network. Use `sslmode=require` or stronger for a database on another host.

## The two database roles

Use an **owner** that runs migrations and a **runtime** role for the server, which cannot change the schema or rewrite evidence. Why: [Database roles](../reference/deployment#database-roles).

`initdb/01-roles.sh` runs once, on the first start of an empty database:

```sh
#!/bin/sh
set -e
psql -v ON_ERROR_STOP=1 --username postgres <<SQL
CREATE ROLE oc_owner LOGIN PASSWORD '$(cat /run/secrets/oc_owner_password)';
CREATE ROLE oc_app   LOGIN PASSWORD '$(cat /run/secrets/oc_app_password)';
CREATE DATABASE openconsentry OWNER oc_owner;
SQL
psql -v ON_ERROR_STOP=1 --username postgres --dbname openconsentry <<'SQL'
REVOKE ALL ON DATABASE openconsentry FROM PUBLIC;
GRANT CONNECT ON DATABASE openconsentry TO oc_app;
ALTER SCHEMA public OWNER TO oc_owner;
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
SQL
```

## Compose file

```yaml
# compose.yaml
services:
  postgres:
    image: postgres:17-alpine
    restart: unless-stopped
    environment:
      POSTGRES_PASSWORD_FILE: /run/secrets/pg_superuser_password
    secrets: [pg_superuser_password, oc_owner_password, oc_app_password]
    volumes:
      - pgdata:/var/lib/postgresql/data
      - ./initdb:/docker-entrypoint-initdb.d:ro
    healthcheck:
      test: ["CMD", "pg_isready", "-U", "postgres"]
      interval: 5s
      timeout: 3s
      retries: 30
    networks: [internal]

  openconsentry:
    image: ghcr.io/kodbrew/openconsentry:0.1.0
    restart: unless-stopped
    depends_on:
      postgres: { condition: service_healthy }
    environment:
      OC_PUBLIC_URL: https://consent.example.com
      OC_DATABASE_URL_FILE: /run/secrets/oc_database_url
      OC_TOMBSTONE_KEY_FILE: /run/secrets/oc_tombstone_key
      OC_TRUSTED_PROXIES: 172.28.0.0/24
      # OC_AUTO_MIGRATE stays off: migrations run with the owner role, below.
    secrets: [oc_database_url, oc_tombstone_key]
    stop_grace_period: 30s
    networks: [internal]

  caddy:
    image: caddy:2
    restart: unless-stopped
    depends_on: [openconsentry]
    # These ports serve the panel to the internet. Until the first administrator exists anyone who reaches it can
    # create it: create it over 127.0.0.1 or an SSH tunnel first (see "First administrator"), or firewall these ports.
    ports: ["80:80", "443:443"]
    volumes:
      - ./Caddyfile:/etc/caddy/Caddyfile:ro
      - caddy_data:/data
      - caddy_config:/config
    networks: [internal]

networks:
  internal:
    ipam:
      config:
        - subnet: 172.28.0.0/24

volumes:
  pgdata:
  caddy_data:
  caddy_config:

secrets:
  pg_superuser_password: { file: ./secrets/pg_superuser_password }
  oc_owner_password: { file: ./secrets/oc_owner_password }
  oc_app_password: { file: ./secrets/oc_app_password }
  oc_database_url: { file: ./secrets/oc_database_url }
  oc_tombstone_key: { file: ./secrets/oc_tombstone_key }
```

The `internal` network has a fixed subnet so that `OC_TRUSTED_PROXIES` can name it. The PostgreSQL port is not published.

```
# Caddyfile
consent.example.com {
	reverse_proxy openconsentry:8080 {
		health_uri /readyz
		health_interval 5s
	}
}
```

Caddy gets and renews a certificate for `consent.example.com` by itself once DNS points at the host and ports 80 and 443 are open. It sets `X-Forwarded-For` to the client's address.

::: warning Create the first administrator before Caddy serves the panel
On a fresh database, create the first administrator over 127.0.0.1 or an SSH tunnel before you let the proxy route to the panel port: until it exists, anyone who reaches the panel can create it. See [First administrator](#first-administrator).
:::

## A separate host for legal pages

To give the documents' public pages their own address, for example `https://legal.example.com`, while the panel and the APIs stay on `consent.example.com`, set `OC_PUBLIC_DOCS_URL` and point a second site of the proxy at the same server:

```yaml
    environment:
      OC_PUBLIC_URL: https://consent.example.com
      OC_PUBLIC_DOCS_URL: https://legal.example.com
```

```
# Caddyfile, next to the consent.example.com site above
legal.example.com {
	handle /doc/* {
		reverse_proxy openconsentry:8080
	}
	handle {
		respond 404
	}
}
```

Every public link OpenConsentry gives out (`public_url` in the APIs, the panel's link) then starts with `https://legal.example.com/doc/…`. The pages still answer on `consent.example.com`, so links handed out before keep working.

The server tells the hosts apart by the request's `Host`, or by `X-Forwarded-Host` when the request comes from an address in `OC_TRUSTED_PROXIES`. On the documents host it answers only `/doc/…`, `/healthz` and `/readyz`; the panel, `/api/…` and `/v1/…` are 404 there, and a request whose host does not parse cleanly gets 400. This check backs up the proxy's routing; it does not replace it:

- **Route only `/doc/` to the documents host,** as above, and keep the panel's site (`consent.example.com`) a separate site of its own that works without the documents host.
- **Make sure the proxy sets `X-Forwarded-Host` itself.** Because the proxy is trusted, the server believes that header over `Host`. Caddy sets it to the original host and ignores a value sent by the client unless you configure Caddy's own `trusted_proxies`; if you do, put only the proxies in front of Caddy there. With nginx, set both headers yourself, otherwise a client's `X-Forwarded-Host` passes straight through:

```nginx
server {
    server_name legal.example.com;
    # listen and TLS settings as for your other sites
    location /doc/ {
        proxy_pass http://openconsentry:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-Host $host;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    }
    location / {
        return 404;
    }
}
```

## Client IP: `OC_TRUSTED_PROXIES`

The server records each decision's client IP and limits sign-in attempts per IP. Forwarded headers are read **only** from addresses in `OC_TRUSTED_PROXIES`; otherwise the connection's address is used, which behind a proxy is always the proxy. Set it to the network your proxy is on (here `172.28.0.0/24`). Do not put `0.0.0.0/0` there: a client could then fake its IP. Without it, every request seems to come from Caddy, so all decisions record Caddy's address, one person's wrong passwords count against everyone, and all visitors share one [API limit](../reference/configuration#api-rate-limits). The sign-in and translation limits are kept in memory by each instance; with more than one replica each counts separately ([Deployment](../reference/deployment#it-sits-in-the-critical-path)). If your proxy sets another header (for example `cf-connecting-ip` behind Cloudflare), set `OC_CLIENT_IP_HEADER`. See [Configuration](../reference/configuration#client-ip-and-proxies).

### Check the client address

Do this once the server is reachable from outside, before an application depends on it, and again after a change of proxy or CDN. `GET /v1/health` needs no key, stores nothing and counts against the limit per address.

1. Set a small limit for the test: `OC_RATE_IP_PER_SEC=1` and `OC_RATE_IP_BURST=20`.
2. From one machine outside your network, send 40 requests in quick succession (40 more for each further replica), each with a different made-up address:

   ```sh
   for i in $(seq 1 40); do
     curl -s -o /dev/null -w '%{http_code}\n' https://consent.example.com/v1/health \
       -H "X-Forwarded-For: 203.0.113.$i" -H "CF-Connecting-IP: 203.0.113.$i"
   done | sort | uniq -c
   ```

   Expect `200` first and then `429`. Cloudflare may refuse a request that carries `CF-Connecting-IP`; then leave that header out.
3. While the first machine gets `429`, send one request from a second machine with another public address. Expect `200`.
4. Remove the two test values.

| Result | Meaning | What to do |
|---|---|---|
| `429` on the first machine, `200` on the second | Each visitor counts on their own, and a made-up header changes nothing. | Nothing. |
| Never `429` | The server believes the client's header. | Narrow `OC_TRUSTED_PROXIES` to your own proxy, make sure the proxy overwrites the header, and that nobody can reach the server around it. |
| `429` on both machines | Everyone counts as one client: the server sees the proxy. | Set `OC_TRUSTED_PROXIES`, and `OC_CLIENT_IP_HEADER` if your proxy uses another header. |

## First start

```sh
docker compose up -d postgres

# 1. Migrate with the owner role. Its URL is passed to this one-off
#    container only; the running service never holds it. The empty
#    OC_DATABASE_URL_FILE overrides the service's own setting, because
#    a *_FILE variable wins over the plain one.
docker compose run --rm \
  -e OC_DATABASE_URL_FILE= \
  -e OC_DATABASE_URL="$(cat secrets/oc_owner_database_url)" \
  openconsentry migrate
```

Then grant the runtime role access, as the owner:

```sh
docker compose exec -T postgres psql -U oc_owner -d openconsentry <<'SQL'
GRANT USAGE ON SCHEMA public TO oc_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO oc_app;
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO oc_app;
REVOKE INSERT, UPDATE, DELETE, TRUNCATE ON schema_migrations FROM oc_app;
REVOKE UPDATE, DELETE, TRUNCATE ON consent_events, audit_log, consent_requests, import_tombstones FROM oc_app;
REVOKE DELETE, TRUNCATE ON event_evidence FROM oc_app;
SQL
```

Run these grants again after every upgrade that adds tables. Then start the server:

```sh
docker compose up -d
docker compose ps    # openconsentry should become healthy
```

The server refuses to start while migrations are pending, which is what you want.

## First administrator

There is no command for it. The first time the server starts with an empty users table, the panel shows **Create the first administrator** instead of the sign-in, for 15 minutes:

1. Start the stack (above).
2. Within 15 minutes, open the panel.
3. Enter your email, a name and a password (at least 12 characters, twice). The account is the instance administrator and is signed in right away.

![The first-run setup screen](/screenshots/first-run-light.webp){.screenshot .only-light}
![The first-run setup screen](/screenshots/first-run-dark.webp){.screenshot .only-dark}

The screen works at phone width too:

![The first-run setup screen on a phone](/screenshots/first-run-phone.webp){.screenshot .phone}

::: warning Keep the panel private until setup is done
Until the first administrator exists, **anyone who can reach the panel can create it.** With the Compose file above, Caddy serves the panel on the internet as soon as DNS points at the host. Either allow ports 80 and 443 only from your own address until you have created the administrator, or reach the panel privately for the setup: publish the container's port on the host's loopback only (`ports: ["127.0.0.1:8080:8080"]` on the `openconsentry` service), open an SSH tunnel (`ssh -L 8080:127.0.0.1:8080 you@host`) or use your VPN, and open http://localhost:8080. Remove the extra port afterwards.
:::

The screen works over https (as behind Caddy) and at an IP address or `localhost` over plain http. A host name over plain http is refused with *For the first setup, open the panel by its IP address or over https.*: otherwise a web page you visit during the setup could point its own name at your server and create the administrator through your browser.

The window counts from the start of the process and opens only when the users table is empty at that moment. After 15 minutes the screen says *Setup timed out. Restart the container to open it again.*; `docker compose restart openconsentry` opens it for another 15 minutes. A running server never opens it again, even if every user is deleted later. With several replicas, each counts from its own start.

The server logs the window at WARN when it starts (`first-run setup open until …; anyone who can reach the panel can create the first administrator`) and the creation at WARN with the new user's pseudonymous id (`u_…`) only. The email, the client IP and the user agent of the creation are kept in the audit log (`user.created`, `via: first_run`), not in the log stream. Attempts are rate-limited per client IP together with the sign-in.

With single sign-on only (`OC_AUTH_LOCAL=false`) there is no setup screen: the first administrator comes from `OC_OIDC_ADMIN_GROUP`. Without that group and without an existing administrator nobody could ever become one, so the server logs an ERROR (`auth.no_admin_possible`) at start. See [Connecting Authentik](./authentik#first-admin). If the only administrator is locked out later, see [Troubleshooting and recovery](./troubleshooting#locked-out-administrator).

Then follow [First run](../reference/deployment#first-run): create a workspace, set allowed origins, publish documents, build gates and create an application key.

## Health endpoints

| Endpoint | Use |
|---|---|
| `GET /healthz` | Liveness: 200 while the process runs |
| `GET /readyz` | Readiness: 200 only when the database answers within 2 s, 503 while draining |
| `GET /v1/health` | For your applications' own checks: `{"status":"ok"}` or 503 `{"status":"unavailable"}`; unaffected by draining |

Restart on `/healthz`, route on `/readyz`, and never restart on readiness failures: a database outage would restart every instance at once. On SIGTERM an instance answers 503 on `/readyz` for `OC_SHUTDOWN_DELAY` (5 s by default), then stops, giving in-flight requests up to 20 s. Keep `stop_grace_period` at 30 s or more. If you change `OC_LISTEN_ADDR`, override the image health check with `openconsentry healthcheck --url …`.

## Next

- [Backups and upgrades](./operations)
- [Logs, metrics and traces](./observability)
- [Connecting Authentik](./authentik) or [other OIDC providers](./oidc)
- Every setting: [Configuration](../reference/configuration)
