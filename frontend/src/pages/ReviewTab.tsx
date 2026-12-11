import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import { useAnalyses, useBaseline, useGaps, useModel } from '../hooks/queries'
import { Empty, ErrorBox, Loading } from '../components/States'
import { useOpenEvidence } from '../components/EvidenceDrawer'
import type { HistoryEntry } from '../api/types'
import { ReviewQueue } from './ReviewQueue'

export function ReviewTab({ pid, version }: { pid: string; version: number }) {
  const model = useModel(pid, version)
  const gaps = useGaps(pid, version)
  const [section, setSection] = useState<'Queue' | 'Gaps' | 'History'>('Queue')
  if (model.isLoading || gaps.isLoading) return <Loading what="Loading review" />
  if (model.error) return <ErrorBox error={model.error} onRetry={() => void model.refetch()} />
  if (!model.data) return <Empty>Run an analysis first.</Empty>
  return (
    <div>
      <Baseline pid={pid} version={model.data ? (version || undefined) : undefined} />
      <div role="group" aria-label="Review sections" className="row">
        <button aria-pressed={section === 'Queue'} onClick={() => setSection('Queue')}>Queue</button>
        <button aria-pressed={section === 'Gaps'} onClick={() => setSection('Gaps')}>Gaps report ({gaps.data?.gaps.length ?? 0})</button>
        <button aria-pressed={section === 'History'} onClick={() => setSection('History')}>Decision history</button>
      </div>
      {section === 'Queue' ? <ReviewQueue pid={pid} version={version} /> : section === 'Gaps' ? <Gaps pid={pid} version={version} /> : <History pid={pid} />}
    </div>
  )
}

function Gaps({ pid, version }: { pid: string; version: number }) {
  const q = useGaps(pid, version)
  const open = useOpenEvidence()
  if (q.error) return <ErrorBox error={q.error} onRetry={() => void q.refetch()} />
  const r = q.data
  if (!r) return null
  return (
    <div>
      <h3>Completeness by module</h3>
      <ul className="scores" aria-label="Completeness by module">
        {r.modules.map((m) => (
          <li key={m.module}>
            <span>{m.module}</span>
            <meter min={0} max={100} value={m.score} aria-label={`${m.module} completeness`} />
            <strong>{m.score}%</strong> <span className="muted small">{m.flagged} of {m.items} items flagged</span>
          </li>
        ))}
      </ul>
      <h3>What the documents leave open</h3>
      {r.gaps.length === 0 ? <Empty>No gaps found.</Empty> : (
        <ul className="review-list">
          {r.gaps.map((g) => (
            <li key={g.id} className={`card gap ${g.severity}`}>
              <p><span className={`sev ${g.severity}`}>{g.severity}</span> <strong>{g.message}</strong></p>
              <p><em>To fix:</em> {g.hint}</p>
              {g.quote && <p className="muted">From the document: {g.evidence_id ? <button className="link" onClick={() => open(g.evidence_id)}>“{g.quote.length > 160 ? g.quote.slice(0, 160) + '…' : g.quote}”</button> : `“${g.quote}”`}</p>}
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

const verb = (a: HistoryEntry['action'], v: string) => (a === null ? 'cleared' : a === 'edit' ? `edited to “${v}”` : a === 'confirm' ? 'confirmed' : 'rejected')

/** Every decision change, newest first. Undo reverts the newest change that is still in effect. */
function History({ pid }: { pid: string }) {
  const qc = useQueryClient()
  const q = useQuery({ queryKey: ['history', pid], queryFn: () => api.overrideHistory(pid) })
  const undo = useMutation({
    mutationFn: () => api.undoOverride(pid),
    onSuccess: () => { for (const k of ['history', 'model', 'gaps']) void qc.invalidateQueries({ queryKey: [k, pid] }) },
  })
  if (q.isPending) return <Loading />
  if (q.error) return <ErrorBox error={q.error} onRetry={() => void q.refetch()} />
  const canUndo = q.data.some((h) => !h.undone)
  return (
    <div>
      <div className="row">
        <button className="primary" disabled={!canUndo || undo.isPending} onClick={() => undo.mutate()}>Undo last decision</button>
      </div>
      {undo.error && <ErrorBox error={undo.error} />}
      {q.data.length === 0 ? <Empty>No decisions yet. Confirm, edit or reject an assumed item and it shows up here.</Empty> : (
        <ul aria-label="Decision history" className="review-list">
          {q.data.map((h) => (
            <li key={h.id} className="card">
              <span style={h.undone ? { textDecoration: 'line-through' } : undefined}>
                <strong>{h.subject_type} {h.name}</strong>: {verb(h.action, h.new_value)}
              </span>{' '}
              <span className="muted small">{h.undone ? 'undone · ' : ''}{new Date(h.created_at).toLocaleString()}</span>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

/** Approve the shown version as the baseline. Blocks nothing; the header, the version diff and exports show it. */
function Baseline({ pid, version }: { pid: string; version?: number }) {
  const qc = useQueryClient()
  const base = useBaseline(pid)
  const analyses = useAnalyses(pid)
  const [note, setNote] = useState('')
  const shown = version ?? (analyses.data ?? []).filter((a) => a.status === 'done').map((a) => a.version).sort((x, y) => y - x)[0]
  const approve = useMutation({
    mutationFn: () => api.approveBaseline(pid, shown!, note),
    onSuccess: () => { setNote(''); void qc.invalidateQueries({ queryKey: ['baseline', pid] }); void qc.invalidateQueries({ queryKey: ['review', pid] }) },
  })
  const b = base.data
  return (
    <section aria-label="Approved baseline" className="card">
      <p>{b ? <><strong>Approved baseline: Analysis {b.version}</strong> <span className="muted small">by {b.approved_by}, {new Date(b.approved_at).toLocaleDateString()}{b.note ? ` · ${b.note}` : ''}</span></> : <span className="muted">No baseline approved yet.</span>}</p>
      {shown !== undefined && b?.version !== shown && (
        <form className="row" onSubmit={(e) => { e.preventDefault(); approve.mutate() }}>
          <label htmlFor="baseline-note" className="sr-only">Note</label>
          <input id="baseline-note" value={note} maxLength={1000} placeholder="Note (optional)" onChange={(e) => setNote(e.target.value)} />
          <button type="submit" disabled={approve.isPending}>Approve Analysis {shown} as baseline</button>
        </form>
      )}
      {approve.error != null && <ErrorBox error={approve.error} />}
    </section>
  )
}
