# Contributing

How to contribute to OpenConsentry: what to open first, how to set up, the code style, the tests that are expected, the Contributor License Agreement, the licenses and how to report a security problem. It is for anyone sending a change.

## Before you start

- **Bugs and small fixes:** open a pull request, or an issue first if you are not sure it is a bug.
- **New features or behaviour changes:** open an issue first and describe the problem. OpenConsentry is evidence software, so some changes (the evidence chain, gate decisions, erasure) need careful discussion before code.
- **Questions:** the [documentation](../guide/how-it-works) and [Architecture](../reference/architecture) answer most of them; otherwise ask in [Discussions](https://github.com/kodbrew/openconsentry/discussions).
- **First contribution:** issues labelled [`good first issue`](https://github.com/kodbrew/openconsentry/labels/good%20first%20issue) are small and well described; [`help wanted`](https://github.com/kodbrew/openconsentry/labels/help%20wanted) marks work we would welcome help with.

Set up your machine with [Setting up](./setup).

## Making a change

1. Fork the repository and create a branch from `master`.
2. Make a focused change. One topic per pull request.
3. Run the checks and tests ([Tests](./testing)):

   ```sh
   make db
   make check
   make test
   ```
4. Update the documentation and SDK READMEs when behaviour or an API changes. Docs are in `docs/`; check names, options and examples against the code.
5. Commit and open a pull request. On your first pull request, agree to the CLA (below). Say what changed and why, and how you tested it.

The maintainer reviews every pull request; it merges after CI passes and the code owner approves. See [Repository settings](./repository) for the exact rules.

## Code style

- **Go:** `gofmt` is enforced (`make check` and CI fail on unformatted files in `api`, `cmd`, `internal` and `sdk/go`), and so is `go vet`. Keep to the standard library where reasonable; the Go SDK has no dependencies.
- **TypeScript:** it must compile with `tsc` (`npx tsc -b web`, and the three SDK builds). The SDKs have no runtime dependencies beyond their peers.
- **Logging:** never log personal data, tokens, request bodies or query strings. Use the stable `event` field. See [Logs](../self-hosting/observability).
- **Fail closed:** anything on the gate path treats errors and timeouts as "not allowed". Do not add code paths that can pass a gate after a failure.
- **Evidence is append-only.** Do not add code that updates or deletes consent events.
- **Documentation:** English, short sentences, plain language, sentence-case headings.

## Tests

A change needs tests, unless it only touches documentation or comments:

- Behaviour in `internal/consent`, `internal/store` or `internal/api` needs a Go test, including the failure and refusal cases.
- SDK changes need tests in that SDK and consistent behaviour across the SDKs.
- A bug fix starts with a test that fails without the fix.

Go tests need `OC_TEST_DATABASE_URL`, or the database tests are skipped. See [Tests](./testing).

## Contributor License Agreement (CLA)

Before your first pull request can be merged, you agree to the [Kodbrew Individual CLA](https://github.com/kodbrew/openconsentry/blob/master/CLA.md). In short: you keep the copyright in your work; you give Kodbrew a license to use, change and relicense it under any terms, commercial ones included; you grant a patent license for your contribution; and you confirm you have the right to contribute it.

To agree, post this comment on the pull request, exactly:

```text
I have read the Kodbrew CLA and I agree to it.
```

The **CLA** check finds the comment and turns green. You agree once: the check also accepts an agreement you posted on any earlier pull request in a `kodbrew` repository. Every commit author on the pull request must agree, and commits whose author email is not linked to a GitHub account cannot be checked, so add that email to your GitHub account or rewrite the commit.

If you contribute for your employer, or your employer owns what you write, your employer signs the [Corporate CLA](https://github.com/kodbrew/openconsentry/blob/master/CLA-corporate.md) first. Questions go to opensource@kodbrew.com.

## Licenses

| Part | License |
|---|---|
| Server and panel (everything outside `sdk/`) | AGPL-3.0, see `LICENSE` |
| SDKs in `sdk/` (Node, React, React Native, Go) | Apache-2.0, see the `LICENSE` file in each SDK |

Your contribution is licensed under the license of the part you change. The SDKs are Apache-2.0 so they can be used in closed-source applications; do not add dependencies with licenses that would break that.

## Reporting a security problem

Do not open a public issue for a vulnerability. Use GitHub's private vulnerability reporting on the repository (the **Security** tab, then **Report a vulnerability**). Include what you found, how to reproduce it and what it affects. See [SECURITY.md](https://github.com/kodbrew/openconsentry/blob/master/SECURITY.md) for what to include and the supported versions.

Please report privately if you find anything that could:
- let a request pass a gate without consent;
- alter, delete or forge evidence, or break the chain;
- reach another workspace's data;
- leak personal data into logs or traces.

## Conduct

Be respectful and assume good intent. Keep discussion about the work. Everyone taking part follows the [Code of Conduct](https://github.com/kodbrew/openconsentry/blob/master/CODE_OF_CONDUCT.md); report problems to opensource@kodbrew.com.
