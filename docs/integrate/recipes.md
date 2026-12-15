# Common tasks

Short recipes for things most apps need after the first gate works. It is for backend and frontend developers. Examples use the Node SDK (`oc`, created as in [Backends](./backend)); the same calls exist in the [Go SDK](./go) and over [HTTP](./http).

## Delete an account: erase the customer

When a user deletes their account, or you answer a deletion request, erase their personal data in OpenConsentry too:

```ts
await oc.eraseCustomer(user.id)
```

In one transaction the customer's id, display name, email, IP addresses, user agents and metadata are deleted, their client tokens are revoked, and the erasure is logged. The decisions themselves (which document, which version, accepted or declined, when) and the evidence chain stay, and still verify, but nothing links them to the person any more.

- It cannot be undone.
- If the same person signs up again with the same user id, they are a new customer and are asked again.

Details in [Personal data](../system/privacy).

## Show status and let people withdraw

For a privacy or settings screen, read the customer's state on your server and show it:

```ts
const { documents } = await oc.customer(user.id)
// documents: [{ document_key, document_name, action, version_number, current_version, is_current, decided_at }]
```

| Field | Meaning |
|---|---|
| `action` | `accepted`, `declined`, `withdrawn`, or `""` when never decided |
| `version_number` | The version they decided on |
| `current_version` | The version in effect now |
| `is_current` | They accepted the version in effect |

To let them withdraw, for example "I no longer want marketing messages":

```ts
app.post('/api/privacy/marketing/withdraw', requireLogin, async (req, res) => {
  try {
    await oc.withdraw({ customer: req.user.id, document: 'marketing' })
    res.status(204).end()
  } catch (e) {
    if (e instanceof OpenConsentryError && e.code === 'nothing_to_withdraw') return res.status(204).end()
    res.status(502).end()
  }
})
```

A browser or app can do the same with a client token: `client.status()` and `client.withdraw({ document: 'marketing' })`.

A withdrawn required document blocks its gates again. A withdrawn optional document is not offered again until a new version.

## Publish a new version

You do not change your app. In the panel, publish the new version of the document with an effective date. From that moment:

- A gate check for a customer who accepted an older version answers `consent_required`, with the document listed as `outdated` and `accepted_version` set.
- `<ConsentGate>` shows the new text on the customer's next visit to a gated step, and the same happens in your own screens if you handle `pending`.
- Before the effective date, the version is *scheduled* and customers are still asked about the version in effect.

Because you do not cache `allow`, nothing else is needed. If someone is in the middle of accepting the old version when the new one takes effect, recording fails with `version_mismatch` and the gate shows the new text. See [Documents](../system/documents).

## Show which version someone accepted

```ts
const { documents } = await oc.customer(user.id)
const terms = documents.find((d) => d.document_key === 'terms')
// terms.version_number, terms.decided_at, terms.is_current
```

To show them the text they accepted, fetch that version on your server:

```ts
const doc = await oc.documentVersion('terms', terms.version_number!, 'en')
// doc.title, doc.body_html
```

For the full history of decisions with timestamps:

```ts
const events = await oc.customerEvents(user.id) // oldest first
```

## Export evidence for a request

For a data-subject request, an audit or a dispute:

```ts
const bundle = await oc.exportCustomer(user.id)
await fs.writeFile(`evidence-${user.id}.json`, JSON.stringify(bundle, null, 2))
```

The bundle is one self-contained JSON file: the customer and their current state, all their events with hashes, the exact text of every version they decided on, their key for checking personal fingerprints, the check of their events against the chain, and written steps to re-check it with SHA-256 and HMAC-SHA256. Admins can also use **Export** on a customer in the panel. See [Evidence](../system/evidence#exporting-one-customer-s-evidence).

Export before you erase a customer if you need to keep proof: after erasure, the bundle can no longer be linked to the person.

## Several apps and environments

- **One workspace per application.** Documents, gates, customers, keys and evidence never mix between workspaces.
- **Test and live mode.** Every workspace has both. A key belongs to one mode, and the customers and evidence of the two modes are fully separate. Documents and gates are shared.
- **Environments.** Use a test key in development and staging, and a live key in production. Give each app its own key (**Developers** in the panel) so you can revoke one without touching the others.
- **Allowed origins** are per workspace and apply to both modes. Add your staging and local origins there.

See [Testing](./testing) and [Concepts](../guide/concepts#workspaces-and-modes).
