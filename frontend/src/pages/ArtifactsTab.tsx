import { useState } from 'react'
import type { ColDef } from 'ag-grid-community'
import { useAnalyses, useArtifact, useArtifacts } from '../hooks/queries'
import { Empty, ErrorBox, Loading, StatusBadge } from '../components/States'
import { Grid } from '../components/Grid'
import { Mermaid } from '../components/Mermaid'
import { useOpenEvidence } from '../components/EvidenceDrawer'
import { ExportMenu } from '../components/ExportMenu'
import { UISpecView } from '../render/Renderer'
import type { ArtifactInfo } from '../api/types'

export function ArtifactsTab({ pid, version, projectName, initialSel = null }: { pid: string; version: number; projectName: string; initialSel?: string | null }) {
  const an = useAnalyses(pid)
  const hasModel = !!an.data?.some((a) => a.status === 'done')
  const q = useArtifacts(pid, version, hasModel)
  const [sel, setSel] = useState<string | null>(initialSel)
  if (an.isLoading || q.isLoading) return <Loading what="Loading artifacts" />
  if (an.data && !hasModel) return <Empty>No artifacts yet. Analyze the documents first, then choose “Generate all artifacts” on the Ask page.</Empty>
  if (q.error) return <ErrorBox error={q.error} />
  if (!q.data?.length) return <Empty>No artifacts yet. Choose “Generate all artifacts” on the Ask page.</Empty>
  const cur = q.data.find((a) => a.id === sel) ?? q.data[0]!
  return (
    <>
    <ExportMenu pid={pid} version={version} name={projectName} />
    <div className="split">
      <nav aria-label="Artifacts">
        <ul className="list">
          {q.data.map((a) => (
            <li key={a.id}><button className="link" aria-current={a.id === cur.id} onClick={() => setSel(a.id)}>{title(a)}</button></li>
          ))}
        </ul>
      </nav>
      <section aria-label={title(cur)}><ArtifactView info={cur} /></section>
    </div>
    </>
  )
}

const title = (a: ArtifactInfo) => `${a.agent} · ${a.kind.replace(/_/g, ' ')}${a.name ? ` · ${a.name}` : ''}`

function ArtifactView({ info }: { info: ArtifactInfo }) {
  const q = useArtifact(info.id)
  if (q.isLoading) return <Loading what="Loading artifact" />
  if (q.error) return <ErrorBox error={q.error} />
  if (!q.data) return null
  const c = q.data.content as Record<string, unknown>
  switch (info.kind) {
    case 'er_diagram': case 'module_diagram': return <Mermaid source={String(c.source ?? '')} name={info.kind} />
    case 'folder_tree': return <FolderTree c={c as unknown as TreeContent} />
    case 'ddl': return <Ddl sql={String(c.sql ?? '')} />
    case 'endpoints': return <Endpoints c={c as unknown as EndpointsContent} />
    case 'ui_spec': return <UISpecArtifact c={c as unknown as UISpecContent} />
    case 'security_findings': return <Findings c={c as unknown as FindingsContent} />
    case 'module_summary': return <ModuleSummary c={c as unknown as { modules: ModuleRow[]; warnings?: string[] }} />
    default: return <pre className="code">{JSON.stringify(c, null, 2)}</pre>
  }
}

function useCopy(text: string) {
  const [done, setDone] = useState(false)
  return [done, async () => { try { await navigator.clipboard.writeText(text); setDone(true); setTimeout(() => setDone(false), 1500) } catch { /* clipboard blocked */ } }] as const
}

function Ddl({ sql }: { sql: string }) {
  const [copied, copy] = useCopy(sql)
  const download = () => {
    const url = URL.createObjectURL(new Blob([sql], { type: 'text/plain' }))
    const a = document.createElement('a'); a.href = url; a.download = 'schema.sql'; a.click(); URL.revokeObjectURL(url)
  }
  return (
    <div>
      <div className="row"><button onClick={copy}>{copied ? 'Copied' : 'Copy'}</button><button onClick={download}>Download .sql</button></div>
      <pre className="code">{sql}</pre>
    </div>
  )
}

interface TreeNode { name: string; type: string; children?: TreeNode[] }
interface TreeContent { stack: string; text: string; tree: TreeNode }

function Tree({ n, depth }: { n: TreeNode; depth: number }) {
  const [open, setOpen] = useState(depth < 2)
  if (n.type !== 'dir') return <li>📄 {n.name}</li>
  return (
    <li>
      <button className="link" aria-expanded={open} onClick={() => setOpen(!open)}>{open ? '📂' : '📁'} {n.name}</button>
      {open && n.children?.length ? <ul>{n.children.map((c, i) => <Tree key={i} n={c} depth={depth + 1} />)}</ul> : null}
    </li>
  )
}

function FolderTree({ c }: { c: TreeContent }) {
  const [copied, copy] = useCopy(c.text ?? '')
  return (
    <div>
      <div className="row"><strong>{c.stack}</strong><button onClick={copy}>{copied ? 'Copied' : 'Copy as text'}</button></div>
      <ul className="tree"><Tree n={c.tree} depth={0} /></ul>
    </div>
  )
}

interface Endpoint { method: string; path: string; entity: string; kind: string; summary: string; roles: string[] | null }
interface EndpointsContent { endpoints: Endpoint[] | null; warnings?: string[] }
const endpointCols: ColDef<Endpoint>[] = [
  { headerName: 'Method', field: 'method', maxWidth: 110 }, { headerName: 'Path', field: 'path', flex: 2 }, { headerName: 'Entity', field: 'entity' },
  { headerName: 'Kind', field: 'kind', maxWidth: 110 }, { headerName: 'Summary', field: 'summary', flex: 2 },
  { headerName: 'Roles', valueGetter: (p) => (p.data?.roles ?? []).join(', ') },
]

function Warnings({ w }: { w?: string[] | null }) {
  return w?.length ? <details><summary>{w.length} warning(s)</summary><ul>{w.map((x, i) => <li key={i}>{x}</li>)}</ul></details> : null
}

function Endpoints({ c }: { c: EndpointsContent }) {
  if (!c.endpoints?.length) return <Empty>No endpoints.</Empty>
  return <><Grid rows={c.endpoints} columns={endpointCols} label="Endpoints" height={480} /><Warnings w={c.warnings} /></>
}

interface UISpecContent { spec: unknown; warnings?: string[]; generated_by?: string }
function UISpecArtifact({ c }: { c: UISpecContent }) {
  return (
    <div>
      <p className="muted small">Layout made by: <StatusBadge status={c.generated_by === 'ai' ? 'ai' : 'fallback'} /> · fields marked “assumed” are not in the project model.</p>
      <Warnings w={c.warnings} />
      <UISpecView spec={c.spec} />
    </div>
  )
}

interface ModuleRow { name: string; entities: number; screens: number; roles: string[] | null; description: string; described_by: string }
const moduleCols: ColDef<ModuleRow>[] = [
  { headerName: 'Module', field: 'name' }, { headerName: 'Entities', field: 'entities', maxWidth: 110 }, { headerName: 'Screens', field: 'screens', maxWidth: 110 },
  { headerName: 'Roles', valueGetter: (p) => (p.data?.roles ?? []).join(', ') }, { headerName: 'Description', field: 'description', flex: 3 },
  { headerName: 'Source', field: 'described_by', maxWidth: 120 },
]
function ModuleSummary({ c }: { c: { modules: ModuleRow[] | null; warnings?: string[] } }) {
  if (!c.modules?.length) return <Empty>No modules.</Empty>
  return <><Grid rows={c.modules} columns={moduleCols} label="Module summary" /><Warnings w={c.warnings} /></>
}

interface Finding { rule: string; severity: string; subject: string; message: string; recommendation: string; evidence: { evidence_id?: string; chunk_id?: string; quote?: string }[] | null }
interface FindingsContent { disclaimer: string; findings: Finding[] | null; counts?: Record<string, number>; warnings?: string[] }
const SEVERITIES = ['high', 'medium', 'low', 'info']

function Findings({ c }: { c: FindingsContent }) {
  const [shown, setShown] = useState<string[]>(SEVERITIES)
  const [sel, setSel] = useState<Finding | null>(null)
  const open = useOpenEvidence()
  const rows = (c.findings ?? []).filter((f) => shown.includes(f.severity))
  return (
    <div>
      <p className="muted"><em>{c.disclaimer}</em></p>
      <fieldset className="row"><legend>Severity</legend>
        {SEVERITIES.map((s) => (
          <label key={s}><input type="checkbox" checked={shown.includes(s)} onChange={(e) => setShown(e.target.checked ? [...shown, s] : shown.filter((x) => x !== s))} /> {s}{c.counts?.[s] != null ? ` (${c.counts[s]})` : ''}</label>
        ))}
      </fieldset>
      {rows.length === 0 ? <Empty>No findings for the selected severities.</Empty> : <Grid rows={rows} columns={findingCols} label="Security findings" onRowClicked={setSel} />}
      {sel && (
        <div className="card">
          <h3>{sel.rule}: {sel.subject || 'project'} <StatusBadge status={sel.severity} /></h3>
          <p>{sel.message}</p><p><strong>Recommendation:</strong> {sel.recommendation}</p>
          <ul>{(sel.evidence ?? []).map((e, i) => <li key={i}>{e.evidence_id ? <button className="link" onClick={() => open(e.evidence_id!)}>“{e.quote ?? 'evidence'}”</button> : e.quote ? `“${e.quote}”` : null}</li>)}</ul>
        </div>
      )}
      <Warnings w={c.warnings} />
    </div>
  )
}
const findingCols: ColDef<Finding>[] = [
  { headerName: 'Severity', field: 'severity', maxWidth: 120, cellRenderer: (p: { value: string }) => <StatusBadge status={p.value} /> },
  { headerName: 'Rule', field: 'rule', maxWidth: 100 }, { headerName: 'Subject', field: 'subject' }, { headerName: 'Finding', field: 'message', flex: 3 },
]
