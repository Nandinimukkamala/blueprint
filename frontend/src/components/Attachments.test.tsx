import '@testing-library/jest-dom/vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { vi } from 'vitest'
import { Attachments } from './Attachments'

const content: Record<string, { kind: string; name: string; content: unknown }> = {
  ui: { kind: 'ui_spec', name: 'PurchaseOrderForm', content: { generated_by: 'ai', spec: { screen: 'PurchaseOrderForm', title: 'Purchase order', layout: [{ type: 'mystery' }] } } },
  er: { kind: 'er_diagram', name: '', content: { source: 'erDiagram' } },
  tb: { kind: 'security_findings', name: '', content: { findings: [{ rule: 'R1', severity: 'high', message: 'm' }] } },
}
vi.mock('../hooks/queries', () => ({ useArtifact: (id: string) => ({ data: content[id], isLoading: false, error: null }) }))
vi.mock('./Mermaid', () => ({ Mermaid: ({ source }: { source: string }) => <div data-testid="diagram">{source}</div> }))
vi.mock('./Grid', () => ({ Grid: ({ rows, label }: { rows: unknown[]; label: string }) => <div role="region" aria-label={label}>{rows.length} rows</div> }))

describe('answer attachments', () => {
  it('draws a UI spec with caption, and an unknown block as a placeholder', () => {
    render(<Attachments items={[{ kind: 'ui_spec', ref: 'ui' }]} onOpen={() => {}} />)
    expect(screen.getByRole('heading', { level: 2, name: 'Purchase order' })).toBeInTheDocument()
    expect(screen.getByText(/Unsupported block type/)).toBeInTheDocument()
    expect(screen.getByText(/PurchaseOrderForm · layout made by AI/)).toBeInTheDocument()
  })
  it('draws a diagram, a table and a stat', () => {
    render(<Attachments items={[{ kind: 'diagram', ref: 'er' }, { kind: 'table', ref: 'tb' }, { kind: 'stat', ref: 'entities', label: 'entities', value: 12 }]} onOpen={() => {}} />)
    expect(screen.getByTestId('diagram')).toHaveTextContent('erDiagram')
    expect(screen.getByRole('region', { name: 'security findings' })).toHaveTextContent('1 rows')
    expect(screen.getByLabelText('12 entities')).toBeInTheDocument()
  })
  it('Open full size passes the artifact id', async () => {
    const open = vi.fn()
    render(<Attachments items={[{ kind: 'diagram', ref: 'er' }]} onOpen={open} />)
    await userEvent.click(screen.getByRole('button', { name: 'Open full size' }))
    expect(open).toHaveBeenCalledWith('er')
    expect(screen.getByRole('button', { name: 'Copy' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Download' })).toBeInTheDocument()
  })
})
