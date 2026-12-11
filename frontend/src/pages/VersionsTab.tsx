import { useState } from 'react'
import type { Change, ChangeKind, ModelDiff } from '../api/types'
import { useBaseline, useDiff, useAnalyses } from '../hooks/queries'
import { useOpenEvidence } from '../components/EvidenceDrawer'
import { Empty, ErrorBox, Loading, StatusBadge } from '../components/States'

export type KindFilter = 'all' | ChangeKind

/** Keeps the changes of the chosen kind ("all" keeps everything). */
export function filterChanges(rows: Change[] | null | undefined, f: KindFilter): Change[] {
  const r = rows ?? []
  return f === 'all' ? r : r.filter((c) => c.kind === f)
}

const SECTIONS: [keyof ModelDiff, string][] = [
  ['entities', 'Entities'], ['fields', 'Fields'], ['relationships', 'Relationships'],
  ['roles', 'Roles'], ['screens', 'Screens'], ['permissions', 'Permissions'],
]

function ChangeList({ title, rows }: { title: string; rows: Change[] }) {
  const open = useOpenEvidence()
  if (!rows.length) return null
  return (
    <section>
      <h3>{title} ({rows.length})</h3>
      <ul className="list">
        {rows.map((c, i) => (
          <li key={`${c.kind}-${c.parent ?? ''}-${c.name}-${i}`}>
            <span className={`badge ${c.kind}`}>{c.kind}</span>{' '}
            <strong>{c.parent ? `${c.parent}.${c.name}` : c.name}</strong>
            {c.details?.map((d) => <div key={d} className="muted">{d}</div>)}
            {c.evidence?.[0] && <> <button type="button" className="link" onClick={() => open(c.evidence![0]!.id)}>evidence</button></>}
          </li>
        ))}
      </ul>
    </section>
  )
}

export function VersionsTab({ pid }: { pid: string }) {
  const q = useAnalyses(pid)
  const done = (q.data ?? []).filter((a) => a.status === 'done').map((a) => a.version).sort((x, y) => x - y)
  const [pick, setPick] = useState<{ from: number; to: number } | null>(null)
  const [filter, setFilter] = useState<KindFilter>('all')
  const to = pick?.to ?? done[done.length - 1] ?? 0
  const baseline = useBaseline(pid).data?.version
  // later analyses are compared with the approved baseline unless the reader picks another pair
  const from = pick?.from ?? (baseline && baseline < to && done.includes(baseline) ? baseline : done[done.length - 2]) ?? 0
  const diff = useDiff(pid, from, to, from > 0 && to > 0 && from !== to)
  if (q.isLoading) return <Loading what="Loading versions" />
  if (q.error) return <ErrorBox error={q.error} />
  if (!q.data?.length) return <Empty>No versions yet.</Empty>
  return (
    <div>
      <ul className="list">
        {q.data.map((a) => (
          <li key={a.version}>v{a.version}{a.version === baseline ? ' (approved baseline)' : ''} <StatusBadge status={a.status} /> · {new Date(a.created_at).toLocaleString()}
            {a.summary?.counts ? ` · ${Object.entries(a.summary.counts).map(([k, n]) => `${n} ${k}`).join(', ')}` : ''}</li>
        ))}
      </ul>
      {done.length < 2 ? <Empty>Run a second analysis to compare versions.</Empty> : (
        <>
          <div className="row">
            <label>From <select value={from} onChange={(e) => setPick({ from: Number(e.target.value), to })}>
              {done.map((v) => <option key={v} value={v}>v{v}{v === baseline ? ' (baseline)' : ''}</option>)}</select></label>
            <label>To <select value={to} onChange={(e) => setPick({ from, to: Number(e.target.value) })}>
              {done.map((v) => <option key={v} value={v}>v{v}</option>)}</select></label>
            <div role="group" aria-label="Change filter" className="row">
              {(['all', 'added', 'changed', 'removed'] as const).map((k) => (
                <button key={k} type="button" aria-pressed={filter === k} onClick={() => setFilter(k)}>{k}</button>
              ))}
            </div>
          </div>
          {from === to ? <Empty>Pick two different versions.</Empty>
            : diff.isLoading ? <Loading what="Comparing" />
            : diff.error ? <ErrorBox error={diff.error} />
            : diff.data && (() => {
              const d = diff.data
              const shown = SECTIONS.map(([k, title]) => ({ title, rows: filterChanges(d[k], filter) }))
              return shown.every((s) => !s.rows.length)
                ? <Empty>{filter === 'all' ? `No differences between v${from} and v${to}.` : `No ${filter} items.`}</Empty>
                : shown.map((s) => <ChangeList key={s.title} title={s.title} rows={s.rows} />)
            })()}
        </>
      )}
    </div>
  )
}
