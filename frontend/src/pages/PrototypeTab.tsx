import { useState } from 'react'
import { usePrototype } from '../hooks/queries'
import { Empty, ErrorBox, Loading } from '../components/States'
import { useOpenEvidence } from '../components/EvidenceDrawer'
import type { Prototype } from '../api/types'

function Player({ proto, index }: { proto: Prototype; index: number }) {
  const sc = proto.scenarios[index]!
  const open = useOpenEvidence()
  const [done, setDone] = useState(0) // steps taken so far
  const [as, setAs] = useState('') // '' = the role the scenario uses for this step
  const [blocked, setBlocked] = useState<string | null>(null)
  const step = sc.steps[done]
  const roleNames = Object.keys(sc.steps[0]!.roles)
  const role = as || step?.role || sc.steps[sc.steps.length - 1]!.role
  const last = sc.steps[Math.max(0, done - 1)]
  const state = done === 0 ? '(not created yet)' : last!.to
  const hidden = proto.hidden[sc.entity]?.[role] ?? []
  const sample = proto.samples[sc.entity] ?? {}
  const verdict = step?.roles[role]
  const link = step ? proto.links.find((l) => l.screen === step.screen && l.action === step.action) : undefined
  const go = () => {
    if (!step) return
    if (verdict?.allowed) { setDone(done + 1); setBlocked(null) }
    else setBlocked(verdict?.reason ?? 'Not allowed.')
  }
  return (
    <div>
      <p className="muted small">Step {Math.min(done + 1, sc.steps.length)} of {sc.steps.length}{step ? ` · scenario role: ${step.role}` : ' · finished'}</p>
      <label>Play as{' '}
        <select value={as || step?.role || role} onChange={(e) => { setAs(e.target.value); setBlocked(null) }}>
          {roleNames.map((r) => <option key={r}>{r}</option>)}
        </select>
      </label>
      <section className="card" aria-label={`Screen ${step?.screen || sc.entity}`}>
        <h3>{step?.screen || sc.entity} <span className="muted small">as {role}</span></h3>
        {done > 0 && (
          <dl aria-label="Record">
            {Object.entries(sample).filter(([f]) => !hidden.includes(f)).map(([f, val]) => (
              <div key={f}><dt>{f}</dt><dd>{/status|state/i.test(f) ? state : val}</dd></div>
            ))}
          </dl>
        )}
        {done > 0 && hidden.length > 0 && <p className="muted small">Hidden from {role}: {hidden.join(', ')}</p>}
        <p>State: <strong>{state}</strong></p>
        {step ? <button className="primary" onClick={go}>{step.action}</button> : <p role="status">Scenario finished in state “{state}”.</p>}
        {link && <p className="muted small">Leads to screen {link.target} (matched by name)</p>}
        {step?.assumed && <p className="muted small">This step is assumed: no document states it.</p>}
        {blocked && (
          <div role="alert" className="error">
            {blocked}
            {verdict?.evidence && <> <button className="link" onClick={() => open(verdict.evidence!.id)}>“{verdict.evidence.quote}”</button></>}
          </div>
        )}
      </section>
      <button onClick={() => { setDone(0); setBlocked(null); setAs('') }}>Restart</button>
    </div>
  )
}

export function PrototypeTab({ pid, version }: { pid: string; version: number }) {
  const q = usePrototype(pid, version)
  const [idx, setIdx] = useState(0)
  if (q.isLoading) return <Loading what="Loading prototype" />
  if (q.error) return <ErrorBox error={q.error} onRetry={() => void q.refetch()} />
  const p = q.data!
  const download = () => {
    const url = URL.createObjectURL(new Blob([p.markdown], { type: 'text/markdown' }))
    const a = document.createElement('a'); a.href = url; a.download = 'test-cases.md'; a.click(); URL.revokeObjectURL(url)
  }
  return (
    <div>
      <p className="banner" role="note">{p.note}</p>
      {p.scenarios.length === 0 ? <Empty>No scenario could be built: it needs an entity with a status field and a role allowed to create it.</Empty> : (
        <div>
          <label>Scenario{' '}
            <select value={idx} onChange={(e) => setIdx(Number(e.target.value))}>{p.scenarios.map((s, i) => <option key={s.name} value={i}>{s.name}</option>)}</select>
          </label>{' '}
          <button onClick={download}>Export test cases (Markdown)</button>
          <Player key={idx} proto={p} index={idx} />
        </div>
      )}
      <h2>State machines</h2>
      {p.machines.length === 0 && <p className="muted">No status fields found.</p>}
      {p.machines.map((m) => (
        <section key={`${m.entity}.${m.field}`} aria-label={`States of ${m.entity}`}>
          <h3>{m.entity}.{m.field}</h3>
          <ul>{m.transitions.map((t) => <li key={t.from + t.to}>{t.from} → {t.to} ({t.action}){t.status === 'assumed' ? ' · assumed' : ' · stated'}</li>)}</ul>
        </section>
      ))}
    </div>
  )
}
