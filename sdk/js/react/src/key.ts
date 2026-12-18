/**
 * A random idempotency key. Uses crypto.randomUUID where it exists (browsers);
 * React Native has no Web Crypto by default, and an idempotency key only needs
 * to be unique, not secret. Not exported from the package.
 */
export function newKey(): string {
  const c = (globalThis as { crypto?: { randomUUID?: () => string } }).crypto
  if (c?.randomUUID) return c.randomUUID()
  const hex = (n: number) => Array.from({ length: n }, () => Math.floor(Math.random() * 16).toString(16)).join('')
  return `${hex(8)}-${hex(4)}-4${hex(3)}-${'89ab'[Math.floor(Math.random() * 4)]}${hex(3)}-${hex(12)}`
}
