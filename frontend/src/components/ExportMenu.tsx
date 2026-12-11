import { useState } from 'react'
import { api } from '../api/client'
import { download, type Endpoint } from '../export/exports'
import { runExport } from '../export/run'
import { ErrorBox } from './States'

/** Builds the downloads in the browser from the stored artifacts and model. Nothing here asks the model for anything. */
export function ExportMenu({ pid, version, name }: { pid: string; version: number; name: string }) {
  const [err, setErr] = useState<unknown>(null)
  const [busy, setBusy] = useState(false)
  const slug = name.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '') || 'project'

  async function files(zip: boolean) {
    const [m, arts, base] = await Promise.all([api.model(pid, version || undefined), api.artifacts(pid, version || undefined), api.baseline(pid)])
    const ddl = arts.find((a) => a.kind === 'ddl'); const ep = arts.find((a) => a.kind === 'endpoints')
    return runExport({
      name, slug, model: m, zip,
      baseline: base ? `Approved baseline: Analysis ${base.version}, approved ${base.approved_at.slice(0, 10)}${base.note ? ` (${base.note})` : ''}` : undefined,
      ddl: ddl ? String(((await api.artifact(ddl.id)).content as { sql?: string }).sql ?? '') : undefined,
      endpoints: ep ? ((await api.artifact(ep.id)).content as { endpoints?: Endpoint[] }).endpoints ?? [] : undefined,
    })
  }
  async function run(kind: 'md' | 'sql' | 'openapi' | 'zip') {
    setBusy(true); setErr(null)
    try {
      const { files: f, zip } = await files(kind === 'zip')
      if (zip) { download(`${slug}.zip`, zip, 'application/zip'); return }
      const key = Object.keys(f).find((k) => k.endsWith(kind === 'md' ? '.md' : kind === 'sql' ? '.sql' : '.json'))
      if (!key) { setErr(new Error('That file needs artifacts. Choose “Generate all artifacts” on the Ask page first.')); return }
      download(key, f[key]!, 'text/plain')
    } catch (e) { setErr(e) } finally { setBusy(false) }
  }
  return (
    <div>
      <div className="row" role="group" aria-label="Export">
        <span>Export</span>
        <button disabled={busy} onClick={() => void run('md')}>Model (.md)</button>
        <button disabled={busy} onClick={() => void run('sql')}>Schema (.sql)</button>
        <button disabled={busy} onClick={() => void run('openapi')}>OpenAPI (.json)</button>
        <button disabled={busy} onClick={() => void run('zip')}>All (.zip)</button>
      </div>
      {err != null && <ErrorBox error={err} />}
    </div>
  )
}
