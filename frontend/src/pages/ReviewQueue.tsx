import { useEffect, useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import { useReview } from '../hooks/queries'
import { Empty, ErrorBox, Loading } from '../components/States'
import { useOpenEvidence } from '../components/EvidenceDrawer'
import type { Override, ReviewItem, ReviewSentence } from '../api/types'

const FIELD_TYPES = ['string', 'int', 'decimal', 'bool', 'date', 'datetime', 'enum', 'reference']
const CARDS = ['one_to_one', 'one_to_many', 'many_to_many']

type Act = 'accept' | 'edit' | 'reject'
interface Undo { label: string; run: () => Promise<unknown> }

/** One list of everything that needs a decision. J/K move, A accepts, E edits, R rejects; Undo reverts the last decision. */
export function ReviewQueue({ pid, version }: { pid: string; version: number }) {
  const q = useReview(pid, version)
  const qc = useQueryClient()
  const open = useOpenEvidence()
  const [sel, setSel] = useState(0)
  const [editing, setEditing] = useState<string | null>(null)
  const [value, setValue] = useState('')
  const [undo, setUndo] = useState<Undo | null>(null)
  const refresh = () => { for (const k of ['review', 'model', 'gaps', 'history', 'annotations']) void qc.invalidateQueries({ queryKey: [k, pid] }) }

  const decide = useMutation({
    mutationFn: async ({ it, act, val }: { it: ReviewItem; act: Act; val?: string }) => {
      if (it.kind === 'gap') { await api.setGapDecision(pid, it.name, act === 'accept' ? 'accept' : 'reject'); return { label: it.label, run: () => api.setGapDecision(pid, it.name, '') } }
      const o: Override = { subject_type: it.subject_type as Override['subject_type'], name: it.name, action: act === 'accept' ? 'confirm' : act, new_value: val ?? '' }
      await api.setOverride(pid, o)
      return { label: it.label, run: () => api.undoOverride(pid) }
    },
    onSuccess: (u) => { setUndo(u); setEditing(null); refresh() },
  })
  const dismiss = useMutation({
    mutationFn: async (s: ReviewSentence) => {
      const span = { chunk_id: s.chunk_id, start: s.start, end: s.end }
      await api.dismissGap(pid, span)
      return { label: 'a sentence', run: () => api.undismissGap(pid, span) }
    },
    onSuccess: (u) => { setUndo(u); refresh() },
  })
  const undoIt = useMutation({ mutationFn: (u: Undo) => u.run(), onSuccess: () => { setUndo(null); refresh() } })

  const items = q.data?.items ?? []
  const cur = items[Math.min(sel, items.length - 1)]
  const busy = decide.isPending || dismiss.isPending || undoIt.isPending
  const startEdit = (it: ReviewItem) => { if (it.editable) { setEditing(it.key); setValue('') } }
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      const t = e.target as HTMLElement
      if (['INPUT', 'SELECT', 'TEXTAREA'].includes(t.tagName) || e.ctrlKey || e.metaKey || e.altKey) return
      const k = e.key.toLowerCase()
      if (k === 'j') setSel((i) => Math.min(Math.min(i, items.length - 1) + 1, items.length - 1))
      else if (k === 'k') setSel((i) => Math.max(Math.min(i, items.length - 1) - 1, 0))
      else if (cur && !busy && k === 'a') decide.mutate({ it: cur, act: 'accept' })
      else if (cur && !busy && k === 'r') decide.mutate({ it: cur, act: 'reject' })
      else if (cur && k === 'e') { e.preventDefault(); startEdit(cur) }
    }
    document.addEventListener('keydown', onKeyDown)
    return () => document.removeEventListener('keydown', onKeyDown)
  })
  if (q.isLoading) return <Loading what="Loading the review queue" />
  if (q.error) return <ErrorBox error={q.error} onRetry={() => void q.refetch()} />
  if (!q.data) return <Empty>Run an analysis first.</Empty>
  const r = q.data

  return (
    <div>
      <p role="status" aria-label="Review progress"><strong>{r.overall.reviewed} of {r.overall.total} reviewed</strong>{' '}
        <progress max={Math.max(r.overall.total, 1)} value={r.overall.reviewed} aria-label="Reviewed overall" /></p>
      <ul className="scores" aria-label="Progress by module">
        {r.modules.map((m) => <li key={m.module}><span>{m.module}</span> <span className="muted small">{m.reviewed} of {m.total}</span></li>)}
      </ul>
      <p className="muted small">Keys: J / K move, A accept, E edit, R reject. Your decisions are kept when you analyze again.</p>
      {(decide.error || dismiss.error || undoIt.error) != null && <ErrorBox error={decide.error ?? dismiss.error ?? undoIt.error} />}
      {undo && (
        <div className="banner" role="status">
          <span>Decided {undo.label}.</span>
          <button disabled={busy} onClick={() => undoIt.mutate(undo)}>Undo</button>
        </div>
      )}
      {items.length === 0 ? <Empty>Nothing left to decide.</Empty> : (
        <ul className="review-list" aria-label="Review queue">
          {items.map((it, i) => (
            <li key={it.key} className="card" aria-current={cur === it ? 'true' : undefined} style={cur === it ? { outline: '2px solid var(--accent)' } : undefined} onClick={() => setSel(i)}>
              <strong>{it.label}</strong>{' '}
              {it.new && <span className="badge added">new since baseline</span>}{' '}
              <span className="muted small">{it.kind === 'gap' ? `gap${it.severity ? `, ${it.severity}` : ''}` : 'assumed'} · {it.module}</span>
              <p className="muted">{it.kind === 'gap' ? `To fix: ${it.reason}` : it.reason ? `Why it was assumed: ${it.reason}` : 'No reason recorded.'}</p>
              {it.evidence_id && <button className="link" onClick={() => open(it.evidence_id!)}>See the nearest quote</button>}
              {editing === it.key ? (
                <form className="row" onSubmit={(e) => { e.preventDefault(); if (value.trim()) decide.mutate({ it, act: 'edit', val: value.trim() }) }}>
                  <label htmlFor={`edit-${it.key}`} className="sr-only">New value</label>
                  {it.editable === 'field_type' || it.editable === 'cardinality' ? (
                    <select id={`edit-${it.key}`} autoFocus value={value} onChange={(e) => setValue(e.target.value)}>
                      <option value="">Choose…</option>
                      {(it.editable === 'field_type' ? FIELD_TYPES : CARDS).map((x) => <option key={x}>{x}</option>)}
                    </select>
                  ) : <input id={`edit-${it.key}`} autoFocus value={value} placeholder="New description" onChange={(e) => setValue(e.target.value)} />}
                  <button className="primary" type="submit" disabled={!value.trim() || busy}>Save</button>
                  <button type="button" onClick={() => setEditing(null)}>Cancel</button>
                </form>
              ) : (
                <div className="row">
                  <button className="primary" disabled={busy} onClick={() => decide.mutate({ it, act: 'accept' })}>Accept</button>
                  {it.editable && <button onClick={() => startEdit(it)}>Edit</button>}
                  <button disabled={busy} onClick={() => decide.mutate({ it, act: 'reject' })}>Reject</button>
                </div>
              )}
            </li>
          ))}
        </ul>
      )}
      {r.sentences.length > 0 && (
        <section>
          <h3>Sentences nothing covers ({r.sentences.length})</h3>
          <p className="muted small">The text asks for something here that the model does not mention. Create it from the document pane on Explore, or dismiss it.</p>
          <ul className="review-list" aria-label="Uncovered sentences">
            {r.sentences.map((s) => (
              <li key={`${s.chunk_id}:${s.start}`} className="card">
                <p>“{s.text}”</p>
                <button disabled={busy} onClick={() => dismiss.mutate(s)}>Dismiss</button>
              </li>
            ))}
          </ul>
        </section>
      )}
    </div>
  )
}
