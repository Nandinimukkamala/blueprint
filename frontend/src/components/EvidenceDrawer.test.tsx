import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { EvidenceProvider, EvidenceView, splitAtQuote, useOpenEvidence } from './EvidenceDrawer'
import type { EvidenceDetail } from '../api/types'

const detail: EvidenceDetail = {
  id: 'e1', quote: 'must be approved', document: 'po.md', document_id: 'd1', chunk_id: 'c1',
  heading_path: 'Purchase orders > Approval', page: 3, chunk_text: 'Every order over 5000 must be approved by a manager. Légal too.',
  quote_start: 22, quote_end: 38,
}

describe('evidence highlighting', () => {
  it('splits the chunk around the quote', () => expect(splitAtQuote(detail)).toEqual(['Every order over 5000 ', 'must be approved', ' by a manager. Légal too.']))
  it('counts offsets in runes, not bytes', () => {
    expect(splitAtQuote({ chunk_text: 'é–é target', quote_start: 4, quote_end: 10 })?.[1]).toBe('target')
  })
  it('returns null when the quote is not located', () => {
    expect(splitAtQuote({ ...detail, quote_start: -1 })).toBeNull()
    expect(splitAtQuote({ ...detail, quote_end: 9999 })).toBeNull()
  })
  it('marks the quote and shows document, section and page', () => {
    const { container } = render(<EvidenceView d={detail} />)
    expect(container.querySelector('mark')?.textContent).toBe('must be approved')
    expect(screen.getByText('po.md')).toBeInTheDocument()
    expect(screen.getByText('Purchase orders > Approval')).toBeInTheDocument()
    expect(screen.getByText('3')).toBeInTheDocument()
  })
  it('falls back to the plain passage with a note', () => {
    const { container } = render(<EvidenceView d={{ ...detail, quote_start: -1, quote_end: -1 }} />)
    expect(container.querySelector('mark')).toBeNull()
    expect(screen.getByText(/not found in this passage/)).toBeInTheDocument()
  })
})

function Opener() {
  const open = useOpenEvidence()
  return <button onClick={() => open('e1')}>open</button>
}

describe('drawer focus', () => {
  it('moves focus in, closes on Escape and returns focus to the opener', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => new Response(JSON.stringify(detail), { status: 200, headers: { 'Content-Type': 'application/json' } })))
    const user = userEvent.setup()
    render(<QueryClientProvider client={new QueryClient()}><EvidenceProvider><Opener /></EvidenceProvider></QueryClientProvider>)
    const btn = screen.getByText('open')
    await user.click(btn)
    const dialog = await screen.findByRole('dialog', { name: 'Evidence' })
    expect(dialog).toHaveFocus()
    expect(await screen.findByText('po.md')).toBeInTheDocument()
    await user.keyboard('{Escape}')
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(btn).toHaveFocus()
    vi.unstubAllGlobals()
  })
})
