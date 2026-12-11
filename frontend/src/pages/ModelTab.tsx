import { lazy, Suspense, useMemo, useState } from 'react'
import { useView } from '../shared/viewState'
import { ErrorBoundary } from '../shared/ErrorBoundary'
import { DocumentPane } from '../source/DocumentPane'
import type { ColDef } from 'ag-grid-community'
import { ApiError } from '../api/client'
import { useAnalyses, useArtifacts, useModel } from '../hooks/queries'
import { useLive } from '../hooks/useLiveAnalysis'
import { BuildingView } from './BuildingView'
import { Empty, ErrorBox, Loading, StatusBadge } from '../components/States'
import { Grid } from '../components/Grid'
import { useOpenEvidence } from '../components/EvidenceDrawer'
import { EvidenceList } from '../components/EvidenceList'
import { Inspector } from '../components/Inspector'
import type { Entity, Evidence, Module, Permission, ProjectModel, Role } from '../api/types'

export type StatusFilter = 'all' | 'stated' | 'assumed'

/** Keeps rows with the chosen status ("all" keeps everything). */
export function filterByStatus<T extends { status: string }>(rows: T[] | null | undefined, f: StatusFilter): T[] {
  const r = rows ?? []
  return f === 'all' ? r : r.filter((x) => x.status === f)
}

const statusCol = <T extends { status: string }>(): ColDef<T> => ({
  headerName: 'Status', field: 'status' as ColDef<T>['field'], maxWidth: 120,
  cellRenderer: (p: { value: string }) => <StatusBadge status={p.value} />,
})

const roleCols: ColDef<Role>[] = [{ headerName: 'Role', field: 'name' }, { headerName: 'Description', field: 'description', flex: 3 }, statusCol<Role>()]
const moduleCols: ColDef<Module>[] = [{ headerName: 'Module', field: 'name' }, { headerName: 'Description', field: 'description', flex: 3 }, statusCol<Module>()]

const SECTIONS = ['Entities', 'Roles', 'Modules', 'Permissions'] as const
const Canvas = lazy(() => import('../components/Canvas')) // keeps React Flow and dagre out of the first bundle
type Section = (typeof SECTIONS)[number]

export function ModelTab({ pid, version }: { pid: string; version: number }) {
  const done = useAnalyses(pid)
  const hasModel = !!done.data?.some((a) => a.status === 'done')
  const q = useModel(pid, version, hasModel)
  const [section, setSection] = useState<Section>('Entities')
  const [filter, setFilter] = useState<StatusFilter>('all')
  const [view, setView] = useView()
  const live = useLive(pid).data
  const sourceOpen = !!view.doc // `doc` holds the document id ("first" = the first one)
  if (done.isLoading) return <Loading what="Loading model" />
  if (done.data && !hasModel && live?.items.length) return <BuildingView pid={pid} />
  if (done.data && !hasModel) return <Empty>No model yet. Upload documents and run an analysis first.</Empty>
  if (q.isLoading) return <Loading what="Loading model" />
  if (q.error instanceof ApiError && (q.error.status === 404 || q.error.status === 409)) return <Empty>No model yet. Upload documents and run an analysis first.</Empty>
  if (q.error) return <ErrorBox error={q.error} />
  if (!q.data) return null
  const m = q.data
  if (!(m.entities?.length || m.roles?.length || m.screens?.length || m.modules?.length)) {
    return <Empty>The model is empty. Run an analysis first.</Empty>
  }
  return (
    <div>
      <div className="row between">
        <div role="group" aria-label="Model sections" className="row">
          {SECTIONS.map((s) => <button key={s} aria-pressed={section === s} onClick={() => setSection(s)}>{s}</button>)}
        </div>
        <div className="row">
          <button aria-pressed={sourceOpen} onClick={() => setView({ doc: sourceOpen ? '' : 'first' })}>Source document</button>
          {section !== 'Permissions' && <StatusFilterBar value={filter} onChange={setFilter} />}
        </div>
      </div>
      <div className={sourceOpen ? 'split' : undefined}>
      {sourceOpen && (
        <ErrorBoundary label="Source document">
          <DocumentPane pid={pid} version={version} model={m} item={view.item} docId={view.doc} onDoc={(d) => setView({ doc: d }, true)} onSelect={(k) => { if (k.startsWith('entity:')) setSection('Entities'); setView({ item: k }) }} />
        </ErrorBoundary>
      )}
      <div>
      {section === 'Entities' && <EntitiesView pid={pid} version={version} m={m} filter={filter} />}
      {section === 'Roles' && <Detail<Role> rows={filterByStatus(m.roles, filter)} cols={roleCols} label="Roles" />}
      {section === 'Modules' && <Detail<Module> rows={filterByStatus(m.modules, filter)} cols={moduleCols} label="Modules" evidence={(s) => s.evidence} />}
      {section === 'Permissions' && <PermissionMatrix m={m} />}
      </div>
      </div>
    </div>
  )
}

export function StatusFilterBar({ value, onChange }: { value: StatusFilter; onChange: (f: StatusFilter) => void }) {
  return (
    <div className="row">
      <label htmlFor="status-filter">Show</label>
      <select id="status-filter" value={value} onChange={(e) => onChange(e.target.value as StatusFilter)}>
        <option value="all">all</option><option value="stated">stated</option><option value="assumed">assumed</option>
      </select>
    </div>
  )
}

/** Grid plus a detail panel for the clicked row; clicking also opens its first evidence in the drawer. */
function Detail<T extends { id: string; name: string; description: string; status: string }>({ rows, cols, label, evidence }: {
  rows: T[]; cols: ColDef<T>[]; label: string; evidence?: (r: T) => Evidence[] | null
}) {
  const [sel, setSel] = useState<T | null>(null)
  const open = useOpenEvidence()
  if (rows.length === 0) return <Empty>No {label.toLowerCase()} match this filter.</Empty>
  const ev = sel && evidence ? evidence(sel) ?? [] : []
  return (
    <>
      <Grid rows={rows} columns={cols} label={label} getRowId={(r) => r.id} onRowClicked={(r) => { setSel(r); const e = evidence?.(r)?.[0]; if (e) open(e.id) }} />
      {sel && (
        <div className="card">
          <h3>{sel.name} <StatusBadge status={sel.status} /></h3>
          <p>{sel.description}</p>
          <EvidenceList items={ev} />
        </div>
      )}
    </>
  )
}

function EntitiesView({ pid, version, m, filter }: { pid: string; version: number; m: ProjectModel; filter: StatusFilter }) {
  const [q, setQ] = useState('')
  const [canvas, setCanvas] = useState(false)
  const arts = useArtifacts(pid, version)
  const rows = useMemo(() => filterEntities(filterByStatus(m.entities, filter), q), [m.entities, filter, q])
  const [view, setView] = useView()
  const selName = view.item.startsWith('entity:') ? view.item.slice(7) : null
  const setSelName = (n: string) => setView({ item: `entity:${n}` })
  const open = useOpenEvidence()
  const sel = (m.entities ?? []).find((e) => e.name === selName) ?? null
  const pick = (e: Entity) => { setSelName(e.name); const ev = e.evidence?.[0]; if (ev) open(ev.id) }
  const inspector = <Inspector pid={pid} version={version} model={m} onSelect={(k) => setView({ item: k })} />
  const toggle = (
    <div role="radiogroup" aria-label="Entity view" className="row">
      {([false, true] as const).map((c) => <button key={String(c)} role="radio" aria-checked={canvas === c} onClick={() => setCanvas(c)}>{c ? 'Canvas' : 'List'}</button>)}
    </div>
  )
  if (canvas) {
    return (
      <div>
        {toggle}
        <ErrorBoundary label="Canvas"><Suspense fallback={<Loading what="Loading canvas" />}>
          <Canvas model={m} arts={arts.data ?? []} selected={view.item} onSelect={(k) => setView({ item: k, lens: '' })} />
        </Suspense></ErrorBoundary>
        {inspector}
      </div>
    )
  }
  return (
    <div className="master-detail">
      <div className="master">
        {toggle}
        <label htmlFor="entity-search" className="sr-only">Search entities</label>
        <input id="entity-search" type="search" placeholder="Search entities" value={q} onChange={(e) => setQ(e.target.value)} />
        {rows.length === 0 ? <Empty>No entities match.</Empty> : (
          <ul className="entity-list" aria-label="Entities">
            {rows.map((e) => (
              <li key={e.id}>
                <button aria-pressed={sel?.name === e.name} onClick={() => pick(e)}>
                  <span>{e.name}</span><span className="hint">{e.fields?.length ?? 0} fields</span>
                </button>
              </li>
            ))}
          </ul>
        )}
      </div>
      <div className="detail">
        {inspector}
      </div>
    </div>
  )
}

/** Case-insensitive match on name, aliases and description. */
export function filterEntities(rows: Entity[], q: string): Entity[] {
  const t = q.trim().toLowerCase()
  if (!t) return rows
  return rows.filter((e) => [e.name, e.description, ...(e.aliases ?? [])].some((x) => x.toLowerCase().includes(t)))
}

/** Roles as rows, subjects (screens, entities) as columns, cells list the actions. */
export function buildMatrix(perms: Permission[] | null | undefined): { subjects: string[]; roles: string[]; cell: (role: string, subject: string) => Permission[] } {
  const ps = perms ?? []
  const subjects = [...new Set(ps.map((p) => p.subject))].sort()
  const roles = [...new Set(ps.map((p) => p.role))].sort()
  return { subjects, roles, cell: (role, subject) => ps.filter((p) => p.role === role && p.subject === subject) }
}

function PermissionMatrix({ m }: { m: ProjectModel }) {
  const open = useOpenEvidence()
  const mx = useMemo(() => buildMatrix(m.permissions), [m.permissions])
  if (mx.roles.length === 0) return <Empty>No permissions were found in the documents.</Empty>
  return (
    <div className="scroll">
      <table className="preview-table">
        <caption className="sr-only">Permission matrix</caption>
        <thead><tr><th scope="col">Role</th>{mx.subjects.map((s) => <th key={s} scope="col">{s}</th>)}</tr></thead>
        <tbody>
          {mx.roles.map((r) => (
            <tr key={r}>
              <th scope="row">{r}</th>
              {mx.subjects.map((s) => {
                const ps = mx.cell(r, s)
                return (
                  <td key={s}>{ps.map((p) => {
                    const e = p.evidence?.[0]
                    return e ? <button key={p.id} className="link" title="Show evidence" onClick={() => open(e.id)}>{p.action}</button> : <span key={p.id}>{p.action}</span>
                  }).reduce<React.ReactNode[]>((a, x, i) => (i ? [...a, ', ', x] : [x]), [])}</td>
                )
              })}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}
