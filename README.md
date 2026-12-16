<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="brand/svg/logo/openconsentry-logo-color-on-dark.svg">
    <img src="brand/svg/logo/openconsentry-logo-color.svg" alt="OpenConsentry" height="56">
  </picture>
</p>

<p align="center">
  <b>Legal documents your apps can enforce, and proof they were accepted.</b><br>
  Self-hosted. Open source. One binary and PostgreSQL.
</p>

<p align="center">
  <a href="https://kodbrew.github.io/openconsentry/">Documentation</a> ·
  <a href="https://kodbrew.github.io/openconsentry/guide/quickstart">Quick start</a> ·
  <a href="https://kodbrew.github.io/openconsentry/reference/api">API</a>
</p>

<p align="center">
  <a href="https://github.com/kodbrew/openconsentry/actions/workflows/ci.yml"><img src="https://github.com/kodbrew/openconsentry/actions/workflows/ci.yml/badge.svg?branch=master" alt="CI"></a>
  <a href="https://scorecard.dev/viewer/?uri=github.com/kodbrew/openconsentry"><img src="https://api.scorecard.dev/projects/github.com/kodbrew/openconsentry/badge" alt="OpenSSF Scorecard"></a>
  <a href="https://pkg.go.dev/github.com/kodbrew/openconsentry/sdk/go"><img src="https://pkg.go.dev/badge/github.com/kodbrew/openconsentry/sdk/go.svg" alt="Go Reference"></a>
</p>

---

Every app has terms of use, a privacy notice, maybe a KVKK or GDPR notice and a marketing permission. Every app needs to show the current version at the right moment, stop the user until they accept it, and later prove who accepted which text and when. OpenConsentry does that once, for all your apps:

- **Write and version legal texts** in a panel, in several languages. Published versions never change, and a new version takes effect on the date you choose.
- **Gate any step.** Ask at sign-up or checkout: *may this person continue?* The server answers `allow`, or lists the documents to show. When you publish a new version, everyone is asked again at their next gate, with no code change in your app.
- **Keep evidence that holds up.** Each decision stores the exact version, a fingerprint of the exact text shown, time, IP and user agent, linked in a tamper-evident chain. Export one person's proof as a single file.
- **See where everyone stands.** For any customer: which version of each document they accepted, declined or withdrew, and whether it's the current one.
- **Respect privacy.** Erase a person, or drop raw IP addresses after N days, and the evidence still verifies.
- **Use your own sign-in.** Built-in accounts with per-workspace roles, single sign-on with Authentik, Keycloak or any OIDC provider, or both.

## How a gate works

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/public/diagrams/readme-gate-dark.svg">
  <img src="docs/public/diagrams/readme-gate-light.svg" width="520" alt="Your app calls checkGate('signup', user-42). OpenConsentry answers consent_required with Terms v2 (title, text, fingerprint). Your app shows Terms v2 and the user accepts. Your app calls record(accept Terms v2); OpenConsentry stores evidence and answers allow. Your app continues.">
</picture>

Errors and timeouts count as "not allowed": a consent check that silently passes proves nothing. The [guide](https://kodbrew.github.io/openconsentry/guide/how-it-works) explains the whole flow.

With React, it is one component:

```tsx
<ConsentGate client={client} gate="signup">
  <SignupForm />
</ConsentGate>
```

It shows each pending document. A box unlocks after the text has been scrolled to the end, optional documents never block, and the children render only after the server says `allow`.

## Quick start

```sh
docker compose up -d --wait            # PostgreSQL for local use
docker build -t openconsentry .
docker run -d -p 127.0.0.1:8080:8080 \
  -e OC_DATABASE_URL='postgres://openconsentry:openconsentry@host.docker.internal:5453/openconsentry?sslmode=disable' \
  -e OC_TOMBSTONE_KEY="$(openssl rand -hex 32)" \
  -e OC_AUTO_MIGRATE=true --name openconsentry openconsentry
```

Within 15 minutes, open http://localhost:8080 and create the first administrator on the setup screen. Until it exists, anyone who can reach the port can create it, so keep the port private (as the `127.0.0.1:` above does) until then. Then create a workspace, a document, a gate and a key. The [quick start](https://kodbrew.github.io/openconsentry/guide/quickstart) walks through it.

## SDKs

| | Package | |
|---|---|---|
| Node.js | [`@openconsentry/node`](sdk/js/node) | Check gates, record decisions, read customers, issue browser tokens |
| React | [`@openconsentry/react`](sdk/js/react) | `<ConsentGate>` and a browser client |
| React Native | [`@openconsentry/react-native`](sdk/js/react-native) | `<ConsentGate>` for iOS and Android, with Expo support |
| Go | [`github.com/kodbrew/openconsentry/sdk/go`](sdk/go) | The same, for Go services |

Any other language can use the [HTTP API](docs/reference/api.md) directly.

## Running it for real

OpenConsentry sits in front of sign-ups and payments, so run it like a payment dependency:
- at least two replicas;
- PostgreSQL with failover and backups;
- a runtime database role that can only append evidence.

[Deployment](docs/reference/deployment.md) has a Docker Swarm/Traefik example, Kubernetes notes and the database role setup; [configuration](docs/reference/configuration.md) lists every setting.

## Repository

| Path | |
|---|---|
| `cmd/openconsentry` | The server and its maintenance commands |
| `internal/` | API, panel back end, consent logic, storage |
| `web/` | The panel (React), embedded into the binary at build time |
| `sdk/` | Client libraries |
| `examples/signup` | A small app using `<ConsentGate>`, with a Playwright test |
| `docs/` | The documentation site |

Development: `make db` starts PostgreSQL, `make run` builds and runs everything, and `make test` runs the Go and JS tests. You need Go 1.26 and Node 24 (the SDKs run on Node 20+).

Contributions are welcome: see [Contributing](docs/development/contributing.md) and [MAINTAINERS.md](MAINTAINERS.md). Questions go to [Discussions](https://github.com/kodbrew/openconsentry/discussions).

## Security

Please report vulnerabilities privately through GitHub's **Report a vulnerability** button on the Security tab, not in a public issue. See [SECURITY.md](SECURITY.md).

## License

The server and panel are licensed under [AGPL-3.0](LICENSE). The SDKs in `sdk/` are licensed under [Apache-2.0](sdk/js/node/LICENSE), so you can use them in closed-source apps.
