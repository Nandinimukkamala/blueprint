import type { Span, Summary } from '../api/types'

const fmt = (ms: number) => (ms >= 1000 ? `${(ms / 1000).toFixed(1)} s` : `${ms} ms`)

/** Stage timeline, model calls, tokens, cache hits and warnings of one analysis, from its stored run summary. */
export function Diagnostics({ s }: { s: Summary }) {
  const spans: Span[] = s.trace?.spans ?? []
  const stages = spans.filter((x) => x.attrs?.stage)
  const total = Math.max(1, ...spans.map((x) => x.start_ms + x.ms))
  const calls = spans.filter((x) => x.name === 'llm.call')
  const slow = spans.filter((x) => x.name === 'batch').sort((a, b) => b.ms - a.ms).slice(0, 5)
  const t = s.tokens
  return (
    <details>
      <summary>Diagnostics</summary>
      {!s.trace && <p className="muted small">This analysis predates timing data. Run a new analysis to see the timeline.</p>}
      {stages.length > 0 && (
        <table className="preview-table" aria-label="Stage timeline">
          <thead><tr><th>Stage</th><th>Duration</th><th>Timeline</th></tr></thead>
          <tbody>
            {stages.map((x) => (
              <tr key={x.id}>
                <td>{x.name}</td><td>{fmt(x.ms)}</td>
                <td><div aria-hidden="true" style={{ marginLeft: `${(x.start_ms / total) * 100}%`, width: `${Math.max(1, (x.ms / total) * 100)}%`, height: 8, background: 'currentColor', opacity: 0.6 }} /></td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      <p className="muted small">
        {calls.length || t.llm_calls} model calls · {t.input} tokens in / {t.output} out · {t.cache_hits} cache hits
        {s.reused_batches ? ` · ${s.reused_batches} batches reused` : ''} · {t.retries ?? 0} retries · {t.rate_limited ?? 0} rate limited (429) · {t.timeouts ?? 0} timeouts
        {s.trace && <> · trace <code>{s.trace.id.slice(0, 8)}</code> (the persist step is not in the timeline)</>}
      </p>
      {slow.length > 0 && (
        <p className="muted small">Slowest batches: {slow.map((b) => `#${String(b.attrs?.index ?? '?')} ${fmt(b.ms)}`).join(', ')}</p>
      )}
      {s.warnings?.length > 0 && <ul>{s.warnings.map((w, i) => <li key={i}>{w}</li>)}</ul>}
    </details>
  )
}
