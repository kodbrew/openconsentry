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
- **Presentation** (when the app reported it): how the decision was asked for, whether this document was opened, and, when reported, whether it was read to the end and whether that was required (see [clickwrap](../integrate/clickwrap.md#the-evidence) and [scrolling to the end](../integrate/theming.md#scrolling-to-the-end)). These fields are in `canonical` only when they were sent, so older events hash as before.
- **Filled-in text** (a version with [placeholders](./documents.md#placeholders)): `rendered_hash` and `values_hash`, keyed fingerprints of the exact text shown and of the values; the text and values themselves are in the decision's evidence row. See [Filled-in texts](#filled-in-texts).
- **Chain:** `seq`, `prev_hash`, `hash`, and `canonical`, the exact bytes that were hashed.

## The chain

Each workspace has two chains, one for live and one for test. Events in a chain are numbered 1, 2, 3, …

<HashChain />

`canonical` is a JSON object with a fixed field order containing every evidence field, including `prev_hash`; `hash` is the SHA-256 of those bytes. For example:

```json
{"v":1,"id":"01a2…","workspace":"7ba7…","mode":"live","seq":812,"customer_id":"b0a9…",
 "subject_hash":"2446…","document":"terms","document_id":"3f18…","version_id":"0291…",
 "version":2,"language":"tr","sha256":"d9cf…","action":"accepted","gate":"signup",
 "source":"client","ip_hash":"63f6…","ua_hash":"8a1e…","metadata_hash":"1969…",
 "occurred_at":"2026-05-01T10:00:00.000000Z","recorded_at":"2026-05-01T10:00:00.012345Z",
 "prev_hash":"8c0d…"}
```

Imported events also carry `import_system` and `import_ref`. The decision's id in the source system may itself be personal (some systems use an email or a name), so the chain does not hold it. `import_ref` is the HMAC-SHA256, keyed with the customer's salt, of `import_system`, one zero byte and the id. The id itself (`import_id` in API responses and exports) is kept outside the chain and is deleted when the customer is erased.

A decision recorded with a server render also carries `rendered_hash` and `values_hash`, last; see [Filled-in texts](#filled-in-texts). Events without them hash as they always did.

Because each event includes the previous hash, changing or deleting any event breaks every hash after it. Appends are serialized per chain, so the chain is always a single line, even with many instances writing at once.

## Verifying

**Verify evidence** on the panel's Evidence page (publishers and admins), or `openconsentry verify --workspace SLUG [--mode live|test]`, reads the whole chain in one consistent snapshot and checks:
- every `hash` is the SHA-256 of its `canonical`;
- every `canonical` matches the stored fields;
- every `prev_hash` is the previous event's `hash`;
- the chain ends at the recorded head;
- where raw personal values still exist, their fingerprints match (including an imported event's source id against its `import_ref`);
- every decision recorded with a render has its evidence row, for its version and language, and while that row has not been erased its text and values match `rendered_hash` and `values_hash`; a decision recorded here (not imported, not a withdrawal) on a version with placeholders must have one. `evidence_checked` counts the rows checked;
- every decision recorded here (not imported) names the version that was in effect at its `recorded_at`: the highest-numbered published version of the document whose `effective_at` is at or before it, allowing one minute for clocks that differ. A withdrawal names the version that was accepted, which only has to have taken effect;
- each customer's current state per document is what the events give. The check replays the events with the same rules recording uses: a decision made here replaces the state when it is later in the chain, and an imported one replaces only an imported state, and only when it happened later. The result must equal the stored current state, row for row. A difference names the customer and the document (`state_customer_id`, `state_document`).

The result reports the number of events, the head, and the first broken `seq` with what is wrong.

The current state is what gate checks read, so the last check matters: someone with the runtime role's password can't rewrite events, but could otherwise change a customer's current state without trace.

When to run it:
- before giving evidence to an auditor, a regulator or a court;
- after restoring a backup;
- after any manual database work;
- regularly, as a habit (it is read-only).

### Against someone with database access

Someone with full database access could rewrite history and recompute every hash. Two defences:
- **The runtime role can't do it.** The server runs as a role that cannot update, delete or truncate evidence, or disable the triggers; see [Deployment](../reference/deployment#database-roles).
- **Anchors.** Every hour each instance logs every chain's head (`event=chain.anchor`, with `seq` and `head_hash`). Keep those logs where database administrators can't edit them. A rewritten chain no longer contains the logged hashes at those positions.

## Filled-in texts

::: v-pre
A version with [placeholders](./documents.md#placeholders) (`{{price}}`) is a template: what a customer agrees to is the text filled in for them. For those versions the proof is the filled-in text itself, kept as it was returned:

1. The application asks the server to render the document with its values. The server checks the values, fills the template in once, stores the result (`document_renders`) and returns it with a `render_id` and its `rendered_sha256`. The application shows that HTML byte for byte.
2. The decision names the `render_id`. Inside the recording transaction the server locks the render, checks it (same workspace and mode, same customer, not used, not expired, the version still in effect), and has the database copy the stored text, the values, the version and the language into the decision's evidence row (`event_evidence`). The render is marked used and its copy of the text and values is cleared. Nothing is filled in a second time.
3. The event gets a random 32-byte `render_key`, kept in the evidence row, and two chain fields:
   - `rendered_hash` = HMAC-SHA256(`render_key`, the 32-byte SHA-256 of the text's UTF-8 bytes);
   - `values_hash` = HMAC-SHA256(`render_key`, the values as canonical JSON: keys sorted, also inside a money value, no spaces, strings escaped as JSON requires but without escaping `<`, `>` and `&`).
   The event's `sha256` stays the fingerprint of the template, in the language shown.

To check a filled-in decision, take the text and values from its evidence row and the key, and recompute both HMACs: they must equal the event's `rendered_hash` and `values_hash`, which the chain protects. **Verify evidence** does this for every such decision. The template, the values and the [formatting rules](./documents.md#values-and-how-they-are-written) of the declaration's `format_version` also let anyone render the text again and get the same bytes, as an independent check; the evidence does not depend on it.

The fingerprints are keyed so that, once the key is gone, they cannot be tested against guessed values such as a buyer's name. Erasing a customer deletes the key, the text and the values of their decisions' evidence rows (`erased_at` is set) and their renders; the chain still verifies, and the hashes can no longer be checked. A document's [evidence retention](./privacy.md#evidence-retention) (10 years by default) keeps an evidence row through an erasure until its `retain_until`, fixed when the decision was recorded: the text, values and key stay, the hashes can still be checked, and your server finds the row with `GET /v1/evidence?customer=<id>`. When `retain_until` has passed, the hourly job deletes them as the erasure would have.

Evidence rows are never deleted: a trigger refuses every change except that erasure, which it allows only once the decision's customer is marked erased and the row's retention has ended, the hold that keeps a row through an erasure, and moving `retain_until` later. Verification reports evidence that is erased while its customer still has a key. Renders are short-lived: one is usable for 24 hours by one decision. A trigger keeps what a render is and what it returned from changing. The hourly job clears an unused render's text and values once it has expired, and deletes every render row 72 hours after it expired, used or not; the evidence of a used one is in its evidence row.
:::

## Exporting one customer's evidence

`GET /v1/customers/{id}/export`, or **Export** on a customer in the panel, produces one self-contained JSON file. It contains:
- the customer and their current state per document;
- all their events, with `canonical` and hashes;
- the exact text of every version they decided on, in each language, with its fingerprint;
- the customer's key (`customer_salt`), so their personal fingerprints can be checked;
- for every version the customer decided on: `effective_at` (from when the text applied, as its publisher stated), `published_at` (when it was published, by the server clock) and `backdated` (`effective_at` more than a minute before `published_at`, the text of an earlier system; see [past effective dates](../guide/import#past-effective-dates));
- `version_history`: every published version of the documents involved, with its id, number, `effective_at`, `published_at` and `backdated`. Each decision recorded in OpenConsentry must name the version that was in effect when it was recorded (the highest-numbered version whose `effective_at` is at or before `recorded_at`, with one minute for clock differences), and the export checks that;
- the check of this customer's events: each one's `hash` and `canonical`, its links to the events before and after it in the chain, its personal fingerprints, the version in effect, and that the chain head is the stored hash of the event at its position (`chain.scope` is `customer`). An export does not verify the whole chain; that is **Verify evidence**, above;
- `chain.links`, one entry per event: `prev_event_hash` is the hash of the event at `seq - 1` and must equal the event's `prev_hash`; `next_prev_hash` is the `prev_hash` of the event at `seq + 1` and must equal the event's `hash` (absent only when the event is the chain head);
- `chain.neighbours`: the other customers' chain events right before and after this customer's events, and the chain head, by `seq` and `hash` only. An export is about one person, so it does not describe anyone else's decisions. The server read those neighbours in full and checked that each one's canonical text hashes to its `hash` and that the links above come from that text, not from a stored column. Checking the neighbours independently needs a full-chain verification by the operator: **Verify evidence** or `openconsentry verify`, above;
- `evidence`, one entry for each decision recorded with a filled-in text: the text the customer was shown (`rendered_html`, byte for byte as the server returned it, read from the evidence row and never filled in again), `placeholder_values`, the event's `render_key` (hex), `erased_at`, and its retention: `retain_until`, `retention_basis` and `customer_erased_at`. With them, `rendered_hash` and `values_hash` can be recomputed from the export alone; the export's check does exactly that. After an erasure the text, values and key are empty, unless a retention keeps them. Each version with placeholders carries its declaration (`placeholders`, with its `format_version`), so the text can also be filled in again independently;
- written verification steps, so a third party can re-check everything with standard tools: SHA-256 and HMAC-SHA256.

Give it to the person for a data request, or to whoever needs proof in a dispute.

## What the evidence proves, and what it doesn't

It proves that a decision for exactly this text was recorded at this time through this channel, and has not been altered since. It does not prove who was holding the device. Your app's own sign-in is what ties a customer id to a person, which is why the customer id is your user id.
