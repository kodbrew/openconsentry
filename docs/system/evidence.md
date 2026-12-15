# Evidence and the chain

Every accept, decline and withdrawal becomes an **event**. Events are only ever added: nothing updates or deletes one, neither the app nor a database role without table ownership.

## What an event holds

- **Who:** the customer (as a keyed fingerprint in the chain; see [Personal data](./privacy)).
- **What:** the document key and id, the exact version, the language shown, and the SHA-256 of that text.
- **Decision:** `accepted`, `declined` or `withdrawn`.
- **Where:** the gate, and the source: `api` (your server), `client` (browser or app) or `import`.
- **When:**
  - `occurred_at` is when the decision happened; for imports, the original time;
  - `recorded_at` is when OpenConsentry stored it.
- **Context:** IP address, user agent and your own metadata, as fingerprints in the chain, with the raw values stored next to it.
- **Chain:** `seq`, `prev_hash`, `hash`, and `canonical`, the exact bytes that were hashed.

## The chain

Each workspace has two chains, one for live and one for test. Events in a chain are numbered 1, 2, 3, …

```
event 1                  event 2                  event 3
canonical₁ ─sha256─▶ h₁  canonical₂ ─sha256─▶ h₂  canonical₃ ─sha256─▶ h₃
(prev_hash = 000…)       (prev_hash = h₁)         (prev_hash = h₂)
```

`canonical` is a JSON object with a fixed field order containing every evidence field, including `prev_hash`; `hash` is the SHA-256 of those bytes. For example:

```json
{"v":1,"id":"01a2…","workspace":"7ba7…","mode":"live","seq":812,"customer_id":"b0a9…",
 "subject_hash":"2446…","document":"terms","document_id":"3f18…","version_id":"0291…",
 "version":2,"language":"tr","sha256":"d9cf…","action":"accepted","gate":"signup",
 "source":"client","ip_hash":"63f6…","ua_hash":"8a1e…","metadata_hash":"1969…",
 "occurred_at":"2026-05-01T10:00:00.000000Z","recorded_at":"2026-05-01T10:00:00.012345Z",
 "prev_hash":"8c0d…"}
```

Imported events also carry `import_system` and `import_id`.

Because each event includes the previous hash, changing or deleting any event breaks every hash after it. Appends are serialized per chain, so the chain is always a single line, even with many instances writing at once.

## Verifying

**Verify evidence** on the panel's Evidence page (publishers and admins), or `openconsentry verify --workspace SLUG [--mode live|test]`, reads the whole chain in one consistent snapshot and checks:
- every `hash` is the SHA-256 of its `canonical`;
- every `canonical` matches the stored fields;
- every `prev_hash` is the previous event's `hash`;
- the chain ends at the recorded head;
- where raw personal values still exist, their fingerprints match.

The result reports the number of events, the head, and the first broken `seq` with what is wrong.

When to run it:
- before giving evidence to an auditor, a regulator or a court;
- after restoring a backup;
- after any manual database work;
- regularly, as a habit (it is read-only).

### Against someone with database access

Someone with full database access could rewrite history and recompute every hash. Two defences:
- **The runtime role can't do it.** The server runs as a role that cannot update, delete or truncate evidence, or disable the triggers; see [Deployment](../reference/deployment#database-roles).
- **Anchors.** Every hour each instance logs every chain's head (`event=chain.anchor`, with `seq` and `head_hash`). Keep those logs where database administrators can't edit them. A rewritten chain no longer contains the logged hashes at those positions.

## Exporting one customer's evidence

`GET /v1/customers/{id}/export`, or **Export** on a customer in the panel, produces one self-contained JSON file. It contains:
- the customer and their current state per document;
- all their events, with `canonical` and hashes;
- the exact text of every version they decided on, in each language, with its fingerprint;
- the customer's key (`customer_salt`), so their personal fingerprints can be checked;
- the chain verification result;
- written verification steps, so a third party can re-check everything with standard tools: SHA-256 and HMAC-SHA256.

Give it to the person for a data request, or to whoever needs proof in a dispute.

## What the evidence proves, and what it doesn't

It proves that a decision for exactly this text was recorded at this time through this channel, and has not been altered since. It does not prove who was holding the device. Your app's own sign-in is what ties a customer id to a person, which is why the customer id is your user id.
