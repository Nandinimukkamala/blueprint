import AxeBuilder from '@axe-core/playwright'
import { expect, test } from '@playwright/test'

// Fixtures only: no analysis, no LLM, no sign-in.
const NOW = '2026-01-01T00:00:00Z'
const json = (body: unknown) => ({ contentType: 'application/json', body: JSON.stringify(body) })
const ent = (id: string, name: string, module: string, status = 'stated') => ({ id, name, aliases: [], description: `${name} description`, module, status, assumption_reason: status === 'assumed' ? 'inferred' : null, fields: [], evidence: [] })
const model = {
  modules: [], screens: [], permissions: [{ id: 'p1', role: 'Storekeeper', subject_type: 'entity', subject: 'Vendor', action: 'view', status: 'stated', evidence: [] }],
  roles: [{ id: 'r1', name: 'Storekeeper', description: '', status: 'stated' }],
  field_restrictions: [{ id: 'f1', role: 'Storekeeper', entity: 'Vendor', field: 'bankAccount', restriction: 'hidden', status: 'stated', assumption_reason: null, evidence: [] }],
  entities: [ent('e1', 'Vendor', 'Buying'), ent('e2', 'PurchaseOrder', 'Buying', 'assumed'), ent('e3', 'StockItem', 'Stock')],
  relationships: [{ id: 'r1', from: 'Vendor', to: 'PurchaseOrder', cardinality: 'one_to_many', label: '', status: 'stated', assumption_reason: null, evidence: [] }, { id: 'r2', from: 'PurchaseOrder', to: 'StockItem', cardinality: 'many_to_many', label: '', status: 'stated', assumption_reason: null, evidence: [] }],
}

test('canvas: select a node, switch lens and role, deep link restores it; keyboard works; axe is clean', async ({ page }) => {
  await page.addInitScript(() => sessionStorage.setItem('blueprint.token', 'fake-token'))
  await page.route('**/api/projects/p1', (r) => r.fulfill(json({ id: 'p1', name: 'Canvas', description: '', created_at: NOW })))
  await page.route('**/api/projects/p1/analyses*', (r) => r.fulfill(json({ items: [{ version: 1, status: 'done', summary: null, created_at: NOW }], next_cursor: null })))
  await page.route('**/api/projects/p1/model*', (r) => r.fulfill(json(model)))
  await page.route('**/api/projects/p1/artifacts*', (r) => r.fulfill(json([])))
  await page.route('**/api/projects/p1/documents*', (r) => r.fulfill(json({ items: [], next_cursor: null })))
  await page.route('**/api/projects/p1/gaps*', (r) => r.fulfill(json({ gaps: [], modules: [] })))
  await page.route('**/api/projects/p1/baseline', (r) => r.fulfill(json({ baseline: null })))

  await page.goto('/projects/p1?tab=Explore')
  await page.getByRole('radio', { name: 'Canvas' }).click()
  const canvas = page.getByRole('region', { name: 'Model canvas' })
  await expect(canvas.locator('.react-flow__node').filter({ hasText: 'Vendor' })).toBeVisible()
  await expect(canvas.locator('.react-flow__minimap')).toBeVisible()
  await expect(canvas.getByText('Buying', { exact: true })).toBeVisible() // module group

  await canvas.locator('.react-flow__node').filter({ hasText: 'Vendor' }).click()
  expect(page.url()).toContain('item=entity%3AVendor')
  const insp = page.getByRole('region', { name: 'Inspector: Vendor' })
  await expect(insp).toBeVisible()

  await insp.getByRole('radio', { name: 'Access' }).click()
  await insp.getByLabel('View as').selectOption('Storekeeper')
  await expect(insp.getByText('Hidden for Storekeeper:')).toBeVisible()
  await expect(insp.getByText('field Vendor.bankAccount')).toBeVisible()
  const url = page.url()
  expect(url).toContain('lens=access'); expect(url).toContain('role=Storekeeper')

  await page.reload()
  await page.getByRole('radio', { name: 'Canvas' }).click()
  await expect(page.getByRole('region', { name: 'Inspector: Vendor' }).getByText('Hidden for Storekeeper:')).toBeVisible()

  // the assumed entity is amber and the module filter narrows the graph
  await expect(canvas.locator('.react-flow__node.assumed')).toHaveCount(1)
  await page.getByLabel('Module', { exact: true }).selectOption('Stock')
  await expect(canvas.locator('.react-flow__node').filter({ hasText: 'Vendor' })).toHaveCount(0)
  await page.getByLabel('Module', { exact: true }).selectOption('')

  // keyboard: the list fallback is operable without a mouse
  await page.getByRole('radio', { name: 'List' }).click()
  await page.getByRole('button', { name: /^PurchaseOrder/ }).focus()
  await page.keyboard.press('Enter')
  expect(page.url()).toContain('item=entity%3APurchaseOrder')

  await page.getByRole('radio', { name: 'Canvas' }).click()
  await page.waitForTimeout(300)
  const { violations } = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()
  expect(violations.filter((v) => v.impact === 'serious' || v.impact === 'critical').map((v) => `${v.id}: ${v.nodes[0]?.html.slice(0, 140)}`)).toEqual([])
})
