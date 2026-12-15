# Releasing

How OpenConsentry's pieces are released: the Docker image, the Go SDK, the npm packages and the documentation site. It is for maintainers. Each piece has its own version and its own trigger.

| Piece | How it is released |
|---|---|
| Server (Docker image) | A git tag `vX.Y.Z`, handled by the `Release image` workflow |
| Go SDK | A git tag `sdk/go/vX.Y.Z` |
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

Anyone can check that an image was built by this repository's workflow:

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

Users then run `go get github.com/kodbrew/openconsentry/sdk/go@v0.1.0`. No workflow is involved; a tag is the release. Do not move or delete a tag after the Go proxy has seen it. If a release is wrong, publish a new version.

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

The workflow `.github/workflows/release-npm.yml` runs on tags matching `sdk-js-v*`. It:

1. checks out the tag and sets up Node 24 with the npm registry;
2. **checks that the tag matches** the version in each of the three `package.json` files, and fails otherwise (`sdk-js-v0.2.0` needs `0.2.0` everywhere);
3. runs `npm ci` and `npm test --workspace @openconsentry/node`;
4. publishes `@openconsentry/node`, then `@openconsentry/react`, then `@openconsentry/react-native` with `npm publish --workspace …`. Each package's `prepublishOnly` script builds it first.

### Trusted publishing

The workflow uses npm trusted publishing with OIDC (`id-token: write`). No npm token is stored in the repository, and provenance is attached automatically. For this to work, each package on npmjs.com must list this GitHub repository and the workflow file `release-npm.yml` as its trusted publisher. Set that up once per package before the first release.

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

The `publish` job has the condition `vars.NPM_PUBLISH_ENABLED == 'true'`. Until the repository variable `NPM_PUBLISH_ENABLED` is set to `true` (Settings, Secrets and variables, Actions, Variables), pushing a tag does nothing. Turn it on only when the packages and their trusted publishers exist.

## Documentation

`.github/workflows/docs.yml` builds this site and publishes it to GitHub Pages (`https://kodbrew.github.io/openconsentry/`). It runs on pushes to `master` that touch `docs/**`, `sdk/**/README.md` or the workflow itself, and manually (`workflow_dispatch`). It:

1. checks out, sets up Node 24, runs `npm ci`;
2. runs `npm run build --workspace docs` (VitePress fails on dead internal links);
3. uploads `docs/.vitepress/dist` and deploys it with `actions/deploy-pages`.

It is switched off until two things are done: the repository variable `PAGES_ENABLED` is `true`, and Settings, Pages, Source is **GitHub Actions**. The site's base path is `/openconsentry/` (set in `docs/.vitepress/config.mts`), which is what GitHub Pages serves for this repository.

## Checklist

1. `make check` and `make test` pass; CI is green.
2. Write release notes in the GitHub release (there is no changelog file).
3. Docker image: build with the version, push to your registry.
4. Go SDK: tag `sdk/go/vX.Y.Z` if the SDK changed.
5. npm: bump the three versions, tag `sdk-js-vX.Y.Z` if a JavaScript SDK changed (all three are published together).
6. Check that the docs describe any new behaviour, and that the SDK READMEs match the code.
