# Adding a gate to your app

There are two ways to put a gate in front of a step.

## A. In the browser, with `<ConsentGate>`

This suits sign-up forms, checkout pages and settings screens.

1. **Your backend issues a client token** for the signed-in user. The secret key never leaves the server.

   ```ts
   import { OpenConsentry } from '@kodbrew/openconsentry-node'
   const oc = new OpenConsentry({ baseUrl: process.env.OPENCONSENTRY_URL, apiKey: process.env.OPENCONSENTRY_KEY })

   app.post('/api/consent-token', requireLogin, async (req, res) => {
     const { token } = await oc.createClientToken(req.user.id)
     res.json({ token })
   })
   ```

2. **Allow your site's origin** in the workspace settings, for example `https://app.example.com`.

3. **Wrap the step** in the component.

   ```tsx
   import { createBrowserClient, ConsentGate, labelsTr } from '@kodbrew/openconsentry-react'

   const client = createBrowserClient({
     baseUrl: 'https://consent.example.com',
     token: () => fetch('/api/consent-token', { method: 'POST' }).then((r) => r.json()).then((j) => j.token),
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

## Rules of thumb

- **Treat errors as "not allowed".** The SDKs' `isAllowed` / `Allowed(err)` do this; don't write your own check.
- **Don't cache `allow`.** Check at the moment it matters; a check takes a few milliseconds of indexed queries.
- **Keep the timeout short.** The SDKs use 5 s and retry once.
- **Use test keys while developing.** Test customers and evidence are kept apart from live ones.
- **Let OpenConsentry hold the texts.** Don't copy legal texts into your app. Publish a new version in the panel; the next check shows it.
