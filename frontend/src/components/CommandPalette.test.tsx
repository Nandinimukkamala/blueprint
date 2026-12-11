import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { vi } from 'vitest'
import { CommandPalette } from './CommandPalette'

describe('command palette', () => {
  it('opens with Ctrl+K, filters, runs on Enter and closes on Escape', async () => {
    const a = vi.fn(); const b = vi.fn()
    render(<CommandPalette commands={[{ label: 'Go to Explore', hint: 'section', run: a }, { label: 'Vendor', hint: 'entity', run: b }]} />)
    expect(screen.queryByRole('dialog')).toBeNull()
    await userEvent.keyboard('{Control>}k{/Control}')
    await userEvent.type(screen.getByLabelText('Search'), 'vend{Enter}')
    expect(b).toHaveBeenCalledOnce(); expect(a).not.toHaveBeenCalled()
    expect(screen.queryByRole('dialog')).toBeNull()
    await userEvent.keyboard('{Control>}k{/Control}{Escape}')
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('offers typed text as a question and lists recent questions when empty', async () => {
    const ask = vi.fn()
    render(<CommandPalette commands={[{ label: 'Vendor', hint: 'entity', run: vi.fn() }]} onAsk={ask} recent={['old one']} />)
    await userEvent.keyboard('{Control>}k{/Control}')
    expect(screen.getByText('old one')).toBeInTheDocument()
    await userEvent.type(screen.getByLabelText('Search'), 'how many{Enter}')
    expect(ask).toHaveBeenCalledWith('how many')
  })
})
