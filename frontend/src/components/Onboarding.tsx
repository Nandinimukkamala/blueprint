import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { api, uploadDocument } from '../api/client'
import { keys } from '../hooks/queries'
import { ErrorBox } from './States'
import sampleText from '../sample/purchase-order-module.md?raw'

const STEPS = [
  ['Upload documents', 'Add requirements, BRDs or module descriptions (PDF, DOCX, PPTX, Markdown or text).'],
  ['Analyze', 'Blueprint reads them and builds a model of entities, screens and roles, each linked to a quote.'],
  ['Explore and ask', 'Browse the model, or ask the agents and see screens, diagrams and tables as answers.'],
]

/** Shown in an empty project: the three steps, plus one button that runs the whole thing on a sample document. */
export function Onboarding({ pid, onStarted }: { pid: string; onStarted: (jobId: string) => void }) {
  const qc = useQueryClient()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<unknown>(null)
  const run = async () => {
    setBusy(true); setError(null)
    try {
      const file = new File([sampleText], 'purchase-order-module.md', { type: 'text/markdown' })
      await uploadDocument(pid, file, () => {})
      void qc.invalidateQueries({ queryKey: keys.documents(pid) })
      const job = await api.startAnalysis(pid)
      onStarted(job.job_id)
    } catch (e) { setError(e) } finally { setBusy(false) }
  }
  return (
    <section className="card" aria-label="Getting started">
      <h2>Start with three steps</h2>
      <ol>{STEPS.map(([t, d]) => <li key={t}><strong>{t}.</strong> <span className="muted">{d}</span></li>)}</ol>
      <p>No document at hand?</p>
      <button className="primary" onClick={() => void run()} disabled={busy}>{busy ? 'Starting…' : 'Try with the sample purchase order document'}</button>
      {error != null && <ErrorBox error={error} onRetry={() => void run()} />}
    </section>
  )
}
