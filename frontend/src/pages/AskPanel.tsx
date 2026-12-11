import { TurnView } from './AgentsTab'
import type { Turn } from './askHelpers'

/** The newest palette question and its answer, shown inline above the current section. */
export default function AskPanel({ pid, turn, onPreview, onAsk, onClose }: {
  pid: string; turn: Turn; onPreview: (artifactId: string) => void; onAsk: (q: string) => void; onClose: () => void
}) {
  return (
    <section className="card" role="region" aria-label="Answer">
      <div className="row between"><strong>Answer</strong><button onClick={onClose}>Close answer</button></div>
      <TurnView pid={pid} turn={turn} onPreview={onPreview} onAsk={onAsk} />
    </section>
  )
}
