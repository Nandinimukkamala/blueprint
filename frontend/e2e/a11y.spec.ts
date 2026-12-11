import AxeBuilder from '@axe-core/playwright'
import { expect, test, type Page } from '@playwright/test'
import { mkdirSync } from 'node:fs'
import { join } from 'node:path'

// axe on every project tab, light and dark, with a fixture model (no analysis, no LLM). Serious/critical violations fail the test.
// Screenshots of the main views go to docs/screenshots (SHOTS=1).
const NOW = '2026-01-01T00:00:00Z'
const ev = [{ id: 'ev1', document: 'po.md', quote: 'A vendor is a company.', page: null }]
const model = {
  modules: [{ id: 'm1', name: 'Purchasing', description: 'Buying', status: 'stated', evidence: ev }],
  entities: [
    { id: 'e1', name: 'Vendor', description: 'A company we buy from', module: 'Purchasing', status: 'stated', evidence: ev, fields: [{ id: 'f1', name: 'email', type: 'string', required: true, enum_values: null, status: 'stated', assumption_reason: '' }] },
    { id: 'e2', name: 'Invoice', description: 'A bill', module: 'Purchasing', status: 'assumed', assumption_reason: 'guess', evidence: [], fields: [] },
  ],
  relationships: [{ id: 'r1', from: 'Invoice', to: 'Vendor', cardinality: 'one_to_many', label: 'from', status: 'stated', assumption_reason: '', evidence: ev }],
  roles: [{ id: 'ro1', name: 'Requester', description: 'Asks for goods', status: 'stated', evidence: ev }],
  screens: [{ id: 's1', name: 'VendorList', kind: 'list', description: 'All vendors', module: 'Purchasing', entity: 'Vendor', status: 'stated', fields: [], evidence: ev }],
  permissions: [{ id: 'p1', role: 'Requester', subject_type: 'entity', subject: 'Vendor', action: 'view', status: 'stated', assumption_reason: '', evidence: ev }],
  field_restrictions: [],
}
const TABS = ['Documents', 'Analysis', 'Explore', 'Screens', 'Review', 'Ask', 'Artifacts', 'Versions', 'Skills']

async function openProject(page: Page) {
  const json = (body: unknown) => ({ contentType: 'application/json', body: JSON.stringify(body) })
  await page.route('**/api/projects/*/analyses*', (r) => r.fulfill(json({ items: [{ version: 1, status: 'done', summary: { counts: { entities: 2 }, assumed: {}, warnings: [], batches: 1, failed_batches: 0, tokens: {} }, created_at: NOW }], next_cursor: null })))
  await page.route('**/api/projects/*/model', (r) => r.fulfill(json(model)))
  await page.route('**/api/projects/*/model?*', (r) => r.fulfill(json(model)))
  await page.route('**/api/projects/*/gaps*', (r) => r.fulfill(json({ gaps: [], modules: [{ module: 'Purchasing', score: 80, items: 5, flagged: 1 }] })))
  await page.route('**/api/projects/*/artifacts*', (r) => r.fulfill(json([])))
  await page.goto('/login')
  await page.getByRole('button', { name: /create an account|register/i }).first().click()
  await page.getByLabel('Email').fill(`e2e-a11y-${Date.now()}@example.com`)
  await page.getByLabel('Password').fill('correct-horse-battery')
  await page.getByRole('button', { name: 'Register' }).click()
  await page.getByLabel('Project name').fill('Accessibility')
  await page.getByRole('button', { name: 'Create project' }).click()
}

async function check(page: Page, where: string) {
  const { violations } = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()
  if (process.env.AXE_ALL) console.log(where, violations.map((v) => v.id + ':' + v.impact).join(' ') || 'none')
  const bad = violations.filter((v) => v.impact === 'serious' || v.impact === 'critical')
  expect(bad.map((v) => `${where}: ${v.id} (${v.nodes.length}) ${v.nodes[0]?.html.slice(0, 120)}`)).toEqual([])
}

for (const scheme of ['light', 'dark'] as const) {
  test(`no serious accessibility violations on any view (${scheme})`, async ({ page }) => {
    await page.emulateMedia({ colorScheme: scheme })
    await openProject(page)
    await check(page, 'projects')
    await page.getByRole('link', { name: /Accessibility/ }).click()
    for (const t of TABS) {
      await page.getByRole('tab', { name: new RegExp(`^${t}`) }).click()
      await page.waitForTimeout(300)
      await check(page, `${scheme}/${t}`)
      if (process.env.SHOTS && scheme === 'light' && ['Documents', 'Explore', 'Screens', 'Review'].includes(t)) {
        mkdirSync(join(process.cwd(), '..', 'docs', 'screenshots'), { recursive: true })
        await page.screenshot({ path: join(process.cwd(), '..', 'docs', 'screenshots', `${t.toLowerCase()}.png`), fullPage: true })
      }
    }
    await page.getByRole('tab', { name: /^Review/ }).click()
    await page.getByRole('button', { name: 'Decision history' }).click()
    await check(page, `${scheme}/Review history`)
  })
}
