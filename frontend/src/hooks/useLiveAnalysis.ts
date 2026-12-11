import { useEffect } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import type { LiveModel, PartialItem } from '../api/types'
import { keys } from './queries'
import { useEventStream, type StreamState } from './useEventStream'

const key = (pid: string) => ['live', pid] as const

/** The partial model built from `model_partial` events; null when no analysis is being followed. Cache-only: never fetched. */
export const useLive = (pid: string) =>
  useQuery<LiveModel | null>({ queryKey: key(pid), queryFn: () => null, enabled: false, staleTime: Infinity, initialData: null })

/**
 * Follows an analysis job's events once and writes `model_partial` deltas into the query cache, so views read
 * them like any other query. Events with an id at or below the last applied one are ignored (no duplicates).
 */
export function useLiveAnalysis(pid: string, jobId: string | null): StreamState {
  const qc = useQueryClient()
  const stream = useEventStream(jobId ? `/jobs/${jobId}/events` : null)
  useEffect(() => {
    if (!jobId) return
    qc.setQueryData<LiveModel | null>(key(pid), (cur) => {
      let next = cur ?? { lastId: 0, done: 0, total: 0, items: [] }
      for (const e of stream.events) {
        if (e.type !== 'model_partial' || e.id <= next.lastId) continue
        const d = (e.data ?? {}) as { done?: number; total?: number; items?: PartialItem[] }
        next = { lastId: e.id, done: d.done ?? 0, total: d.total ?? 0, items: [...next.items, ...(d.items ?? [])] }
      }
      return next === cur ? cur : next
    })
  }, [stream.events, jobId, pid, qc])
  // The page follows the job, not the Analysis tab, so the end of the job is handled here: refetch what it changed, then drop the partial model.
  useEffect(() => {
    if (!jobId || !stream.finished) return
    void Promise.all([
      qc.invalidateQueries({ queryKey: keys.analyses(pid) }),
      qc.invalidateQueries({ queryKey: ['model', pid] }),
      qc.invalidateQueries({ queryKey: ['usage', pid] }),
    ]).then(() => clearLive(qc, pid))
  }, [stream.finished, jobId, pid, qc])
  return stream
}

export const clearLive = (qc: ReturnType<typeof useQueryClient>, pid: string) => qc.setQueryData(key(pid), null)
