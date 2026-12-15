# Setting up

How to build and run OpenConsentry on your machine for development: prerequisites, the local database, the server, the panel dev server and the project layout. It is for contributors.

## Prerequisites

| Tool | Version |
|---|---|
| Go | 1.26 (`go.mod` says `go 1.26.2`, toolchain `go1.26.12`) |
| Node.js | 24 is what the Dockerfile and CI use (`node:24.12.0`); the Node SDK itself supports Node 20+ |
| Docker | For the local PostgreSQL (`docker compose`), and to build the image |
| make | Optional but the Makefile wraps everything below |

PostgreSQL 15 or newer is needed; the local setup uses 17.

## Get the code

```sh
git clone https://github.com/kodbrew/openconsentry
cd openconsentry
```

## Database

```sh
make db
```

This runs `docker compose up -d --wait`: PostgreSQL 17 on `127.0.0.1:5453` with user, password and database all named `openconsentry`. The URL is:

```
postgres://openconsentry:openconsentry@127.0.0.1:5453/openconsentry?sslmode=disable
```

The `docker-compose.yml` is for local development only. Data lives in the `pgdata` volume.

## Run the server

```sh
make run
```

This installs the JavaScript dependencies (`npm ci`), builds the panel, builds the server with the panel embedded (`-tags ui`) into `bin/openconsentry`, and runs it with:

```
OC_DATABASE_URL=postgres://openconsentry:openconsentry@127.0.0.1:5453/openconsentry?sslmode=disable
OC_AUTO_MIGRATE=true
OC_SHUTDOWN_DELAY=0s
OC_TOMBSTONE_KEY=local-development-tombstone-key-not-secret
```

Everything else is the default: it listens on `:8080` and `OC_PUBLIC_URL` is `http://localhost:8080`. Open http://localhost:8080.

Create the first superadmin in another terminal:

```sh
./bin/openconsentry user create --email you@example.com --superadmin --password-link
```

The command needs the same `OC_DATABASE_URL` in its environment:

```sh
export OC_DATABASE_URL='postgres://openconsentry:openconsentry@127.0.0.1:5453/openconsentry?sslmode=disable'
```

Open the printed link and choose a password.

Other targets: `make build` builds `bin/openconsentry` only, `make image` builds the Docker image `openconsentry:$VERSION`, `make clean` removes the binary. `make help` lists them.

### Environment variables for local work

The defaults are enough. Useful ones:

| Variable | Why |
|---|---|
| `OC_LOG_LEVEL=debug` | More logs |
| `OC_PUBLIC_URL` | Must be the origin the browser uses. See the panel dev server below. |
| `OC_SECURE_COOKIES=false` | Default for `http` URLs already |
| `OC_CLIENT_TOKEN_TTL=2m` | To test token renewal |

The full list is in [Configuration](../reference/configuration).

## Panel dev server

The panel is a React app in `web/`, built with Vite and embedded into the binary for releases. For fast iteration run Vite, which serves the panel on port 5173 and proxies `/api` and `/auth` to the Go server:

```sh
npm ci
npm run dev --workspace web
```

By default it proxies to `http://127.0.0.1:8080`; set `OC_DEV_BACKEND` to change that.

The server rejects changes whose `Origin` header is not exactly `OC_PUBLIC_URL`, so when you use the dev server at `http://localhost:5173`, start the Go server with a matching public URL:

```sh
OC_PUBLIC_URL=http://localhost:5173 OC_DATABASE_URL=… OC_TOMBSTONE_KEY=local-development-tombstone-key-not-secret OC_AUTO_MIGRATE=true ./bin/openconsentry serve
```

Without the embedded panel build (`-tags ui`) the server has only a fallback page, which is fine when you use Vite.

## Documentation site

```sh
npm run dev --workspace docs     # live preview
npm run build --workspace docs   # checks links, writes docs/.vitepress/dist
```

## Project layout

| Path | |
|---|---|
| `cmd/openconsentry` | The `openconsentry` binary: `serve`, `migrate`, `user`, `verify`, `healthcheck`, `version` |
| `internal/api` | The `/v1` HTTP API |
| `internal/panel` | Panel back end: sign-in, sessions, workspaces, documents, gates, admin |
| `internal/consent` | Gate evaluation, recording decisions, import, erasure |
| `internal/store` | PostgreSQL access, the evidence chain |
| `internal/db` | Connection pool and the SQL migrations (`migrations/`) |
| `internal/auth` | Passwords, API keys, client tokens, OIDC |
| `internal/config` | Environment configuration |
| `internal/obs` | JSON logging and OpenTelemetry |
| `internal/httpx`, `internal/apperr`, `internal/htmlsafe`, `internal/server` | HTTP helpers, errors, HTML sanitizing, wiring |
| `internal/testdb` | Per-test databases for Go tests |
| `web/` | The panel (React, Vite, Tailwind) |
| `sdk/js/node`, `sdk/js/react`, `sdk/js/react-native` | JavaScript SDKs (npm workspaces) |
| `sdk/go` | The Go SDK, its own Go module |
| `examples/signup` | Example app with a Playwright test |
| `docs/` | This site (VitePress) |
| `brand/` | Logos and brand files |

The root `package.json` defines npm workspaces for `web`, `docs`, `sdk/js/*` and `examples/*`. For how the pieces fit together see [Architecture](../reference/architecture).

Next: [Tests](./testing).
