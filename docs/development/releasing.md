# Releasing

How OpenConsentry's pieces are released: the Docker image, the Go SDK, the npm packages and the documentation site. It is for maintainers. Each piece has its own version and its own trigger.

| Piece | How it is released |
|---|---|
| Server (Docker image) | A git tag `vX.Y.Z`, handled by the `Release image` workflow |
| Go SDK | A git tag `sdk/go/vX.Y.Z`, checked by the `Release Go SDK` workflow |
| JavaScript SDKs | A git tag `sdk-js-vX.Y.Z`, handled by the `Release npm packages` workflow |
| Documentation | The `Docs` workflow on pushes to `master` |

Before any release run `make check` and `make test`, and make sure CI is green on the commit you are tagging.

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
git tag sdk/go/v0.1.0
git push origin sdk/go/v0.1.0
```

Users then run `go get github.com/kodbrew/openconsentry/sdk/go@v0.1.0`. The tag is the release; there is nothing to upload. The workflow `.github/workflows/release-go.yml` runs on tags matching `sdk/go/v*`. It checks that `sdk/go/go.mod` names the module the tag is for, runs `go vet` and the tests at the tag, asks the Go module proxy (`proxy.golang.org`) for the new version so it is cached at once, and checks that the [pkg.go.dev page](https://pkg.go.dev/github.com/kodbrew/openconsentry/sdk/go) shows it with its license and README. It needs no secret. To repeat a failed run, choose **Run workflow** and enter the existing tag.

Do not move or delete a tag after the Go proxy has seen it: the proxy keeps the first content it saw for good. If a release is wrong, publish a new version.

## npm packages

Three packages share one version number:
- `@openconsentry/node` (`sdk/js/node`)
- `@openconsentry/react` (`sdk/js/react`)
- `@openconsentry/react-native` (`sdk/js/react-native`)

To release:

1. Set the same `version` in the three `package.json` files, for example `0.2.0`, and commit.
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

To update a pin, look up the commit behind the new tag and replace both the SHA and the comment:

```sh
gh api repos/actions/checkout/git/ref/tags/v6 --jq '.object.type + " " + .object.sha'
# if the type is "tag" (an annotated tag), follow it to the commit:
gh api repos/actions/checkout/git/tags/<object sha> --jq .object.sha
```

For an action with a path (`owner/repo/path@v1`), look up `owner/repo`. Check the diff between the old and new release before you update a pin.

## Checklist

1. `make check` and `make test` pass; CI is green.
2. Write release notes in the GitHub release (there is no changelog file).
3. Docker image: build with the version, push to your registry.
4. Go SDK: tag `sdk/go/vX.Y.Z` if the SDK changed.
5. npm: bump the three versions, tag `sdk-js-vX.Y.Z` if a JavaScript SDK changed (all three are published together).
6. Check that the docs describe any new behaviour, and that the SDK READMEs match the code.
