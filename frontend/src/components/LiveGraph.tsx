import { ReactFlow, Background, type Edge, type Node } from '@xyflow/react'
import '@xyflow/react/dist/style.css'

/** Entities on a circle, relationships as edges: a cheap layout, because the model is still changing. */
export default function LiveGraph({ entities, rels }: { entities: string[]; rels: { from: string; to: string }[] }) {
  const R = Math.max(120, entities.length * 22)
  const nodes: Node[] = entities.map((n, i) => {
    const a = (2 * Math.PI * i) / Math.max(1, entities.length)
    return { id: n, position: { x: Math.round(R * Math.cos(a)), y: Math.round(R * Math.sin(a)) }, data: { label: n } }
  })
  const have = new Set(entities)
  const edges: Edge[] = rels.filter((r) => have.has(r.from) && have.has(r.to)).map((r, i) => ({ id: `${r.from}>${r.to}#${i}`, source: r.from, target: r.to }))
  return (
    <div className="graph" role="region" aria-label="Entities found so far">
      <ReactFlow key={entities.length} nodes={nodes} edges={edges} fitView nodesDraggable={false} nodesConnectable={false} elementsSelectable={false} proOptions={{ hideAttribution: true }}>
        <Background />
      </ReactFlow>
    </div>
  )
}
