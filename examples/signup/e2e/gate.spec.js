import { test, expect } from '@playwright/test'

test('content stays hidden until every required document is read and accepted', async ({ page }) => {
  const user = `pw-${Date.now()}`
  await page.goto(`/?user=${user}`)
  await expect(page.getByRole('heading', { name: 'Devam etmeden önce' })).toBeVisible()
  await expect(page.getByTestId('welcome')).toHaveCount(0)

  const submit = page.getByRole('button', { name: 'Devam et' })
  await expect(submit).toBeDisabled()

  // Required documents unlock only after scrolling to the end.
  const sections = page.locator('section.oc-gate__doc')
  const n = await sections.count()
  for (let i = 0; i < n; i++) {
    const s = sections.nth(i)
    const box = s.locator('.oc-gate__body')
    await box.evaluate((el) => el.scrollTo(0, el.scrollHeight))
    const agree = s.getByRole('checkbox')
    await expect(agree).toBeEnabled()
    await agree.check()
  }
  await expect(submit).toBeEnabled()
  await submit.click()
  await expect(page.getByTestId('welcome')).toContainText(user)

  // A reload asks the server again and goes straight through.
  await page.reload()
  await expect(page.getByTestId('welcome')).toBeVisible()
})
