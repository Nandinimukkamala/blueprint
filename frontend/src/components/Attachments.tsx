import { useMemo, useState } from 'react'
import type { ColDef } from 'ag-grid-community'
import { useArtifact } from '../hooks/queries'
import { Grid } from './Grid'
import { Mermaid } from './Mermaid'
import { ErrorBox, Loading } from './States'
import { UISpecView } from '../render/Renderer'
import type { Attachment } from '../api/types'

/** Renders the things an agent attached to its answer, each with Open full size, Copy and Download. */
export function Attachments({ items, onOpen }: { items: Attachment[]; onOpen: (artifactId: string) => void }) {
  return <div className="attachments">{items.map((a, i) => <AttachmentView key={`${a.kind}-${a.ref}-${i}`} a={a} onOpen={onOpen} />)}</div>
}

function AttachmentView({ a, onOpen }: { a: Attachment; onOpen: (artifactId: string) => void }) {
  if (a.kind === 'stat') return <Stat a={a} />
  return <ArtifactAttachment a={a} onOpen={onOpen} />
}

function Stat({ a }: { a: Attachment }) {
  const text = `${a.value ?? '?'} ${a.label ?? a.ref}`
  return (
    <figure className="card stat">
      <p className="stat-value" aria-label={text}>{a.value ?? '–'}</p>
      <figcaption className="muted">{a.label ?? a.ref}</figcaption>
      <Actions copyText={text} fileName={`${a.ref}-count.txt`} />
    </figure>
  )
}

function ArtifactAttachment({ a, onOpen }: { a: Attachment; onOpen: (artifactId: string) => void }) {
  const q = useArtifact(a.ref)
  if (q.isLoading) return <Loading what="Loading attachment" />
  if (q.error) return <ErrorBox error={q.error} />
  if (!q.data) return null
  const c = q.data.content as Record<string, unknown>
  const json = JSON.stringify(c, null, 2)
  const name = q.data.name || q.data.kind.replace(/_/g, ' ')
  return (
    <figure className="card attachment">
      <div className="attachment-body">
        {a.kind === 'ui_spec' && <UISpecView spec={c.spec} />}
        {a.kind === 'diagram' && <Mermaid source={String(c.source ?? '')} name={q.data.kind} />}
        {a.kind === 'table' && <CompactTable c={c} label={name} />}
      </div>
      <figcaption className="muted small">{name}{a.kind === 'ui_spec' && c.generated_by ? ` · layout made by ${c.generated_by === 'ai' ? 'AI' : 'a plain fallback'}` : ''}</figcaption>
      <Actions copyText={json} fileName={`${q.data.kind}${q.data.name ? '-' + q.data.name : ''}.json`} onOpen={() => onOpen(a.ref)} />
    </figure>
  )
}

/** First array of objects in the artifact, shown with its scalar columns. */
function CompactTable({ c, label }: { c: Record<string, unknown>; label: string }) {
  const rows = useMemo(() => {
    const arr = Object.values(c).find((v) => Array.isArray(v) && v.length > 0 && typeof v[0] === 'object')
    return (arr as Record<string, unknown>[] | undefined) ?? []
  }, [c])
  const cols = useMemo<ColDef<Record<string, unknown>>[]>(() => {
    const first = rows[0] ?? {}
    return Object.keys(first).filter((k) => typeof first[k] !== 'object').slice(0, 6).map((k) => ({ headerName: k.replace(/_/g, ' '), field: k }))
  }, [rows])
  if (!rows.length) return <p className="muted">Nothing to show.</p>
  return <Grid rows={rows} columns={cols} label={label} height={Math.min(260, 48 + rows.length * 32)} />
}

function Actions({ copyText, fileName, onOpen }: { copyText: string; fileName?: string; onOpen?: () => void }) {
  const [copied, setCopied] = useState(false)
  const copy = async () => { try { await navigator.clipboard.writeText(copyText); setCopied(true); setTimeout(() => setCopied(false), 1500) } catch { /* clipboard blocked */ } }
  const download = () => {
    const url = URL.createObjectURL(new Blob([copyText], { type: 'text/plain' }))
    const el = document.createElement('a'); el.href = url; el.download = fileName ?? 'attachment.json'; el.click(); URL.revokeObjectURL(url)
  }
  return (
    <div className="row">
      {onOpen && <button onClick={onOpen}>Open full size</button>}
      <button onClick={copy}>{copied ? 'Copied' : 'Copy'}</button>
      {fileName && <button onClick={download}>Download</button>}
    </div>
  )
}
