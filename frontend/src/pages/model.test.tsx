import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { buildMatrix, filterByStatus, StatusFilterBar, type StatusFilter } from './ModelTab'
import { citationEvidence } from './AgentsTab'
import { summarizeEvents } from './AnalysisTab'
import type { Permission, ProjectModel } from '../api/types'

const rows = [{ id: '1', status: 'stated' }, { id: '2', status: 'assumed' }, { id: '3', status: 'stated' }]

describe('model table filters', () => {
  it('filters by status', () => {
    expect(filterByStatus(rows, 'all')).toHaveLength(3)
    expect(filterByStatus(rows, 'stated').map((r) => r.id)).toEqual(['1', '3'])
    expect(filterByStatus(rows, 'assumed').map((r) => r.id)).toEqual(['2'])
    expect(filterByStatus(null, 'stated')).toEqual([])
  })
  it('the filter bar reports the chosen status', async () => {
    function Host() { const [f, setF] = useState<StatusFilter>('all'); return <><StatusFilterBar value={f} onChange={setF} /><output>{filterByStatus(rows, f).length}</output></> }
    render(<Host />)
    await userEvent.selectOptions(screen.getByLabelText('Show'), 'assumed')
    expect(screen.getByRole('status')).toHaveTextContent('1')
  })
  it('builds the permission matrix', () => {
    const p = (id: string, role: string, subject: string, action: string): Permission => ({ id, subject_id: id, evidence: null, role, subject_type: 'screen', subject, action })
    const m = buildMatrix([p('1', 'Approver', 'PO', 'approve'), p('2', 'Requester', 'PO', 'create'), p('3', 'Requester', 'PO', 'edit')])
    expect(m.roles).toEqual(['Approver', 'Requester'])
    expect(m.subjects).toEqual(['PO'])
    expect(m.cell('Requester', 'PO').map((x) => x.action)).toEqual(['create', 'edit'])
    expect(m.cell('Approver', 'Nope')).toEqual([])
  })
})

describe('citations and job events', () => {
  const model = {
    entities: [{ id: 'e1', name: 'Vendor', evidence: [{ id: 'ev1', chunk_id: 'c', quote: 'q' }], fields: [{ id: 'f1', name: 'email' }] }],
    screens: [{ id: 's1', name: 'PO Form', evidence: [{ id: 'ev2', chunk_id: 'c', quote: 'q' }] }], roles: [{ id: 'r1', name: 'Approver' }],
  } as unknown as ProjectModel
  it('maps citations to evidence ids', () => {
    expect(citationEvidence({ type: 'entity', id: 'e1' }, model)).toEqual({ label: 'Vendor', evidenceId: 'ev1' })
    expect(citationEvidence({ type: 'field', id: 'f1' }, model)).toEqual({ label: 'Vendor.email', evidenceId: 'ev1' })
    expect(citationEvidence({ type: 'screen', id: 's1' }, model).evidenceId).toBe('ev2')
    expect(citationEvidence({ type: 'role', id: 'r1' }, model)).toEqual({ label: 'Approver', evidenceId: null })
    expect(citationEvidence({ type: 'evidence', id: 'ev9' }, undefined).evidenceId).toBe('ev9')
    expect(citationEvidence({ type: 'entity', id: 'gone' }, model).evidenceId).toBeNull()
  })
  it('folds job events', () => {
    const v = summarizeEvents([
      { id: 1, type: 'progress', data: { stage: 'map', done: 2, total: 5 } }, { id: 2, type: 'warning', data: { msg: 'careful' } },
      { id: 3, type: 'error', data: { msg: 'boom', will_retry: true } }, { id: 4, type: 'done', data: {} },
    ])
    expect(v).toMatchObject({ stage: 'map', done: 2, total: 5, warnings: ['careful'], finished: true, ok: true, error: null })
    expect(summarizeEvents([{ id: 1, type: 'error', data: { msg: 'dead', will_retry: false } }])).toMatchObject({ finished: true, ok: false, error: 'dead' })
  })
  it('keeps the newest model_partial tally', () => {
    const v = summarizeEvents([
      { id: 1, type: 'model_partial', data: { counts: { entities: 2 }, entities: ['A', 'B'] } },
      { id: 2, type: 'model_partial', data: { counts: { entities: 3 }, entities: ['A', 'B', 'C'] } },
    ])
    expect(v.partial).toEqual({ counts: { entities: 3 }, entities: ['A', 'B', 'C'] })
  })
})
