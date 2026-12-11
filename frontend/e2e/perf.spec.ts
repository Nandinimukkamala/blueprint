import { expect, test, type Page } from '@playwright/test'

// Page-load measurements with the browser's own performance APIs (LCP, long tasks, load time).
// On demand only: `make e2e-perf` (PERF=1). No model is called; the Explore page uses a fixture model.
test.skip(!process.env.PERF, 'set PERF=1 (make e2e-perf) to measure')
test.setTimeout(120_000)

const RUNS = 5
const NOW = '2026-01-01T00:00:00Z'
const json = (body: unknown) => ({ contentType: 'application/json', body: JSON.stringify(body) })
const ev = [{ id: 'ev1', document: 'po.md', quote: 'A vendor is a company.', page: null }]
const entities = Array.from({ length: 40 }, (_, i) => ({
  id: `e${i}`, name: `Entity${i}`, description: 'Synthetic entity for page-load timing', module: i % 2 ? 'Purchasing' : 'Stock', status: 'stated', evidence: ev,
  fields: Array.from({ length: 8 }, (_, j) => ({ id: `f${i}-${j}`, name: `field${j}`, type: 'string', required: false, enum_values: null, status: 'stated', assumption_reason: '' })),
}))
const model = { modules: [], entities, relationships: [], roles: [], screens: [], permissions: [], field_restrictions: [] }

async function arm(page: Page) {
  await page.addInitScript(() => {
    const w = window as unknown as { __lt: number[]; __lcp: number }
    w.__lt = []
    w.__lcp = 0
    new PerformanceObserver((l) => l.getEntries().forEach((e) => w.__lt.push(e.duration))).observe({ type: 'longtask', buffered: true })
    new PerformanceObserver((l) => { const e = l.getEntries(); w.__lcp = e[e.length - 1].startTime }).observe({ type: 'largest-contentful-paint', buffered: true })
  })
}

async function read(page: Page) {
  await page.waitForLoadState('load')
  await page.waitForTimeout(1500) // let LCP and late long tasks settle
  return page.evaluate(() => {
    const w = window as unknown as { __lt: number[]; __lcp: number }
    const n = performance.getEntriesByType('navigation')[0] as PerformanceNavigationTiming
    const fcp = performance.getEntriesByName('first-contentful-paint')[0]?.startTime ?? 0
    return { fcp, lcp: w.__lcp, dcl: n.domContentLoadedEventEnd, load: n.loadEventEnd, longTasks: w.__lt.length, longMs: w.__lt.reduce((a, b) => a + b, 0), maxLong: Math.max(0, ...w.__lt), transfer: n.transferSize }
  })
}

const med = (xs: number[]) => [...xs].sort((a, b) => a - b)[Math.floor(xs.length / 2)]
function report(name: string, rs: Awaited<ReturnType<typeof read>>[]) {
  const f = (k: keyof (typeof rs)[0]) => med(rs.map((r) => r[k] as number)).toFixed(0)
  console.log(`PERF | ${name} | FCP ${f('fcp')} ms | LCP ${f('lcp')} ms | DOMContentLoaded ${f('dcl')} ms | load ${f('load')} ms | long tasks ${f('longTasks')} (${f('longMs')} ms total, max ${f('maxLong')} ms)`)
}

test('login page, cold load (new browser context each run)', async ({ browser }) => {
  const rs = []
  for (let i = 0; i < RUNS; i++) {
    const ctx = await browser.newContext()
    const page = await ctx.newPage()
    await arm(page)
    await page.goto('/login')
    rs.push(await read(page))
    await ctx.close()
  }
  report('login, cold', rs)
  expect(rs.length).toBe(RUNS)
})

test('project Explore tab with a 40-entity fixture model (reload, warm HTTP cache)', async ({ page }) => {
  await page.route('**/api/projects/*/analyses*', (r) => r.fulfill(json({ items: [{ version: 1, status: 'done', summary: { counts: { entities: 40 }, assumed: {}, warnings: [], batches: 1, failed_batches: 0, tokens: {} }, created_at: NOW }], next_cursor: null })))
  await page.route('**/api/projects/*/model*', (r) => r.fulfill(json(model)))
  await page.route('**/api/projects/*/gaps*', (r) => r.fulfill(json({ gaps: [], modules: [] })))
  await page.route('**/api/projects/*/artifacts*', (r) => r.fulfill(json([])))
  await arm(page)
  await page.goto('/login')
  await page.getByRole('button', { name: /create an account|register/i }).first().click()
  await page.getByLabel('Email').fill(`e2e-perf-${Date.now()}@example.com`)
  await page.getByLabel('Password').fill('correct-horse-battery')
  await page.getByRole('button', { name: 'Register' }).click()
  await page.getByLabel('Project name').fill('Perf')
  await page.getByRole('button', { name: 'Create project' }).click()
  await page.getByRole('link', { name: /Perf/ }).click()
  await page.getByRole('tab', { name: /^Explore/ }).click()
  await expect(page.getByText('Entity0').first()).toBeVisible()
  const rs = []
  const open: number[] = []
  for (let i = 0; i < RUNS; i++) {
    await page.reload() // the tab is not in the URL yet, so the project opens on Documents
    await page.waitForLoadState('load')
    const t = Date.now()
    await page.getByRole('tab', { name: /^Explore/ }).click()
    await expect(page.getByText('Entity0').first()).toBeVisible()
    open.push(Date.now() - t)
    rs.push(await read(page))
  }
  report('project page after reload, then Explore tab opened (40 entities)', rs)
  console.log(`PERF | Explore tab click to first entity visible, median ${med(open)} ms`)
})
