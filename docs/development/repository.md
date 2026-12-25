# Repository settings

How the GitHub repository is protected and set up for outside contributions. It is for maintainers, and for contributors who want to know what a pull request goes through. OpenOutbox uses the same setup.

## The default branch (`master`)

A ruleset (`master`) applies to the default branch:

| Rule | Setting |
|---|---|
| Changes | Only through a pull request; direct pushes, force pushes and deletion are blocked |
| Merge method | Squash only |
| Approvals | 1, from the code owner (`.github/CODEOWNERS`), given after the last push. A new push dismisses earlier approvals |
| Conversations | All review threads must be resolved |
| Status checks | Must pass, and the branch must be up to date with `master` |
| Signed commits | Required. Squash merges made on GitHub are signed by GitHub |
| Bypass | Repository admins, only through a pull request. That is how the maintainer merges their own pull requests, since GitHub does not allow approving your own |

The required status checks are `go`, `js`, `image`, `kotlin`, `android`, `flutter`, `swift`, `Go lint (staticcheck)`, `Go vulnerabilities (govulncheck)`, `Secret scan (gitleaks)` and `Kodbrew CLA`. A newer check becomes required once it has passed on `master`.

Merged branches are deleted automatically.

## Release tags

A second ruleset (`release tags`) covers these tags. Creating, updating and deleting them is restricted, and so are force pushes; only repository admins bypass the rules, so only an admin can create a release tag, and nobody can move or delete one.

| Tag | Release |
|---|---|
| `v*` | The server image (`release-image.yml`) and the documentation site (`docs.yml`) |
| `sdk/go/v*` | The Go SDK (`release-go.yml`) |
| `sdk-js-v*` | The npm packages (`release-npm.yml`) |
| `sdk-kotlin-v*` | The Kotlin and Android libraries on Maven Central (`release-maven.yml`) |
| `sdk-flutter-v*` | The Flutter package on pub.dev (`release-pub.yml`) |

`sdk-swift-v*`, the marker tag of a Swift release, is not in the ruleset yet; add it before the first such tag. The Swift package itself is tagged in `kodbrew/openconsentry-swift`. See [Releasing](./releasing).

The publishing jobs run in GitHub environments that accept only their own refs:

| Environment | Accepts | Secrets | Used by |
|---|---|---|---|
| `ghcr` | tags `v*` | none | `release-image.yml` (the server image) |
| `npm` | tags `sdk-js-v*`, and `master` for a manual rerun of a failed release | none | `release-npm.yml` |
| `maven` | tags `sdk-kotlin-v*` | `MAVEN_CENTRAL_USERNAME`, `MAVEN_CENTRAL_PASSWORD`, `MAVEN_SIGNING_KEY`, `MAVEN_SIGNING_KEY_PASSWORD` | `release-maven.yml` |
| `pub.dev` | tags `sdk-flutter-v*` | none | `release-pub.yml` |
| `github-pages` | tags `v*`, and `master` | none | `docs.yml` (the deploy job) |

There is no required reviewer on the environments: the admin-only tags are the gate. npm and pub.dev publishing use OIDC tokens and the image is pushed with the workflow's own token, so no long-lived token is stored for them. The Maven Central upload uses a Central Portal user token: that token and the signing key are secrets of the `maven` environment only, so no other job can read them, and a manual rerun of a Maven release starts from the tag, not from `master`.

Each publishing workflow is switched off until its repository variable is `true`: `IMAGE_PUBLISH_ENABLED`, `NPM_PUBLISH_ENABLED`, `MAVEN_PUBLISH_ENABLED`, `PUB_PUBLISH_ENABLED`, and `PAGES_ENABLED` for the documentation site.

## GitHub Actions

- The default workflow token is read-only. Each job asks for the permissions it needs.
- Actions must be pinned to a full commit SHA.
- Pull requests from forks run only after a maintainer approves the run, for every outside contributor.
- `persist-credentials: false` on every checkout.

## Checks

| Check | Workflow | What it does |
|---|---|---|
| `go`, `js`, `image`, `kotlin`, `android`, `flutter`, `swift` | `ci.yml` | Go and SDK tests, the panel build, the Docker build, the Kotlin, Android, Flutter and Swift builds and tests |
| Panel layout (phone to desktop) | `ci.yml` | The layout test: every page of the panel in Chromium, from 360 to 1440 px |
| Go lint (staticcheck) | `ci.yml` | `make lint` |
| Go vulnerabilities (govulncheck) | `ci.yml` | `make vulncheck`; fails only on a vulnerability the code calls |
| Secret scan (gitleaks) | `ci.yml` | Scans the commits of a pull request or push |
| Workflow audit (zizmor) | `security.yml` | Audits the workflows when they change, and weekly |
| CodeQL | default setup | Go and JavaScript/TypeScript code scanning |
| OpenSSF Scorecard | `scorecard.yml` | Weekly supply-chain score; the badge is in the README |

## Security features

- Secret scanning with push protection. Scanning for generic (non-provider) patterns needs a paid GitHub plan; gitleaks covers that in CI.
- Private vulnerability reporting, see [SECURITY.md](https://github.com/kodbrew/openconsentry/blob/master/SECURITY.md).
- Dependabot security updates, plus weekly version updates (`.github/dependabot.yml`).
- Code scanning alerts from CodeQL and Scorecard.

## Contributions

- Issue forms for bugs and feature requests. Questions go to [Discussions](https://github.com/kodbrew/openconsentry/discussions), security reports to a private advisory.
- A pull request template with a checklist.
- Labels `good first issue` and `help wanted`.
- Contributors agree to the [CLA](https://github.com/kodbrew/openconsentry/blob/master/CLA.md) once, by a pull request comment; the `CLA` workflow (`.github/workflows/cla.yml`) checks it on every pull request. See [Contributing](./contributing).

Who maintains, reviews and releases: [MAINTAINERS.md](https://github.com/kodbrew/openconsentry/blob/master/MAINTAINERS.md).
