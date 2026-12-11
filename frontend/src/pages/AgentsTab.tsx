import { useState, type FormEvent } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import { useModel } from '../hooks/queries'
import { useEventStream } from '../hooks/useEventStream'
import { useOpenEvidence } from '../components/EvidenceDrawer'
import { ErrorBox } from '../components/States'
import { JobProgress } from './AnalysisTab'
import { Attachments } from '../components/Attachments'
import { AGENTS, type AgentName, type Citation, type ProjectModel } from '../api/types'
import { followUps, loadHistory, ROLES, saveHistory, toolLabel, type Turn } from './askHelpers'

const LABEL = Object.fromEntries(AGENTS.map((a) => [a, ROLES[a].label])) as Record<AgentName, string>

/** Evidence id a citation points at, found in the model (the chip opens the drawer with it). */
export function citationEvidence(c: Citation, m: ProjectModel | undefined): { label: string; evidenceId: string | null } {
  if (c.type === 'evidence') return { label: 'evidence', evidenceId: c.id }
  if (!m) return { label: c.type, evidenceId: null }
  if (c.type === 'entity') { const e = m.entities?.find((x) => x.id === c.id); return { label: e?.name ?? c.type, evidenceId: e?.evidence?.[0]?.id ?? null } }
  if (c.type === 'field') {
    const e = m.entities?.find((x) => x.fields?.some((f) => f.id === c.id))
    const f = e?.fields?.find((x) => x.id === c.id)
    return { label: e && f ? `${e.name}.${f.name}` : c.type, evidenceId: e?.evidence?.[0]?.id ?? null }
  }
  if (c.type === 'screen') { const s = m.screens?.find((x) => x.id === c.id); return { label: s?.name ?? c.type, evidenceId: s?.evidence?.[0]?.id ?? null } }
  if (c.type === 'artifact') return { label: 'preview', evidenceId: null }
  const r = m.roles?.find((x) => x.id === c.id)
  return { label: r?.name ?? c.type, evidenceId: null }
}

export function AgentsTab({ pid, version, onPreview }: { pid: string; version: number; onPreview: (artifactId: string) => void }) {
  const [agent, setAgent] = useState<AgentName>('backend')
  const [question, setQuestion] = useState('')
  const [turns, setTurns] = useState<Turn[]>(() => loadHistory(pid))
  const [runAllJob, setRunAllJob] = useState<string | null>(null)
  const [runningAll, setRunningAll] = useState(false)
  const [asRole, setAsRole] = useState('') // answer as this role: fields hidden for it are not shown to the agent
  const qc = useQueryClient()
  const roleModel = useModel(pid, version, true)
  const ask = useMutation({
    mutationFn: (v: { q: string; agent: AgentName }) => api.ask(pid, v.agent, v.q, version || undefined, asRole),
    onSuccess: (r, v) => { setTurns((t) => { const n = [...t, { runId: r.run_id, agent: v.agent, question: v.q, asRole: asRole || undefined }]; saveHistory(pid, n); return n }); setQuestion('') },
  })
  const runAll = useMutation({ mutationFn: () => api.runAll(pid, version || undefined), onSuccess: (r) => { setRunAllJob(r.job_id); setRunningAll(true) } })
  const submit = (e: FormEvent) => { e.preventDefault(); if (question.trim()) ask.mutate({ q: question.trim(), agent }) }

  return (
    <div>
      <div role="tablist" aria-label="Agent" className="row">
        {AGENTS.map((a) => <button key={a} role="tab" aria-selected={agent === a} onClick={() => setAgent(a)} title={ROLES[a].blurb}>{LABEL[a]}</button>)}
      </div>
      <p className="muted small">{ROLES[agent].blurb}</p>
      <div className="chat" aria-live="polite">
        {turns.length === 0 && (
          <div>
            <p className="muted">Ask the {LABEL[agent]} agent about the project. Try one of these:</p>
            <div className="row" aria-label="Example questions">
              {ROLES[agent].examples.map((q) => <button key={q} className="chip" onClick={() => ask.mutate({ q, agent })}>{q}</button>)}
            </div>
          </div>
        )}
        {turns.length > 0 && <div className="row"><button className="link" onClick={() => { setTurns([]); saveHistory(pid, []) }}>Clear history</button></div>}
        {turns.map((t) => <TurnView key={t.runId} pid={pid} turn={t} onPreview={onPreview} onAsk={(q) => ask.mutate({ q, agent: t.agent })} />)}
      </div>
      <form onSubmit={submit} className="row">
        <label htmlFor="q" className="sr-only">Question for the {LABEL[agent]} agent</label>
        <input id="q" value={question} maxLength={2000} placeholder={`Ask the ${LABEL[agent]} agent…`} onChange={(e) => setQuestion(e.target.value)} />
        <label htmlFor="ask-as" className="muted small">Answer as</label>
        <select id="ask-as" value={asRole} onChange={(e) => setAsRole(e.target.value)}>
          <option value="">everyone</option>
          {(roleModel.data?.roles ?? []).map((r) => <option key={r.id} value={r.name}>{r.name}</option>)}
        </select>
        <button type="submit" className="primary" disabled={ask.isPending || !question.trim()}>Ask question</button>
      </form>
      {ask.error && <ErrorBox error={ask.error} />}
      <hr />
      <button onClick={() => runAll.mutate()} disabled={runAll.isPending || runningAll}>Generate all artifacts</button>
      {runAll.error && <ErrorBox error={runAll.error} />}
      {runAllJob && <JobProgress key={runAllJob} jobId={runAllJob} onFinished={() => { void qc.invalidateQueries({ queryKey: ['artifacts', pid] }); setRunningAll(false) }} />}
    </div>
  )
}

export function TurnView({ pid, turn, onPreview, onAsk }: { pid: string; turn: Turn; onPreview: (artifactId: string) => void; onAsk: (q: string) => void }) {
  const stream = useEventStream(`/agent-runs/${turn.runId}/events`)
  const run = useQuery({
    queryKey: ['agent-run', turn.runId, stream.finished],
    queryFn: () => api.agentRun(turn.runId),
    enabled: stream.finished || stream.events.some((e) => e.type === 'done' || e.type === 'error'),
  })
  const model = useModel(pid, run.data?.version ?? 0, !!run.data)
  const open = useOpenEvidence()
  const tools = [...new Set(stream.events.filter((e) => e.type === 'tool_call').map((e) => toolLabel(String((e.data as { name?: string }).name))))]
  const a = run.data?.answer
  // every call with its arguments and what came back, in order (shown collapsed under the answer)
  const trace: { name: string; args: string; result: string }[] = []
  for (const e of stream.events) {
    const d = e.data as { name?: string; args?: string; summary?: string; error?: string }
    if (e.type === 'tool_call') trace.push({ name: String(d.name), args: String(d.args ?? '').replace(/\s+/g, ' '), result: '' })
    else if (e.type === 'tool_result' && trace.length) trace[trace.length - 1]!.result = d.error ? `error: ${d.error}` : String(d.summary ?? '')
  }
  return (
    <div className="turn">
      <p><strong>You ({LABEL[turn.agent]}{turn.asRole ? `, as ${turn.asRole}` : ''}):</strong> {turn.question}</p>
      {tools.length > 0 && !a && (
        <ul className="muted small" aria-label="Tool activity">
          {tools.map((t) => <li key={t}>{t}{run.data ? '' : '…'}</li>)}
        </ul>
      )}
      {!run.data && !stream.error && <p role="status" className="muted">Thinking…</p>}
      {stream.error && !run.data && <ErrorBox error={stream.error} />}
      {run.error && <ErrorBox error={run.error} />}
      {run.data?.status === 'failed' && <ErrorBox error={run.data.error ?? 'The agent failed'} />}
      {a && (
        <div className="answer">
          <p className="prewrap">{a.answer_markdown}</p>
          {a.attachments?.length ? <Attachments items={a.attachments} onOpen={onPreview} /> : null}
          {a.choices?.length ? (
            <div className="row" aria-label="Which screen?">
              {a.choices.map((c) => <button key={c} className="chip" onClick={() => onAsk(`Show me the ${c} screen`)}>{c}</button>)}
            </div>
          ) : null}
          {!!run.data?.skills_loaded?.length && <p className="muted small">Skills loaded: {run.data.skills_loaded.map((n) => <code key={n}>{n} </code>)}</p>}
          {a.partial && <p className="muted small">This answer is partial: a limit stopped the run.</p>}
          {a.citations?.length ? (
            <div className="row" aria-label="Citations">
              {a.citations.map((c, i) => {
                if (c.type === 'artifact') return <button key={i} className="chip" onClick={() => onPreview(c.id)}>{i + 1} Open preview</button>
                const r = citationEvidence(c, model.data)
                return <button key={i} className="chip" disabled={!r.evidenceId} onClick={() => r.evidenceId && open(r.evidenceId)} title={r.evidenceId ? 'Show the quote this came from' : 'No quote recorded for this item'}>{i + 1} {r.label}</button>
              })}
            </div>
          ) : null}
          <div className="row" aria-label="Follow-up questions">
            {followUps(turn.agent, turn.question, a).map((q) => <button key={q} className="chip" onClick={() => onAsk(q)}>{q}</button>)}
          </div>
          {a.assumptions?.length ? <details><summary>Assumptions</summary><ul>{a.assumptions.map((x, i) => <li key={i}>{x}</li>)}</ul></details> : null}
          {trace.length > 0 && (
            <details>
              <summary>How this was answered ({trace.length} tool call{trace.length === 1 ? '' : 's'})</summary>
              <ol className="small">{trace.map((t, i) => <li key={i}><code>{t.name}</code> <span className="muted">{t.args}</span> → {t.result}</li>)}</ol>
            </details>
          )}
        </div>
      )}
    </div>
  )
}
