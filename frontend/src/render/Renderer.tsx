import type { ReactNode } from 'react'

// Pure mapping from a UI spec (JSON from the model) to inert preview components.
// Nothing here executes or injects HTML from the spec: every value is rendered as text.

export interface UIColumn { label: string; widget: string; entity_field?: string; custom?: boolean }
export interface UIField extends UIColumn { required?: boolean; readonly?: boolean }
export type Block = { type: string; title?: string } & Record<string, unknown>
export interface UISpec { screen: string; title: string; layout: Block[] }

const arr = <T,>(v: unknown): T[] => (Array.isArray(v) ? (v as T[]) : [])
const text = (v: unknown): string => (typeof v === 'string' ? v : '')

function Assumed({ custom }: { custom?: boolean }) {
  return custom ? <span className="badge assumed" title="Not in the project model: suggested by the layout">assumed</span> : null
}

function Control({ f }: { f: UIField }) {
  const id = `ctl-${Math.abs(hash(f.label + f.entity_field))}`
  const common = { id, disabled: true, readOnly: true, required: !!f.required }
  switch (f.widget) {
    case 'textarea': return <textarea {...common} rows={3} />
    case 'select': return <select {...common}><option>Select…</option></select>
    case 'checkbox': return <input {...common} type="checkbox" />
    case 'number': case 'decimal': return <input {...common} type="number" />
    case 'date': return <input {...common} type="date" />
    default: return <input {...common} type="text" placeholder={f.widget === 'readonly' || f.readonly ? 'read-only' : ''} />
  }
}

function hash(s: string): number {
  let h = 0
  for (const c of s) h = (h * 31 + c.charCodeAt(0)) | 0
  return h
}

function Field({ f }: { f: UIField }) {
  const id = `ctl-${Math.abs(hash(f.label + f.entity_field))}`
  return (
    <div className="field">
      <label htmlFor={id}>{f.label}{f.required ? <span aria-label="required"> *</span> : null} <Assumed custom={f.custom} /></label>
      <Control f={f} />
    </div>
  )
}

function Table({ cols, extra }: { cols: UIColumn[]; extra?: ReactNode }) {
  return (
    <table className="preview-table">
      <thead><tr>{cols.map((c, i) => <th key={i}>{c.label} <Assumed custom={c.custom} /></th>)}</tr></thead>
      <tbody><tr>{cols.map((_, i) => <td key={i} className="muted">—</td>)}</tr></tbody>
      {extra}
    </table>
  )
}

function Section({ b }: { b: Block }) {
  const cols = Math.min(Math.max(Number(b.columns) || 1, 1), 4)
  return <div className="grid" style={{ gridTemplateColumns: `repeat(${cols}, minmax(0, 1fr))` }}>{arr<UIField>(b.fields).map((f, i) => <Field key={i} f={f} />)}</div>
}

function LinesTable({ b }: { b: Block }) {
  const cols = arr<UIColumn>(b.columns)
  const totals = arr<string>(b.totals)
  return (
    <>
      <Table cols={cols} />
      {totals.length > 0 && <p className="totals">{totals.map((t, i) => <span key={i}>{t}: <b>—</b></span>)}</p>}
    </>
  )
}

function Kpis({ b }: { b: Block }) {
  return (
    <div className="kpis">
      {arr<{ label: string; hint?: string }>(b.cards).map((c, i) => (
        <div className="kpi" key={i}><div className="muted">{c.label}</div><div className="kpi-value">—</div>{c.hint && <div className="muted small">{c.hint}</div>}</div>
      ))}
    </div>
  )
}

function Chart({ b }: { b: Block }) {
  const bars = [40, 70, 55, 90, 30]
  return (
    <figure>
      <svg viewBox="0 0 200 80" role="img" aria-label={`${text(b.chart_type) || 'chart'} chart placeholder`} className="chart">
        {text(b.chart_type) === 'line'
          ? <polyline fill="none" stroke="currentColor" strokeWidth="2" points={bars.map((v, i) => `${10 + i * 45},${75 - v * 0.7}`).join(' ')} />
          : bars.map((v, i) => <rect key={i} x={10 + i * 38} y={75 - v * 0.7} width="26" height={v * 0.7} fill="currentColor" opacity="0.55" />)}
      </svg>
      <figcaption className="muted small">Placeholder shape, no data. Series: {arr<string>(b.series).join(', ')}</figcaption>
    </figure>
  )
}

function DataTable({ b }: { b: Block }) {
  return (
    <>
      {arr<{ label: string; widget: string }>(b.filters).length > 0 && (
        <div className="row">{arr<{ label: string; widget: string }>(b.filters).map((f, i) => <Field key={i} f={f} />)}</div>
      )}
      <Table cols={arr<UIColumn>(b.columns)} />
    </>
  )
}

function Actions({ b }: { b: Block }) {
  return (
    <div className="row">
      {arr<{ label: string; role?: string }>(b.actions).map((a, i) => (
        <button key={i} disabled title={a.role ? `Only for ${a.role}` : undefined}>{a.label}{a.role ? ` (${a.role})` : ''}</button>
      ))}
    </div>
  )
}

const BLOCKS: Record<string, (p: { b: Block }) => ReactNode> = {
  section: Section, lines_table: LinesTable, kpi_cards: Kpis, chart: Chart, data_table: DataTable, action_bar: Actions,
}

export function RenderBlock({ b }: { b: Block }) {
  const C = Object.hasOwn(BLOCKS, b.type) ? BLOCKS[b.type] : undefined
  if (!C) return <p role="note" className="unsupported">Unsupported block type: “{String(b.type)}”</p>
  return (
    <section className="block" aria-label={b.title || b.type}>
      {b.title && <h3>{b.title}</h3>}
      <C b={b} />
    </section>
  )
}

/** Draws a whole screen. A malformed spec shows a message instead of crashing. */
export function UISpecView({ spec }: { spec: unknown }) {
  const s = spec as Partial<UISpec> | null
  if (!s || typeof s !== 'object' || !Array.isArray(s.layout)) return <p role="alert" className="error">This UI spec is not valid.</p>
  return (
    <div className="ui-preview">
      <h2>{text(s.title) || text(s.screen)}</h2>
      {s.layout.map((b, i) => <RenderBlock key={i} b={b as Block} />)}
    </div>
  )
}
