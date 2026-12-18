# Personal data

Evidence must last, but personal data must be erasable. OpenConsentry gets both by keeping personal values **out of the chain**: the chain holds only keyed fingerprints of them.

## What is personal, and where it lives

| Value | In the chain | Stored raw in |
|---|---|---|
| Your customer id | `subject_hash`: HMAC with the customer's own random key (salt) | customers, event_personal |
| Display name, email (optional) | not in the chain | customers |
| IP address, user agent | `ip_hash`, `ua_hash`: HMAC with a random key per event | event_personal |
| Your metadata | `metadata_hash`: HMAC with the customer's salt | event_personal |
| Placeholder values and the filled-in text (a buyer's name, a price) | `rendered_hash`, `values_hash`: HMAC with a random key per event | event_evidence; until used or expired, document_renders |

Idempotency keys and request fingerprints of decisions are also HMACs with the customer's salt.

Renders are different: a render request's `Idempotency-Key` and request fingerprint, and the render's `rendered_sha256`, are plain SHA-256, not HMACs. The fingerprint covers the values, and `rendered_sha256` the filled-in text, so someone holding the database who can guess every value could confirm the guess. They are kept only as long as the render: the Idempotency-Key and fingerprint are cleared when the render is used or expires, and the whole row is deleted 72 hours after it expires.

How long a render keeps its text and values:
- **Used** by a decision: they move to the decision's evidence row in the recording transaction and are cleared from the render.
- **Not used:** the render expires 24 hours after it was made, and the hourly job clears its text and values within the next hour. The row stays as a marker (with `rendered_sha256`) until it is deleted, 96 hours after it was made.
- **Erasure** deletes the renders made for the customer and those their decisions used. A render your server made without a `customer` is bound to nobody, so erasing a customer does not find it. Its text and values go when it is used or expires, as above, and its row within 96 hours.

A keyed fingerprint can't be reversed or matched against guesses without its key. While the keys exist, anyone holding the raw value can prove it matches. Once the key is deleted, the fingerprint is just noise.

## Erasing a customer

Admins can erase a customer in the panel; your server can call `DELETE /v1/customers/{id}`. In one transaction:
- the customer's salt, display name and email are deleted, and their id is replaced with `erased:<random>`;
- every raw personal value of their events is deleted: customer id, IP, user agent, metadata, the per-event keys, and the source ids of their imported decisions;
- each of those source ids leaves a tombstone (see below);
- the filled-in texts and values of their decisions about documents with [placeholders](./evidence.md#filled-in-texts), and the keys of those decisions' `rendered_hash` and `values_hash`, are deleted, and so are the renders made for them (the evidence rows can only be cleared once the customer is marked erased; the hourly job repeats this, for customers erased in the last 7 days, in case an older server erased one during a rolling upgrade);
- their client tokens are revoked;
- the erasure is written to the audit log.

What stays: the decisions themselves (which document, which version, accepted or declined, when) and the chain. The chain still verifies end to end, but nothing in it can be linked back to the person any more.

If the same person signs up again with the same user id, they are a new customer and are asked to accept again.

**Imports can't bring them back.** A tombstone is an HMAC-SHA256 of the import's system name and the decision's source id, keyed with a per-workspace key derived from the server's `OC_TOMBSTONE_KEY`. It holds no customer id and no customer key. An import that sends one of those source ids again is refused with 409 `import_erased`. The key is read from the environment or a file and is never stored in the database, so someone with only a database dump can't test guessed ids or emails against the tombstones. Tombstones can't be changed or deleted, except together with their workspace.

Two limits remain. Tombstones are written in the same transaction as the erasure, so someone who could watch the database's writes at that moment could tell which tombstones belong to the erased person. And someone holding both the key and the database can test guesses: a short or predictable source id (a sequence number, an email) can be confirmed as erased that way. Keep the key apart from the database and its backups.

Don't change the key: tombstones made with an old key are no longer recognized, and the server refuses to start with a different key until you replace it on purpose. The server does not start without it. See [configuration](../reference/configuration#erasure-and-import) and [importing](../guide/import).

Typical use: call erase when a user deletes their account, or when you answer a deletion request.

## Network retention

IP addresses and user agents are useful evidence for a while, but not forever. In the workspace settings, set **network data retention** to a number of days. An hourly job then deletes the raw IP and user agent of older events, together with their per-event keys. The rest of the record stays, and the chain keeps verifying.

## Machine translation

When an instance admin allows machine translation for a workspace, editors can send a document's title and text to DeepL or OpenAI. That is document text, not personal data: customer records, decisions and evidence are never sent. OpenAI requests are made with `store: false`. If your legal texts themselves contain personal data, such as a named contact person, that text goes to the provider too. See [documents](documents.md#machine-translation).

## Logs and traces

Server logs never contain IP addresses, emails, customer ids, tokens or request bodies. Traces carry only the method, route pattern and status. So logs can be shipped and kept without becoming a second copy of personal data.

## Backups

A backup holds personal data as it was when the backup was taken. If you restore one, erasures made after it are undone. Keep backups only as long as your erasure promises allow, or re-apply erasures after a restore; the audit log lists them as `customer.erased`.
