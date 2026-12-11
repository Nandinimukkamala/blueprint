import { buildExport, type ExportJob, type ExportResult } from './build'

/** Builds an export off the main thread so a large model does not freeze the page. Falls back to inline where Workers do not exist (tests). */
export function runExport(job: ExportJob): Promise<ExportResult> {
  if (typeof Worker === 'undefined') return Promise.resolve(buildExport(job))
  return new Promise((resolve, reject) => {
    const w = new Worker(new URL('./export.worker.ts', import.meta.url), { type: 'module' })
    w.onmessage = (e: MessageEvent<{ ok?: ExportResult; error?: string }>) => {
      w.terminate()
      if (e.data.ok) resolve(e.data.ok); else reject(new Error(e.data.error ?? 'export failed'))
    }
    w.onerror = () => { w.terminate(); reject(new Error('export worker failed')) }
    w.postMessage(job)
  })
}
