# Clickwrap: accepting terms with the action button

Clickwrap is the familiar line under a purchase or sign-up button: "By tapping **Buy** you agree to the Terms of use and the Sales contract." The customer accepts the documents by pressing the button that completes the action, without a separate checkbox.

OpenConsentry records clickwrap acceptances like any other decision, in the same evidence chain, and also records how the acceptance was presented: the button's words, where it was, and which documents the customer opened.

## When to use it

Use clickwrap for documents that are part of the action itself:
- **contracts**: terms of use, a distance sales contract, subscription terms;
- **notices**: a privacy notice (in Turkey, the *aydınlatma metni*), which the customer acknowledges rather than consents to.

In OpenConsentry these are documents with the category **contract** or **notice**. Set the category on the document page in the panel. Until a document's category is confirmed, it counts as **consent**, and the panel shows a reminder at the top of every page.

Use an explicit choice, such as [`<ConsentGate>`](web.md) or [your own screen](custom-ui.md), when the customer must decide about each document on its own: the first sign-up, or any document whose category is consent.

## Why consent can't be clickwrap

Consent must be given freely, specifically and unambiguously, as a separate decision (GDPR Article 7, and *açık rıza* under KVKK). A customer who presses "Buy" has decided to buy; they have not decided to receive marketing messages or to let their data be shared. Bundling consent into the purchase button makes the consent invalid, and a record of it would be worthless as evidence.

So the server refuses it. A clickwrap request that includes a document whose category is `consent` is rejected with 422 `consent_requires_explicit` and nothing is recorded:

```json
{ "error": { "code": "consent_requires_explicit",
             "message": "marketing cannot be accepted with clickwrap: consent needs its own explicit decision",
             "details": { "documents": ["marketing"] } } }
```

`details.documents` lists the documents to ask about separately. A decline is never clickwrap either: not pressing the button is not a decision.

If a gate has both kinds, record the contracts and notices with clickwrap and show the consent documents with an explicit choice, before or after the action.

## The sentence and the button

Your app draws the sentence itself, right next to the button and before the customer presses it. OpenConsentry gives it what it needs:
- each document's name, version and fingerprint from the gate check;
- a way to show each document: in your app, from [`GET /v1/client/documents/{key}`](../reference/api.md#documents), or on its [public page](../system/documents.md#public-links), whose address is `public_url`.

Use the button's exact words in the sentence, and send the same words as `action_label`. Link every document, and remember which ones the customer opened in this session.

A paywall in React, with the browser client from [`@openconsentry/react`](web.md#purchase-buttons-clickwrap). `res` is the gate check (`client.checkGate('checkout')`), and a `<DocumentReader client={client} />` is mounted once in the app:

```tsx
import { clickwrapDocuments, ConsentRequiresExplicitError, type ConsentDocument, type GateResult } from '@openconsentry/react'

function Paywall({ res }: { res: GateResult }) {
  const buy = 'Satın al'
  const docs = clickwrapDocuments(res) // the pending contracts and notices
  return (
    <div>
      <button onClick={() => void purchase()}>{buy}</button>
      {docs.length > 0 && (
        <p className="legal">
          “{buy}” düğmesine dokunarak şu metinleri kabul etmiş olursunuz:{' '}
          {docs.map((d, i) => (
            <span key={d.document}>
              {i > 0 && ', '}
              <DocLink doc={d} />
            </span>
          ))}
          .
        </p>
      )}
    </div>
  )

  async function purchase() {
    try {
      await client.recordClickwrap(res, { actionLabel: buy, surface: 'paywall' })
    } catch (e) {
      if (e instanceof ConsentRequiresExplicitError) return showConsentGate(e.documents)
      throw e
    }
    // … then complete the purchase
  }
}

function DocLink({ doc }: { doc: ConsentDocument }) {
  return (
    <a
      href={doc.public_url ?? '#'}
      onClick={(e) => {
        e.preventDefault()
        // The exact text being accepted: the pending version, in its language.
        void client.openDocument(doc.document, { version: doc.version, language: doc.language })
      }}
    >
      {doc.title}
    </a>
  )
}
```

- `clickwrapDocuments(res)` is the gate's pending contracts and notices; `explicitDocuments(res)` the pending documents that need explicit consent.
- `openDocument(key, { version, language })` shows the document in the SDK's reader and notes that the customer opened it.
- `public_url` (also `await client.documentUrl(key)`) is the document's public page, or `null` while its public link is off or the server has neither `OC_PUBLIC_URL` nor `OC_PUBLIC_DOCS_URL`; open the document in the SDK's reader then. Here it is the link's address, so the link still works in a new tab.
- `recordClickwrap(res, …)` records the gate's pending contracts and notices, with the documents opened in this session. If the gate also has pending consent documents, it throws `ConsentRequiresExplicitError` instead of recording: ask for those separately, for example with `<ConsentGate>`.

These SDK calls come with the SDK releases that add clickwrap (`@openconsentry/react` and `@openconsentry/react-native` 0.2.0, and the mobile SDKs' first releases). The [React](web.md#purchase-buttons-clickwrap) and [React Native](mobile.md#purchase-buttons-clickwrap) guides have the details. Without an SDK, record the acceptance yourself when the button is pressed, with the versions and fingerprints from the gate check:

```http
POST /v1/client/consents
Authorization: Bearer oc_ct_…

{
  "gate": "checkout",
  "idempotency_key": "order-8812",
  "decisions": [
    { "document": "terms",   "version_id": "…", "sha256": "…", "action": "accept" },
    { "document": "privacy", "version_id": "…", "sha256": "…", "action": "accept" }
  ],
  "presentation": {
    "method": "clickwrap",
    "action_label": "Satın al",
    "surface": "paywall",
    "opened_documents": ["terms"]
  }
}
```

- `opened_documents` lists the keys the customer opened. Each must be one of the request's documents.
- `surface` is your own name for the place, such as `paywall` or `checkout`.

The same `presentation` works on `POST /v1/consents` from your backend. An explicit choice can send one too, with `"method": "explicit"`, so its evidence also says which documents were opened. The [API reference](../reference/api.md#presentation) has every rule.

## The evidence

Each document's event stores the presentation, and it goes into the event's hash:
- `presentation_method`: `clickwrap` or `explicit`;
- `action_label` and `surface`;
- `document_opened`: whether the customer opened this event's document;
- `document_scrolled_to_end` and `scroll_required`, when the app reported scrolling (see [scrolling to the end](./theming.md#scrolling-to-the-end)).

The panel's evidence view and the customer export show it in plain words, for example:

> Clickwrap: 'Satın al' on paywall. Kullanım Koşulları opened.

The other document of the same acceptance says, for example, `Aydınlatma Metni not opened.`

Events recorded without a presentation have none of these fields, and their hashes are exactly what they were before the fields existed, so the chain of an existing installation verifies unchanged.

The evidence does not show what your screen looked like: it records what your app reported. Keep the button's words, the sentence and the links accurate, so the record is accurate too.
