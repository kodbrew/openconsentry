# Gates and decisions

## How a gate answers

A gate is a list of documents, each **required** or **optional**. For one customer and language, the server looks at each document:

1. Which version is in effect now?
2. What was this customer's latest decision on this document, and for which version?

That gives each document a **status**:

| Status | Meaning | Required document | Optional document |
|---|---|---|---|
| `accepted` | Accepted the version in effect | satisfied | done |
| `outdated` | Accepted an older version | **pending** | offered |
| `missing` | Never decided, or declined an older version | **pending** | offered |
| `declined` | Declined the version in effect | **pending** | not offered again |
| `withdrawn` | Accepted, then withdrew | **pending** | not offered again |

The answer is **`allow`** only when every required document is satisfied; otherwise it is **`consent_required`**:
- **`pending`** lists the required documents that are not satisfied, with their full text.
- **`optional_pending`** lists optional ones to offer once. They never affect the decision.
- **`documents`** lists every document of the gate with its status, but without text, plus `accepted_version` when they accepted an older one.

Decisions are **per document, not per gate**. Accepting version 3 of the terms at sign-up also satisfies the terms at checkout.

**A misconfigured gate stays closed.** If the gate has no documents at all, or a required document has no version in effect (never published, or only scheduled), the check fails with 409 `gate_misconfigured`. It never answers `allow` without the text, and the panel warns about such gates. An optional document without a version is simply not offered.

## How a decision is recorded

The app sends, for each document: the document key, the `version_id`, the `sha256` it received, and `accept` or `decline`. In one database transaction, the server:

1. Finds or creates the customer, and locks them, which orders this against a concurrent erasure.
2. Looks up the idempotency key. If it was seen before with the same request, it returns the first receipt (`replayed: true`); if with a different request, it refuses with `idempotency_mismatch`.
3. If a gate was named, checks that it exists and that every decided document belongs to it; otherwise it refuses (404, or 400 `invalid_request`). Then it locks each document, so a publication can't slip in between the check and the write.
4. Checks that `version_id` is still the version in effect and that `sha256` matches its text. If not, it refuses with `version_mismatch` and nothing is written. The person must see the new text.
5. Appends one evidence event per decision to the chain and updates the customer's current state.
6. If a gate was named, evaluates it again and returns the new answer with the receipt, so the app knows at once whether to continue.

**Idempotency keys** are per customer. The SDKs create one per call, and a retry reuses it, so a timeout followed by a retry never records twice, even if the retry comes from another network.

## Scrolling to the end

On a gate's page in the panel, **Require scrolling to the end before accepting** (off by default) makes the SDKs' reader unlock a document's checkbox only once the customer has scrolled to the end of its text. When it is off, opening the document is enough. Publishers and admins can change it, and each change is audited as `gate.scroll_setting_changed`.

The gate check returns the setting as `require_scroll_to_end`, and an app can override it per screen. The server records what the app reports (which documents were opened and read to the end, and whether that was required); it does not enforce it. See [Theming the consent UI](../integrate/theming.md#scrolling-to-the-end).

## Withdrawal

`POST /v1/consents/withdraw` records that the customer withdrew their acceptance of the version they last accepted. If they have no standing acceptance it refuses with `nothing_to_withdraw`. A withdrawn required document blocks its gates again, and a withdrawn optional one is not offered again until a new version.

Typical use is a privacy settings screen with "I no longer want marketing messages".

## Which decision is current

Each customer's current decision per document is the **latest in chain order**, not the latest by clock. Instances may have slightly different clocks, so a withdrawal recorded a moment after an acceptance always wins.

Imported decisions follow their own rule: they become current only when the customer has never decided on that document in OpenConsentry, and among imports the newest by its original time wins. See [Moving from another system](../guide/import).

## Server or browser

Both ask the same rules.

| | Server (`/v1/…`, secret key) | Browser or app (`/v1/client/…`, client token) |
|---|---|---|
| Customer | Named in the request | Fixed by the token |
| IP and user agent | Sent by your backend (optional) | Taken from the request |
| Allowed callers | Anyone with the key | Only the workspace's allowed origins (browsers) |
| Source in evidence | `api` | `client` |

When it matters, for example before charging, check the gate on your server even if the browser already passed it. A browser can be tampered with.
