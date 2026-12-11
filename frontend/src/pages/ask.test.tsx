import '@testing-library/jest-dom/vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { vi } from 'vitest'
import { followUps, loadHistory, ROLES, saveHistory, toolLabel } from './askHelpers'
import { stageLabel } from './AnalysisTab'
import { Onboarding } from '../components/Onboarding'

const upload = vi.fn().mockResolvedValue({})
const start = vi.fn().mockResolvedValue({ job_id: 'job-1', version: 1 })
vi.mock('../api/client', () => ({ uploadDocument: (...a: unknown[]) => upload(...a), api: { startAnalysis: (...a: unknown[]) => start(...a) } }))

describe('ask helpers', () => {
  it('has four roles with example chips', () => {
    expect(Object.keys(ROLES)).toHaveLength(4)
    for (const r of Object.values(ROLES)) expect(r.examples.length).toBeGreaterThan(1)
  })
  it('suggests follow-ups by attachment and never repeats the question', () => {
    const f = followUps('frontend', 'Show me the PO form', { attachments: [{ kind: 'ui_spec', ref: 'x' }] })
    expect(f[0]).toBe('Which roles can use this screen?')
    expect(f).toHaveLength(3)
    expect(followUps('frontend', 'show me the po form', { attachments: [] })).not.toContain('Show me the PO form')
  })
  it('names tools in plain words', () => {
    expect(toolLabel('count_items')).toBe('Counting in the database')
    expect(toolLabel('something_new')).toBe('Working')
    expect(stageLabel('map')).toBe('Reading your documents')
  })
  it('keeps history per project and survives bad data', () => {
    saveHistory('p1', [{ runId: 'r1', agent: 'backend', question: 'q' }])
    expect(loadHistory('p1')).toHaveLength(1)
    expect(loadHistory('p2')).toEqual([])
    localStorage.setItem('blueprint.ask.p3', '{oops')
    expect(loadHistory('p3')).toEqual([])
  })
})

describe('sample document button', () => {
  it('uploads the sample and starts the analysis in one click', async () => {
    const started = vi.fn()
    render(<QueryClientProvider client={new QueryClient()}><Onboarding pid="p1" onStarted={started} /></QueryClientProvider>)
    expect(screen.getAllByRole('listitem')).toHaveLength(3)
    await userEvent.click(screen.getByRole('button', { name: /sample purchase order/ }))
    await waitFor(() => expect(started).toHaveBeenCalledWith('job-1'))
    const file = upload.mock.calls[0]![1] as File
    expect(file.name).toBe('purchase-order-module.md')
    expect(file.size).toBeGreaterThan(500)
  })
})
