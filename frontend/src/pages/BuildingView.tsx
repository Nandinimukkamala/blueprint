import { lazy, Suspense, useMemo, useState } from 'react'
import { useLive } from '../hooks/useLiveAnalysis'
import { ErrorBoundary } from '../shared/ErrorBoundary'
import { DocumentPane } from '../source/DocumentPane'
import { Loading } from '../components/States'
import type { AnnotationSpan, ProjectModel } from '../api/types'

const LiveGraph = lazy(() => import('../components/LiveGraph')) // React Flow stays out of the first bundle
const EMPTY: ProjectModel = { modules: null, entities: null, relationships: null, roles: null, screens: null, permissions: null }
const uniq = (xs: string[]) => [...new Map(xs.map((x) => [x.toLowerCase(), x])).values()].sort()

/** Read-only view of the model while the first analysis is still reading. Partial results are never used for answers. */
export function BuildingView({ pid }: { pid: string }) {
  const live = useLive(pid).data
  const [doc, setDoc] = useState('first')
  const [src, setSrc] = useState(false)
  const items = useMemo(() => live?.items ?? [], [live])
  const entities = uniq(items.filter((i) => i.type === 'entity').map((i) => i.name))
  const roles = uniq(items.filter((i) => i.type === 'role').map((i) => i.name))
  const screens = uniq(items.filter((i) => i.type === 'screen').map((i) => i.name))
  const rels = items.filter((i) => i.type === 'relationship').map((i) => ({ from: i.from ?? '', to: i.to ?? '' }))
  const spans = useMemo(() => {
    const out: Record<string, AnnotationSpan[]> = {}
    items.forEach((it, n) => (it.spans ?? []).forEach((sp, k) => {
      ;(out[sp.chunk_id] ??= []).push({ evidence_id: `live:${n}:${k}`, start: sp.start, end: sp.end, subject_type: it.type, subject_id: it.name, status: it.status, approximate: false })
    }))
    return out
  }, [items])
  return (
    <div aria-label="Model being built">
      <p role="status"><span className="badge">building</span> Read-only. Reading your documents{live?.total ? `: batch ${live.done} of ${live.total}` : '…'}. These are partial results and are not used for answers.</p>
      <ul className="counts" aria-label="Found so far">
        <li>{entities.length} entities</li><li>{roles.length} roles</li><li>{screens.length} screens</li><li>{Object.values(spans).reduce((n, s) => n + s.length, 0)} highlights</li>
      </ul>
      <div className="row"><button aria-pressed={src} onClick={() => setSrc(!src)}>Source document</button></div>
      <div className={src ? 'split' : undefined}>
        {src && <ErrorBoundary label="Source document"><DocumentPane pid={pid} version={0} model={EMPTY} item="" docId={doc} onDoc={setDoc} onSelect={() => undefined} live={spans} /></ErrorBoundary>}
        <div>
          {entities.length > 0 && <ErrorBoundary label="Graph"><Suspense fallback={<Loading what="Loading graph" />}><LiveGraph entities={entities} rels={rels} /></Suspense></ErrorBoundary>}
          <ul aria-label="Entities found so far">{entities.map((e) => <li key={e}>{e}</li>)}</ul>
        </div>
      </div>
    </div>
  )
}
