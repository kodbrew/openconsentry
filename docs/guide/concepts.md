# Concepts

## Workspaces and modes

A **workspace** holds one application's documents, gates, customers, keys and evidence. One installation can host many workspaces; nothing crosses between them.

Every workspace has two **modes**:
- **live**: real customers and real evidence;
- **test**: for development; its customers and evidence are kept fully apart from live.

Documents and gates are shared by both modes. A key belongs to one mode.

## Documents and versions

A **document** has a key (`terms`), a name, and versions. A version holds the text in each of the workspace's languages.

- **Draft**: being written. Only one at a time.
- **Scheduled**: published with a future effective date.
- **In effect**: the newest version whose effective date has passed. This is what customers are asked to accept.
- **Superseded**: an older published version.

Published versions never change. A typo fix is a new version, and customers are asked again. If a change is too small to matter legally, wait and bundle it with the next real change.

The text is cleaned when it is saved, so it can't carry scripts. Its SHA-256 fingerprint identifies exactly what a customer saw.

## Gates

A **gate** is a moment in your app that needs consent: `signup`, `checkout`, `booking`. It lists documents, each **required** or **optional**:
- **Required**: the gate answers `allow` only when the customer accepted the version in effect.
- **Optional**: offered as an unticked box and never blocks. A decline is respected until the next version.

The same document can be in several gates. Accepting it once counts everywhere.

## Customers

A **customer** is identified by your own user id, any string up to 200 characters. A customer is created on first sight. You may attach a display name and email, which are shown only in the panel.

## Evidence

Each decision is stored with:
- the customer, document, exact version, language and text fingerprint;
- accept, decline or withdraw;
- the gate and source (your server, the browser, or an import);
- the time, IP address, user agent and your metadata.

Personal values are stored apart from the chain; the chain holds only their keyed fingerprints. This lets you:
- **Erase** a customer: their personal data is deleted, and the chain still verifies, but its records can no longer be linked to them.
- **Set network retention**: raw IP addresses and user agents are deleted after the days you choose, and the rest of the record stays.

## Keys and tokens

| Credential | Where | Can |
|---|---|---|
| Application key `oc_live_…`/`oc_test_…` | Your server | Everything for its workspace and mode, except import |
| Limited key `oc_live_…`/`oc_test_…` | A server that needs only part of that, such as a checkout | Only what its [scopes](../reference/api.md#limited-keys) list |
| Import key | A one-off migration script | Only import past decisions |
| Client token `oc_ct_…` | The browser, for 15 minutes | Check and decide for one customer, from allowed origins |

## Panel users

Panel users can sign in with email and password, with single sign-on (any OIDC provider, such as Authentik, Keycloak or Google), or both. Roles are set per workspace:

| Role | Can |
|---|---|
| Viewer | Read everything |
| Editor | Also write drafts |
| Publisher | Also publish versions, edit gates, verify the chain |
| Admin | Also manage members, keys, settings, and erase customers |

Instance superadmins create workspaces and manage accounts.
