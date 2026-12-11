import { useMemo, useState } from 'react'
import { ReactFlow, Background, Controls, MiniMap, Handle, Position, type NodeProps } from '@xyflow/react'
import '@xyflow/react/dist/style.css'
import { useArtifact } from '../hooks/queries'
import { UISpecView } from '../render/Renderer'
import { layoutModel, neighbours, type CanvasFilter, type CanvasMode } from './graphLayout'
import type { ArtifactInfo, ProjectModel } from '../api/types'

/** Screen node: the real renderer, scaled down, from the stored UI spec (nothing is generated here). */
function ScreenNode({ data }: NodeProps) {
  const art = (data as { art?: ArtifactInfo }).art
  const a = useArtifact(art?.id ?? null)
  const spec = (a.data?.content as { spec?: unknown } | undefined)?.spec
  return (
    <div className={`graph-screen ${(data as { status: string }).status}`}>
      <Handle type="target" position={Position.Left} isConnectable={false} /><Handle type="source" position={Position.Right} isConnectable={false} />
      <strong>{(data as { label: string }).label}</strong>
      {spec ? <div className="thumb" aria-hidden="true" {...{ inert: '' }}><div className="thumb-inner"><UISpecView spec={spec} /></div></div> : <div className="thumb muted">No preview yet</div>}
    </div>
  )
}
/** Module box: React Flow's built-in group draws no label. */
function GroupNode({ data }: NodeProps) { return <div className="graph-group-label">{(data as { label: string }).label}</div> }
const nodeTypes = { screen: ScreenNode, group: GroupNode }

export default function Canvas({ model, arts, selected, onSelect }: { model: ProjectModel; arts: ArtifactInfo[]; selected: string; onSelect: (key: string) => void }) {
  const [mode, setMode] = useState<CanvasMode>('entities')
  const [filter, setFilter] = useState<CanvasFilter>({ module: '', status: 'all' })
  const [hover, setHover] = useState<string | null>(null)
  const laid = useMemo(() => {
    const l = layoutModel(model, mode, filter)
    const byName = new Map(arts.filter((a) => a.kind === 'ui_spec').map((a) => [a.name, a]))
    for (const n of l.nodes) if (n.type === 'screen') (n.data as { art?: ArtifactInfo }).art = byName.get((n.data as { name: string }).name)
    return l
  }, [model, arts, mode, filter])
  const lit = hover ? neighbours(hover, laid.edges) : null
  const nodes = laid.nodes.map((n) => {
    const key = n.type === 'screen' ? n.id : `entity:${n.id}`
    const st = (n.data as { status?: string }).status
    const cls = [n.className, st === 'assumed' && n.type !== 'group' ? 'assumed' : '', selected === key ? 'sel' : '', lit && n.type !== 'group' && !lit.has(n.id) ? 'dim' : ''].filter(Boolean).join(' ')
    return { ...n, className: cls, ariaLabel: n.type === 'group' ? undefined : `${n.type === 'screen' ? 'Screen' : 'Entity'} ${(n.data as { label: string }).label}${st ? `, ${st}` : ''}` }
  })
  const edges = laid.edges.map((e) => ({ ...e, className: lit && !(lit.has(e.source) && lit.has(e.target) && (e.source === hover || e.target === hover)) ? 'dim' : '' }))
  return (
    <div>
      <div className="row" role="group" aria-label="Canvas options">
        <div role="radiogroup" aria-label="Canvas shows" className="row">
          {(['entities', 'screens'] as const).map((x) => <button key={x} role="radio" aria-checked={mode === x} onClick={() => setMode(x)}>{x === 'entities' ? 'Entities' : 'Screens'}</button>)}
        </div>
        <label htmlFor="cv-module">Module</label>
        <select id="cv-module" value={filter.module} onChange={(e) => setFilter({ ...filter, module: e.target.value })}>
          <option value="">all</option>{laid.modules.map((x) => <option key={x}>{x}</option>)}
        </select>
        <label htmlFor="cv-status">Status</label>
        <select id="cv-status" value={filter.status} onChange={(e) => setFilter({ ...filter, status: e.target.value as CanvasFilter['status'] })}>
          <option value="all">all</option><option value="stated">stated</option><option value="assumed">assumed</option>
        </select>
      </div>
      <div className="graph canvas-graph" role="region" aria-label="Model canvas">
        {nodes.length === 0 ? <p className="muted">Nothing matches these filters.</p> : (
          <ReactFlow nodes={nodes} edges={edges} nodeTypes={nodeTypes} fitView minZoom={0.1} onlyRenderVisibleElements nodesDraggable={false} nodesConnectable={false} elementsSelectable
            onNodeClick={(_, n) => { if (n.type !== 'group') onSelect(n.type === 'screen' ? n.id : `entity:${n.id}`) }}
            onNodeMouseEnter={(_, n) => setHover(n.type === 'group' ? null : n.id)} onNodeMouseLeave={() => setHover(null)} proOptions={{ hideAttribution: true }}>
            <Background /><Controls showInteractive={false} /><MiniMap pannable zoomable ariaLabel="Minimap" />
          </ReactFlow>
        )}
      </div>
    </div>
  )
}
