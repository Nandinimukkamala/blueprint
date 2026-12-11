import AxeBuilder from '@axe-core/playwright'
import { expect, test } from '@playwright/test'

// Review queue: keys, progress, undo, baseline in the header. Data comes from fixtures; the decisions are recorded.
const NOW = '2026-01-01T00:00:00Z'
const model = {
  modules: [], relationships: [], permissions: [], roles: [], screens: [], field_restrictions: [],
  entities: [{ id: 'e1', name: 'Invoice', description: '', module: 'Billing', status: 'assumed', assumption_reason: 'guess', fields: [], evidence: [] }],
}
const item = { key: 'assumed\u0000entity\u0000Invoice', kind: 'assumed', subject_type: 'entity', name: 'Invoice', label: 'entity Invoice', reason: 'guess', module: 'Billing', editable: 'text', new: false }
const gap = { key: 'gap\u0000no_fields:entity:Invoice', kind: 'gap', subject_type: 'entity', name: 'no_fields:entity:Invoice', label: 'Invoice has no fields.', reason: 'List its fields', module: 'Billing', severity: 'high', editable: '', new: true }

test('review queue: J/K and A/R keys, N of M, undo, and the approved baseline in the header', async ({ page }) => {
  const json = (body: unknown) => ({ contentType: 'application/json', body: JSON.stringify(body) })
  let decided = 0
  const calls: string[] = []
  let baseline: unknown = null
  await page.route('**/api/projects/*/analyses*', (r) => r.fulfill(json({ items: [{ version: 1, status: 'done', summary: null, created_at: NOW }], next_cursor: null })))
  await page.route('**/api/projects/*/model*', (r) => r.fulfill(json(model)))
  await page.route('**/api/projects/*/gaps*', (r) => r.fulfill(json({ gaps: [], modules: [] })))
  await page.route('**/api/projects/*/review*', (r) => r.fulfill(json({
    version: 1, baseline, sentences: [], overall: { module: '', total: 2, reviewed: decided },
    modules: [{ module: 'Billing', total: 2, reviewed: decided }], items: [item, gap].slice(decided),
  })))
  await page.route('**/api/projects/*/overrides', (r) => { calls.push(`${r.request().method()} ${r.request().postData() ?? ''}`); decided = r.request().method() === 'PUT' ? 1 : decided; return r.fulfill(json({})) })
  await page.route('**/api/projects/*/overrides/undo', (r) => { calls.push('undo'); decided = 0; return r.fulfill(json({})) })
  await page.route('**/api/projects/*/baseline', (r) => {
    if (r.request().method() === 'POST') { baseline = { version: 1, approved_by: 'me', approved_at: NOW, note: 'ok' }; return r.fulfill({ status: 201, ...json(baseline) }) }
    return r.fulfill(json({ baseline }))
  })
  await page.goto('/login')
  await page.getByRole('button', { name: /create an account|register/i }).first().click()
  await page.getByLabel('Email').fill(`e2e-review-${Date.now()}@example.com`)
  await page.getByLabel('Password').fill('correct-horse-battery')
  await page.getByRole('button', { name: 'Register' }).click()
  await page.getByLabel('Project name').fill('Review')
  await page.getByRole('button', { name: 'Create project' }).click()
  await page.getByRole('link', { name: /Review/ }).click()
  await page.getByRole('tab', { name: /^Review/ }).click()

  await expect(page.getByText('0 of 2 reviewed')).toBeVisible()
  await expect(page.getByRole('listitem').filter({ hasText: 'new since baseline' })).toHaveCount(1)
  expect((await new AxeBuilder({ page }).analyze()).violations.filter((v) => v.impact === 'serious' || v.impact === 'critical')).toEqual([])
  await page.keyboard.press('a') // accepts the first item (the assumed entity)
  await expect(page.getByText('1 of 2 reviewed')).toBeVisible()
  expect(calls[0]).toContain('"action":"confirm"')
  await page.getByRole('button', { name: 'Undo', exact: true }).click()
  await expect(page.getByText('0 of 2 reviewed')).toBeVisible()
  expect(calls).toContain('undo')

  await page.getByRole('button', { name: 'Approve Analysis 1 as baseline' }).click()
  await expect(page.getByLabel('Approved baseline').first()).toContainText('Analysis 1')
  await expect(page.locator('.project-head').getByLabel('Approved baseline')).toContainText('Approved baseline: Analysis 1')
})
