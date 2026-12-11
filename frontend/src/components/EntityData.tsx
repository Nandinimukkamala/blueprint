import { lazy, Suspense } from 'react'
import { ErrorBoundary } from '../shared/ErrorBoundary'
import { Empty, Loading, StatusBadge } from './States'
import type { Entity, Relationship } from '../api/types'

const EntityGraph = lazy(() => import('./EntityGraph')) // keeps React Flow out of the first bundle

/** Fields and relationships of one entity (the Data lens, and what the Explore detail card always showed). */
export function EntityData({ e, rels, onSelect }: { e: Entity; rels: Relationship[]; onSelect: (name: string) => void }) {
  const mine = rels.filter((r) => r.from === e.name || r.to === e.name)
  return (
    <>
      {e.aliases?.length ? <p className="muted">Also called: {e.aliases.join(', ')}</p> : null}
      <p>{e.description}</p>
      <h4>Fields</h4>
      {e.fields?.length ? (
        <table className="preview-table">
          <thead><tr><th>Name</th><th>Type</th><th>Required</th><th>Status</th></tr></thead>
          <tbody>{e.fields.map((f) => (
            <tr key={f.id}><td>{f.name}</td><td>{f.type}{f.enum_values?.length ? ` (${f.enum_values.join(', ')})` : ''}</td><td>{f.required ? 'yes' : 'no'}</td><td><StatusBadge status={f.status} reason={f.assumption_reason} /></td></tr>
          ))}</tbody>
        </table>
      ) : <Empty>No fields.</Empty>}
      <h4>Relationships</h4>
      {mine.length ? (
        <>
          <ErrorBoundary label="Graph"><Suspense fallback={<Loading what="Loading graph" />}>
            <EntityGraph name={e.name} rels={rels} onSelect={onSelect} />
          </Suspense></ErrorBoundary>
          <ul>{mine.map((r) => <li key={r.id}>{r.from} → {r.to} ({r.cardinality}){r.label ? `: ${r.label}` : ''} <StatusBadge status={r.status} reason={r.assumption_reason} /></li>)}</ul>
        </>
      ) : <Empty>No relationships.</Empty>}
    </>
  )
}
