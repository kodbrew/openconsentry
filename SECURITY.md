# Security policy

OpenConsentry stores evidence that people accepted legal texts, so we treat security reports as a priority.

## Reporting a vulnerability

Please report vulnerabilities privately through GitHub: open the repository's **Security** tab and choose
**Report a vulnerability**. Do not open a public issue, pull request or discussion for a security problem.

A useful report includes:

- the version or commit you tested;
- the component: server, panel, a Node / React / React Native / Go SDK, the container image or a workflow;
- the steps to reproduce, with a request or a small script if you have one;
- what an attacker gains, and what access they need first (none, a client key, a panel role, database access);
- any logs or output, with real personal data and secrets removed.

We aim to acknowledge a report within 7 days and keep you informed until the issue is fixed. When a fix is
released we publish a GitHub security advisory and credit you, unless you prefer to stay anonymous.

Please give us a reasonable time to release a fix before you disclose the issue publicly, and do not access, change
or delete data that is not yours while testing.

## Supported versions

Only the latest minor release receives security fixes. Upgrade to it before reporting, if you can.

## Bug bounty

There is no bug bounty program.

## Scope notes

How access, evidence and privacy are protected, and the limits we know of, are described in the documentation:
[Access and security](https://kodbrew.github.io/openconsentry/system/access),
[Evidence](https://kodbrew.github.io/openconsentry/system/evidence) and
[Privacy](https://kodbrew.github.io/openconsentry/system/privacy). Deployment settings that matter for security, such
as `OC_TRUSTED_PROXIES` and `OC_TOMBSTONE_KEY`, are in the
[configuration reference](https://kodbrew.github.io/openconsentry/reference/configuration).
