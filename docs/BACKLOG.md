# Backlog

Known gaps that were reviewed and left for later. Each entry: what, risk, proposed fix.

## `import_erased` answers whether a source id was erased

- **What:** an import that sends a source id with a tombstone is refused with 409 `import_erased` and the event's index. Whoever holds an import key can therefore test whether a given (system, id) belonged to a customer who was erased.
- **Risk:** low. Import keys are created by admins for one migration and should be revoked afterwards; the answer reveals only that some erased customer had that source id.
- **Proposed fix:** refuse the whole import with a generic conflict and report the indexes only in the panel, or rate-limit refused imports per key.

## Erasures made before tombstones existed

- **What:** customers erased by a build without tombstones left none, so their imported decisions could be imported again.
- **Risk:** low; no release without tombstones was deployed. A database from such a build would have the gap for its earlier erasures only.
- **Proposed fix:** none possible from the data (the ids are gone). Operators of such a database check their import files against the erasure requests they have answered before re-running an import.

## Concurrent imports can deadlock

- **What:** two imports running at once that touch the same customers in a different order lock those customers in a different order. PostgreSQL then aborts one of them with a deadlock error.
- **Risk:** low. Nothing is written by the aborted import (it runs in one transaction) and it can be re-run, but the error is unfriendly.
- **Proposed fix:** sort an import's events by customer before taking locks, or take one advisory lock per workspace and mode for the length of an import.

## Exports don't carry the neighbours' records (decision)

- **What:** a customer export lists the chain events next to the customer's own by `seq` and `hash` only. The server checks those neighbours from their full canonical text, but an outside verifier holding only the export can't recompute them.
- **Why:** owner decision. An export for one person must not reveal other customers' internal ids, documents, actions or times.
- **Risk:** an independent check of the neighbouring links needs a full-chain verification (`openconsentry verify`) by the operator.
- **Possible later fix:** signed chain anchors, so an export can prove its events against an anchor without any neighbour's content.

## Leap day and the 10-year limit on effective dates

- **What:** the app computes the limit with Go `AddDate(10, 0, 0)`, the trigger with `+ interval '10 years'`. On 29 February they differ by one day, so a publish in that gap passes the app check and the trigger refuses it with a raw `check_violation` instead of 400 `effective_at_out_of_range`.
- **Risk:** very low; an unfriendly error once every four years for a date ten years ahead.
- **Proposed fix:** read the limit from the database (`SELECT clock_timestamp() + interval '10 years'`) in `PublishDraft`.

## Migrations table from an older build

- **What:** if `schema_migrations` exists without the `checksum` column and has no rows (the first migration of an older build failed), `CREATE TABLE IF NOT EXISTS` keeps the old table and the insert fails with "column checksum does not exist".
- **Risk:** very low; only databases whose very first migration failed under a pre-checksum build.
- **Proposed fix:** detect the missing column and either add it (no rows to backfill) or refuse with a clear message.

## Replacing the tombstone key while a server runs

- **What:** `openconsentry tombstone-key replace --confirm` updates the stored fingerprint, but a server that is still running keeps the old key in memory and writes tombstones with it until it restarts; those tombstones are not recognised afterwards.
- **Risk:** low; an operator procedure issue.
- **Proposed fix:** the command and the docs say to stop every server first, or the server re-checks the fingerprint before writing tombstones.

## Renders of a server key have no daily cap

- **What:** a client token's customer can hold 50 unused renders and make 200 a day; a server key is limited only in rate (50 a second, bursts of 500). Unused renders keep their text for about a day.
- **Risk:** low to medium. Whoever holds a leaked key with `documents:render` could fill the disk until the key is revoked.
- **Proposed fix:** a cap on unused renders per limited key, once real volumes show what a safe number is.

## Nobody is told when a workspace renders far more than usual

- **What:** renders are not counted per workspace and day, so unusual growth of `document_renders` shows only as disk use.
- **Risk:** low to medium; it is the early warning for the missing cap above.
- **Proposed fix (next release):** an hourly job logs each workspace's number of renders and their stored size for the last 24 hours, and warns when they are far above that workspace's usual day. The counts also show what a safe cap is.

## Extending evidence of a customer an older server erased

- **What:** while servers older than 0.3.0 and newer ones run on one database, an erasure by the older server does not mark the evidence rows. `GET /v1/evidence/{event_id}` reads the erasure from the customer, but `POST /v1/evidence/extend` looks only at the evidence row, so it can extend evidence whose document keeps nothing after an erasure.
- **Risk:** low; it needs mixed versions, an erasure in that window and an extension before the hourly job runs.
- **Proposed fix:** read the erasure from `customers` in `ExtendEvidence` as well, and treat "erased and no running retention" as ended.
