import { useOpenEvidence } from './EvidenceDrawer'
import type { Evidence } from '../api/types'

export function EvidenceList({ items, reason }: { items: Evidence[]; reason?: string }) {
  const open = useOpenEvidence()
  if (items.length === 0) return <p className="muted">{reason ? `Assumed: ${reason}` : 'No supporting quote recorded.'}</p>
  return <ul>{items.map((e, i) => <li key={`${e.id}-${i}`}><button className="link" onClick={() => open(e.id)}>“{e.quote.length > 120 ? e.quote.slice(0, 120) + '…' : e.quote}”</button></li>)}</ul>
}
