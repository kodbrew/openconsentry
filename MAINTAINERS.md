# Maintainers

OpenConsentry is maintained by [Kodbrew](https://kodbrew.com).

| Role | Who |
|---|---|
| Maintainer, code owner | Ensar Kurt ([@ensarkurrt](https://github.com/ensarkurrt)) |

## How changes land

- Every change reaches `master` through a pull request. Direct pushes are blocked.
- A pull request needs the CI checks to pass, the branch to be up to date with `master`, all review threads resolved, and an approval from the code owner. The approval must come after the last push.
- Pull requests are squash-merged. The merge commit is signed by GitHub.
- A pull request from a fork runs CI only after a maintainer approves the workflow run.

## Releases

Only the maintainer can create release tags (`v*`, `sdk-js-v*`, `sdk/go/v*`). A tag starts the release workflow for that part. Tags cannot be moved or deleted. See [Releasing](docs/development/releasing.md).

## Security

Report vulnerabilities privately, as described in [SECURITY.md](SECURITY.md).

The repository settings behind these rules are listed in [Repository settings](docs/development/repository.md).
