// The app's own backend. It keeps the secret key and hands the browser a
// short-lived client token for the signed-in user. Here the "signed-in user"
// comes from a header to keep the example small; use your real session.
import { createServer } from 'node:http'
import { OpenConsentry } from '@kodbrew/openconsentry-node'

const oc = new OpenConsentry({ baseUrl: process.env.OPENCONSENTRY_URL ?? 'http://localhost:8080', apiKey: process.env.OPENCONSENTRY_KEY ?? '' })
const port = Number(process.env.PORT ?? 5198)

createServer(async (req, res) => {
  if (req.method === 'POST' && req.url === '/api/consent-token') {
    const user = String(req.headers['x-demo-user'] ?? '')
    if (!/^[A-Za-z0-9_.:@-]{1,128}$/.test(user)) {
      res.writeHead(400).end()
      return
    }
    try {
      const tok = await oc.createClientToken(user)
      res.writeHead(200, { 'content-type': 'application/json' }).end(JSON.stringify({ token: tok.token }))
    } catch {
      res.writeHead(502).end()
    }
    return
  }
  res.writeHead(404).end()
}).listen(port, '127.0.0.1', () => console.log(`example backend on http://127.0.0.1:${port}`))
