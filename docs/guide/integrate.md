# Adding a gate to your app

There are two ways to put a gate in front of a step.

## A. In the browser, with `<ConsentGate>`

This suits sign-up forms, checkout pages and settings screens.

1. **Your backend issues a client token** for the signed-in user. The secret key never leaves the server.

   ```ts
   import { OpenConsentry } from '@openconsentry/node'
   const oc = new OpenConsentry({ baseUrl: process.env.OPENCONSENTRY_URL, apiKey: process.env.OPENCONSENTRY_KEY })

   app.post('/api/consent-token', requireLogin, async (req, res) => {
     const { token } = await oc.createClientToken(req.user.id)
     res.json({ token })
   })
   ```

2. **Allow your site's origin** in the workspace settings, for example `https://app.example.com`.

3. **Wrap the step** in the component.

   ```tsx
   import { createBrowserClient, ConsentGate, labelsTr } from '@openconsentry/react'

   const client = createBrowserClient({
     baseUrl: 'https://consent.example.com',
     token: async () => {
       const r = await fetch('/api/consent-token', { method: 'POST' })
       if (!r.ok) throw new Error(`consent token: HTTP ${r.status}`) // signed out, or your backend failed
       return (await r.json()).token
     },
   })

   <ConsentGate client={client} gate="checkout" labels={labelsTr}>
     <PayButton />
   </ConsentGate>
   ```

4. **Check again on the server** before the step really happens, for example before charging. A browser can be tampered with; your server's own check cannot.

   ```ts
   const res = await oc.checkGate('checkout', { customer: user.id }).catch(() => null)
   if (!isAllowed(res)) return res.status(409).json({ error: 'consent_required' })
   ```

## B. On the server only

This suits APIs, mobile apps with their own UI, and background jobs.

```ts
const res = await oc.checkGate('signup', { customer: user.id, language: 'tr' }).catch(() => null)
if (!isAllowed(res)) {
  // Return res.pending to your client and let it show title + body_html.
}
// When the person accepted what was shown:
await oc.record({ customer: user.id, gate: 'signup', decisions: res.pending.map(accepting), ip, user_agent })
```

Always send back the `version_id` and `sha256` you received. They prove which exact text the person saw.

## The same calls in each SDK

Clickwrap and single-document calls have the same job in every SDK, under each platform's own name. See [Purchase buttons (clickwrap)](../integrate/kotlin#purchase-buttons-clickwrap) for Kotlin; the Android, iOS and Flutter pages have the same section.

| Call | JS (`@openconsentry/react`) | Kotlin / Java | Android (Compose) | Swift | Flutter |
|---|---|---|---|---|---|
| Fetch one document | `client.getDocument(key)` | `client.getDocument(key, version, language)` | the core's `client.getDocument` | `try await client.getDocument(key)` | `await client.getDocument(key)` |
| Its public link | `client.documentUrl(key)` | `client.documentUrl(key): String?` | the core's `client.documentUrl` | `try await client.documentUrl(key) -> URL?` | `await client.documentUrl(key)` (`String?`) |
| Show it in the SDK's reader | `client.openDocument(key)` | none (no UI) | `rememberDocumentReader(client)` + `DocumentReaderSheet(reader)`, then `reader.openDocument(key)` | `ConsentDocumentReader(client:)` + `.documentReaderSheet(reader)`, then `reader.openDocument(key)` | `openDocument(context, client, key)` |
| Record a clickwrap | `client.recordClickwrap(gate, { actionLabel, surface })` | `client.recordClickwrap(gateResult, actionLabel, surface)` | the core's `client.recordClickwrap` | `try await client.recordClickwrap(gate: gateResult, actionLabel:, surface:)` | `await client.recordClickwrap(gateResult, actionLabel:, surface:)` |
| Pending consent documents | throws; the server's code is `consent_requires_explicit` | `ConsentRequiresExplicitException` | the core's exception | a `ConsentError` where `requiresExplicitConsent` | `ConsentRequiresExplicitError` |

The JS `recordClickwrap` takes the gate's key and checks it; the Kotlin, Swift and Flutter calls take the `GateResult` of a check you already made. A document counts as opened only when it was opened through the SDK's reader on the same client.

## Rules of thumb

- **Treat errors as "not allowed".** The SDKs' `isAllowed` / `Allowed(err)` do this; don't write your own check.
- **Don't cache `allow`.** Check at the moment it matters; a check takes a few milliseconds of indexed queries.
- **Keep the timeout short.** The SDKs use 5 s and retry once.
- **Use test keys while developing.** Test customers and evidence are kept apart from live ones.
- **Let OpenConsentry hold the texts.** Don't copy legal texts into your app. Publish a new version in the panel; the next check shows it.
