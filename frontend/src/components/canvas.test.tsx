import { MemoryRouter } from 'react-router-dom'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { vi } from 'vitest'
import { api } from '../api/client'
import { layoutModel, neighbours } from './graphLayout'
import { Inspector, ddlFor, lensesFor } from './Inspector'
import type { ProjectModel } from '../api/types'

const ent = (name: string, module: string | null, status = 'stated') => ({ id: name, name, description: `${name} desc`, aliases: [], module, status, assumption_reason: null, fields: [], evidence: [] })
const rel = (from: string, to: string) => ({ id: `${from}>${to}`, from, to, cardinality: 'one_to_many', label: '', status: 'stated', assumption_reason: null, evidence: [] })

describe('canvas layout', () => {
  const m = {
    modules: [], roles: [], permissions: [], field_restrictions: [],
    entities: [ent('Vendor', 'Buying'), ent('PO', 'Buying', 'assumed'), ent('Item', 'Stock')],
    relationships: [rel('Vendor', 'PO'), rel('PO', 'Item')],
    screens: [{ id: 's', name: 'POForm', kind: 'form', module: 'Buying', entity: 'PO', status: 'stated', fields: [], evidence: [] }],
  } as unknown as ProjectModel

  it('groups entities by module and keeps every edge', () => {
    const l = layoutModel(m, 'entities', { module: '', status: 'all' })
    expect(l.nodes.filter((n) => n.type === 'group').map((n) => n.id).sort()).toEqual(['module:Buying', 'module:Stock'])
    expect(l.nodes.find((n) => n.id === 'PO')?.parentId).toBe('module:Buying')
    expect(l.edges).toHaveLength(2)
  })
  it('filters by module and status and drops edges to hidden entities', () => {
    expect(layoutModel(m, 'entities', { module: 'Buying', status: 'all' }).edges).toHaveLength(1)
    const assumed = layoutModel(m, 'entities', { module: '', status: 'assumed' })
    expect(assumed.nodes.filter((n) => n.type !== 'group').map((n) => n.id)).toEqual(['PO'])
    expect(assumed.edges).toHaveLength(0)
  })
  it('screens mode shows screens linked to their entity', () => {
    const l = layoutModel(m, 'screens', { module: '', status: 'all' })
    expect(l.nodes.some((n) => n.type === 'screen')).toBe(true)
    expect(l.edges).toEqual([expect.objectContaining({ source: 'screen:POForm', target: 'PO' })])
  })
  it('hover keeps only direct neighbours lit', () => {
    const l = layoutModel(m, 'entities', { module: '', status: 'all' })
    expect([...neighbours('PO', l.edges)].sort()).toEqual(['Item', 'PO', 'Vendor'])
    expect([...neighbours('Vendor', l.edges)].sort()).toEqual(['PO', 'Vendor'])
  })
  it('lays out a large model (400 entities, 600 relationships, 20 modules) (measured 0.7-1.0 s alone, about 2 s under load; the limit only catches a blow-up)', () => {
    const entities = Array.from({ length: 400 }, (_, i) => ent(`E${i}`, `M${i % 20}`))
    const relationships = Array.from({ length: 600 }, (_, i) => rel(`E${i % 400}`, `E${(i * 7 + 1) % 400}`)).filter((r) => r.from !== r.to)
    const t = performance.now()
    const l = layoutModel({ ...m, entities, relationships, screens: [] } as unknown as ProjectModel, 'entities', { module: '', status: 'all' })
    const ms = performance.now() - t
    console.log(`layout of 400 entities: ${ms.toFixed(0)} ms`)
    expect(l.nodes.length).toBe(420)
    expect(ms).toBeLessThan(5000)
  })
})

describe('inspector lenses', () => {
  it('knows which lenses an item type has', () => {
    expect(lensesFor('entity')).toEqual(['data', 'screen', 'access', 'risks', 'evidence'])
    expect(lensesFor('field')).toEqual(['evidence'])
  })
  it('cuts one entity out of the generated schema', () => {
    const sql = 'create table "vendors" (\n  "id" uuid\n);\n\ncreate table "purchase_orders" (\n  "id" uuid\n);\n\nalter table "purchase_orders" add foreign key ("vendor_id") references "vendors" ("id");'
    expect(ddlFor(sql, 'Vendor')).toContain('"vendors"')
    expect(ddlFor(sql, 'Vendor')).not.toContain('create table "purchase_orders"')
    expect(ddlFor(sql, 'PurchaseOrder')).toContain('alter table')
    expect(ddlFor(sql, 'Nothing')).toBe('')
  })

  const model = {
    modules: [], relationships: [], screens: [],
    entities: [ent('PO', null)],
    roles: [{ id: 'r1', name: 'Storekeeper' }, { id: 'r2', name: 'Buyer' }],
    permissions: [{ id: 'p1', role: 'Buyer', subject_type: 'entity', subject: 'PO', action: 'approve' }, { id: 'p2', role: 'Storekeeper', subject_type: 'entity', subject: 'PO', action: 'view' }],
    field_restrictions: [{ id: 'f1', role: 'Storekeeper', entity: 'PO', field: 'unitPrice', restriction: 'hidden', status: 'stated', assumption_reason: null, evidence: [] }],
  } as unknown as ProjectModel
  function renderAt(url: string) {
    vi.spyOn(api, 'artifacts').mockResolvedValue([{ id: 'sec', agent: 'security', kind: 'security_findings', name: '', version: 1, created_at: '' }])
    vi.spyOn(api, 'artifact').mockResolvedValue({ id: 'sec', agent: 'security', kind: 'security_findings', name: '', version: 1, created_at: '', content: { findings: [{ rule: 'S1', severity: 'high', subject: 'PO', message: 'No audit trail.', recommendation: 'Log changes.' }, { rule: 'S2', severity: 'low', subject: 'Other', message: 'x', recommendation: 'y' }] } })
    vi.spyOn(api, 'gaps').mockResolvedValue({ gaps: [], modules: [] })
    return render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><MemoryRouter initialEntries={[url]}><Inspector pid="p" version={0} model={model} onSelect={() => {}} /></MemoryRouter></QueryClientProvider>)
  }
  it('Access lens with a role from the URL lists what is hidden for that role', async () => {
    renderAt('/?item=entity%3APO&lens=access&role=Storekeeper')
    expect(await screen.findByText('Hidden for Storekeeper:')).toBeInTheDocument()
    expect(screen.getByText('field PO.unitPrice')).toBeInTheDocument()
    expect(screen.getByText('action approve')).toBeInTheDocument()
  })
  it('Risks lens shows only the findings for the selected item, and the lens switch is a radio group', async () => {
    renderAt('/?item=entity%3APO&lens=risks')
    expect(await screen.findByText('No audit trail.')).toBeInTheDocument()
    expect(screen.queryByText('x')).toBeNull()
    await userEvent.click(screen.getByRole('radio', { name: 'Access' }))
    expect(await screen.findByRole('heading', { name: 'Permissions' })).toBeInTheDocument()
  })
})
