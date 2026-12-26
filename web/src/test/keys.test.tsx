import { describe, expect, it } from 'vitest'
import { readFileSync } from 'node:fs'
import { en } from '@/i18n/en'
import { tr } from '@/i18n/tr'
import { keyScopes } from '@/lib/types'

describe('limited keys', () => {
  it('offers exactly the scopes the server knows', () => {
    const go = readFileSync(new URL('../../../internal/store/keyscopes.go', import.meta.url), 'utf8')
    const server = [...go.matchAll(/KeyScope\w+\s*=\s*"([^"]+)"/g)].map((m) => m[1])
    expect([...keyScopes]).toEqual(server)
  })

  it('explains every scope in both languages', () => {
    for (const s of keyScopes) {
      expect(en[`dev.scope.${s}`]).toBeTruthy()
      expect(tr[`dev.scope.${s}`]).toBeTruthy()
    }
  })
})
