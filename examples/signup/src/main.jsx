import { createRoot } from 'react-dom/client'
import { ConsentGate, createBrowserClient, labelsTr } from '@kodbrew/openconsentry-react'

// One demo user per page load unless ?user= is given.
const user = new URLSearchParams(location.search).get('user') ?? `demo-${crypto.randomUUID().slice(0, 8)}`

const client = createBrowserClient({
  baseUrl: import.meta.env.VITE_OPENCONSENTRY_URL ?? 'http://localhost:8080',
  // Ask our own backend for a fresh token whenever one is needed.
  token: async () => {
    const r = await fetch('/api/consent-token', { method: 'POST', headers: { 'x-demo-user': user } })
    if (!r.ok) throw new Error('token')
    return (await r.json()).token
  },
})

createRoot(document.getElementById('root')).render(
  <ConsentGate client={client} gate="signup" language="tr" labels={labelsTr} metadata={{ screen: 'signup-example' }}>
    <h1 data-testid="welcome">Hoş geldiniz, {user}</h1>
    <p>Bu içerik yalnızca sunucu izin verdikten sonra görünür.</p>
  </ConsentGate>,
)
