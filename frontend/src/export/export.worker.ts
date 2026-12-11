import { buildExport, type ExportJob } from './build'

self.onmessage = (e: MessageEvent<ExportJob>) => {
  try { self.postMessage({ ok: buildExport(e.data) }) } catch (err) { self.postMessage({ error: err instanceof Error ? err.message : 'export failed' }) }
}
