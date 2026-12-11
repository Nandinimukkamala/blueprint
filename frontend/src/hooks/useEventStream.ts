import { useEffect, useRef, useState } from 'react'
import { authHeaders, toError } from '../api/client'
import { SSEParser, toJobEvent } from '../api/sse'
import type { JobEvent } from '../api/types'

export interface StreamState {
  events: JobEvent[]
  /** true once the server closed the stream after a terminal job state */
  finished: boolean
  /** true while waiting to reconnect */
  reconnecting: boolean
  error: string | null
}

const MAX_BACKOFF_MS = 10_000

/**
 * Streams job events from `url` (null = idle). Uses fetch rather than EventSource because the API needs an
 * Authorization header. Reconnects with exponential backoff and sends Last-Event-ID so no event repeats.
 * The server closes the stream after the job's last event; that sets `finished`.
 */
export function useEventStream(url: string | null, opts: { baseDelayMs?: number } = {}): StreamState {
  const [state, setState] = useState<StreamState>({ events: [], finished: false, reconnecting: false, error: null })
  const base = useRef(opts.baseDelayMs ?? 500)

  useEffect(() => {
    if (!url) { setState({ events: [], finished: false, reconnecting: false, error: null }); return }
    setState({ events: [], finished: false, reconnecting: false, error: null })
    const ctl = new AbortController()
    let last = 0
    let attempt = 0

    const run = async () => {
      while (!ctl.signal.aborted) {
        try {
          const headers: Record<string, string> = { ...authHeaders(), Accept: 'text/event-stream' }
          if (last > 0) headers['Last-Event-ID'] = String(last)
          const res = await fetch('/api' + url, { headers, signal: ctl.signal })
          if (!res.ok) {
            const err = await toError(res)
            if (res.status < 500 && res.status !== 429) { setState((s) => ({ ...s, error: err.message, reconnecting: false })); return }
            throw err
          }
          if (!res.body) throw new Error('streaming is not supported by this browser')
          attempt = 0
          setState((s) => ({ ...s, reconnecting: false, error: null }))
          const reader = res.body.getReader()
          const dec = new TextDecoder()
          const parser = new SSEParser()
          for (;;) {
            const { done, value } = await reader.read()
            if (done) break
            const evs = parser.push(dec.decode(value, { stream: true })).map(toJobEvent).filter((e) => e.id === 0 || e.id > last) // never repeat an event
            if (evs.length) {
              for (const e of evs) last = Math.max(last, e.id)
              setState((s) => ({ ...s, events: [...s.events, ...evs] }))
            }
          }
          setState((s) => ({ ...s, finished: true, reconnecting: false }))
          return
        } catch (e) {
          if (ctl.signal.aborted) return
          attempt++
          setState((s) => ({ ...s, reconnecting: true, error: e instanceof Error ? e.message : 'connection lost' }))
          await new Promise((r) => setTimeout(r, Math.min(base.current * 2 ** (attempt - 1), MAX_BACKOFF_MS)))
        }
      }
    }
    void run()
    return () => ctl.abort()
  }, [url])

  return state
}
