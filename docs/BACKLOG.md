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
