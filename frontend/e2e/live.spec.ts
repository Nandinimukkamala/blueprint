import { expect, test } from '@playwright/test'

// B6: items appear while the analysis reads, the graph and document fill in, a dropped event stream resumes
// with Last-Event-ID without losing or repeating an event, and the saved model matches what was shown.
// The job's event stream is replaced inside the page (a timed stream that drops once); everything else is mocked.
const NOW = '2026-01-01T00:00:00Z'
const json = (body: unknown) => ({ contentType: 'application/json', body: JSON.stringify(body) })
const text = 'A Vendor supplies an Item. A PurchaseOrder is raised by a buyer.'
const at = (w: string) => text.indexOf(w)
const item = (name: string) => ({ type: 'entity', name, status: 'stated', spans: [{ chunk_id: 'c1', start: at(name), end: at(name) + name.length }] })
const EVENTS = [
  { id: 1, type: 'progress', data: { stage: 'map', done: 0, total: 3 } },
  { id: 2, type: 'model_partial', data: { done: 1, total: 3, items: [item('Vendor')] } },
  { id: 3, type: 'model_partial', data: { done: 2, total: 3, items: [item('Item')] } },
  { id: 4, type: 'model_partial', data: { done: 3, total: 3, items: [item('PurchaseOrder')] } },
  { id: 5, type: 'progress', data: { stage: 'persist', done: 1, total: 1 } },
  { id: 6, type: 'done', data: {} },
]
const ent = (n: string) => ({ id: n, name: n, aliases: [], description: '', module: null, status: 'stated', assumption_reason: null, fields: [], evidence: [] })
const finalModel = { modules: [], roles: [], screens: [], permissions: [], field_restrictions: [], relationships: [], entities: ['Vendor', 'Item', 'PurchaseOrder'].map(ent) }

test('the model builds up while the analysis runs and survives a dropped event stream', async ({ page }) => {
  let phase: 'idle' | 'running' | 'done' = 'idle'
  await page.addInitScript((events) => {
    sessionStorage.setItem('blueprint.token', 'fake-token')
    const w = window as unknown as { __resumes: number[] }
    w.__resumes = []
    const real = window.fetch.bind(window)
    const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms))
    window.fetch = (url, init) => {
      if (!String(url).includes('/jobs/j1/events')) return real(url, init)
      const last = Number((init?.headers as Record<string, string> | undefined)?.['Last-Event-ID'] ?? 0)
      w.__resumes.push(last)
      const firstConnection = w.__resumes.length === 1
      const todo = events.filter((e) => e.id > last)
      const enc = new TextEncoder()
      let i = 0
      return Promise.resolve(new Response(new ReadableStream({
        async pull(c) {
          await sleep(1200)
          if (firstConnection && i >= 3) { c.error(new Error('connection reset')); return } // after three events the network drops
          if (i >= todo.length) { c.close(); return }
          const e = todo[i++]!
          c.enqueue(enc.encode(`id: ${e.id}\nevent: ${e.type}\ndata: ${JSON.stringify(e.data)}\n\n`))
        },
      }), { status: 200, headers: { 'Content-Type': 'text/event-stream' } }))
    }
  }, EVENTS)
  await page.route('**/api/**', (r) => r.fulfill({ status: 404, ...json({ error: { code: 'not_found', message: 'not found' } }) })) // anything unmocked: 404, never 401
  await page.route('**/api/projects/p1', (r) => r.fulfill(json({ id: 'p1', name: 'Live', description: '', created_at: NOW })))
  await page.route('**/api/projects/p1/analyses*', (r) => {
    if (r.request().method() === 'POST') { phase = 'running'; return r.fulfill({ status: 202, ...json({ job_id: 'j1', version: 1 }) }) }
    const items = phase === 'idle' ? [] : [{ version: 1, status: phase === 'done' ? 'done' : 'running', summary: null, created_at: NOW }]
    return r.fulfill(json({ items, next_cursor: null }))
  })
  await page.route('**/api/projects/p1/usage', (r) => r.fulfill(json({ tokens_today: 0, budget: 0 })))
  await page.route('**/api/projects/p1/baseline', (r) => r.fulfill(json({ baseline: null })))
  await page.route('**/api/projects/p1/artifacts*', (r) => r.fulfill(json([])))
  await page.route('**/api/projects/p1/gaps*', (r) => r.fulfill(json({ gaps: [], modules: [] })))
  await page.route('**/api/projects/p1/model*', (r) => r.fulfill(json(finalModel)))
  await page.route('**/api/projects/p1/documents*', (r) => r.fulfill(json({ items: [{ id: 'd1', project_id: 'p1', filename: 'po.md', mime: 'text/markdown', size_bytes: 10, content_hash: 'h', status: 'parsed', created_at: NOW }], next_cursor: null })))
  await page.route('**/api/documents/d1/content', (r) => r.fulfill(json({ document_id: 'd1', filename: 'po.md', chunks: [{ id: 'c1', ordinal: 0, heading_path: 'Intro', page: null, text }] })))

  await page.goto('/projects/p1?tab=Analysis')
  await page.getByRole('button', { name: 'Analyze documents' }).click()
  await page.getByRole('tab', { name: /^Explore/ }).click() // the job keeps being followed while another section is open
  const found = page.getByLabel('Found so far', { exact: true })
  await expect(page.getByText('building', { exact: true })).toBeVisible()
  await expect(found).toContainText('1 entities')
  await expect(found).toContainText('2 entities')
  await page.getByRole('button', { name: 'Source document' }).click()
  await expect(page.getByRole('button', { name: /entity Vendor, stated/ })).toBeVisible() // highlight from a partial result
  await expect(found).toContainText('3 entities') // arrives after the stream dropped and resumed
  expect(await page.evaluate(() => (window as unknown as { __resumes: number[] }).__resumes)).toEqual([0, 3])
  await expect(page.getByRole('listitem').filter({ hasText: /^PurchaseOrder$/ })).toHaveCount(1) // nothing repeated
  phase = 'done'

  await expect(page.getByText('building', { exact: true })).toBeHidden()
  await expect(page.getByLabel('What this analysis found')).toContainText('3 entities') // the saved version has what the partials showed
})
