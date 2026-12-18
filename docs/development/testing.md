# Tests

How to run the checks and tests of the repository, and what CI runs. It is for contributors.

## The short version

```sh
make db       # local PostgreSQL, once
make check    # vet, gofmt, TypeScript
make test     # Go and JavaScript tests
```

| Target | Runs |
|---|---|
| `make test` | `test-go` and `test-js` |
| `make test-go` | `go test -race -count=1 ./...` in the repository root with `OC_TEST_DATABASE_URL` set to the local database, then the same in `sdk/go` |
| `make test-js` | `npm test --workspace @openconsentry/node`, then builds `@openconsentry/react` and `@openconsentry/react-native` (a type check) |
| `make check` | `go vet` (root and `sdk/go`), `gofmt -l` on `api`, `cmd`, `internal` and `sdk/go` (fails if it lists anything), `npx tsc -b web`, and builds of the three SDK packages |

## Go tests

Most Go tests use a real PostgreSQL through `internal/testdb`. Each test gets a fresh, migrated database cloned from a template. Set `OC_TEST_DATABASE_URL` to a server where the user may create databases; the `make db` service works:

```sh
export OC_TEST_DATABASE_URL='postgres://openconsentry:openconsentry@127.0.0.1:5453/openconsentry?sslmode=disable'
go test -race -count=1 ./...
```

**Without `OC_TEST_DATABASE_URL` the database tests are skipped**, not failed. A green run without it proves little; make sure the variable is set. `make test-go` sets it for you.

Run one package or test:

```sh
go test -race -count=1 ./internal/consent -run TestImport
```

The areas covered include the consent logic (`internal/consent`), the HTTP API end to end (`internal/server`), the evidence chain, request logging (`internal/obs`) and the sign-in limiter (`internal/panel`).

### Go SDK

`sdk/go` is a separate module, so run its tests from there:

```sh
cd sdk/go && go vet ./... && go test -race -count=1 ./...
```

They use a fake HTTP server and need no database.

## Kotlin SDK tests

`sdk/kotlin` is a separate Gradle build. It needs JDK 17 or newer to build; the library itself targets Java 11:

```sh
cd sdk/kotlin && ./gradlew build
```

The tests run against a local stub HTTP server and need no database. They cover request shapes, retries, timeouts, the client token refresh, and use from Java. `E2eTest` talks to a real server and is **skipped** unless `OC_E2E_URL` and `OC_E2E_KEY` are set, like the Node test below.

The Android module (`sdk/kotlin/android`) is part of the same build when an Android SDK is found (`ANDROID_HOME`, `ANDROID_SDK_ROOT` or `sdk.dir` in `local.properties`); `-Popenconsentry.jvmOnly=true` leaves it out. Its unit tests run on the JVM, with no emulator, and cover the gate's state holder and the reader's link rules. Animal Sniffer checks that the core uses only what Android 7.0 (API 24) has:

```sh
cd sdk/kotlin && ./gradlew :animalsnifferMain :android:assembleRelease :android:testDebugUnitTest :android:lintRelease
```

## JavaScript tests

```sh
npm ci
npm test --workspace @openconsentry/node
```

This builds the Node SDK and runs `node --test test/*.test.js`:
- `retry.test.js` tests the retry-once behaviour against a local stub HTTP server.
- `e2e.test.js` talks to a real server and is **skipped** unless `OC_E2E_URL` and `OC_E2E_KEY` (a test key) are set. `OC_E2E_GATE` names the gate (default `signup`), which needs at least one required document.

The React and React Native packages each have `npm test --workspace @openconsentry/react` (and `…/react-native`): it builds the package and renders `<ConsentGate>` and `<DocumentReader>` with a fake client, checking that an answer arriving after the client or gate changed never opens the gate, every state, the keyboard flow, the scroll rule and the presentation it sends. The React tests check the theme resolver, which React Native shares, against `sdk/theme-vectors.json`, the vectors every SDK uses. The React tests use `react-test-renderer` and React Testing Library on happy-dom; the React Native tests use `react-test-renderer`.

`npm run test:visual --workspace @openconsentry/react` builds the package and takes screenshots of the gate and the reader with Playwright (Chrome): light and dark, phone and desktop, custom accents, Turkish, focus and every state. It writes them to `sdk/js/react/test/visual/out/` (or `OC_SHOTS_DIR`) and checks computed styles such as the focus ring and the disabled Continue. CI does not run it. The React Native test stubs `react-native` and `react-native-webview` (`test/setup.js`); build `@openconsentry/react` first, since the React Native package imports it. `make test-js` and CI run both. The panel (`web/`) has a `test` script (`vitest run`), which `make` and CI do not run today.

## The Playwright example

`examples/signup` is a Node backend plus a React page with `<ConsentGate>`, and one Playwright test (`e2e/gate.spec.js`). It needs a running server with a `signup` gate that has a required document, a test key, and `http://localhost:5199` in the workspace's allowed origins:

```sh
export OPENCONSENTRY_URL=http://localhost:8080
export OPENCONSENTRY_KEY=oc_test_…
npm run e2e --workspace openconsentry-example-signup
```

Playwright starts the example backend (port 5198) and Vite (port 5199) itself. It uses the `chrome` browser channel unless `PW_CHANNEL` is set. CI does not run it. What it checks is described in [Testing](../integrate/testing#browser-tests-the-playwright-example).

## What CI runs

`.github/workflows/ci.yml` runs on pushes to `master` and on pull requests:

| Job | Steps |
|---|---|
| `go` | PostgreSQL 17 service, `go vet ./...`, `gofmt` check, `go test -race -count=1 ./...`, then vet and test in `sdk/go` |
| `js` | Node 24, `npm ci`, lint of `api/openapi/management.yaml` with Redocly CLI, `npx tsc -b web`, build the panel, test the Node, React and React Native SDKs |
| `image` | `docker build` of the image |
| `kotlin` | Temurin 21, `./gradlew -Popenconsentry.jvmOnly=true build test` in `sdk/kotlin` (the core alone) |
| `android` | Temurin 21 and the runner's Android SDK: Animal Sniffer on the core, then build, unit tests and lint of `sdk/kotlin/android` |

Run `make check` and `make test` before you push; they cover the same ground.

## Writing tests

- A change to gate or recording behaviour needs a test in `internal/consent` or `internal/server`, including the failure case. Gates fail closed, so test that.
- A change to an SDK needs a test in that SDK, and the same behaviour in the other SDKs (timeouts, retry once, fail closed).
- Do not make tests depend on the clock or on each other; each test gets its own database.
