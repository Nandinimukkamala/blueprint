import { MemoryRouter } from 'react-router-dom'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { vi } from 'vitest'
import { api } from '../api/client'
import { oneHop } from '../components/EntityGraph'
import { filterEntities } from './ModelTab'
import { ScreensTab } from './ScreensTab'
import type { Entity, ProjectModel, Relationship } from '../api/types'

const ent = (name: string, description = '', aliases: string[] = []) => ({ id: name, name, description, aliases }) as Entity
const rel = (id: string, from: string, to: string) => ({ id, from, to, cardinality: '1:N' }) as Relationship

describe('Explore', () => {
  it('searches entities by name, alias and description', () => {
    const rows = [ent('Vendor', 'supplier of goods', ['Supplier']), ent('Item')]
    expect(filterEntities(rows, 'vend')).toHaveLength(1)
    expect(filterEntities(rows, 'supplier')).toHaveLength(1)
    expect(filterEntities(rows, 'zzz')).toHaveLength(0)
    expect(filterEntities(rows, '  ')).toHaveLength(2)
  })
  it('the graph holds only the entity and its direct neighbours', () => {
    const g = oneHop('PO', [rel('1', 'PO', 'Vendor'), rel('2', 'Line', 'PO'), rel('3', 'Vendor', 'Country')])
    expect(g.nodes.map((n) => n.id).sort()).toEqual(['Line', 'PO', 'Vendor'])
    expect(g.edges).toHaveLength(2)
  })
})

const model = {
  entities: [], relationships: [], modules: [],
  roles: [{ id: 'r1', name: 'Requester' }, { id: 'r2', name: 'Approver' }],
  screens: [{ id: 's1', name: 'POForm', kind: 'form', module: '', entity: 'PO', status: 'stated', fields: [], evidence: [] }],
  permissions: [
    { id: 'p1', role: 'Requester', subject: 'PO', subject_type: 'entity', action: 'create', subject_id: 'x', evidence: null },
    { id: 'p2', role: 'Approver', subject: 'PO', subject_type: 'entity', action: 'approve', subject_id: 'x', evidence: null },
  ],
} as unknown as ProjectModel
const spec = { screen: 'POForm', title: 'PO form', layout: [{ type: 'action_bar', actions: [{ label: 'Save Draft' }, { label: 'Approve' }] }, { type: 'hologram' }] }

describe('Screens', () => {
  it('switching role hides the buttons the model does not allow and lists them; unknown blocks get a placeholder', async () => {
    vi.spyOn(api, 'model').mockResolvedValue(model)
    vi.spyOn(api, 'artifacts').mockResolvedValue([{ id: 'a1', agent: 'frontend', kind: 'ui_spec', name: 'POForm', version: 1, created_at: '' }])
    vi.spyOn(api, 'artifact').mockResolvedValue({ id: 'a1', agent: 'frontend', kind: 'ui_spec', name: 'POForm', version: 1, created_at: '', content: { spec } })
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><MemoryRouter><ScreensTab pid="p" version={0} /></MemoryRouter></QueryClientProvider>)
    await userEvent.click(await screen.findByRole('button', { name: 'Open POForm' }))
    expect(await screen.findByRole('button', { name: 'Approve' })).toBeInTheDocument()
    expect(screen.getByText(/Unsupported block type: “hologram”/)).toBeInTheDocument()
    await userEvent.selectOptions(screen.getByLabelText('View as'), 'Approver')
    await waitFor(() => expect(screen.queryByRole('button', { name: 'Save Draft' })).toBeNull())
    expect(screen.getByRole('button', { name: 'Approve' })).toBeInTheDocument()
    expect(screen.getByText(/Hidden for Approver/)).toBeInTheDocument()
    expect(screen.getByText('button “Save Draft”')).toBeInTheDocument()
  })

  it('editing the JSON updates the preview, bad JSON keeps the last good one, reset restores it', async () => {
    vi.spyOn(api, 'model').mockResolvedValue(model)
    vi.spyOn(api, 'artifacts').mockResolvedValue([{ id: 'a1', agent: 'frontend', kind: 'ui_spec', name: 'POForm', version: 1, created_at: '' }])
    vi.spyOn(api, 'artifact').mockResolvedValue({ id: 'a1', agent: 'frontend', kind: 'ui_spec', name: 'POForm', version: 1, created_at: '', content: { spec } })
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><MemoryRouter><ScreensTab pid="p" version={0} /></MemoryRouter></QueryClientProvider>)
    await userEvent.click(await screen.findByRole('button', { name: 'Open POForm' }))
    await userEvent.click(await screen.findByRole('button', { name: 'JSON' }))
    const box = screen.getByLabelText(/Edit the layout/)
    await userEvent.clear(box)
    await userEvent.click(box)
    await userEvent.paste('{"title":"Edited title","layout":[]}')
    expect(await screen.findByRole('heading', { name: 'Edited title' })).toBeInTheDocument()
    await userEvent.type(box, '}')
    expect(await screen.findByText(/Not applied yet/)).toBeInTheDocument()
    expect(screen.getByRole('heading', { name: 'Edited title' })).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Reset to saved' }))
    expect(await screen.findByRole('heading', { name: 'PO form' })).toBeInTheDocument()
  })
})
