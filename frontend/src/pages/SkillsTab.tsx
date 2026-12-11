import { useQuery } from '@tanstack/react-query'
import { api } from '../api/client'
import { Empty, ErrorBox, Loading } from '../components/States'

/** Read-only list of the instruction packs agents can load (they ship with the app). */
export function SkillsTab() {
  const q = useQuery({ queryKey: ['skills'], queryFn: api.skills })
  if (q.isPending) return <Loading />
  if (q.error) return <ErrorBox error={q.error} />
  if (!q.data.length) return <Empty>No skills are enabled (the server runs with SKILLS=off).</Empty>
  return (
    <ul aria-label="Skills">
      {q.data.map((s) => (
        <li key={s.name}>
          <strong>{s.name}</strong> <span className="muted small">for {s.agents.join(', ')}</span>
          <div>{s.description}</div>
        </li>
      ))}
    </ul>
  )
}
