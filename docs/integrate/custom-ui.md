# Your own consent screen

How to build a consent screen that fits your design, instead of `<ConsentGate>`. It is for frontend developers who need full control of layout, wording or flow.

The rules do not change: show the exact text the server gave you, send back the exact version, and let the server decide.

## What the gate response contains

A gate check ([Gates](../system/gates)) returns:

```json
{
  "decision": "consent_required",
  "gate": "signup",
  "customer": "user-42",
  "mode": "live",
  "language": "en",
  "pending": [ { "document": "terms", "name": "Terms of use", "kind": "terms", "required": true,
                 "status": "outdated", "version_id": "…", "version": 2, "accepted_version": 1,
                 "effective_at": "…", "published_at": "…", "backdated": false,
                 "language": "en", "title": "Terms of use",
                 "body_html": "<p>…</p>", "sha256": "…" } ],
  "optional_pending": [ { "document": "marketing", "required": false, "status": "missing", "…": "…" } ],
  "documents": [ "every document of the gate, with its status, without body_html" ],
  "checked_at": "…"
}
```

| Field | Use |
|---|---|
| `decision` | `allow` means continue. Anything else, or an error, means do not. |
| `pending` | Required documents the customer must accept, with full text |
| `optional_pending` | Optional documents to offer once. They never block. |
| `documents` | Every document of the gate with its `status`, without text. Good for a summary. |
| `status` | `missing`, `outdated` (accepted an older version), `accepted`, `declined`, `withdrawn` |
| `version`, `accepted_version` | Show "updated since you accepted version 1" when `accepted_version` is set and differs |
| `title`, `body_html` | What to render |
| `version_id`, `sha256` | Must be sent back unchanged when recording |

## Where the text comes from

- **From the check.** `pending` and `optional_pending` already carry `title` and `body_html`. Normally this is all you need.
- **From the documents API.** `GET /v1/documents/{key}?language=en` returns the version in effect with its text, and `GET /v1/documents/{key}/versions/{n}` returns a specific published version, for example to show what someone accepted earlier. Both need a server key, so call them from your backend (`oc.document(key, lang)`, `oc.documentVersion(key, n, lang)`).

The browser client has no document-reading call, because a client token cannot read documents in bulk. Use the text from `checkGate`.

## Render it safely

`body_html` is sanitized by the server when the draft is saved: only a fixed set of tags (paragraphs, headings up to h4, lists, tables, quotes, code, basic formatting and links). Scripts, styles, images, iframes and event handlers are removed, and links are limited to `http`, `https`, `mailto` and `tel`. See [Documents](../system/documents).

So it is safe to render as HTML:

```tsx
<div className="legal-text" dangerouslySetInnerHTML={{ __html: doc.body_html }} />
```

Still:
- Render only what OpenConsentry returned. Do not mix in user input.
- Do not edit, trim or re-format the text before showing it. The `sha256` fingerprint stands for the exact text.
- In a mobile app, use a WebView rather than a `Text` component.

## Record accept or decline with the exact version

For every document you showed, send its `version_id` and `sha256` back, with `accept` or `decline`:

```tsx
import { accepting, createBrowserClient, declining, isAllowed, type GateResult } from '@openconsentry/react'

const client = createBrowserClient({ baseUrl, token: fetchTokenFromMyBackend })

async function submit(res: GateResult, accepted: Record<string, boolean>) {
  const decisions = [...res.pending, ...res.optional_pending].map((d) => (accepted[d.document] ? accepting(d) : declining(d)))
  const receipt = await client.record({ gate: res.gate, language: res.language, decisions })
  return receipt.gate !== undefined && isAllowed(receipt.gate)
}
```

The same `accepting(d)` and `declining(d)` are in `@openconsentry/node`, and `openconsentry.Accepting` and `Declining` in Go. In React and React Native, `@openconsentry/react/headless` gives the gate's state and its single idempotency key without markup (`useConsentGate`, `useConsentForm`), for a screen of your own.

Rules:

- **Required documents can only be accepted.** A decline of a required document is recorded, but the gate stays closed.
- **Unticked optional documents are recorded as declines.** That is what lets the gate not ask again until the next version. If you leave them out, they are offered again.
- **One call records all decisions** in one transaction, and `receipt.gate` is the new answer.
- `409 version_mismatch` means a newer version took effect while the person read. Nothing was written. Run `checkGate` again and show the new text.
- Pass `language` as the one you showed; the evidence records which language was actually shown.
- Keep the same `idempotency_key` when you retry the same submit. The clients generate one per call when you omit it.

## Reading and scrolling are yours

The server records the decision; it does not know whether the person read anything. `<ConsentGate>` enforces "scroll to the end" in the browser (and "read it in the reader" on mobile), but that is front-end behaviour. If you build your own screen and want that requirement, implement it yourself, for example by enabling the accept box when the text container has scrolled to its end:

```tsx
function onScroll(e: React.UIEvent<HTMLDivElement>) {
  const el = e.currentTarget
  if (el.scrollTop + el.clientHeight >= el.scrollHeight - 4) setRead(true)
}
```

If the text is short and not scrollable, treat it as read at once.

## Always check on the server too

A custom screen is just as tamperable as `<ConsentGate>`. Before the protected action, check the gate from your backend, as in [Backends](./backend).

## Withdrawing

For a privacy screen, show `client.status()` (the customer's current state per document) and call:

```ts
await client.withdraw({ document: 'marketing' })
```

See [Common tasks](./recipes#show-status-and-let-people-withdraw).
