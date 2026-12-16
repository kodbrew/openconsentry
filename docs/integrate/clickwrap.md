# Clickwrap: accepting terms with the action button

Clickwrap is the familiar line under a purchase or sign-up button: "By tapping **Buy** you agree to the Terms of use and the Sales contract." The customer accepts the documents by pressing the button that completes the action, without a separate checkbox.

OpenConsentry records clickwrap acceptances like any other decision, in the same evidence chain, and also records how the acceptance was presented: the button's words, where it was, whether the documents were linked, and which ones the customer opened.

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

## The button and its footer

Put the sentence right next to the button, before the customer presses it:
- Use the button's exact words in the sentence, and send the same words as `action_label`.
- Link every document. A link can open the document in your app (read it with [`GET /v1/client/documents/{key}`](../reference/api.md#documents)) or its [public page](../system/documents.md#public-links).
- Keep track of which documents the customer opened in this session.

Then record the acceptance when the button is pressed, with the versions and fingerprints from the gate check, as any decision:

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
    "links_shown": true,
    "opened_documents": ["terms"]
  }
}
```

- `links_shown` is `true` only when every document was actually shown as a link. It defaults to `false`; the acceptance is still recorded, and the evidence says the links were not shown.
- `opened_documents` lists the keys the customer opened. Each must be one of the request's documents.
- `surface` is your own name for the place, such as `paywall` or `checkout`.

The same `presentation` works on `POST /v1/consents` from your backend. An explicit choice can send one too, with `"method": "explicit"`, so its evidence also says whether the links were shown and opened. The [API reference](../reference/api.md#presentation) has every rule.

## The evidence

Each document's event stores the presentation, and it goes into the event's hash:
- `presentation_method`: `clickwrap` or `explicit`;
- `action_label` and `surface`;
- `links_shown`;
- `document_opened`: whether the customer opened this event's document.

The panel's evidence view and the customer export show it in plain words, for example:

> Clickwrap: 'Satın al' on paywall. Links shown. Kullanım Koşulları opened.

Events recorded without a presentation have none of these fields, and their hashes are exactly what they were before the fields existed, so the chain of an existing installation verifies unchanged.

What the evidence does not show is what your screen looked like. It records what your app reported. Keep the button's words, the sentence and the links honest, and the record will say so.
