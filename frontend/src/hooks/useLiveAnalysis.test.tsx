import type { ReactNode } from 'react'
import { renderHook, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { useLive, useLiveAnalysis } from './useLiveAnalysis'

const enc = new TextEncoder()
const ev = (id: number, type: string, data: unknown) => `id: ${id}\nevent: ${type}\ndata: ${JSON.stringify(data)}\n\n`
const part = (id: number, name: string) => ev(id, 'model_partial', { done: id, total: 3, items: [{ type: 'entity', name, status: 'stated', spans: [] }] })
const body = (chunks: string[], fail: boolean, gate: Promise<void> = Promise.resolve()) => {
  let i = 0
  return new ReadableStream<Uint8Array>({ async pull(c) { if (i < chunks.length) c.enqueue(enc.encode(chunks[i++]!)); else { await gate; if (fail) c.error(new Error('reset')); else c.close() } } })
}

describe('useLiveAnalysis', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('applies partial events to the query cache once each, across a dropped and replayed stream', async () => {
    let n = 0
    let release = () => {}
    const gate = new Promise<void>((r) => { release = r }) // keeps the job open until the cache has been looked at
    vi.stubGlobal('fetch', vi.fn(async () => (++n === 1
      ? new Response(body([part(1, 'Vendor'), part(2, 'Item')], true), { status: 200 })
      : new Response(body([part(2, 'Item'), part(3, 'Order'), ev(4, 'done', {})], false, gate), { status: 200 })))) // id 2 is replayed on purpose
    const qc = new QueryClient()
    const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={qc}>{children}</QueryClientProvider>
    const { result } = renderHook(() => ({ s: useLiveAnalysis('p1', 'j1'), live: useLive('p1') }), { wrapper })
    await waitFor(() => expect(result.current.live.data?.items).toHaveLength(3))
    expect(result.current.live.data?.items.map((i) => i.name)).toEqual(['Vendor', 'Item', 'Order'])
    expect(result.current.live.data?.done).toBe(3)
    release()
    await waitFor(() => expect(result.current.s.finished).toBe(true))
    await waitFor(() => expect(result.current.live.data).toBeNull()) // the saved model replaces the partial one when the job ends
  })
})
