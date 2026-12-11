import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { vi } from 'vitest'
import { api } from '../api/client'
import type { Annotations, ProjectModel } from '../api/types'
import { DocumentPane } from './DocumentPane'

const text = 'A Vendor supplies items. Prices must not be visible to clerks.'
const model = {
  modules: [], relationships: [], permissions: [], screens: [],
  entities: [{ id: 'e1', name: 'Vendor', status: 'assumed', assumption_reason: 'inferred from the text', fields: [], evidence: [] }],
  roles: [{ id: 'r1', name: 'Clerk', status: 'stated' }],
} as unknown as ProjectModel
const ann: Annotations = {
  version: 1,
  documents: [{ document_id: 'd1', filename: 'po.md', chunks: [{ chunk_id: 'c1', ordinal: 0, spans: [{ evidence_id: 'ev1', start: 2, end: 8, subject_type: 'entity', subject_id: 'e1', status: 'assumed', approximate: false }] }] }],
  possible_gaps: [{ document_id: 'd1', chunk_id: 'c1', start: 25, end: 62 }],
}

function setup(onSelect = vi.fn(), item = '') {
  vi.spyOn(api, 'documents').mockResolvedValue([{ id: 'd1', project_id: 'p', filename: 'po.md', mime: 'text/markdown', size_bytes: 1, content_hash: 'h', status: 'parsed', created_at: '' }])
  vi.spyOn(api, 'content').mockResolvedValue({ document_id: 'd1', filename: 'po.md', chunks: [{ id: 'c1', ordinal: 0, heading_path: 'PO', page: null, text }] })
  vi.spyOn(api, 'annotations').mockResolvedValue(ann)
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <DocumentPane pid="p" version={0} model={model} item={item} docId="first" onDoc={() => {}} onSelect={onSelect} />
    </QueryClientProvider>,
  )
  return onSelect
}

describe('DocumentPane', () => {
  afterEach(() => vi.restoreAllMocks())

  it('underlines items as escaped text, selects on click and shows a card on hover', async () => {
    const onSelect = setup()
    const v = await screen.findByRole('button', { name: /entity Vendor, assumed/ })
    expect(v).toHaveTextContent('Vendor')
    expect(v).toHaveClass('ann', 'assumed') // assumed items get the dotted style
    await userEvent.hover(v)
    expect(screen.getByRole('tooltip')).toHaveTextContent('inferred from the text')
    await userEvent.click(v)
    expect(onSelect).toHaveBeenCalledWith('entity:Vendor')
  })

  it('n and p move through the highlights', async () => {
    const onSelect = setup()
    const region = await screen.findByRole('region', { name: 'Source document' })
    region.focus()
    await userEvent.keyboard('n')
    expect(onSelect).toHaveBeenCalledWith('entity:Vendor')
  })

  it('marks an uncovered sentence, and Dismiss tells the server', async () => {
    setup()
    const dismiss = vi.spyOn(api, 'dismissGap').mockResolvedValue(undefined)
    await userEvent.click(await screen.findByRole('button', { name: /Possible gap/ }))
    expect(screen.getByRole('dialog', { name: 'Possible gap' })).toHaveTextContent('Prices must not be visible')
    await userEvent.click(screen.getByRole('button', { name: 'Dismiss' }))
    expect(dismiss).toHaveBeenCalledWith('p', { chunk_id: 'c1', start: 25, end: 62 })
  })

  it('selected text can be added as a role, with its offsets', async () => {
    setup()
    const add = vi.spyOn(api, 'addManual').mockResolvedValue({} as never)
    await screen.findByRole('button', { name: /entity Vendor/ }) // text has loaded
    const body = screen.getByRole('region', { name: 'Source document' })
    const seg = body.querySelectorAll('[data-start="25"]')[0]!.firstChild! // "Prices must not be visible to clerks."
    const r = document.createRange()
    r.setStart(seg, 0); r.setEnd(seg, 6) // "Prices"
    window.getSelection()!.removeAllRanges(); window.getSelection()!.addRange(r)
    fireEvent.mouseUp(body)
    await userEvent.click(await screen.findByRole('button', { name: 'Add as role' }))
    await userEvent.clear(screen.getByLabelText('Name'))
    await userEvent.type(screen.getByLabelText('Name'), 'Pricer')
    await userEvent.click(screen.getByRole('button', { name: 'Add' }))
    await waitFor(() => expect(add).toHaveBeenCalledWith('p', { action: 'add', subject_type: 'role', name: 'Pricer', selection: { chunk_id: 'c1', start: 25, end: 31 } }))
  })

  it('attach needs a selected item', async () => {
    setup(vi.fn(), 'entity:Vendor')
    const add = vi.spyOn(api, 'addManual').mockResolvedValue({} as never)
    await screen.findByRole('button', { name: /entity Vendor/ }) // text has loaded
    const body = screen.getByRole('region', { name: 'Source document' })
    const seg = body.querySelectorAll('[data-start="25"]')[0]!.firstChild!
    const r = document.createRange(); r.setStart(seg, 0); r.setEnd(seg, 6)
    window.getSelection()!.removeAllRanges(); window.getSelection()!.addRange(r)
    fireEvent.mouseUp(body)
    await userEvent.click(await screen.findByRole('button', { name: 'Attach as evidence to Vendor' }))
    await userEvent.click(screen.getByRole('button', { name: 'Attach' }))
    await waitFor(() => expect(add).toHaveBeenCalledWith('p', { action: 'attach', subject_type: 'entity', name: 'Vendor', selection: { chunk_id: 'c1', start: 25, end: 31 } }))
  })
})
