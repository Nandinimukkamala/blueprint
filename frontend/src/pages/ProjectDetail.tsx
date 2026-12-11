import { lazy, Suspense, useState } from 'react'
import { useView } from '../shared/viewState'
import { ErrorBoundary } from '../shared/ErrorBoundary'
import { Link, useParams } from 'react-router-dom'
import { useQueryClient } from '@tanstack/react-query'
import { keys, useAnalyses, useBaseline, useDocuments, useModel, useProject } from '../hooks/queries'
import { useLiveAnalysis } from '../hooks/useLiveAnalysis'
import { ErrorBox, Loading } from '../components/States'
import { DocumentsTab } from './DocumentsTab'
import { CommandPalette } from '../components/CommandPalette'
import { api } from '../api/client'
import { loadHistory, saveHistory, type Turn } from './askHelpers'

const AskPanel = lazy(() => import('./AskPanel')) // the answer view shares the Ask tab's chunk

const AnalysisTab = lazy(() => import('./AnalysisTab').then((m) => ({ default: m.AnalysisTab }))) // own chunk: keeps AG Grid, React Flow and Mermaid out of the first load
const ModelTab = lazy(() => import('./ModelTab').then((m) => ({ default: m.ModelTab }))) // own chunk: keeps AG Grid, React Flow and Mermaid out of the first load
const ReviewTab = lazy(() => import('./ReviewTab').then((m) => ({ default: m.ReviewTab }))) // own chunk: keeps AG Grid, React Flow and Mermaid out of the first load
const ScreensTab = lazy(() => import('./ScreensTab').then((m) => ({ default: m.ScreensTab }))) // own chunk: keeps AG Grid, React Flow and Mermaid out of the first load
const PrototypeTab = lazy(() => import('./PrototypeTab').then((m) => ({ default: m.PrototypeTab })))
const AgentsTab = lazy(() => import('./AgentsTab').then((m) => ({ default: m.AgentsTab }))) // own chunk: keeps AG Grid, React Flow and Mermaid out of the first load
const ArtifactsTab = lazy(() => import('./ArtifactsTab').then((m) => ({ default: m.ArtifactsTab }))) // own chunk: keeps AG Grid, React Flow and Mermaid out of the first load
const VersionsTab = lazy(() => import('./VersionsTab').then((m) => ({ default: m.VersionsTab }))) // own chunk: keeps AG Grid, React Flow and Mermaid out of the first load
const SkillsTab = lazy(() => import('./SkillsTab').then((m) => ({ default: m.SkillsTab }))) // own chunk: keeps AG Grid, React Flow and Mermaid out of the first load

const TABS = ['Documents', 'Analysis', 'Explore', 'Screens', 'Prototype', 'Review', 'Ask', 'Artifacts', 'Versions', 'Skills'] as const
type Tab = (typeof TABS)[number]

export function ProjectDetail() {
  const { id = '' } = useParams()
  const q = useProject(id)
  const [view, setView] = useView()
  const tab: Tab = (TABS as readonly string[]).includes(view.tab) ? (view.tab as Tab) : 'Documents'
  const setTab = (t: Tab) => setView({ tab: t, item: '' })
  const [previewId, setPreviewId] = useState<string | null>(null)
  const version = view.version // 0 = latest finished version
  const setVersion = (n: number) => setView({ version: n })
  const [askErr, setAskErr] = useState<unknown>(null)
  const [asked, setAsked] = useState<Turn | null>(null) // palette question shown inline
  const [startedJob, setStartedJob] = useState<string | null>(null) // the analysis job being followed (started here or from the sample button)
  const jobStream = useLiveAnalysis(id, startedJob)
  const qc = useQueryClient()

  const docs = useDocuments(id)
  const baseline = useBaseline(id).data
  const analyses = useAnalyses(id)
  const done = (analyses.data ?? []).filter((a) => a.status === 'done')
  const running = (analyses.data ?? []).some((a) => a.status === 'running' || a.status === 'queued')
  const current = done.find((a) => a.version === version) ?? done[0]
  const model = useModel(id, version, done.length > 0)
  const latestDoc = Math.max(0, ...(docs.data ?? []).map((d) => Date.parse(d.created_at)))
  const stale = !!done[0] && latestDoc > Date.parse(done[0].created_at)
  const hint: Partial<Record<Tab, string>> = {
    Documents: docs.data ? `${docs.data.length} files` : '',
    Analysis: running ? 'Running' : current ? `Analysis ${current.version}` : 'Not run yet',
    Explore: model.data ? `${model.data.entities?.length ?? 0} entities` : '',
    Review: model.data ? `${(model.data.entities ?? []).filter((e) => e.status === 'assumed').length} assumed` : '',
    Screens: model.data ? `${model.data.screens?.length ?? 0} screens` : '',
  }

  const commands = [
    ...TABS.map((t) => ({ label: `Go to ${t}`, hint: 'section', run: () => setTab(t) })),
    ...(model.data?.entities ?? []).map((e) => ({ label: e.name, hint: 'entity', run: () => setView({ tab: 'Explore', item: `entity:${e.name}`, lens: '' }) })),
    ...(model.data?.entities ?? []).filter((e) => e.evidence?.length).map((e) => ({ label: `Source: ${e.name}`, hint: 'document passage', run: () => setView({ tab: 'Explore', item: `entity:${e.name}`, lens: '', doc: 'first' }) })),
    ...(model.data?.screens ?? []).map((x) => ({ label: x.name, hint: 'screen', run: () => setView({ tab: 'Screens', item: `screen:${x.name}` }) })),
    ...(model.data?.roles ?? []).map((r) => ({ label: `View as ${r.name}`, hint: 'role', run: () => setView({ role: r.name }) })),
    ...(['data', 'screen', 'access', 'risks', 'evidence'] as const).map((l) => ({ label: `Show ${l} lens`, hint: 'lens', run: () => setView({ tab: 'Explore', lens: l }) })),
  ]
  const ask = (question: string, agent = 'auto') => {
    api.ask(id, agent, question, version || undefined, '', { lens: view.lens, item: view.item }).then((r) => {
      const t: Turn = { runId: r.run_id, agent: r.agent as Turn['agent'], question }
      saveHistory(id, [...loadHistory(id), t]); setAsked(t)
    }).catch((e: unknown) => setAskErr(e))
  }
  // hovering a section warms its first request; the request is the one the section makes anyway
  const warm = (t: Tab) => {
    if (!done.length) return
    if (t === 'Explore' || t === 'Screens') void qc.prefetchQuery({ queryKey: keys.model(id, version), queryFn: () => api.model(id, version || undefined), staleTime: 30_000 })
    else if (t === 'Review') void qc.prefetchQuery({ queryKey: ['review', id, version], queryFn: () => api.review(id, version || undefined), staleTime: 30_000 })
    else if (t === 'Versions') void qc.prefetchQuery({ queryKey: keys.analyses(id), queryFn: () => api.analyses(id), staleTime: 30_000 })
  }
  const onKey = (e: React.KeyboardEvent) => {
    const i = TABS.indexOf(tab)
    const next = e.key === 'ArrowDown' ? i + 1 : e.key === 'ArrowUp' ? i - 1 : null
    if (next === null) return
    const t = TABS[(next + TABS.length) % TABS.length]!
    setTab(t)
    document.getElementById(`tab-${t}`)?.focus()
  }

  if (q.isLoading) return <main><Loading what="Loading project" /></main>
  if (q.error) return <main><ErrorBox error={q.error} onRetry={() => void q.refetch()} /><Link to="/">Back to projects</Link></main>
  const m = model.data
  return (
    <div className="shell">
      <CommandPalette commands={commands} onAsk={(t) => { setAskErr(null); ask(t) }} recent={loadHistory(id).map((t) => t.question).reverse()} />
      <div className="rail">
        <p><Link to="/">← All projects</Link></p>
        <div role="tablist" aria-label="Project sections" aria-orientation="vertical" onKeyDown={onKey}>
          {TABS.map((t) => (
            <button key={t} id={`tab-${t}`} role="tab" aria-selected={tab === t} aria-controls="panel" tabIndex={tab === t ? 0 : -1} onClick={() => setTab(t)} onMouseEnter={() => warm(t)}>
              <span>{t}</span><span className="hint">{hint[t]}</span>
            </button>
          ))}
        </div>
      </div>
      <main className="shell-main">
        <div className="project-head">
          <div>
            <h1>{q.data?.name}</h1>
            {q.data?.description && <p className="muted">{q.data.description}</p>}
            {baseline && <p className="muted small" aria-label="Approved baseline">Approved baseline: Analysis {baseline.version}{current && current.version !== baseline.version ? ` (showing Analysis ${current.version})` : ''}</p>}
          </div>
          {done.length > 0 && (
            <div>
              <label htmlFor="ver">Analysis shown</label>
              <select id="ver" value={current?.version ?? 0} onChange={(e) => setVersion(Number(e.target.value))}>
                {done.map((a) => <option key={a.version} value={a.version}>Analysis {a.version} · {new Date(a.created_at).toLocaleDateString()}</option>)}
              </select>
            </div>
          )}
        </div>
        {m && (
          <ul className="counts" aria-label="What this analysis found">
            <li>{m.entities?.length ?? 0} entities</li><li>{m.screens?.length ?? 0} screens</li><li>{m.roles?.length ?? 0} roles</li>
          </ul>
        )}
        {stale && (
          <div className="banner" role="status">
            <span><strong>Out of date.</strong> Documents were added after Analysis {done[0]!.version}.</span>
            <button className="primary" onClick={() => setTab('Analysis')}>Analyze again</button>
          </div>
        )}
        {askErr != null && <ErrorBox error={askErr} />}
        {asked && (
          <ErrorBoundary key={asked.runId} label="Answer"><Suspense fallback={<Loading what="Asking" />}>
            <AskPanel pid={id} turn={asked} onPreview={(a) => { setPreviewId(a); setTab('Artifacts'); setAsked(null) }} onAsk={(qq) => ask(qq, asked.agent)} onClose={() => setAsked(null)} />
          </Suspense></ErrorBoundary>
        )}
        <div id="panel" role="tabpanel" aria-labelledby={`tab-${tab}`} className="panel">
          <ErrorBoundary key={tab} label={tab}>
          <Suspense fallback={<Loading what="Loading section" />}>
          {tab === 'Documents' && <DocumentsTab pid={id} onSampleStarted={(j) => { setStartedJob(j); setTab('Analysis') }} />}
          {tab === 'Analysis' && <AnalysisTab pid={id} version={version} setVersion={setVersion} jobId={startedJob} stream={jobStream} onStarted={setStartedJob} />}
          {tab === 'Explore' && <ModelTab pid={id} version={version} />}
          {tab === 'Screens' && <ScreensTab pid={id} version={version} />}
          {tab === 'Prototype' && <PrototypeTab pid={id} version={version} />}
          {tab === 'Review' && <ReviewTab pid={id} version={version} />}
          {tab === 'Ask' && <AgentsTab pid={id} version={version} onPreview={(a) => { setPreviewId(a); setTab('Artifacts') }} />}
          {tab === 'Artifacts' && <ArtifactsTab pid={id} version={version} projectName={q.data?.name ?? 'project'} initialSel={previewId} />}
          {tab === 'Versions' && <VersionsTab pid={id} />}
          {tab === 'Skills' && <SkillsTab />}
          </Suspense>
          </ErrorBoundary>
        </div>
      </main>
    </div>
  )
}
