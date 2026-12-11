import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { vi } from 'vitest'
import { api } from '../api/client'
import { ReviewTab } from './ReviewTab'
import type { ProjectModel, Review } from '../api/types'

const model = {
  modules: [], roles: [], screens: [], permissions: [],
  entities: [
    { id: 'e1', name: 'Invoice', status: 'assumed', assumption_reason: 'guess', evidence: [], fields: [{ id: 'f1', name: 'amount', type: 'string', status: 'assumed', assumption_reason: 'x', required: false, enum_values: null }] },
    { id: 'e2', name: 'Vendor', status: 'stated', evidence: [], fields: [] },
  ],
  relationships: [{ id: 'r1', from: 'Invoice', to: 'Vendor', cardinality: 'one_to_many', label: '', status: 'assumed', assumption_reason: 'y' }],
} as unknown as ProjectModel

const item = (kind: 'assumed' | 'gap', subject_type: string, name: string, editable: Review['items'][number]['editable']) =>
  ({ key: `${kind}:${subject_type}:${name}`, kind, subject_type, name, label: `${subject_type} ${name}`, reason: 'guess', module: 'Billing', editable, new: false })
const review: Review = {
  version: 1, baseline: null, sentences: [{ document_id: 'd', chunk_id: 'c', start: 1, end: 9, text: 'Totals must be logged.' }],
  overall: { module: '', total: 4, reviewed: 1 }, modules: [{ module: 'Billing', total: 4, reviewed: 1 }],
  items: [item('assumed', 'entity', 'Invoice', 'text'), item('assumed', 'field', 'Invoice.amount', 'field_type'), item('gap', 'entity', 'no_fields:entity:Invoice', '')],
}
const wrap = (ui: React.ReactNode) => render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>{ui}</QueryClientProvider>)
const stubs = () => {
  vi.spyOn(api, 'model').mockResolvedValue(model)
  vi.spyOn(api, 'gaps').mockResolvedValue({ gaps: [], modules: [] })
  vi.spyOn(api, 'baseline').mockResolvedValue(null)
  vi.spyOn(api, 'analyses').mockResolvedValue([])
  vi.spyOn(api, 'review').mockResolvedValue(review)
}

describe('Review', () => {
  it('shows N of M, Accept sends the decision, Edit of a field sends its new type, Undo reverts', async () => {
    stubs()
    const set = vi.spyOn(api, 'setOverride').mockImplementation(async (_p, o) => o)
    const undo = vi.spyOn(api, 'undoOverride').mockResolvedValue({} as never)
    wrap(<ReviewTab pid="p" version={0} />)
    expect(await screen.findByText('1 of 4 reviewed')).toBeInTheDocument()
    await userEvent.click(screen.getAllByRole('button', { name: 'Accept' })[0]!)
    await waitFor(() => expect(set).toHaveBeenCalledWith('p', { subject_type: 'entity', name: 'Invoice', action: 'confirm', new_value: '' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Undo' }))
    await waitFor(() => expect(undo).toHaveBeenCalledWith('p'))
    await userEvent.click(screen.getAllByRole('button', { name: 'Edit' })[1]!)
    await userEvent.selectOptions(screen.getByLabelText('New value'), 'decimal')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(set).toHaveBeenCalledWith('p', { subject_type: 'field', name: 'Invoice.amount', action: 'edit', new_value: 'decimal' }))
  })
  it('keys: J moves to the next item and R rejects it; a gap is decided through the gap endpoint', async () => {
    stubs()
    const set = vi.spyOn(api, 'setOverride').mockImplementation(async (_p, o) => o)
    const gap = vi.spyOn(api, 'setGapDecision').mockResolvedValue(undefined)
    wrap(<ReviewTab pid="p" version={0} />)
    await screen.findByText('1 of 4 reviewed')
    await userEvent.keyboard('jr')
    await waitFor(() => expect(set).toHaveBeenCalledWith('p', { subject_type: 'field', name: 'Invoice.amount', action: 'reject', new_value: '' }))
    await userEvent.keyboard('ja')
    await waitFor(() => expect(gap).toHaveBeenCalledWith('p', 'no_fields:entity:Invoice', 'accept'))
  })
  it('an uncovered sentence can be dismissed and approving a baseline sends the shown version', async () => {
    stubs()
    vi.spyOn(api, 'analyses').mockResolvedValue([{ version: 2, status: 'done' }] as never)
    const dismiss = vi.spyOn(api, 'dismissGap').mockResolvedValue(undefined)
    const approve = vi.spyOn(api, 'approveBaseline').mockResolvedValue({ version: 2, approved_by: 'a', approved_at: '2026-01-01T00:00:00Z', note: 'ok' })
    wrap(<ReviewTab pid="p" version={0} />)
    await userEvent.click(await screen.findByRole('button', { name: 'Dismiss' }))
    await waitFor(() => expect(dismiss).toHaveBeenCalledWith('p', { chunk_id: 'c', start: 1, end: 9 }))
    await userEvent.type(screen.getByLabelText('Note'), 'ok')
    await userEvent.click(screen.getByRole('button', { name: 'Approve Analysis 2 as baseline' }))
    await waitFor(() => expect(approve).toHaveBeenCalledWith('p', 2, 'ok'))
  })
  it('History lists changes (undone ones marked) and Undo calls the server', async () => {
    stubs()
    const h = { subject_type: 'entity', prev_action: null, prev_value: '', created_at: '2026-01-01T00:00:00Z' } as const
    vi.spyOn(api, 'overrideHistory').mockResolvedValue([
      { ...h, id: 2, name: 'Invoice', action: 'edit', new_value: 'x', undone: false },
      { ...h, id: 1, name: 'Vendor', action: 'reject', new_value: '', undone: true },
    ])
    const undo = vi.spyOn(api, 'undoOverride').mockResolvedValue({ ...h, id: 2, name: 'Invoice', action: 'edit', new_value: 'x', undone: true })
    wrap(<ReviewTab pid="p" version={0} />)
    await userEvent.click(await screen.findByRole('button', { name: 'Decision history' }))
    const items = await screen.findAllByRole('listitem')
    expect(items[0]).toHaveTextContent('Invoice: edited to “x”')
    expect(items[1]).toHaveTextContent('undone')
    await userEvent.click(screen.getByRole('button', { name: 'Undo last decision' }))
    await waitFor(() => expect(undo).toHaveBeenCalledWith('p'))
  })
})
