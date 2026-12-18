# Releasing

How OpenConsentry's pieces are released: the Docker image, the Go SDK, the npm packages, the Kotlin and Android libraries, the Flutter package, the Swift package and the documentation site. It is for maintainers. Each piece has its own version and its own trigger.

| Piece | How it is released |
|---|---|
| Server (Docker image) | A git tag `vX.Y.Z`, handled by the `Release image` workflow |
| Go SDK | A git tag `sdk/go/vX.Y.Z`, checked by the `Release Go SDK` workflow |
| JavaScript SDKs | A git tag `sdk-js-vX.Y.Z`, handled by the `Release npm packages` workflow |
| Kotlin and Android SDKs | A git tag `sdk-kotlin-vX.Y.Z`, uploaded by the `Release Maven packages` workflow, then published by hand on the Central Portal |
| Flutter SDK | A git tag `sdk-flutter-vX.Y.Z`, handled by the `Release pub.dev package` workflow (the first version by hand) |
| Swift SDK | By hand: a copy of `sdk/swift` in `kodbrew/openconsentry-swift`, tagged `X.Y.Z` there |
| Documentation | The `Docs` workflow on a `v*` tag |

Before any release run `make check` and `make test`, and make sure CI is green on the commit you are tagging.

Every publishing workflow (image, npm, Maven, pub.dev, documentation) is switched off by a repository variable until its registry is ready, and every release tag can be created only by an admin and never moved or deleted (see [Repository settings](./repository#release-tags)). A tag pushed while its workflow is switched off publishes nothing.

## Docker image

The `Dockerfile` has three stages: it builds the panel with Node, builds the Go binary with the panel embedded, and copies the binary onto `gcr.io/distroless/static-debian12:nonroot`. The build stages run on the build machine's platform and cross-compile Go, so multi-platform builds need no emulation. The version string comes from the `VERSION` build argument.

To release, tag the commit and push the tag:

```sh
git tag v0.2.0
git push origin v0.2.0
```

`.github/workflows/release-image.yml` then:

1. builds `linux/amd64` and `linux/arm64` images and pushes them to `ghcr.io/kodbrew/openconsentry` as `0.2.0` and `0.2`, using the workflow's `GITHUB_TOKEN`;
2. attaches an SBOM and a provenance attestation (`mode=max`);
3. signs the image digest with cosign, keyless, using the workflow's GitHub OIDC identity, and verifies the signature.

There is no `latest` tag: deployments pin a version. Like the npm workflow it is switched off until the repository variable `IMAGE_PUBLISH_ENABLED` is `true`.

Anyone can check that an image was built by this repository's workflow. The release workflow signs with cosign v3, so verifying needs cosign v3 or later; v2 reports "no signatures found".

```sh
cosign verify ghcr.io/kodbrew/openconsentry:0.2.0 \
  --certificate-identity-regexp '^https://github.com/kodbrew/openconsentry/.github/workflows/release-image.yml@refs/tags/v' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

For a local image, `make image` (or `docker build --build-arg VERSION=0.1.0 -t openconsentry:0.1.0 .`) builds one for your machine. CI builds the image on every push and pull request but does not push it.

## Go SDK

The Go SDK is its own module, `github.com/kodbrew/openconsentry/sdk/go`, in the `sdk/go` directory of the repository. Go versions modules in subdirectories with a tag that **starts with the directory path**:

```sh
# first set const Version = "0.1.0" in sdk/go/openconsentry.go and merge
git tag sdk/go/v0.1.0
git push origin sdk/go/v0.1.0
```

Users then run `go get github.com/kodbrew/openconsentry/sdk/go@v0.1.0`. The tag is the release; there is nothing to upload. The workflow `.github/workflows/release-go.yml` runs on tags matching `sdk/go/v*`. It checks that `sdk/go/go.mod` names the module the tag is for and that the `Version` constant in `sdk/go/openconsentry.go` (sent in the User-Agent) matches the tag, runs `go vet` and the tests at the tag, asks the Go module proxy (`proxy.golang.org`) for the new version so it is cached at once, and checks that the [pkg.go.dev page](https://pkg.go.dev/github.com/kodbrew/openconsentry/sdk/go) shows it with its license and README. It needs no secret. To repeat a failed run, choose **Run workflow** and enter the existing tag.

Do not move or delete a tag after the Go proxy has seen it: the proxy keeps the first content it saw for good. If a release is wrong, publish a new version.

## npm packages

Three packages share one version number:
- `@openconsentry/node` (`sdk/js/node`)
- `@openconsentry/react` (`sdk/js/react`)
- `@openconsentry/react-native` (`sdk/js/react-native`)

To release:

1. Set the same `version` in the three `package.json` files, for example `0.2.0`, and `VERSION` in `sdk/js/node/src/index.ts` (its test fails when the two differ), and commit.
2. Tag and push:

   ```sh
   git tag sdk-js-v0.2.0
   git push origin sdk-js-v0.2.0
   ```

The workflow `.github/workflows/release-npm.yml` runs on tags matching `sdk-js-v*`. It has two jobs.

**`build`** has a read-only token (`contents: read`) and no publishing rights. It:

1. checks out the tag (without keeping the checkout credentials) and sets up Node 24;
2. **checks that the tag matches** the version in each of the three `package.json` files, and fails otherwise (`sdk-js-v0.2.0` needs `0.2.0` everywhere);
3. runs `npm ci` and `npm test --workspace @openconsentry/node`;
4. builds the three packages, runs `npm pack` on each, and uploads the three tarballs as a workflow artifact.

**`publish`** runs after `build`. It is the only job with `id-token: write`. It does not check out the repository and runs no `npm ci` or `npm install`, so no dependency install script ever runs next to the publishing identity. It downloads the tarballs and runs `npm publish <tarball> --provenance --access public --ignore-scripts` for each one. The tarballs are built once, in `build`, and the files that are published are exactly the files that were tested and built there.

A version that is already on npm is skipped, so a run that stopped halfway can be finished. To repeat a failed run, open the workflow in the Actions tab, choose **Run workflow** and enter the existing tag (for example `sdk-js-v0.1.1`). That run takes the workflow file from the default branch and the code from the tag, so a fix to the workflow itself does not need a new tag. Release tags cannot be moved or deleted.

### Trusted publishing

The `publish` job uses npm trusted publishing with OIDC (`id-token: write`). No npm token is stored in the repository, and `--provenance` attaches a provenance statement to each package. For this to work, each package on npmjs.com must list this GitHub repository and the workflow file `release-npm.yml` as its trusted publisher. Set that up once per package before the first release.

npm lets you add a trusted publisher only to a package that already exists, so the very first version of each package is published once by hand:

1. Create a short-lived granular access token limited to the `@openconsentry` scope with publish rights.
2. Put the token in a temporary user config (`//registry.npmjs.org/:_authToken=…` in a file you pass with `--userconfig`, never in the repository). From a clean checkout of the release commit, build and publish each package without provenance (provenance needs the OIDC workflow):

   ```sh
   npm ci
   npm test --workspace @openconsentry/node
   for p in node react react-native; do
     npm publish --userconfig /path/to/temp.npmrc --workspace @openconsentry/$p --provenance=false
   done
   ```
3. On each package's settings page on npmjs.com, add the trusted publisher: this repository and `release-npm.yml`.
4. Revoke the token. Every later release goes through the workflow.

### Switched off by default

Both jobs have the condition `vars.NPM_PUBLISH_ENABLED == 'true'`. Until the repository variable `NPM_PUBLISH_ENABLED` is set to `true` (Settings, Secrets and variables, Actions, Variables), pushing a tag does nothing. Turn it on only when the packages and their trusted publishers exist.

## Maven Central (Kotlin and Android)

Two libraries share one version number:
- `com.kodbrew:openconsentry`, the Kotlin/JVM SDK (`sdk/kotlin`, the root Gradle project);
- `com.kodbrew:openconsentry-android`, the Jetpack Compose gate (`sdk/kotlin/android`).

Both build files set up publishing with the `com.vanniktech.maven.publish` plugin: sources jar, javadoc jar from Dokka, the POM (license, SCM, developer), and signing when a signing key is given. Changes go in `sdk/kotlin/CHANGELOG.md`.

To release:

1. Set the same `version` in `sdk/kotlin/build.gradle.kts` and `sdk/kotlin/android/build.gradle.kts`, add the version to `sdk/kotlin/CHANGELOG.md`, update the coordinates in the two READMEs if they changed, and merge.
2. Set the repository variable `MAVEN_PUBLISH_ENABLED` to `true`, just before the release (see "Switched off by default" below).
3. Tag the release commit and push the tag (admin only):

   ```sh
   git tag -s sdk-kotlin-v0.1.0 <commit>
   git push origin sdk-kotlin-v0.1.0
   ```

The workflow `.github/workflows/release-maven.yml` runs on tags matching `sdk-kotlin-v*`. It has two jobs.

**`build`** has a read-only token (`contents: read`) and no secret. It:

1. checks that the tag looks like `sdk-kotlin-vX.Y.Z`, and, for a manual run, that the run was started from that tag;
2. checks out the tag (without keeping the checkout credentials) and sets up Java 21;
3. validates the Gradle wrapper (`gradle/actions/wrapper-validation`), so a changed `gradle-wrapper.jar` cannot run;
4. **checks that the tag matches** the `version` in both build files, and fails otherwise;
5. runs `./gradlew --no-daemon --no-build-cache :build :test :animalsnifferMain :android:assembleRelease :android:testDebugUnitTest :android:lintRelease`, the same checks as the `kotlin` and `android` CI jobs.

**`publish`** runs after `build`, in the `maven` environment, which holds the four secrets `MAVEN_CENTRAL_USERNAME`, `MAVEN_CENTRAL_PASSWORD` (a Central Portal user token), `MAVEN_SIGNING_KEY` (the ASCII-armored private key) and `MAVEN_SIGNING_KEY_PASSWORD`. It checks out the tag again, validates the wrapper and runs `./gradlew --no-daemon --no-build-cache publishToMavenCentral`. The secrets are given to that one step only, as `ORG_GRADLE_PROJECT_mavenCentralUsername`, `…Password`, `…signingInMemoryKey` and `…signingInMemoryKeyPassword`; the step stops first if the user name, the password or the key is empty, because the build files sign only when a key is given and the Portal would refuse an unsigned upload only after it arrived.

Neither job uses a Gradle cache or the build cache, so a release build never restores anything a branch run saved. The `publish` job does run Gradle again, so it downloads the dependencies again next to the secrets; the wrapper check and the fixed versions in the build files are the protection there.

### Publishing on the Central Portal

`publishToMavenCentral` uploads and stops. The plugin waits until the Central Portal has validated the upload (a failed validation fails the job) and prints the deployment id. Then, on [central.sonatype.com](https://central.sonatype.com/publishing/deployments), signed in with the account that owns the `com.kodbrew` namespace:

1. Open the deployment. Check that it has both components, `openconsentry` and `openconsentry-android`, each with the POM, the `.module` file, the jar or aar, `-sources.jar`, `-javadoc.jar` and an `.asc` signature for each file.
2. Press **Publish**. Or press **Drop** to throw the upload away; nothing has reached Maven Central until **Publish**.

A version on Maven Central can never be changed or deleted. After **Publish** a mistake means a new version. It can take some time until the version shows on `repo1.maven.org` and in search.

To repeat a failed run, choose **Run workflow**, pick the tag itself (for example `sdk-kotlin-v0.1.0`) under **Use workflow from**, and enter the same tag. The `maven` environment accepts only `sdk-kotlin-v*` tags, so a run from `master` cannot publish; the `build` job stops such a run at once. The workflow file then comes from the tag, so a fix to the workflow needs a new version. If a run uploaded a deployment and was then repeated, drop the extra deployment on the Portal.

### Switched off by default

Both jobs have the condition `vars.MAVEN_PUBLISH_ENABLED == 'true'`. Set the variable to `true` just before tagging a release; until then a pushed tag does nothing.

## pub.dev (Flutter)

The Flutter package `openconsentry_flutter` (`sdk/flutter`) is versioned in `sdk/flutter/pubspec.yaml`; changes go in `sdk/flutter/CHANGELOG.md`, which pub.dev shows. Since 0.1.0 has not been uploaded yet, its changelog has one `## 0.1.0` entry; later versions get their own entry above it.

### The first version, by hand

pub.dev accepts automated publishing only for a package that already exists, so the first version is uploaded by a maintainer from their own machine:

1. From a clean checkout of the release commit, in `sdk/flutter`: `flutter pub get`, `flutter analyze`, `flutter test`, then `dart pub publish --dry-run` (no warnings), then `dart pub publish`. It signs in with the maintainer's Google account.
2. On the package's admin page on pub.dev, move the package to the verified publisher `kodbrew.com`.
3. On the same page, enable **Automated publishing** from GitHub Actions: repository `kodbrew/openconsentry`, tag pattern `sdk-flutter-v{{version}}`, and require the GitHub Actions environment `pub.dev`.
4. A tag for that version may be pushed afterwards as a marker, for example `sdk-flutter-v0.1.0`, **while `PUB_PUBLISH_ENABLED` is not `true`**. With the variable off the workflow does nothing; with it on, the workflow would try to upload the same version again and fail.

### Later versions

1. Set `version` in `sdk/flutter/pubspec.yaml`, add the version to `sdk/flutter/CHANGELOG.md`, and merge.
2. Make sure the repository variable `PUB_PUBLISH_ENABLED` is `true`.
3. Tag the release commit and push the tag (admin only):

   ```sh
   git tag -s sdk-flutter-v0.1.1 <commit>
   git push origin sdk-flutter-v0.1.1
   ```

The workflow `.github/workflows/release-pub.yml` runs on tags matching `sdk-flutter-v*`. It has two jobs.

**`check`** has a read-only token (`contents: read`). It checks the tag name, checks out the tag, installs Flutter 3.47.5 from its repository at a pinned commit (as CI does), **checks that the tag matches** `version` in `pubspec.yaml`, and runs `flutter pub get`, the formatter check, `flutter analyze`, `flutter test` and `dart pub publish --dry-run`.

**`publish`** runs after `check`, in the `pub.dev` environment, and is the only job with `id-token: write`. It runs no tests. It checks out the tag, installs the same Flutter, checks the version again and runs `flutter pub get`. Then `dart-lang/setup-dart` (pinned to a commit) asks GitHub for an OIDC token with the audience `https://pub.dev` and registers it with `dart pub token add https://pub.dev --env-var PUB_TOKEN`, and the last step runs Flutter's `dart pub publish --force`. pub.dev checks the token: this repository, a tag that matches `sdk-flutter-v{{version}}`, the `pub.dev` environment. No pub.dev token is stored anywhere.

This workflow runs only on tag pushes, the event pub.dev's automated publishing is set up for, so it has no **Run workflow** button. To repeat a failed run, use **Re-run jobs** on the run of the tag; a re-run keeps the tag push as its event.

A version on pub.dev cannot be deleted. It can be retracted for a short time after publishing, so that new resolutions skip it; a mistake otherwise means a new version.

### Switched off by default

Both jobs have the condition `vars.PUB_PUBLISH_ENABLED == 'true'`. Until the repository variable `PUB_PUBLISH_ENABLED` is `true`, pushing a tag does nothing. Turn it on only after the first version was uploaded by hand and automated publishing is set up on pub.dev.

## Swift package

Swift Package Manager reads `Package.swift` from the root of a git repository and takes versions from plain semver tags (`0.1.0`), so it cannot use `sdk/swift` in this repository directly. The package is published from a second repository, `kodbrew/openconsentry-swift`, which holds a copy of `sdk/swift` at its root. The copy is made by hand for each release; there is no workflow. That repository has the same protection as this one: signed commits on its default branch, and tags that only admins can create and nobody can move or delete. Changes go in `sdk/swift/CHANGELOG.md`.

To release (admin, from a machine with Xcode):

1. Add the version to `sdk/swift/CHANGELOG.md` and the README's `from:` line if it changed, and merge. Note the release commit of this repository.
2. In a temporary folder, check out the release commit and clone the Swift repository:

   ```sh
   T=$(mktemp -d)
   git -C /path/to/openconsentry worktree add --detach "$T/main" <commit>
   git clone https://github.com/kodbrew/openconsentry-swift.git "$T/swift"
   ```

3. Replace the package files in the copy with the ones from the release commit. Only these come from `sdk/swift`; the Swift repository's own files (`CONTRIBUTING.md`, `SECURITY.md` and `.github/workflows/ci.yml`) stay. The shared theme vectors go next to the test that reads them, because the copy has no `sdk/` folder:

   ```sh
   cd "$T/swift"
   git rm -r -q --ignore-unmatch Sources Tests
   cp -R "$T/main/sdk/swift/Sources" "$T/main/sdk/swift/Tests" .
   cp "$T/main/sdk/swift/Package.swift" "$T/main/sdk/swift/README.md" "$T/main/sdk/swift/CHANGELOG.md" "$T/main/sdk/swift/LICENSE" .
   cp "$T/main/sdk/theme-vectors.json" Tests/OpenConsentryTests/
   for p in Package.swift README.md CHANGELOG.md LICENSE Sources; do diff -r "$T/main/sdk/swift/$p" "$p"; done
   diff -r -x theme-vectors.json "$T/main/sdk/swift/Tests" Tests
   ```

4. Build and test the copy, as CI does for `sdk/swift` (a build for the simulator, no simulator is started):

   ```sh
   swift build && swift test
   xcodebuild -scheme OpenConsentry-Package -destination 'generic/platform=iOS Simulator' build
   ```

5. Commit with a signature, naming the source commit, tag and push. (Without a local signing key, create the commit through GitHub's GraphQL `createCommitOnBranch`, which GitHub signs, and the tag through the REST API.)

   ```sh
   git add -A
   git commit -S -m "OpenConsentry Swift 0.1.0 (kodbrew/openconsentry@<commit>)"
   git tag -s 0.1.0 -m "OpenConsentry Swift 0.1.0"
   git push origin HEAD 0.1.0
   ```

6. In this repository, push a marker tag on the release commit: `git tag -s sdk-swift-v0.1.0 <commit>` and `git push origin sdk-swift-v0.1.0`. No workflow runs on it; it records which commit was copied. Push it only once `sdk-swift-v*` is in the `release tags` ruleset, so that it cannot be moved either.
7. Remove the worktree (`git -C /path/to/openconsentry worktree remove "$T/main"`) and the temporary folder.

Never move or delete a Swift tag: Swift Package Manager records the tag's commit in each user's `Package.resolved`, and a moved tag breaks their builds. A mistake means a new version.

## Documentation

`.github/workflows/docs.yml` builds this site and publishes it to GitHub Pages (`https://kodbrew.github.io/openconsentry/`). The site always describes the latest server release, so it deploys only from a release tag: on the push of a `v*` tag, or manually (`workflow_dispatch`) with that tag picked as the ref. A merge to `master` does not change the site. Pull requests that touch `docs/**`, `sdk/**/README.md` or the workflow only build it, so a dead link shows up before the release. It:

1. in the `build` job, which has only `contents: read`: checks out, sets up Node 24, runs `npm ci`;
2. runs `npm run build --workspace docs` (VitePress fails on dead internal links);
3. uploads `docs/.vitepress/dist`;
4. in the `deploy` job, which has only `pages: write` and `id-token: write`: deploys it with `actions/deploy-pages`.

The permissions are set per job, not for the whole workflow, so the job that runs `npm ci` cannot write to Pages or request an OIDC token.

It is switched off until two things are done: the repository variable `PAGES_ENABLED` is `true`, and Settings, Pages, Source is **GitHub Actions**. The site's base path is `/openconsentry/` (set in `docs/.vitepress/config.mts`), which is what GitHub Pages serves for this repository.

## Workflow hardening

All workflows follow the same rules:

- **Actions are pinned by commit SHA.** Every `uses:` line names a full 40-character commit and keeps the version as a comment, for example `actions/checkout@<sha> # v6`. A tag can be moved; a commit cannot.
- **Checkouts do not keep credentials.** Every `actions/checkout` that does not push has `persist-credentials: false`, so the token is not left in `.git/config` for later steps.
- **Permissions are set per job** and are the smallest that job needs. The workflow-level default is `contents: read` (or none).
- **Release jobs use no cache.** No dependency, Gradle or build cache is restored in a release workflow, so nothing a branch run saved can reach a published package.
- **Secrets and publishing rights live in one job.** In the npm, Maven and pub.dev workflows the job that builds and tests has a read-only token; only the publishing job runs in an environment, and only it gets the secrets or `id-token: write`.
- **The tag is checked.** Each release workflow checks the tag name with a pattern and against the version in the package files before it builds.

To update a pin, look up the commit behind the new tag and replace both the SHA and the comment:

```sh
gh api repos/actions/checkout/git/ref/tags/v6 --jq '.object.type + " " + .object.sha'
# if the type is "tag" (an annotated tag), follow it to the commit:
gh api repos/actions/checkout/git/tags/<object sha> --jq .object.sha
```

For an action with a path (`owner/repo/path@v1`), look up `owner/repo`. Check the diff between the old and new release before you update a pin.

## Checklist

1. `make check` and `make test` pass; CI is green on the release commit.
2. Release notes: the server and the JavaScript SDKs in the GitHub release; the Kotlin/Android, Flutter and Swift SDKs in their `CHANGELOG.md` (`sdk/kotlin`, `sdk/flutter`, `sdk/swift`), written before the tag.
3. Docker image: tag `vX.Y.Z`.
4. Go SDK: tag `sdk/go/vX.Y.Z` if the SDK changed.
5. npm: bump the three versions, tag `sdk-js-vX.Y.Z` if a JavaScript SDK changed (all three are published together).
6. Kotlin and Android: the same version in both build files and the changelog; `MAVEN_PUBLISH_ENABLED` is `true`; tag `sdk-kotlin-vX.Y.Z`; check the deployment on the Central Portal, then **Publish**.
7. Flutter: version in `pubspec.yaml` and the changelog; the first version by hand (then the `kodbrew.com` publisher and automated publishing on pub.dev); later versions with `PUB_PUBLISH_ENABLED` set to `true` and the tag `sdk-flutter-vX.Y.Z`.
8. Swift: the changelog; copy `sdk/swift` to `kodbrew/openconsentry-swift`, build and test it, signed commit and tag `X.Y.Z` there; marker tag `sdk-swift-vX.Y.Z` here.
9. After each release, install the published version in a new, empty project with the install line from its README.
10. Check that the docs describe any new behaviour, and that the SDK READMEs match the code.
