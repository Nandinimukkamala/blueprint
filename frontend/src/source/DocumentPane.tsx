import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { api } from '../api/client'
import type { AnnotationSpan, ManualItem, ProjectModel } from '../api/types'
import { useAnnotations, useDocContent, useDocuments } from '../hooks/queries'
import { Empty, ErrorBox, Loading, StatusBadge } from '../components/States'
import { segments, primary, selectionIn, type Gap } from './docText'
import { indexModel, parseKey, type Info } from './modelIndex'

const TYPES = ['entity', 'field', 'role', 'screen', 'permission', 'field_restriction', 'relationship', 'module']
const label = (t: string) => t.replace('_', ' ')
const GAP_HELP = 'A sentence with a word like must, shall, can or only that no highlighted item covers. A word list, not understanding: it can miss rules and flag harmless sentences.'

interface Pending { chunkId: string; start: number; end: number; text: string }
interface Target { chunkId: string; ev?: string; key?: string; focus?: boolean; n: number }

/** Renders a chunk only while it is near the viewport; a placeholder keeps its height otherwise. */
function Lazy({ id, force, children }: { id: string; force: boolean; children: ReactNode }) {
  const ref = useRef<HTMLDivElement>(null)
  const [h, setH] = useState(80)
  const [vis, setVis] = useState(typeof IntersectionObserver === 'undefined')
  useEffect(() => {
    if (typeof IntersectionObserver === 'undefined' || !ref.current) return
    const io = new IntersectionObserver(([e]) => {
      if (!e) return
      if (!e.isIntersecting && ref.current && ref.current.offsetHeight > 0) setH(ref.current.offsetHeight)
      setVis(e.isIntersecting)
    }, { rootMargin: '800px 0px' })
    io.observe(ref.current)
    return () => io.disconnect()
  }, [])
  const show = vis || force
  return <div ref={ref} data-chunk-wrap={id} style={show ? undefined : { minHeight: h }}>{show && children}</div>
}

export function DocumentPane({ pid, version, model, item, onSelect, docId, onDoc, live }: {
  pid: string; version: number; model: ProjectModel; item: string
  live?: Record<string, AnnotationSpan[]> // read-only highlights from a running analysis, by chunk id
  onSelect: (item: string) => void; docId: string; onDoc: (id: string) => void
}) {
  const qc = useQueryClient()
  const docs = useDocuments(pid)
  const parsed = (docs.data ?? []).filter((d) => d.status === 'parsed')
  const cur = parsed.find((d) => d.id === docId) ?? parsed[0]
  const content = useDocContent(cur?.id ?? null)
  const ann = useAnnotations(pid, version, !live)
  const info = useMemo(() => indexModel(model), [model])
  const root = useRef<HTMLDivElement>(null)
  const nonce = useRef(0)
  const [picked, setPicked] = useState('') // the item last chosen inside the pane: no need to scroll to it
  const [filter, setFilter] = useState('')
  const [hover, setHover] = useState<{ x: number; y: number; spans: AnnotationSpan[] } | null>(null)
  const [pending, setPending] = useState<Pending | null>(null)
  const [gapPop, setGapPop] = useState<Pending | null>(null)
  const [form, setForm] = useState<string | null>(null)
  const [manual, setManual] = useState<Target | null>(null) // set by n / p and "jump to first mention"
  const [cursor, setCursor] = useState(-1)

  const annDoc = ann.data?.documents.find((d) => d.document_id === cur?.id)
  const spansOf = (chunkId: string) => [...(annDoc?.chunks.find((c) => c.chunk_id === chunkId)?.spans ?? []), ...(live?.[chunkId] ?? [])].filter((s) => !filter || s.subject_type === filter)
  const gapsOf = (chunkId: string): Gap[] => (ann.data?.possible_gaps ?? []).filter((g) => g.chunk_id === chunkId)
  const infoOf = (s: AnnotationSpan): Info => info.get(s.subject_id) ?? { key: `${s.subject_type}:${s.subject_id}`, type: s.subject_type, name: s.subject_id, status: s.status, reason: '' }

  // every located span of this document in reading order, for n / p
  const flat = [...(annDoc?.chunks ?? [])].sort((a, b) => a.ordinal - b.ordinal)
    .flatMap((c) => c.spans.filter((s) => s.start !== null && (!filter || s.subject_type === filter)).sort((a, b) => a.start! - b.start!).map((s) => ({ chunkId: c.chunk_id, s })))

  const firstMention = (key: string): (Target & { docId: string }) | null => {
    for (const d of ann.data?.documents ?? []) for (const c of [...d.chunks].sort((a, b) => a.ordinal - b.ordinal)) {
      const s = c.spans.filter((x) => x.start !== null && infoOf(x).key === key).sort((a, b) => a.start! - b.start!)[0]
      if (s) return { docId: d.document_id, chunkId: c.chunk_id, ev: s.evidence_id, n: 0 }
    }
    return null
  }
  // selecting an item elsewhere (graph, list, URL) brings its first mention into view
  const mention = item && item !== picked ? firstMention(item) : null
  const target: Target | null = mention ?? manual
  useEffect(() => { if (mention && mention.docId !== cur?.id) onDoc(mention.docId) }, [mention?.docId, cur?.id]) // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    if (!target || !content.data || !root.current) return
    const t = setTimeout(() => {
      const el = [...root.current!.querySelectorAll<HTMLElement>('[data-ev]')].find((e) => e.dataset.ev === target.ev)
      const wrap = [...root.current!.querySelectorAll<HTMLElement>('[data-chunk-wrap]')].find((e) => e.dataset.chunkWrap === target.chunkId)
      ;(el ?? wrap)?.scrollIntoView?.({ block: 'center' })
      if (el && target.focus) el.focus({ preventScroll: true })
    }, 0)
    return () => clearTimeout(t)
  }, [target?.ev, target?.chunkId, target?.n, content.data]) // eslint-disable-line react-hooks/exhaustive-deps

  const pick = (key: string) => { setPicked(key); onSelect(key) }
  const step = (d: 1 | -1) => {
    if (!flat.length) return
    const i = Math.min(flat.length - 1, Math.max(0, cursor + d))
    const { chunkId, s } = flat[i]!
    setCursor(i)
    pick(infoOf(s).key)
    setManual({ chunkId, ev: s.evidence_id, focus: true, n: ++nonce.current })
  }
  const onKey = (e: React.KeyboardEvent) => {
    const t = e.target as HTMLElement
    if (t !== root.current && !t.dataset.ev) return
    if (e.key === 'n') step(1)
    else if (e.key === 'p') step(-1)
  }
  const refreshModel = async () => {
    await Promise.all([qc.invalidateQueries({ queryKey: ['model', pid] }), qc.invalidateQueries({ queryKey: ['annotations', pid] }), qc.invalidateQueries({ queryKey: ['gaps', pid] })])
  }
  const grab = () => { if (root.current && !live) { const s = selectionIn(root.current); if (s) { setPending(s); setForm(null); setGapPop(null) } } }

  if (docs.isLoading || ann.isLoading) return <Loading what="Loading source document" />
  if (docs.error || ann.error) return <ErrorBox error={docs.error ?? ann.error} onRetry={() => { void docs.refetch(); void ann.refetch() }} />
  if (!cur) return <Empty>No parsed documents yet.</Empty>

  const selInfo = [...info.values()].find((i) => i.key === item)
  const card = hover && (
    <div role="tooltip" className="ann-card" style={{ left: hover.x, top: hover.y }}>
      {hover.spans.map((s) => {
        const i = infoOf(s)
        return <p key={s.evidence_id + i.key}><strong>{label(i.type)}</strong> {i.name} <StatusBadge status={i.status} reason={i.reason} />{i.reason && <span className="muted"> {i.reason}</span>}</p>
      })}
    </div>
  )
  return (
    <div className="source">
      <div className="row between">
        <div className="row">
          <label htmlFor="src-doc">Document</label>
          <select id="src-doc" value={cur.id} onChange={(e) => onDoc(e.target.value)}>{parsed.map((d) => <option key={d.id} value={d.id}>{d.filename}</option>)}</select>
          <label htmlFor="src-type">Show</label>
          <select id="src-type" value={filter} onChange={(e) => { setFilter(e.target.value); setCursor(-1) }}>
            <option value="">all highlights</option>{TYPES.map((t) => <option key={t} value={t}>{label(t)}</option>)}
          </select>
        </div>
        <span className="muted small">{flat.length} highlights · keys n / p</span>
      </div>
      {selInfo && <p className="small" role="status">Selected: {label(selInfo.type)} <strong>{selInfo.name}</strong> <button className="link" onClick={() => { const f = firstMention(item); if (f) { if (f.docId !== cur.id) onDoc(f.docId); setManual({ ...f, n: ++nonce.current }) } }}>jump to first mention</button></p>}
      <div ref={root} className="source-text" tabIndex={0} role="region" aria-label="Source document" onKeyDown={onKey} onMouseUp={grab} onKeyUp={(e) => { if (e.shiftKey) grab() }} onMouseLeave={() => setHover(null)}>
        {content.isLoading && <Loading what="Loading document" />}
        {content.error != null && <ErrorBox error={content.error} onRetry={() => void content.refetch()} />}
        {content.data?.chunks.map((c) => {
          const gaps = gapsOf(c.id)
          const segs = segments(c.text, spansOf(c.id), gaps)
          return (
            <Lazy key={c.id} id={c.id} force={target?.chunkId === c.id}>
              <div className="chunk" data-chunk={c.id}>
                {c.heading_path && <div className="chunk-head muted small">{c.heading_path}</div>}
                <div className="chunk-body">
                  {segs.map((g) => {
                    const p = primary(g.spans)
                    const flag = g.gap && g.end === g.gap.end && (
                      <button key={`gap${g.start}`} className="gap-btn" aria-label="Possible gap: nothing in the model covers this sentence" title={GAP_HELP}
                        onClick={() => { setGapPop({ chunkId: c.id, start: g.gap!.start, end: g.gap!.end, text: Array.from(c.text).slice(g.gap!.start, g.gap!.end).join('') }); setPending(null); setForm(null) }}>?</button>
                    )
                    if (!p) return <span key={g.start} data-start={g.start} className={g.gap ? 'gap-seg' : undefined}>{g.text}{flag}</span>
                    const i = infoOf(p)
                    const show = (el: HTMLElement) => { const r = el.getBoundingClientRect(); setHover({ x: Math.min(r.left, window.innerWidth - 340), y: r.bottom + 4, spans: g.spans }) }
                    return (
                      <span key={g.start} data-start={g.start} data-ev={p.evidence_id} data-subject={i.key} role="button" tabIndex={0}
                        className={`ann ann-${p.subject_type}${i.status === 'assumed' ? ' assumed' : ''}${i.key === item ? ' sel' : ''}`}
                        aria-label={`${label(i.type)} ${i.name}, ${i.status}`}
                        onClick={() => pick(i.key)} onKeyDown={(e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); pick(i.key) } }}
                        onMouseEnter={(e) => show(e.currentTarget)} onFocus={(e) => show(e.currentTarget)} onBlur={() => setHover(null)} onMouseLeave={() => setHover(null)}>{g.text}</span>
                    )
                  })}
                </div>
              </div>
            </Lazy>
          )
        })}
      </div>
      {card}
      {gapPop && (
        <div className="card" role="dialog" aria-label="Possible gap">
          <p><strong>Possible gap.</strong> <span className="muted small">{GAP_HELP}</span></p>
          <blockquote>{gapPop.text}</blockquote>
          <div className="row">
            <button className="primary" onClick={() => { setPending(gapPop); setGapPop(null); setForm('entity') }}>Create item from this sentence</button>
            <button onClick={() => { void api.dismissGap(pid, { chunk_id: gapPop.chunkId, start: gapPop.start, end: gapPop.end }).then(() => qc.invalidateQueries({ queryKey: ['annotations', pid] })); setGapPop(null) }}>Dismiss</button>
            <button onClick={() => setGapPop(null)}>Close</button>
          </div>
        </div>
      )}
      {pending && (
        <SelectionBar key={`${pending.chunkId}:${pending.start}:${pending.end}`} pid={pid} model={model} pending={pending} item={item} form={form} setForm={setForm} onDone={async (key) => { await refreshModel(); setPending(null); setForm(null); window.getSelection()?.removeAllRanges(); if (key) onSelect(key) }} onCancel={() => { setPending(null); setForm(null) }} />
      )}
    </div>
  )
}

const KINDS: [string, string][] = [['entity', 'entity'], ['field', 'field'], ['role', 'role'], ['rule', 'rule'], ['restriction', 'restriction']]

function SelectionBar({ pid, model, pending, item, form, setForm, onDone, onCancel }: {
  pid: string; model: ProjectModel; pending: Pending; item: string; form: string | null
  setForm: (f: string | null) => void; onDone: (selectKey?: string) => Promise<void>; onCancel: () => void
}) {
  const ents = (model.entities ?? []).map((e) => e.name)
  const roles = (model.roles ?? []).map((r) => r.name)
  const parsed = parseKey(item)
  const quote = pending.text.length > 80 ? pending.text.slice(0, 80) + '…' : pending.text
  const [name, setName] = useState(() => pending.text.replace(/\s+/g, ' ').slice(0, 40))
  const [entity, setEntity] = useState(parsed?.type === 'entity' ? parsed.name : ents[0] ?? '')
  const [role, setRole] = useState(roles[0] ?? '')
  const [value, setValue] = useState('')
  const [action, setAction] = useState('')
  const [subject, setSubject] = useState(ents[0] ?? '')
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState<unknown>(null)
  const sel = { chunk_id: pending.chunkId, start: pending.start, end: pending.end }

  const build = (): { m: ManualItem; select?: string } | null => {
    const n = name.trim()
    switch (form) {
      case 'attach': return parsed ? { m: { action: 'attach', subject_type: parsed.type, name: parsed.name, selection: sel } } : null
      case 'entity': return n ? { m: { action: 'add', subject_type: 'entity', name: n, selection: sel }, select: `entity:${n}` } : null
      case 'role': return n ? { m: { action: 'add', subject_type: 'role', name: n, selection: sel }, select: `role:${n}` } : null
      case 'field': return n && entity ? { m: { action: 'add', subject_type: 'field', name: `${entity}.${n}`, new_value: value || 'string', selection: sel }, select: `entity:${entity}` } : null
      case 'rule': return role && subject && action.trim() ? { m: { action: 'add', subject_type: 'permission', name: [role, 'entity', subject, action.trim()].join('|'), selection: sel } } : null
      case 'restriction': return role && entity && n ? { m: { action: 'add', subject_type: 'field_restriction', name: `${role}|${entity}.${n}`, new_value: value || 'hidden', selection: sel } } : null
    }
    return null
  }
  const b = build()
  const submit = async () => {
    if (!b) return
    setBusy(true); setErr(null)
    try { await api.addManual(pid, b.m); await onDone(b.select) } catch (e) { setErr(e) } finally { setBusy(false) }
  }
  const pickSelect = (v: string, set: (s: string) => void, opts: string[], id: string, text: string) => (
    <><label htmlFor={id}>{text}</label><select id={id} value={v} onChange={(e) => set(e.target.value)}>{opts.map((o) => <option key={o}>{o}</option>)}</select></>
  )
  return (
    <div className="card selection-bar" role="region" aria-label="Selected text">
      <p>Selected: <q>{quote}</q></p>
      <div className="row" role="group" aria-label="Use this text">
        {KINDS.map(([k, l]) => <button key={k} aria-pressed={form === k} onClick={() => { setForm(k); setErr(null) }}>Add as {l}</button>)}
        <button disabled={!parsed} title={parsed ? '' : 'Select an item first'} aria-pressed={form === 'attach'} onClick={() => { setForm('attach'); setErr(null) }}>Attach as evidence{parsed ? ` to ${parsed.name}` : ''}</button>
        <button onClick={onCancel}>Cancel</button>
      </div>
      {form && form !== 'attach' && (
        <div className="row">
          {(form === 'entity' || form === 'role' || form === 'field' || form === 'restriction') && (
            <><label htmlFor="m-name">{form === 'field' || form === 'restriction' ? 'Field name' : 'Name'}</label><input id="m-name" value={name} onChange={(e) => setName(e.target.value)} maxLength={120} /></>
          )}
          {(form === 'field' || form === 'restriction') && pickSelect(entity, setEntity, ents, 'm-entity', 'Entity')}
          {(form === 'rule' || form === 'restriction') && pickSelect(role, setRole, roles, 'm-role', 'Role')}
          {form === 'rule' && <>{pickSelect(subject, setSubject, ents, 'm-subject', 'Entity')}<label htmlFor="m-action">Action</label><input id="m-action" placeholder="view, approve, …" value={action} onChange={(e) => setAction(e.target.value)} /></>}
          {form === 'field' && pickSelect(value || 'string', setValue, ['string', 'int', 'decimal', 'bool', 'date', 'datetime', 'enum', 'reference'], 'm-type', 'Type')}
          {form === 'restriction' && pickSelect(value || 'hidden', setValue, ['hidden', 'readonly'], 'm-restriction', 'Restriction')}
        </div>
      )}
      {form && <div className="row"><button className="primary" disabled={!b || busy} onClick={() => void submit()}>{busy ? 'Saving…' : form === 'attach' ? 'Attach' : 'Add'}</button></div>}
      {err != null && <ErrorBox error={err} />}
    </div>
  )
}
