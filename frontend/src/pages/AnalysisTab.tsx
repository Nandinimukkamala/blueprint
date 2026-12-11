import { useEffect, useRef, useState } from 'react'
import { Diagnostics } from '../components/Diagnostics'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import { useAnalyses, useUsage } from '../hooks/queries'
import { useEventStream, type StreamState } from '../hooks/useEventStream'
import { clearLive } from '../hooks/useLiveAnalysis'
import { Empty, ErrorBox, Loading, StatusBadge } from '../components/States'
import type { Analysis, JobEvent, Summary } from '../api/types'

export interface JobView { stage: string; done: number; total: number; warnings: string[]; error: string | null; finished: boolean; ok: boolean; partial: { counts: Record<string, number>; entities: string[] } | null }

/** Folds job events into what the progress panel shows. */
export function summarizeEvents(events: JobEvent[]): JobView {
  const v: JobView = { stage: '', done: 0, total: 0, warnings: [], error: null, finished: false, ok: false, partial: null }
  for (const e of events) {
    const d = (e.data ?? {}) as Record<string, unknown>
    if (e.type === 'progress') { v.stage = String(d.stage ?? ''); v.done = Number(d.done ?? d.ok ?? 0); v.total = Number(d.total ?? 0) }
    else if (e.type === 'model_partial') v.partial = { counts: (d.counts ?? {}) as Record<string, number>, entities: (d.entities ?? []) as string[] }
    else if (e.type === 'warning') v.warnings.push(String(d.msg ?? ''))
    else if (e.type === 'artifact_failed') v.warnings.push(`${String(d.agent)}/${String(d.kind)}: ${String(d.msg ?? 'failed')}`)
    else if (e.type === 'error') { v.error = String(d.msg ?? 'failed'); if (!d.will_retry) { v.finished = true; v.ok = false } }
    else if (e.type === 'done') { v.finished = true; v.ok = true; v.error = null }
  }
  return v
}

/** Friendly names for the pipeline stages, in the order they run. */
export const STAGES: Record<string, string> = {
  map: 'Reading your documents', reduce: 'Combining what was found', persist: 'Saving the project model',
  artifacts: 'Building diagrams and screens', summary: 'Wrapping up',
}
const GROUPS = [['map', 'reduce', 'persist'], ['artifacts', 'summary']] // the analysis job, and the artifacts job
export const stageLabel = (stage: string) => STAGES[stage] ?? stage

export function JobProgress({ jobId, onFinished, stream }: { jobId: string; onFinished?: (ok: boolean) => void; stream?: StreamState }) {
  const own = useEventStream(stream ? null : `/jobs/${jobId}/events`) // a caller that already follows the job passes its stream
  const s = stream ?? own
  const v = summarizeEvents(s.events)
  const finished = v.finished || s.finished
  const cb = useRef(onFinished)
  useEffect(() => { cb.current = onFinished })
  useEffect(() => { if (finished) cb.current?.(v.ok) }, [finished, v.ok]) // fires once when the job ends
  const pct = v.total ? Math.round((v.done / v.total) * 100) : 0
  return (
    <div className="card" aria-live="polite">
      <div>{finished ? (v.ok ? 'Finished' : 'Failed') : v.stage ? `${stageLabel(v.stage)} (${v.done} of ${v.total})` : 'Waiting to start…'}</div>
      {!finished && v.stage in STAGES && (
        <ol className="steps small" aria-label="Stages">
          {GROUPS.find((g) => g.includes(v.stage))!.map((k, i, g) => {
            const at = g.indexOf(v.stage)
            const state = i < at ? 'done' : i === at ? 'now' : 'next'
            return <li key={k} aria-current={state === 'now' ? 'step' : undefined}>{state === 'done' ? 'Done: ' : state === 'now' ? 'Now: ' : 'Next: '}{STAGES[k]}</li>
          })}
        </ol>
      )}
      {!finished && v.partial && (
        <p className="small" aria-label="Found so far">
          Found so far: {v.partial.counts.entities ?? 0} entities, {v.partial.counts.roles ?? 0} roles, {v.partial.counts.screens ?? 0} screens
          {v.partial.entities.length > 0 && <span className="muted"> ({v.partial.entities.slice(0, 8).join(', ')}{v.partial.entities.length > 8 ? '…' : ''})</span>}
        </p>
      )}
      {!finished && <progress value={pct} max={100} aria-label="Job progress" />}
      {s.reconnecting && <div className="muted small">Connection lost, reconnecting…</div>}
      {s.error && !s.reconnecting && <ErrorBox error={s.error} />}
      {v.error && <ErrorBox error={v.error} />}
      {v.warnings.length > 0 && <details open><summary>{v.warnings.length} warning(s)</summary><ul>{v.warnings.map((w, i) => <li key={i}>{w}</li>)}</ul></details>}
    </div>
  )
}

export function UsageBar({ pid }: { pid: string }) {
  const q = useUsage(pid)
  if (!q.data) return null // usage is secondary information: show nothing while loading or on error
  const { tokens_today: used, budget } = q.data
  if (budget <= 0) return <p className="muted small">Tokens used today: {used.toLocaleString()} (no daily budget set)</p>
  const pct = Math.min(100, Math.round((used / budget) * 100))
  return (
    <p className="muted small">
      <label htmlFor="usage">Tokens today: {used.toLocaleString()} of {budget.toLocaleString()} ({pct}%)</label>{' '}
      <progress id="usage" value={used} max={budget} />
      {pct >= 80 && <strong> {pct >= 100 ? 'Budget reached: new model calls will fail until tomorrow (UTC).' : 'Close to the daily budget.'}</strong>}
    </p>
  )
}

export function SummaryView({ s }: { s: Summary }) {
  const kinds = Object.keys(s.counts ?? {})
  return (
    <div>
      <table className="preview-table">
        <thead><tr><th>Kind</th><th>Total</th><th>Assumed</th></tr></thead>
        <tbody>{kinds.map((k) => <tr key={k}><td>{k}</td><td>{s.counts[k]}</td><td>{s.assumed?.[k] ?? 0}</td></tr>)}</tbody>
      </table>
      <p className="muted small">
        Tokens: {s.tokens?.input ?? 0} in / {s.tokens?.output ?? 0} out · {s.tokens?.llm_calls ?? 0} model calls · {s.tokens?.cache_hits ?? 0} cache hits
        {s.failed_batches ? ` · ${s.failed_batches} of ${s.batches} batches failed` : ''}
      </p>
      {s.warnings?.length > 0 && <details><summary>{s.warnings.length} warning(s)</summary><ul>{s.warnings.map((w, i) => <li key={i}>{w}</li>)}</ul></details>}
    </div>
  )
}

export function AnalysisTab({ pid, version, setVersion, jobId, stream, onStarted }: {
  pid: string; version: number; setVersion: (v: number) => void
  jobId: string | null; stream: StreamState; onStarted: (jobId: string) => void // the job is followed by the page, so it survives tab switches
}) {
  const q = useAnalyses(pid)
  const qc = useQueryClient()
  const [running, setRunning] = useState(!!jobId)
  const start = useMutation({
    mutationFn: () => api.startAnalysis(pid),
    onSuccess: (r) => { clearLive(qc, pid); onStarted(r.job_id); setRunning(true) },
  })
  const done = (q.data ?? []).filter((a) => a.status === 'done')
  const shown: Analysis | undefined = done.find((a) => a.version === version) ?? done[0]

  return (
    <div>
      <UsageBar pid={pid} />
      <button onClick={() => start.mutate()} disabled={start.isPending || running}>Analyze documents</button>
      {start.error && <ErrorBox error={start.error} />}
      {jobId && <JobProgress key={jobId} jobId={jobId} stream={stream} onFinished={(ok) => { if (ok) setVersion(0); setRunning(false) }} />}
      {q.isLoading && <Loading what="Loading analyses" />}
      {q.error && <ErrorBox error={q.error} />}
      {q.data?.length === 0 && <Empty>No analysis yet. Upload documents, then choose “Analyze documents”.</Empty>}
      {done.length > 0 && (
        <div>
          {shown?.summary && <SummaryView s={shown.summary} />}
          {shown?.summary && <Diagnostics s={shown.summary} />}
        </div>
      )}
      {(q.data ?? []).filter((a) => a.status === 'failed').slice(0, 3).map((a) => (
        <p key={a.version} className="error">Analysis {a.version} <StatusBadge status="failed" /> {a.error}</p>
      ))}
    </div>
  )
}
