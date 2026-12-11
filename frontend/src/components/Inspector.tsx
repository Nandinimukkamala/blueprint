import { useMemo } from 'react'
import { useView } from '../shared/viewState'
import { useArtifact, useArtifacts, useGaps } from '../hooks/queries'
import { parseKey } from '../source/modelIndex'
import { UISpecView, type UISpec } from '../render/Renderer'
import { viewAs } from '../render/roleView'
import { Empty, ErrorBox, Loading, StatusBadge } from './States'
import { EntityData } from './EntityData'
import { EvidenceList } from './EvidenceList'
import { useOpenEvidence } from './EvidenceDrawer'
import type { ArtifactInfo, Entity, Evidence, ProjectModel, Screen } from '../api/types'

export type Lens = 'data' | 'screen' | 'access' | 'risks' | 'evidence'
const LABEL: Record<Lens, string> = { data: 'Data', screen: 'Screen', access: 'Access', risks: 'Risks', evidence: 'Evidence' }

/** Which lenses make sense for an item type; everything else only has its evidence. */
export function lensesFor(type: string): Lens[] {
  switch (type) {
    case 'entity': return ['data', 'screen', 'access', 'risks', 'evidence']
    case 'screen': return ['screen', 'access', 'risks', 'evidence']
    case 'role': return ['access', 'evidence']
    default: return ['evidence']
  }
}

/** DDL for one entity: its create table statement and the foreign keys that mention it. Pure text work on the stored artifact. */
export function ddlFor(sql: string, entity: string): string {
  const flat = (s: string) => s.toLowerCase().replace(/[^a-z0-9]/g, '')
  const want = flat(entity)
  const table = (st: string) => /^(?:create|alter) table\s+"?([^"\s(]+)"?/i.exec(st.trim())?.[1] ?? ''
  return sql.split(/\n\s*\n/).filter((st) => { const t = flat(table(st)); return t && (t === want || t === want + 's' || t === want + 'es') }).join('\n\n')
}

const asRows = <T,>(c: unknown, key: string): T[] => ((c as Record<string, T[] | null> | null)?.[key] ?? []) as T[]

function useKind(arts: ArtifactInfo[] | undefined, kind: string) {
  const info = arts?.find((a) => a.kind === kind)
  return useArtifact(info?.id ?? null)
}

export function Inspector({ pid, version, model, onSelect }: { pid: string; version: number; model: ProjectModel; onSelect: (key: string) => void }) {
  const [view, setView] = useView()
  const k = parseKey(view.item)
  if (!k) return <Empty>Pick an item to see its data, screens, access, risks and evidence.</Empty>
  const lenses = lensesFor(k.type)
  const lens: Lens = (lenses as string[]).includes(view.lens) ? (view.lens as Lens) : lenses[0]!
  const entity = k.type === 'entity' ? (model.entities ?? []).find((e) => e.name === k.name) : undefined
  const screen = k.type === 'screen' ? (model.screens ?? []).find((s) => s.name === k.name) : undefined
  const found = entity ?? screen ?? (k.type === 'role' ? (model.roles ?? []).find((r) => r.name === k.name) : undefined)
  const evidence: Evidence[] = (found as { evidence?: Evidence[] | null } | undefined)?.evidence ?? []
  const reason = (found as { assumption_reason?: string | null } | undefined)?.assumption_reason ?? undefined
  return (
    <div className="card" role="region" aria-label={`Inspector: ${k.name}`}>
      <h3>{k.name} {found && <StatusBadge status={found.status} reason={reason} />}</h3>
      <div role="radiogroup" aria-label="Lens" className="lens-bar">
        {lenses.map((l) => <button key={l} role="radio" aria-checked={lens === l} onClick={() => setView({ lens: l }, true)}>{LABEL[l]}</button>)}
      </div>
      {!found && lens !== 'evidence' && <Empty>This item is not in the current model.</Empty>}
      {lens === 'data' && entity && <DataLens pid={pid} version={version} e={entity} model={model} onSelect={(n) => onSelect(`entity:${n}`)} />}
      {lens === 'screen' && <ScreenLens pid={pid} version={version} model={model} entity={entity} screen={screen} />}
      {lens === 'access' && <AccessLens model={model} type={k.type} name={k.name} screen={screen} />}
      {lens === 'risks' && <RisksLens pid={pid} version={version} names={[k.name, ...(screen?.entity ? [screen.entity] : [])]} />}
      {lens === 'evidence' && <EvidenceList items={evidence} reason={reason} />}
    </div>
  )
}

function DataLens({ pid, version, e, model, onSelect }: { pid: string; version: number; e: Entity; model: ProjectModel; onSelect: (n: string) => void }) {
  const arts = useArtifacts(pid, version)
  const ddl = useKind(arts.data, 'ddl')
  const eps = useKind(arts.data, 'endpoints')
  const sql = useMemo(() => ddlFor(String((ddl.data?.content as { sql?: string } | undefined)?.sql ?? ''), e.name), [ddl.data, e.name])
  const endpoints = asRows<{ method: string; path: string; entity: string; summary: string }>(eps.data?.content, 'endpoints').filter((x) => x.entity === e.name)
  return (
    <>
      <EntityData e={e} rels={model.relationships ?? []} onSelect={onSelect} />
      <h4>Schema</h4>
      {ddl.isLoading ? <Loading what="Loading schema" /> : sql ? <pre className="code">{sql}</pre> : <Empty>No generated schema for this entity yet. Choose “Generate all artifacts” on the Ask page.</Empty>}
      <h4>Endpoints</h4>
      {eps.isLoading ? <Loading what="Loading endpoints" /> : endpoints.length ? <ul>{endpoints.map((x) => <li key={x.method + x.path}><code>{x.method} {x.path}</code> {x.summary}</li>)}</ul> : <Empty>No endpoints for this entity.</Empty>}
    </>
  )
}

function RoleSelect({ model }: { model: ProjectModel }) {
  const [view, setView] = useView()
  return (
    <div className="row">
      <label htmlFor="lens-role">View as</label>
      <select id="lens-role" value={view.role} onChange={(e) => setView({ role: e.target.value }, true)}>
        <option value="">everyone</option>{(model.roles ?? []).map((r) => <option key={r.id} value={r.name}>{r.name}</option>)}
      </select>
    </div>
  )
}

function ScreenLens({ pid, version, model, entity, screen }: { pid: string; version: number; model: ProjectModel; entity?: Entity; screen?: Screen }) {
  const [view] = useView()
  const arts = useArtifacts(pid, version)
  const screens = screen ? [screen] : (model.screens ?? []).filter((s) => s.entity === entity?.name)
  return (
    <>
      <RoleSelect model={model} />
      {screens.length === 0 && <Empty>No screen is bound to this entity.</Empty>}
      {screens.map((s) => <ScreenPreview key={s.id} s={s} art={arts.data?.find((a) => a.kind === 'ui_spec' && a.name === s.name)} model={model} role={view.role} />)}
    </>
  )
}

function ScreenPreview({ s, art, model, role }: { s: Screen; art?: ArtifactInfo; model: ProjectModel; role: string }) {
  const a = useArtifact(art?.id ?? null)
  const spec = (a.data?.content as { spec?: UISpec } | undefined)?.spec
  const rv = spec && Array.isArray(spec.layout) ? viewAs(spec, s, role, role ? model.permissions : null, model.field_restrictions) : null
  return (
    <section aria-label={`Screen ${s.name}`}>
      <h4>{s.name} <span className="muted small">{s.kind}</span></h4>
      {!art ? <Empty>No preview for this screen yet.</Empty> : a.isLoading ? <Loading what="Loading preview" /> : a.error ? <ErrorBox error={a.error} /> : (
        <>
          {rv && role && <div className="role-note" role="status"><p>{rv.note}</p>{rv.hidden.length > 0 && <><strong>Hidden for {role}:</strong><ul>{rv.hidden.map((h) => <li key={h}>{h}</li>)}</ul></>}</div>}
          <div className="canvas desktop"><UISpecView spec={rv ? rv.spec : spec} /></div>
        </>
      )}
    </section>
  )
}

function AccessLens({ model, type, name, screen }: { model: ProjectModel; type: string; name: string; screen?: Screen }) {
  const [view] = useView()
  const open = useOpenEvidence()
  const role = view.role
  const subjects = new Set(type === 'role' ? [] : [name, ...(screen?.entity ? [screen.entity] : [])])
  const perms = (model.permissions ?? []).filter((p) => (type === 'role' ? p.role === name : subjects.has(p.subject)))
  const restr = (model.field_restrictions ?? []).filter((r) => (type === 'role' ? r.role === name : subjects.has(r.entity)))
  const shownP = role ? perms.filter((p) => p.role === role) : perms
  const shownR = role ? restr.filter((r) => r.role === role) : restr
  const hidden = restr.filter((r) => role && r.role === role && r.restriction === 'hidden').map((r) => `${r.entity}.${r.field}`)
  const allowed = new Set(shownP.map((p) => p.action))
  const denied = role ? [...new Set(perms.map((p) => p.action))].filter((a) => !allowed.has(a)) : []
  return (
    <>
      {type !== 'role' && <RoleSelect model={model} />}
      {role && (hidden.length > 0 || denied.length > 0) && (
        <div className="role-note" role="status"><strong>Hidden for {role}:</strong>
          <ul>{hidden.map((h) => <li key={h}>field {h}</li>)}{denied.map((a) => <li key={a}>action {a}</li>)}</ul></div>
      )}
      <h4>Permissions</h4>
      {shownP.length === 0 ? <Empty>No permission rows{role ? ` for ${role}` : ''}.</Empty> : (
        <table className="preview-table"><thead><tr><th>Role</th><th>Subject</th><th>Action</th></tr></thead>
          <tbody>{shownP.map((p) => <tr key={p.id}><td>{p.role}</td><td>{p.subject}</td><td>{p.evidence?.[0] ? <button className="link" onClick={() => open(p.evidence![0]!.id)}>{p.action}</button> : p.action}</td></tr>)}</tbody></table>
      )}
      <h4>Field restrictions</h4>
      {shownR.length === 0 ? <Empty>No field restrictions{role ? ` for ${role}` : ''}.</Empty> : (
        <table className="preview-table"><thead><tr><th>Role</th><th>Field</th><th>Restriction</th></tr></thead>
          <tbody>{shownR.map((r) => <tr key={r.id}><td>{r.role}</td><td>{r.entity}.{r.field}</td><td>{r.restriction} <StatusBadge status={r.status} reason={r.assumption_reason ?? undefined} /></td></tr>)}</tbody></table>
      )}
    </>
  )
}

interface Finding { rule: string; severity: string; subject: string; message: string; recommendation: string }

function RisksLens({ pid, version, names }: { pid: string; version: number; names: string[] }) {
  const arts = useArtifacts(pid, version)
  const sec = useKind(arts.data, 'security_findings')
  const gaps = useGaps(pid, version)
  const mine = (s: string) => names.some((n) => s === n || s.startsWith(n + '.') || s.startsWith(n + '|') || s.includes(`|${n}|`))
  const findings = asRows<Finding>(sec.data?.content, 'findings').filter((f) => mine(f.subject))
  const gs = (gaps.data?.gaps ?? []).filter((g) => mine(g.subject))
  if (sec.isLoading || gaps.isLoading) return <Loading what="Loading risks" />
  return (
    <>
      <h4>Security findings</h4>
      {findings.length ? <ul>{findings.map((f, i) => <li key={i}><StatusBadge status={f.severity} /> <strong>{f.rule}</strong> {f.message} <em>{f.recommendation}</em></li>)}</ul>
        : <Empty>{sec.data ? 'No security findings for this item.' : 'No security review yet. Ask the Security agent, or generate all artifacts.'}</Empty>}
      <h4>Gaps</h4>
      {gs.length ? <ul>{gs.map((g) => <li key={g.id}><StatusBadge status={g.severity} /> {g.message} <span className="muted">{g.hint}</span></li>)}</ul> : <Empty>No gaps for this item.</Empty>}
    </>
  )
}
