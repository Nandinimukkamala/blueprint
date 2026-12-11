import { render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { vi } from 'vitest'
import { api } from '../api/client'
import * as stream from '../hooks/useEventStream'
import { TurnView } from './AgentsTab'

describe('Ask answer', () => {
  it('shows the answer first and the tool trace collapsed under it', async () => {
    const ev = (id: number, type: string, data: unknown) => ({ id, type, data })
    vi.spyOn(stream, 'useEventStream').mockReturnValue({
      events: [ev(1, 'tool_call', { name: 'search_docs', args: '{ "query": "password" }' }), ev(2, 'tool_result', { name: 'search_docs', summary: '0 document passages (possible documentation gap)' }), ev(3, 'done', {})],
      finished: true, reconnecting: false, error: null,
    } as never)
    vi.spyOn(api, 'agentRun').mockResolvedValue({ id: 'r', status: 'done', version: 1, skills_loaded: [], answer: { answer_markdown: 'Passwords are not documented.', citations: [], attachments: [], assumptions: [] } } as never)
    vi.spyOn(api, 'model').mockResolvedValue({ entities: [], roles: [], screens: [], modules: [], relationships: [], permissions: [] } as never)
    render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><TurnView pid="p" turn={{ runId: 'r', agent: 'security', question: 'Risks?' }} onPreview={() => {}} onAsk={() => {}} /></QueryClientProvider>)
    const answer = await screen.findByText('Passwords are not documented.')
    const summary = screen.getByText(/How this was answered \(1 tool call\)/)
    expect(summary.closest('details')).not.toHaveAttribute('open')
    expect(answer.compareDocumentPosition(summary) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy() // trace comes after the answer
    expect(screen.getByText(/possible documentation gap/)).toBeInTheDocument()
    expect(screen.queryByLabelText('Tool activity')).toBeNull()
  })
})
