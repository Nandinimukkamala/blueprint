import { expect, test, type Page } from '@playwright/test'

// Command palette and Skills tab. The model comes from a fixture; skills come from the real API (they ship with the app).
const NOW = '2026-01-01T00:00:00Z'
const model = {
  modules: [], relationships: [], permissions: [], roles: [], field_restrictions: [],
  entities: [{ id: 'e1', name: 'Vendor', description: '', module: '', status: 'stated', fields: [], evidence: [] }],
  screens: [{ id: 's1', name: 'VendorList', kind: 'list', description: '', module: '', entity: 'Vendor', status: 'stated', fields: [], evidence: [] }],
}

async function openProject(page: Page) {
  const json = (body: unknown) => ({ contentType: 'application/json', body: JSON.stringify(body) })
  await page.route('**/api/projects/*/analyses*', (r) => r.fulfill(json({ items: [{ version: 1, status: 'done', summary: null, created_at: NOW }], next_cursor: null })))
  await page.route('**/api/projects/*/model*', (r) => r.fulfill(json(model)))
  await page.goto('/login')
  await page.getByRole('button', { name: /create an account|register/i }).first().click()
  await page.getByLabel('Email').fill(`e2e-pal-${Date.now()}@example.com`)
  await page.getByLabel('Password').fill('correct-horse-battery')
  await page.getByRole('button', { name: 'Register' }).click()
  await page.getByLabel('Project name').fill('Palette')
  await page.getByRole('button', { name: 'Create project' }).click()
  await page.getByRole('link', { name: /Palette/ }).click()
  await expect(page.getByRole('tab', { name: /^Explore/ })).toBeVisible() // the palette listens only once the project page is up
}

test('command palette filters, moves with arrows, jumps to a screen and closes with Escape', async ({ page }) => {
  await openProject(page)
  await page.keyboard.press('Control+k')
  const dialog = page.getByRole('dialog', { name: 'Command palette' })
  await expect(dialog).toBeVisible()
  await page.getByLabel('Search').fill('vendor')
  await expect(dialog.getByRole('option')).toHaveCount(3) // the entity, the screen and "Ask: vendor"
  await page.keyboard.press('ArrowDown')
  await expect(dialog.getByRole('option').nth(1)).toHaveAttribute('aria-selected', 'true')
  await page.keyboard.press('Enter') // second hit: the screen
  await expect(dialog).toHaveCount(0)
  await expect(page.getByRole('tab', { name: /Screens/, selected: true })).toBeVisible()

  await page.keyboard.press('Control+k')
  await page.getByLabel('Search').fill('zzzz')
  await expect(dialog.getByRole('option')).toHaveText(/Ask: zzzz/) // nothing to go to, so the text can be asked
  await page.keyboard.press('Escape')
  await expect(dialog).toHaveCount(0)
})

test('asking from the palette routes to an agent and shows the answer inline with its tag', async ({ page }) => {
  const json = (body: unknown) => ({ contentType: 'application/json', body: JSON.stringify(body) })
  let sent: Record<string, unknown> = {}
  await page.route('**/api/projects/*/agents/auto/ask', (r) => { sent = r.request().postDataJSON() as Record<string, unknown>; return r.fulfill({ ...json({ run_id: 'r1', version: 1, agent: 'frontend' }), status: 202 }) })
  await page.route('**/api/agent-runs/r1/events', (r) => r.fulfill({ contentType: 'text/event-stream', body: 'id: 1\nevent: done\ndata: {}\n\n' }))
  await page.route('**/api/agent-runs/r1', (r) => r.fulfill(json({
    id: 'r1', job_id: 'j1', agent: 'frontend', question: 'Show me the vendor form', version: 1, status: 'done', tokens_in: 1, tokens_out: 1, created_at: NOW, finished_at: NOW,
    answer: { answer_markdown: 'Here is the form.', citations: [], assumptions: [] },
  })))
  await page.route('**/api/projects/*/artifacts*', (r) => r.fulfill(json([])))
  await openProject(page)
  await page.keyboard.press('Control+k')
  await page.getByLabel('Search').fill('Show me the vendor form')
  await page.getByRole('option', { name: /Ask: Show me the vendor form/ }).click()
  const panel = page.getByRole('region', { name: 'Answer' })
  await expect(panel.getByText('Here is the form.')).toBeVisible()
  await expect(panel.getByText(/You \(Frontend\)/)).toBeVisible()
  expect(sent.question).toBe('Show me the vendor form')
  await panel.getByRole('button', { name: 'Close answer' }).click()
  await expect(panel).toHaveCount(0)
  await page.keyboard.press('Control+k') // the question is offered again
  await expect(page.getByRole('option', { name: /Show me the vendor form/ })).toBeVisible()
})

test('Skills tab lists the shipped skills, each with the agents that use it', async ({ page }) => {
  await openProject(page)
  await page.getByRole('tab', { name: /Skills/ }).click()
  const items = page.getByRole('list', { name: 'Skills' }).getByRole('listitem')
  await expect(items.first()).toBeVisible() // the Skills section loads on demand
  await expect(items.first()).toContainText('for ')
})

test('Export SVG downloads a parseable SVG with the diagram in it', async ({ page }) => {
  const json = (body: unknown) => ({ contentType: 'application/json', body: JSON.stringify(body) })
  const info = { id: 'a1', agent: 'backend', kind: 'er_diagram', name: 'er', version: 1, created_at: NOW }
  await page.route('**/api/projects/*/artifacts*', (r) => r.fulfill(json([info])))
  await page.route('**/api/artifacts/a1', (r) => r.fulfill(json({ ...info, content: { source: 'erDiagram\n  Vendor {\n    string name\n  }\n  Vendor ||--o{ Item : supplies' } })))
  await openProject(page)
  await page.getByRole('tab', { name: /Artifacts/ }).click()
  await page.getByRole('button', { name: /er/i }).first().click()
  const [dl] = await Promise.all([page.waitForEvent('download'), page.getByRole('button', { name: 'Export SVG' }).click()])
  const text = await (await import('node:fs/promises')).readFile((await dl.path())!, 'utf8')
  const svg = await page.evaluate((s) => { const d = new DOMParser().parseFromString(s, 'image/svg+xml'); return { root: d.documentElement.nodeName, err: d.querySelector('parsererror') !== null, hasVendor: s.includes('Vendor') } }, text)
  expect(svg).toEqual({ root: 'svg', err: false, hasVendor: true })
})
