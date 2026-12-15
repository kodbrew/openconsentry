# Moving from another system

If your app already collected consent somewhere else, bring those decisions in. Then customers who accepted before are not asked again for the same text.

1. **Publish the old texts.** For each document, publish the text your old system showed as a version, oldest first. Under **When should it take effect?** choose **On another date** and enter the date from which the old system showed that text. An imported decision can't be dated before its version took effect, so this is what lets old decisions keep their real dates. A past date is accepted only until the first decision about the document is recorded in OpenConsentry, so do this before your app goes live with the document.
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

The full format is in the [API reference](../reference/api#importing-past-decisions).
