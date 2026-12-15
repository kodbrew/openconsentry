# Moving from another system

If your app already collected consent somewhere else, bring those decisions in. Then customers who accepted before are not asked again for the same text.

1. **Publish the old texts.** For each document, publish the text your old system showed as a version, oldest first. Under **When should it take effect?** choose **On another date** and enter the date from which the old system showed that text. An imported decision can't be dated before its version took effect, so this is what lets old decisions keep their real dates. A past date is accepted only until the first decision about the document is recorded in OpenConsentry, so do this before your app goes live with the document. The rules are [below](#past-effective-dates).
2. **Create an import key.** Under **Developers → New key**, choose **Import**. This key can do nothing but import, and application keys cannot import.
3. **Send the decisions** in batches of up to 1000, oldest first:

   ```ts
   const oc = new OpenConsentry({ baseUrl, apiKey: IMPORT_KEY })
   await oc.importEvents({
     system: 'legacy-crm',
     events: rows.map((r) => ({
       id: String(r.id), customer: r.user_id, document: 'terms', version: r.terms_version,
       action: r.accepted ? 'accepted' : 'declined', occurred_at: r.created_at.toISOString(),
       ip: r.ip, user_agent: r.ua,
     })),
   })
   ```

4. **Revoke the import key** when you're done.

## What to expect

- **Safe to re-run.** The `system` plus the event `id` identify a decision. Sending it again changes nothing, and the same id with different content is refused.
- **Marked as imported.** Imported decisions keep their original time and appear as "Imported from legacy-crm" in the panel and in exports.
- **Ids are personal data too, sometimes.** Use an opaque id from the old system, such as a row number. The id is not written into the evidence chain (only a keyed fingerprint of it is), and it is deleted when the customer is erased.
- **Never overrides decisions made here.** An imported decision never overrides one made in OpenConsentry: once a customer decides here, imports can't change that.
- **Old versions still apply.** Customers whose imported acceptance is of an older version than the one in effect are asked again at their next gate, as usual.
- **Each decision sits in its version's time.** An imported decision must have happened while its version was the one in effect: not before that version took effect, and not at or after the next version took effect. Otherwise the event is refused (400, with its `index`).
- **Erased customers stay erased.** When you erase a customer, the source ids of their imported decisions leave a tombstone. Importing one of them again is refused with 409 `import_erased` and the event's `index`, so re-running an old import file can't bring the person back. Remove those rows from your import, or skip the refused ids. Tombstones exist only for decisions that were imported before the erasure. They depend on the server's `OC_TOMBSTONE_KEY` ([configuration](../reference/configuration#erasure-and-import)).

## Past effective dates

A version normally takes effect when it is published, or later. A past effective date ("backdating") is allowed only for the texts of the system you are moving from, and only when all of these hold:

- **No decision about the document has been recorded in OpenConsentry yet.** Imported decisions don't count; a decision made through your app or the browser SDK does. From the first one on, the document's history here is fixed, and a past date is refused with 409 `backdate_not_allowed`.
- **It is after the previous version's effective date.** Versions take effect in the order of their numbers (409 `effective_order`).
- **It is after every imported decision of the earlier versions.** Those decisions were placed on the version in effect when they happened; a new version can't take that time over (409 `backdate_before_imports`).
- **It is in the year 2000 or later**, a sanity bound against a mistyped year (400 `effective_at_out_of_range`).

Why: a legacy text must carry its real start date, so that each imported decision points at the text that was actually in force when the customer made it. Without that, an old acceptance would look like an acceptance of a text the customer never saw, or would have to be dated wrongly.

Both times are always kept and shown. `effective_at` is the date you entered; `published_at` is when you published, taken from the server clock, which nobody can set. A version whose effective date is more than a minute before its publication is marked `backdated: true`, and a backdated badge appears on it in the panel. All three appear in customer exports, in every API response that describes a version, and in the audit log entry of the publication. So anyone reading the evidence can see that the text was published here later than the date it counts from. The database enforces these rules too, not only the app.

Example: your old system at example.com showed terms version 1 from 2019-05-01 and version 2 from 2023-02-15. Create the document `terms`, publish version 1 with 2019-05-01 and version 2 with 2023-02-15, then import the decisions. A decision from 2021 must name version 1, one from 2024 version 2. Then connect your app.

The full format is in the [API reference](../reference/api#importing-past-decisions).
