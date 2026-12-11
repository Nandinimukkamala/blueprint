import AxeBuilder from '@axe-core/playwright'
import { expect, test, type Page } from '@playwright/test'

// Everything the page reads is served from fixtures (no analysis, no LLM, no sign-in): a fake token is enough because the API is mocked.
const NOW = '2026-01-01T00:00:00Z'
const json = (body: unknown) => ({ contentType: 'application/json', body: JSON.stringify(body) })
const first = 'A Vendor supplies items to the company.'
const filler = Array.from({ length: 70 }, (_, i) => `Filler paragraph ${i} that only makes the document long enough to scroll.`).join('\n\n')
const last = 'A PurchaseOrder is raised by a buyer.'
const at = (t: string, s: string) => [...t.slice(0, t.indexOf(s))].length

const ev = (id: string, chunk: string, quote: string) => ({ id, chunk_id: chunk, quote })
const model = {
  modules: [], roles: [], screens: [], permissions: [], field_restrictions: [],
  entities: [
    { id: 'e1', name: 'Vendor', aliases: [], description: 'Supplier', module: null, status: 'stated', assumption_reason: null, fields: [], evidence: [ev('ev1', 'c1', 'Vendor')] },
    { id: 'e2', name: 'PurchaseOrder', aliases: [], description: 'An order', module: null, status: 'assumed', assumption_reason: 'inferred', fields: [], evidence: [ev('ev2', 'c3', 'PurchaseOrder')] },
  ],
  relationships: [{ id: 'r1', from: 'Vendor', to: 'PurchaseOrder', cardinality: 'one_to_many', label: '', status: 'stated', assumption_reason: null, evidence: [] }],
}
const span = (id: string, ev: string, subject: string, text: string, word: string, status: string) =>
  ({ evidence_id: ev, start: at(text, word), end: at(text, word) + [...word].length, subject_type: 'entity', subject_id: subject, status, approximate: false, _id: id })

async function mockProject(page: Page, m: unknown = model) {
  await page.addInitScript(() => sessionStorage.setItem('blueprint.token', 'fake-token'))
  await page.route('**/api/projects/p1', (r) => r.fulfill(json({ id: 'p1', name: 'Source pane', description: '', created_at: NOW })))
  await page.route('**/api/projects/p1/analyses*', (r) => r.fulfill(json({ items: [{ version: 1, status: 'done', summary: null, created_at: NOW }], next_cursor: null })))
  await page.route('**/api/projects/p1/model*', (r) => r.fulfill(json(m)))
  await page.route('**/api/projects/p1/artifacts*', (r) => r.fulfill(json([])))
  await page.route('**/api/projects/p1/gaps*', (r) => r.fulfill(json({ gaps: [], modules: [] })))
  await page.route('**/api/projects/p1/baseline', (r) => r.fulfill(json({ baseline: null })))
  await page.route('**/api/projects/p1/documents*', (r) => r.fulfill(json({ items: [{ id: 'd1', project_id: 'p1', filename: 'po.md', mime: 'text/markdown', size_bytes: 10, content_hash: 'h', status: 'parsed', created_at: NOW }], next_cursor: null })))
  await page.route('**/api/documents/d1/content', (r) => r.fulfill(json({
    document_id: 'd1', filename: 'po.md',
    chunks: [{ id: 'c1', ordinal: 0, heading_path: 'Intro', page: null, text: first }, { id: 'c2', ordinal: 1, heading_path: 'Filler', page: null, text: filler }, { id: 'c3', ordinal: 2, heading_path: 'Orders', page: null, text: last }],
  })))
  await page.route('**/api/projects/p1/annotations*', (r) => r.fulfill(json({
    version: 1, possible_gaps: [],
    documents: [{ document_id: 'd1', filename: 'po.md', chunks: [
      { chunk_id: 'c1', ordinal: 0, spans: [span('a', 'ev1', 'e1', first, 'Vendor', 'stated')] },
      { chunk_id: 'c3', ordinal: 2, spans: [span('b', 'ev2', 'e2', last, 'PurchaseOrder', 'assumed')] },
    ] }],
  })))

}

test('a highlight selects the item in the list and graph; a graph node scrolls the document to its first quote', async ({ page }) => {
  await mockProject(page)
  await page.goto('/projects/p1?tab=Explore&doc=first')
  await page.getByRole('button', { name: /entity Vendor, stated/ }).click()
  await expect(page.getByRole('button', { name: /^Vendor/, pressed: true })).toBeVisible() // the list item
  await expect(page.getByRole('region', { name: 'Relationships of Vendor' })).toBeVisible()
  expect(page.url()).toContain('item=entity%3AVendor')

  const po = page.getByRole('button', { name: /entity PurchaseOrder, assumed/ })
  await expect(po).not.toBeInViewport() // far down the document
  await page.getByRole('region', { name: 'Relationships of Vendor' }).getByText('PurchaseOrder', { exact: true }).click()
  await expect(po).toBeInViewport()
  await expect(po).toHaveClass(/sel/)
  expect(page.url()).toContain('item=entity%3APurchaseOrder')
})

test('selecting text offers Add as entity, posts the exact selection and shows the new item', async ({ page }) => {
  let posted: unknown = null
  let current: unknown = model
  await mockProject(page, model)
  await page.route('**/api/projects/p1/model*', (r) => r.fulfill(json(current)))
  await page.route('**/api/projects/p1/manual-items', async (r) => {
    posted = r.request().postDataJSON()
    current = { ...model, entities: [...model.entities, { id: 'e3', name: 'SupplyItem', aliases: [], description: '', module: null, status: 'stated', assumption_reason: null, fields: [], evidence: [] }] }
    await r.fulfill({ status: 201, ...json(posted) })
  })
  await page.goto('/projects/p1?tab=Explore&doc=first')
  const text = page.getByRole('region', { name: 'Source document' })
  await expect(text).toContainText(first)
  await page.evaluate(() => {
    const el = document.querySelector('[data-chunk="c1"]')!
    const w = document.createTreeWalker(el, NodeFilter.SHOW_TEXT)
    let n: Node | null; let hit: Text | null = null
    while ((n = w.nextNode())) if ((n.textContent ?? '').includes('supplies items')) { hit = n as Text; break }
    const i = hit!.textContent!.indexOf('supplies items')
    const r = document.createRange(); r.setStart(hit!, i); r.setEnd(hit!, i + 'supplies items'.length)
    const sel = window.getSelection()!; sel.removeAllRanges(); sel.addRange(r)
  })
  await text.dispatchEvent('mouseup')
  await expect(page.getByRole('region', { name: 'Selected text' })).toContainText('supplies items')
  await page.getByRole('button', { name: 'Add as entity' }).click()
  await page.getByLabel('Name', { exact: true }).fill('SupplyItem')
  // axe with the pane open, a highlight selected and the selection bar showing
  const { violations } = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()
  expect(violations.filter((v) => v.impact === 'serious' || v.impact === 'critical').map((v) => `${v.id}: ${v.nodes[0]?.html.slice(0, 120)}`)).toEqual([])
  await page.getByRole('button', { name: 'Add', exact: true }).click()
  await expect(page.getByRole('button', { name: /SupplyItem/ }).first()).toBeVisible()
  expect(posted).toMatchObject({ action: 'add', subject_type: 'entity', name: 'SupplyItem', selection: { chunk_id: 'c1', start: at(first, 'supplies items'), end: at(first, 'supplies items') + 14 } })
})
