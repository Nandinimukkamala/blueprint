import AxeBuilder from '@axe-core/playwright'
import { expect, test } from '@playwright/test'

// The clickable prototype is served from a fixture shaped like the backend's answer for the PO sample.
const NOW = '2026-01-01T00:00:00Z'
const json = (body: unknown) => ({ contentType: 'application/json', body: JSON.stringify(body) })
const quote = { id: 'ev1', chunk_id: 'c1', quote: 'Approver: approves or rejects purchase orders within the approval limit' }
const verdicts = (ok: string[]) => Object.fromEntries(['Requester', 'Approver', 'Storekeeper'].map((r) => [r, ok.includes(r) ? { allowed: true } : { allowed: false, reason: `${r} cannot do this; only ${ok.join(' and ')} can.`, evidence: quote }]))
const proto = {
  note: 'Derived from the document, not real behavior',
  machines: [{ entity: 'PurchaseOrder', field: 'status', states: ['Draft', 'Pending Approval', 'Approved'], transitions: [
    { entity: 'PurchaseOrder', field: 'status', from: 'Draft', to: 'Pending Approval', action: 'Submit', role: 'Requester', status: 'stated', assumption_reason: '', evidence: [] },
    { entity: 'PurchaseOrder', field: 'status', from: 'Pending Approval', to: 'Approved', action: 'Approve', role: 'Approver', status: 'assumed', assumption_reason: 'x', evidence: [] }] }],
  links: [{ screen: 'PurchaseOrderForm', action: 'Approve', target: 'ApprovalQueue', basis: 'name' }],
  samples: { PurchaseOrder: { poNumber: '91', status: 'Draft', totalAmount: '79.11' } },
  hidden: { PurchaseOrder: { Storekeeper: ['totalAmount'] } },
  scenarios: [{ name: 'PurchaseOrder - Requester: Create, Submit; then Approver: Approve', entity: 'PurchaseOrder', steps: [
    { action: 'Create', entity: 'PurchaseOrder', screen: 'PurchaseOrderForm', from: '', to: 'Draft', role: 'Requester', assumed: false, roles: verdicts(['Requester']) },
    { action: 'Submit', entity: 'PurchaseOrder', screen: 'PurchaseOrderForm', from: 'Draft', to: 'Pending Approval', role: 'Requester', assumed: false, roles: verdicts(['Requester']) },
    { action: 'Approve', entity: 'PurchaseOrder', screen: 'PurchaseOrderForm', from: 'Pending Approval', to: 'Approved', role: 'Approver', assumed: false, roles: verdicts(['Approver']) }] }],
  markdown: '# Test cases\n',
}

test('the scenario plays end to end; as Storekeeper the price stays hidden and Approve is blocked with a quote', async ({ page }) => {
  await page.addInitScript(() => sessionStorage.setItem('blueprint.token', 'fake-token'))
  await page.route('**/api/**', (r) => r.fulfill({ status: 404, ...json({ code: 'NOT_FOUND', message: 'no' }) }))
  await page.route('**/api/projects/p1', (r) => r.fulfill(json({ id: 'p1', name: 'Proto', description: '', created_at: NOW })))
  await page.route('**/api/projects/p1/analyses*', (r) => r.fulfill(json({ items: [{ version: 1, status: 'done', summary: null, created_at: NOW }], next_cursor: null })))
  await page.route('**/api/projects/p1/documents*', (r) => r.fulfill(json({ items: [], next_cursor: null })))
  await page.route('**/api/projects/p1/baseline', (r) => r.fulfill(json({ baseline: null })))
  await page.route('**/api/projects/p1/model*', (r) => r.fulfill(json({ modules: [], roles: [], screens: [], permissions: [], field_restrictions: [], relationships: [], entities: [] })))
  await page.route('**/api/projects/p1/prototype*', (r) => r.fulfill(json(proto)))

  await page.goto('/projects/p1?tab=Prototype')
  await expect(page.getByRole('note')).toHaveText('Derived from the document, not real behavior')
  await page.getByRole('button', { name: 'Create', exact: true }).click()
  await expect(page.getByText('State: Draft')).toBeVisible()
  await page.getByRole('button', { name: 'Submit', exact: true }).click()
  await expect(page.getByText('State: Pending Approval')).toBeVisible()
  await expect(page.getByText('Leads to screen ApprovalQueue (matched by name)')).toBeVisible()
  await page.getByRole('button', { name: 'Approve', exact: true }).click()
  await expect(page.getByRole('status')).toContainText('finished in state “Approved”')

  // as Storekeeper: restart, create is blocked too; the record hides the price once a record exists
  await page.getByRole('button', { name: 'Restart' }).click()
  await page.getByLabel('Play as').selectOption('Requester')
  await page.getByRole('button', { name: 'Create', exact: true }).click()
  await page.getByRole('button', { name: 'Submit', exact: true }).click()
  await expect(page.getByLabel('Record')).toContainText('totalAmount') // the Requester sees the price
  await page.getByLabel('Play as').selectOption('Storekeeper')
  await expect(page.getByLabel('Record')).not.toContainText('totalAmount')
  await expect(page.getByText('Hidden from Storekeeper: totalAmount')).toBeVisible()
  await page.getByRole('button', { name: 'Approve', exact: true }).click()
  await expect(page.getByRole('alert')).toContainText('Storekeeper cannot do this')
  await expect(page.getByRole('alert').getByRole('button', { name: /approves or rejects purchase orders/ })).toBeVisible()
  await expect(page.getByText('State: Pending Approval')).toBeVisible()

  const { violations } = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa']).analyze()
  expect(violations.filter((v) => v.impact === 'serious' || v.impact === 'critical').map((v) => `${v.id}: ${v.nodes[0]?.html.slice(0, 120)}`)).toEqual([])
})
