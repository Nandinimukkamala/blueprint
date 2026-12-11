import { useState } from 'react'
import { useView } from '../shared/viewState'
import { useArtifact, useArtifacts, useModel } from '../hooks/queries'
import { Empty, ErrorBox, Loading, StatusBadge } from '../components/States'
import { useOpenEvidence } from '../components/EvidenceDrawer'
import { UISpecView, type UISpec } from '../render/Renderer'
import { viewAs } from '../render/roleView'
import type { ArtifactInfo, Screen } from '../api/types'

const specOf = (content: unknown): unknown => (content as { spec?: unknown } | null)?.spec

/** A small, non-interactive preview: the real renderer drawn at full size and scaled down. */
function Thumb({ id }: { id: string }) {
  const a = useArtifact(id)
  if (a.isLoading) return <div className="thumb skeleton" />
  if (a.error) return <div className="thumb muted">Could not load</div>
  return <div className="thumb" aria-hidden="true" {...{ inert: "" }}><div className="thumb-inner"><UISpecView spec={specOf(a.data?.content)} /></div></div>
}

export function ScreensTab({ pid, version }: { pid: string; version: number }) {
  const model = useModel(pid, version)
  const arts = useArtifacts(pid, version)
  const [view, setView] = useView()
  const sel = view.item.startsWith('screen:') ? view.item.slice(7) : null
  const setSel = (n: string | null) => setView({ item: n ? `screen:${n}` : '' })
  if (model.isLoading || arts.isLoading) return <Loading what="Loading screens" />
  if (model.error) return <ErrorBox error={model.error} onRetry={() => void model.refetch()} />
  const screens = model.data?.screens ?? []
  if (screens.length === 0) return <Empty>No screens were found yet. Run an analysis first.</Empty>
  const byName = new Map<string, ArtifactInfo>((arts.data ?? []).filter((a) => a.kind === 'ui_spec').map((a) => [a.name, a]))
  const chosen = screens.find((s) => s.name === sel)
  if (chosen) return <Canvas pid={pid} version={version} screen={chosen} art={byName.get(chosen.name)} onBack={() => setSel(null)} />
  return (
    <ul className="gallery" aria-label="Screens">
      {screens.map((s) => {
        const a = byName.get(s.name)
        return (
          <li key={s.id}>
            <button className="shot" onClick={() => setSel(s.name)} aria-label={`Open ${s.name}`}>
              {a ? <Thumb id={a.id} /> : <div className="thumb muted">No preview yet</div>}
              <span className="shot-name">{s.name} <StatusBadge status={s.status} /></span>
              <span className="muted small">{s.kind}{s.module ? ` · ${s.module}` : ''}</span>
            </button>
          </li>
        )
      })}
    </ul>
  )
}

type Side = 'Fields' | 'Sources' | 'JSON'
const SIDES: Side[] = ['Fields', 'Sources', 'JSON']

function Canvas({ pid, version, screen, art, onBack }: { pid: string; version: number; screen: Screen; art?: ArtifactInfo; onBack: () => void }) {
  const model = useModel(pid, version)
  const a = useArtifact(art?.id ?? null)
  const open = useOpenEvidence()
  const [device, setDevice] = useState<'desktop' | 'tablet'>('desktop')
  const [view, setView] = useView()
  const role = view.role
  const setRole = (r: string) => setView({ role: r }, true)
  const [side, setSide] = useState<Side>('Fields')
  const roles = model.data?.roles ?? []
  const saved = specOf(a.data?.content) as UISpec | undefined
  const [draft, setDraft] = useState<string | null>(null) // text typed in the JSON tab; null = untouched
  const [edited, setEdited] = useState<UISpec | null>(null) // last draft that parsed to a usable spec
  const [parseErr, setParseErr] = useState('')
  const spec = edited ?? saved
  const edit = (text: string) => {
    setDraft(text)
    try {
      const v = JSON.parse(text) as Partial<UISpec> | null
      if (!v || typeof v !== 'object' || !Array.isArray(v.layout)) throw new Error('a spec needs a "layout" list')
      setEdited(v as UISpec); setParseErr('')
    } catch (e) { setParseErr(e instanceof Error ? e.message : 'not valid JSON') }
  }
  const reset = () => { setDraft(null); setEdited(null); setParseErr('') }
  const rv = spec && Array.isArray(spec.layout) ? viewAs(spec, screen, role, role ? model.data?.permissions : null, model.data?.field_restrictions) : null
  return (
    <div>
      <div className="row between">
        <button onClick={onBack}>← All screens</button>
        <div className="row">
          <div role="group" aria-label="Device width" className="row">
            {(['desktop', 'tablet'] as const).map((d) => <button key={d} aria-pressed={device === d} onClick={() => setDevice(d)}>{d}</button>)}
          </div>
          <label htmlFor="view-as">View as</label>
          <select id="view-as" value={role} onChange={(e) => setRole(e.target.value)}>
            <option value="">everyone</option>
            {roles.map((r) => <option key={r.id} value={r.name}>{r.name}</option>)}
          </select>
        </div>
      </div>
      <h2>{screen.name}</h2>
      <div className="canvas-wrap">
        <div className={`canvas ${device}`}>
          {!art ? <Empty>No preview for this screen yet. Ask the Frontend agent to show it, or generate artifacts.</Empty>
            : a.isLoading ? <Loading what="Loading preview" />
            : a.error ? <ErrorBox error={a.error} />
            : <UISpecView spec={rv ? rv.spec : spec} />}
        </div>
        <aside className="side" aria-label="Screen details">
          {rv && role && (
            <div className="role-note" role="status">
              <p>{rv.note}</p>
              {rv.hidden.length > 0 && <><strong>Hidden for {role}:</strong><ul>{rv.hidden.map((h) => <li key={h}>{h}</li>)}</ul></>}
            </div>
          )}
          <div role="group" aria-label="Panel" className="row">
            {SIDES.map((x) => <button key={x} aria-pressed={side === x} onClick={() => setSide(x)}>{x}</button>)}
          </div>
          {side === 'Fields' && (screen.fields?.length ? (
            <table className="preview-table">
              <thead><tr><th>Label</th><th>Field</th><th>Widget</th></tr></thead>
              <tbody>{screen.fields.map((f, i) => <tr key={i}><td>{f.label}{f.required ? ' *' : ''}</td><td>{f.entity_field}</td><td>{f.widget}</td></tr>)}</tbody>
            </table>
          ) : <Empty>No fields recorded.</Empty>)}
          {side === 'Sources' && ((screen.evidence?.length ?? 0) > 0
            ? <ul>{screen.evidence!.map((e, i) => <li key={`${e.id}-${i}`}><button className="link" onClick={() => open(e.id)}>“{e.quote.length > 120 ? e.quote.slice(0, 120) + '…' : e.quote}”</button></li>)}</ul>
            : <Empty>No quote recorded for this screen.</Empty>)}
          {side === 'JSON' && (spec ? (
            <div>
              <label htmlFor="spec-json" className="muted small">Edit the layout; the preview updates as you type. Edits are not saved.</label>
              <textarea id="spec-json" className="json" rows={18} spellCheck={false} value={draft ?? JSON.stringify(rv && role ? rv.spec : spec, null, 2)} onChange={(e) => edit(e.target.value)} aria-invalid={!!parseErr} aria-describedby="spec-err" />
              <p id="spec-err" role="status" className={parseErr ? 'error' : 'muted small'}>{parseErr ? `Not applied yet: ${parseErr}` : edited ? 'Showing your edits.' : ''}</p>
              {edited && <button onClick={reset}>Reset to saved</button>}
            </div>
          ) : <pre className="json" tabIndex={0}>{JSON.stringify(screen, null, 2)}</pre>)}
        </aside>
      </div>
    </div>
  )
}
