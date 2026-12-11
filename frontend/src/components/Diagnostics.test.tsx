import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import type { Summary } from '../api/types'
import { Diagnostics } from './Diagnostics'

const base: Summary = { counts: {}, assumed: {}, warnings: ['one batch skipped'], batches: 2, failed_batches: 0, tokens: { input: 10, output: 5, llm_calls: 3, cache_hits: 1, retries: 2, rate_limited: 1 } }

describe('Diagnostics', () => {
  it('shows stage rows, calls and warnings from the trace', () => {
    const s: Summary = { ...base, trace: { id: 'abcdef0123456789abcdef0123456789', spans: [
      { id: 1, parent: 0, name: 'analysis', start_ms: 0, ms: 2500 },
      { id: 2, parent: 1, name: 'map', start_ms: 10, ms: 2000, attrs: { stage: true } },
      { id: 3, parent: 2, name: 'batch', start_ms: 10, ms: 1500, attrs: { index: 1 } },
      { id: 4, parent: 3, name: 'llm.call', start_ms: 11, ms: 1400, attrs: { model: 'fake', cache_hit: false } },
    ] } }
    render(<Diagnostics s={s} />)
    expect(screen.getByRole('table', { name: 'Stage timeline' })).toHaveTextContent('map')
    expect(screen.getByText(/2\.0 s/)).toBeInTheDocument()
    expect(screen.getByText(/1 model calls/)).toBeInTheDocument()
    expect(screen.getByText(/1 rate limited/)).toBeInTheDocument()
    expect(screen.getByText('one batch skipped')).toBeInTheDocument()
  })
  it('explains old analyses without a trace', () => {
    render(<Diagnostics s={base} />)
    expect(screen.getByText(/predates timing data/)).toBeInTheDocument()
  })
})
