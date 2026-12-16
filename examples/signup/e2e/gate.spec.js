import { test, expect } from '@playwright/test'

test('content stays hidden until every required document is read and accepted', async ({ page }) => {
  const user = `pw-${Date.now()}`
  await page.goto(`/?user=${user}`)
  await expect(page.getByRole('heading', { name: 'Devam etmeden önce' })).toBeVisible()
  await expect(page.getByTestId('welcome')).toHaveCount(0)

  const submit = page.getByRole('button', { name: 'Devam', exact: true })
  await expect(submit).toBeDisabled()

  // Each box unlocks once its document was opened in the reader (and read to
  // the end, when the gate requires it); the reader's Accept ticks it.
  const cards = page.locator('section.oc-gate__doc')
  const n = await cards.count()
  for (let i = 0; i < n; i++) {
    const card = cards.nth(i)
    await expect(card.getByRole('checkbox')).toBeDisabled()
    await card.getByRole('button', { name: /^Oku/ }).click()
    const reader = page.locator('dialog.oc-reader')
    await expect(reader).toBeVisible()
    await reader.locator('.oc-reader__body').evaluate((el) => el.scrollTo(0, el.scrollHeight))
    await reader.getByRole('button', { name: 'Kabul ediyorum' }).click()
    await expect(reader).toHaveCount(0)
    await expect(card.getByRole('checkbox')).toBeChecked()
    await expect(card.getByRole('button', { name: /^Tekrar oku/ })).toBeVisible()
  }
  await expect(submit).toBeEnabled()
  await submit.click()
  await expect(page.getByTestId('welcome')).toContainText(user)

  // A reload asks the server again and goes straight through.
  await page.reload()
  await expect(page.getByTestId('welcome')).toBeVisible()
})
