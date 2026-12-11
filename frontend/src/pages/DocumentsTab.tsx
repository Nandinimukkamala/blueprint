import { useRef, useState, type DragEvent } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { api, uploadDocument } from '../api/client'
import { keys, useChunks, useDocuments } from '../hooks/queries'
import { Empty, ErrorBox, Loading, StatusBadge } from '../components/States'
import { Onboarding } from '../components/Onboarding'

interface Upload { name: string; pct: number; error?: string }

export function DocumentsTab({ pid, onSampleStarted }: { pid: string; onSampleStarted: (jobId: string) => void }) {
  const q = useDocuments(pid)
  const qc = useQueryClient()
  const input = useRef<HTMLInputElement>(null)
  const [uploads, setUploads] = useState<Upload[]>([])
  const [over, setOver] = useState(false)
  const [preview, setPreview] = useState<string | null>(null)

  const del = useMutation({
    mutationFn: (id: string) => api.deleteDocument(id),
    onSuccess: () => void qc.invalidateQueries({ queryKey: keys.documents(pid) }),
  })

  const upload = async (files: FileList | File[]) => {
    for (const f of Array.from(files)) {
      setUploads((u) => [...u, { name: f.name, pct: 0 }])
      const set = (patch: Partial<Upload>) => setUploads((u) => u.map((x) => (x.name === f.name ? { ...x, ...patch } : x)))
      try {
        await uploadDocument(pid, f, (pct) => set({ pct }))
        set({ pct: 100 })
        setUploads((u) => u.filter((x) => x.name !== f.name))
      } catch (e) {
        set({ error: e instanceof Error ? e.message : 'upload failed' })
      }
      void qc.invalidateQueries({ queryKey: keys.documents(pid) })
    }
  }

  const drop = (e: DragEvent) => { e.preventDefault(); setOver(false); if (e.dataTransfer.files.length) void upload(e.dataTransfer.files) }

  return (
    <div>
      {q.data?.length === 0 && uploads.length === 0 && <Onboarding pid={pid} onStarted={onSampleStarted} />}
      <div className={`dropzone${over ? ' over' : ''}`} onDragOver={(e) => { e.preventDefault(); setOver(true) }} onDragLeave={() => setOver(false)} onDrop={drop}>
        <p>Drag documents here (PDF, DOCX, PPTX, Markdown or text)</p>
        <input ref={input} id="file" type="file" multiple accept=".pdf,.docx,.pptx,.md,.txt" className="sr-only"
          onChange={(e) => { if (e.target.files) void upload(e.target.files); e.target.value = '' }} />
        <label htmlFor="file" className="button">Choose files</label>
      </div>
      {uploads.map((u, i) => (
        <div key={i} className="row">
          <span>{u.name}</span>
          {u.error
            ? <><span role="alert" className="error">{u.error}</span><button onClick={() => setUploads((x) => x.filter((_, j) => j !== i))}>Dismiss</button></>
            : <progress value={u.pct} max={100} aria-label={`Uploading ${u.name}`} />}
        </div>
      ))}
      {q.isLoading && <Loading what="Loading documents" />}
      {q.error && <ErrorBox error={q.error} />}
            {del.error && <ErrorBox error={del.error} />}
      <ul className="list">
        {q.data?.map((d) => (
          <li key={d.id}>
            <div className="row between">
              <div>
                <strong>{d.filename}</strong> <StatusBadge status={d.status} />
                <div className="muted small">{(d.size_bytes / 1024).toFixed(1)} KB · {new Date(d.created_at).toLocaleString()}</div>
                {d.error && <div role="alert" className="error small">{d.error}</div>}
              </div>
              <div className="row">
                {d.status === 'parsed' && <button aria-expanded={preview === d.id} onClick={() => setPreview(preview === d.id ? null : d.id)}>{preview === d.id ? 'Hide chunks' : 'Preview chunks'}</button>}
                <button disabled={del.isPending} onClick={() => { if (confirm(`Delete ${d.filename}?`)) del.mutate(d.id) }}>Delete</button>
              </div>
            </div>
            {preview === d.id && <ChunkPreview docId={d.id} />}
          </li>
        ))}
      </ul>
    </div>
  )
}

function ChunkPreview({ docId }: { docId: string }) {
  const q = useChunks(docId)
  if (q.isLoading) return <Loading what="Loading chunks" />
  if (q.error) return <ErrorBox error={q.error} />
  if (!q.data?.length) return <Empty>This document has no chunks.</Empty>
  return (
    <ol className="chunks">
      {q.data.slice(0, 50).map((c) => (
        <li key={c.id}><div className="muted small">{c.heading_path || 'No heading'}{c.page != null ? ` · page ${c.page}` : ''}</div><div>{c.text.slice(0, 400)}{c.text.length > 400 ? '…' : ''}</div></li>
      ))}
      {q.data.length > 50 && <li className="muted">…and {q.data.length - 50} more chunks</li>}
    </ol>
  )
}
