import { ReactFlow, Background, Controls, type Edge, type Node } from '@xyflow/react'
import '@xyflow/react/dist/style.css'
import type { Relationship } from '../api/types'

/** One-hop neighbourhood of an entity: the entity in the middle, everything it relates to on a circle. Pure, so it is testable. */
export function oneHop(name: string, rels: Relationship[]): { nodes: Node[]; edges: Edge[] } {
  const mine = rels.filter((r) => r.from === name || r.to === name)
  const others = [...new Set(mine.map((r) => (r.from === name ? r.to : r.from)).filter((n) => n !== name))]
  const R = 190
  const nodes: Node[] = [{ id: name, position: { x: 0, y: 0 }, data: { label: name }, className: 'graph-center' }]
  others.forEach((n, i) => {
    const a = (2 * Math.PI * i) / others.length
    nodes.push({ id: n, position: { x: Math.round(R * Math.cos(a)), y: Math.round(R * Math.sin(a)) }, data: { label: n } })
  })
  const edges: Edge[] = mine.map((r) => ({ id: r.id, source: r.from, target: r.to, label: r.cardinality, animated: false }))
  return { nodes, edges }
}

export default function EntityGraph({ name, rels, onSelect }: { name: string; rels: Relationship[]; onSelect: (n: string) => void }) {
  const { nodes, edges } = oneHop(name, rels)
  return (
    <div className="graph" role="region" aria-label={`Relationships of ${name}`}>
      <ReactFlow nodes={nodes} edges={edges} fitView nodesDraggable={false} nodesConnectable={false} elementsSelectable
        onNodeClick={(_, n) => { if (n.id !== name) onSelect(n.id) }} proOptions={{ hideAttribution: true }}>
        <Background /><Controls showInteractive={false} />
      </ReactFlow>
    </div>
  )
}
