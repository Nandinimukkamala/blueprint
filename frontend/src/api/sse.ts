import type { JobEvent } from './types'

/** Incremental parser for text/event-stream. Feed chunks; it returns the complete events found so far. */
export class SSEParser {
  private buf = ''
  private id = ''
  private type = 'message'
  private data: string[] = []

  push(chunk: string): { id: string; type: string; data: string }[] {
    this.buf += chunk
    const out: { id: string; type: string; data: string }[] = []
    let i: number
    while ((i = this.buf.search(/\r\n|\n|\r/)) >= 0) {
      const eol = this.buf.slice(i).match(/^(\r\n|\n|\r)/)![0]
      const line = this.buf.slice(0, i)
      this.buf = this.buf.slice(i + eol.length)
      if (line === '') {
        if (this.data.length) out.push({ id: this.id, type: this.type, data: this.data.join('\n') })
        this.type = 'message'
        this.data = []
        continue
      }
      if (line.startsWith(':')) continue
      const c = line.indexOf(':')
      const field = c < 0 ? line : line.slice(0, c)
      const val = c < 0 ? '' : line.slice(c + 1).replace(/^ /, '')
      if (field === 'id') this.id = val
      else if (field === 'event') this.type = val
      else if (field === 'data') this.data.push(val)
    }
    return out
  }
}

export function toJobEvent(e: { id: string; type: string; data: string }): JobEvent {
  let data: unknown = e.data
  try { data = JSON.parse(e.data) } catch { /* keep raw text */ }
  return { id: Number(e.id) || 0, type: e.type, data }
}
