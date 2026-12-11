import { expect, test } from '@playwright/test'

// Register to a finished analysis on the sample document, timed. This calls the REAL model through the running stack,
// so it only runs on demand: `make e2e-timing` (never under `make e2e-web`).
test.skip(!process.env.TIMING, 'set TIMING=1 (make e2e-timing) to run against the real model')
test.setTimeout(180_000)

test('sample document to a finished model in under two minutes', async ({ page }) => {
  const t0 = Date.now()
  await page.goto('/login')
  await page.getByRole('button', { name: /create an account|register/i }).first().click()
  await page.getByLabel('Email').fill(`e2e-timing-${Date.now()}@example.com`)
  await page.getByLabel('Password').fill('correct-horse-battery')
  await page.getByRole('button', { name: 'Register' }).click()
  await page.getByLabel('Project name').fill('Timing')
  await page.getByRole('button', { name: 'Create project' }).click()
  await page.getByRole('link', { name: /Timing/ }).click()
  await page.getByRole('button', { name: 'Try with the sample purchase order document' }).click()
  await expect(page.getByText('Finished').first()).toBeVisible({ timeout: 150_000 })
  const secs = (Date.now() - t0) / 1000
  console.log(`sample to finished model: ${secs.toFixed(1)}s`)
  expect(secs).toBeLessThan(120)
  await page.getByRole('tab', { name: /^Explore/ }).click()
  await expect(page.getByRole('button', { name: /PurchaseOrder/ }).first()).toBeVisible()
})
