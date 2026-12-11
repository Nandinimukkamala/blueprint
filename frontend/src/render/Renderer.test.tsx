import { render, screen } from '@testing-library/react'
import { UISpecView } from './Renderer'

// Shared with the backend tests: frontend/fixtures/uispec
const valid = import.meta.glob('../../fixtures/uispec/valid/*.json', { eager: true, import: 'default' }) as Record<string, unknown>
const unknownBlock = Object.values(import.meta.glob('../../fixtures/uispec/invalid/unknown-block.json', { eager: true, import: 'default' }))[0]

describe('UI spec renderer', () => {
  it('has the valid fixtures', () => expect(Object.keys(valid).length).toBeGreaterThanOrEqual(2))

  it.each(Object.entries(valid))('draws %s without an unsupported placeholder', (_name, spec) => {
    render(<UISpecView spec={spec} />)
    expect(screen.getByRole('heading', { level: 2 })).toBeInTheDocument()
    expect(screen.queryByText(/Unsupported block type/)).toBeNull()
  })

  it('draws every block type', () => {
    const all = Object.values(valid).flatMap((s) => (s as { layout: { type: string }[] }).layout.map((b) => b.type))
    for (const t of ['section', 'lines_table', 'kpi_cards', 'chart', 'data_table', 'action_bar']) expect(all).toContain(t)
    render(<UISpecView spec={valid['../../fixtures/uispec/valid/purchase-order-form.json']} />)
    expect(screen.getByLabelText(/PO Number/)).toBeDisabled()
    expect(screen.getByText('Submit for approval (Requester)')).toBeInTheDocument()
    expect(screen.getByText('Items')).toBeInTheDocument()
  })

  it('marks fields that are not in the model as assumed', () => {
    render(<UISpecView spec={valid['../../fixtures/uispec/valid/purchase-order-form.json']} />)
    expect(screen.getByText('assumed')).toBeInTheDocument()
  })

  it('shows a visible placeholder for an unknown block type instead of crashing', () => {
    render(<UISpecView spec={unknownBlock} />)
    expect(screen.getByText(/Unsupported block type: “iframe”/)).toBeInTheDocument()
  })

  it('shows a message for a malformed spec', () => {
    render(<UISpecView spec={{ nope: true }} />)
    expect(screen.getByRole('alert')).toHaveTextContent('not valid')
  })

  it('renders hostile text as text, never as HTML', () => {
    const spec = { screen: 'X', title: '<img src=x onerror=alert(1)>', layout: [{ type: 'action_bar', actions: [{ label: '<b>bold</b>' }] }] }
    const { container } = render(<UISpecView spec={spec} />)
    expect(container.querySelector('img')).toBeNull()
    expect(container.querySelector('b')).toBeNull()
    expect(screen.getByText('<b>bold</b>')).toBeInTheDocument()
  })
})
