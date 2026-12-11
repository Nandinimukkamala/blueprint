import { act, renderHook, waitFor } from '@testing-library/react'
import { SSEParser } from '../api/sse'
import { useEventStream } from './useEventStream'

const enc = new TextEncoder()
const ev = (id: number, type: string, data: unknown) => `id: ${id}\nevent: ${type}\ndata: ${JSON.stringify(data)}\n\n`

function body(chunks: string[], failAfter = false): ReadableStream<Uint8Array> {
  let i = 0
  return new ReadableStream({
    pull(c) {
      if (i < chunks.length) { c.enqueue(enc.encode(chunks[i++]!)); return }
      if (failAfter) c.error(new Error('connection reset'))
      else c.close()
    },
  })
}

describe('SSEParser', () => {
  it('handles events split across chunks, comments and CRLF', () => {
    const p = new SSEParser()
    expect(p.push('id: 1\nevent: progress\ndata: {"a"')).toEqual([])
    expect(p.push(':1}\n\n: keepalive\n\nid: 2\r\nevent: done\r\ndata: {}\r\n\r\n')).toEqual([
      { id: '1', type: 'progress', data: '{"a":1}' }, { id: '2', type: 'done', data: '{}' },
    ])
  })
})

describe('useEventStream', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('reconnects after a dropped connection with Last-Event-ID and does not repeat events', async () => {
    const calls: Record<string, string>[] = []
    const fetchMock = vi.fn(async (_url: string, init?: RequestInit) => {
      calls.push({ ...(init?.headers as Record<string, string>) })
      return calls.length === 1
        ? new Response(body([ev(1, 'progress', { stage: 'a' }), ev(2, 'progress', { stage: 'b' })], true), { status: 200 })
        : new Response(body([ev(3, 'done', {})]), { status: 200 })
    })
    vi.stubGlobal('fetch', fetchMock)
    const { result } = renderHook(() => useEventStream('/jobs/j1/events', { baseDelayMs: 1 }))
    await waitFor(() => expect(result.current.finished).toBe(true))
    expect(result.current.events.map((e) => e.id)).toEqual([1, 2, 3])
    expect(calls).toHaveLength(2)
    expect(calls[0]!['Last-Event-ID']).toBeUndefined()
    expect(calls[1]!['Last-Event-ID']).toBe('2')
  })

  it('stops with the server message on a 4xx and does not retry', async () => {
    const fetchMock = vi.fn(async () => new Response(JSON.stringify({ error: { code: 'not_found', message: 'not found' } }), { status: 404 }))
    vi.stubGlobal('fetch', fetchMock)
    const { result } = renderHook(() => useEventStream('/jobs/x/events', { baseDelayMs: 1 }))
    await waitFor(() => expect(result.current.error).toBe('not found'))
    await act(async () => { await new Promise((r) => setTimeout(r, 30)) })
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })

  it('does nothing while the url is null', () => {
    const fetchMock = vi.fn()
    vi.stubGlobal('fetch', fetchMock)
    renderHook(() => useEventStream(null))
    expect(fetchMock).not.toHaveBeenCalled()
  })
})
