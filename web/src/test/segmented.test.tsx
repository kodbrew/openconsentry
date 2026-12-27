import { describe, expect, it } from 'vitest'
import { renderToStaticMarkup } from 'react-dom/server'
import { Segmented } from '@/components/ui/misc'

describe('a row of options', () => {
  it('never submits the form it is in', () => {
    const html = renderToStaticMarkup(
      <Segmented
        value="test"
        onChange={() => {}}
        options={[
          { value: 'test', label: 'Test' },
          { value: 'live', label: 'Live' },
        ]}
      />,
    )
    const buttons = html.match(/<button[^>]*>/g) ?? []
    expect(buttons).toHaveLength(2)
    for (const b of buttons) expect(b).toContain('type="button"')
  })
})
