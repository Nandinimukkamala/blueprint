import { expect, test, type Page } from '@playwright/test'

// The model, its analysis list and one UI spec are served from fixtures, so this test needs no analysis and no LLM.
const NOW = '2026-01-01T00:00:00Z'
const spec = {
  screen: 'PurchaseOrderForm', title: 'Purchase Order Form',
  layout: [
    { type: 'section', title: 'Header', fields: [{ label: 'Vendor', widget: 'select', entity_field: 'vendor' }] },
    { type: 'lines_table', title: 'Lines', columns: [
      { label: 'Item', widget: 'text', entity_field: 'item' },
      { label: 'Unit price', widget: 'decimal', entity_field: 'unitPrice' },
      { label: 'Line total', widget: 'decimal', entity_field: 'lineTotal' },
    ] },
  ],
}
const model = {
  modules: [], entities: [], relationships: [], permissions: [],
  roles: [{ id: 'r1', name: 'Requester', description: '', status: 'stated' }, { id: 'r2', name: 'Storekeeper', description: '', status: 'stated' }],
  screens: [{ id: 's1', name: 'PurchaseOrderForm', kind: 'form', description: '', module: '', entity: 'PurchaseOrder', status: 'stated', fields: [], evidence: [] }],
  field_restrictions: ['unitPrice', 'lineTotal'].map((f, i) => ({ id: `f${i}`, role: 'Storekeeper', entity: 'PurchaseOrderLine', field: f, restriction: 'hidden', status: 'stated', assumption_reason: null, evidence: [] })),
}

async function mockProject(page: Page) {
  const json = (body: unknown) => ({ contentType: 'application/json', body: JSON.stringify(body) })
  await page.route('**/api/projects/*/analyses*', (r) => r.fulfill(json({ items: [{ version: 1, status: 'done', summary: null, created_at: NOW }], next_cursor: null })))
  await page.route('**/api/projects/*/model*', (r) => r.fulfill(json(model)))
  await page.route('**/api/projects/*/artifacts*', (r) => r.fulfill(json([{ id: 'a1', agent: 'frontend', kind: 'ui_spec', name: 'PurchaseOrderForm', version: 1, created_at: NOW }])))
  await page.route('**/api/artifacts/a1', (r) => r.fulfill(json({ id: 'a1', agent: 'frontend', kind: 'ui_spec', name: 'PurchaseOrderForm', version: 1, created_at: NOW, content: { spec } })))
}

test('switching to Storekeeper removes the price columns from the PO form preview', async ({ page }) => {
  await mockProject(page)
  await page.goto('/login')
  await page.getByRole('button', { name: /create an account|register/i }).first().click()
  await page.getByLabel('Email').fill(`e2e-role-${Date.now()}@example.com`)
  await page.getByLabel('Password').fill('correct-horse-battery')
  await page.getByRole('button', { name: 'Register' }).click()
  await page.getByLabel('Project name').fill('Role switch')
  await page.getByRole('button', { name: 'Create project' }).click()
  await page.getByRole('link', { name: /Role switch/ }).click()

  await page.getByRole('tab', { name: 'Screens' }).click()
  await page.getByRole('button', { name: 'Open PurchaseOrderForm' }).click()
  const prices = page.locator('th', { hasText: /Unit price|Line total/ })
  await expect(prices).toHaveCount(2)

  await page.getByLabel('View as').selectOption('Storekeeper')
  await expect(prices).toHaveCount(0)
  await expect(page.locator('th', { hasText: 'Item' })).toBeVisible()
  await expect(page.getByText('Hidden for Storekeeper:')).toBeVisible()

  await page.getByLabel('View as').selectOption('Requester')
  await expect(prices).toHaveCount(2)
})

test('a copied deep link opened in a fresh tab restores the same view', async ({ page, context }) => {
  await mockProject(page)
  await page.goto('/login')
  await page.getByRole('button', { name: /create an account|register/i }).first().click()
  await page.getByLabel('Email').fill(`e2e-link-${Date.now()}@example.com`)
  await page.getByLabel('Password').fill('correct-horse-battery')
  await page.getByRole('button', { name: 'Register' }).click()
  await page.getByLabel('Project name').fill('Deep link')
  await page.getByRole('button', { name: 'Create project' }).click()
  await page.getByRole('link', { name: /Deep link/ }).click()
  await page.getByRole('tab', { name: 'Screens' }).click()
  await page.getByRole('button', { name: 'Open PurchaseOrderForm' }).click()
  await page.getByLabel('View as').selectOption('Storekeeper')
  const url = page.url()
  expect(url).toContain('item=screen%3APurchaseOrderForm')
  expect(url).toContain('role=Storekeeper')

  // A new tab has its own sessionStorage, so copy the token (a real sign-in here would spend the login rate limit; the
  // return-to-link path after sign-in is covered in Login.test.tsx).
  const token = await page.evaluate(() => sessionStorage.getItem('blueprint.token'))
  const fresh = await context.newPage()
  await fresh.addInitScript((t) => { if (t) sessionStorage.setItem('blueprint.token', t) }, token)
  await mockProject(fresh)
  await fresh.goto(url)
  await expect(fresh.getByLabel('View as')).toHaveValue('Storekeeper')
  await expect(fresh.getByText('Hidden for Storekeeper:')).toBeVisible()
  expect(fresh.url()).toBe(url)
})
