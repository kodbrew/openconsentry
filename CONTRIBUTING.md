# Contributing to OpenConsentry

Thanks for helping. This is the short version; the full guide is in [docs/development/contributing.md](docs/development/contributing.md).

- Open an issue first for new features or behaviour changes. Bug fixes can go straight to a pull request.
- Set up with [docs/development/setup.md](docs/development/setup.md), and run `make check` and `make test` before you push. Go tests need `OC_TEST_DATABASE_URL` (`make test-go` sets it) or the database tests are skipped.
- Code style: `gofmt` and `go vet` for Go, a clean `tsc` for TypeScript. Changes need tests, and gates must always fail closed.
- Before we can merge your first pull request, you agree to the [Contributor License Agreement](CLA.md) by commenting on the pull request: `I have read the Kodbrew CLA and I agree to it.` You keep the copyright in your work. Companies sign the [Corporate CLA](CLA-corporate.md).
- Licenses: the server is AGPL-3.0, the SDKs in `sdk/` are Apache-2.0.
- Security problems: do not open a public issue. Use GitHub private vulnerability reporting (the Security tab of the repository).
