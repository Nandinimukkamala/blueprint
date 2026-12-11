import { graphlib, layout } from '@dagrejs/dagre'
import type { Edge, Node } from '@xyflow/react'
import type { ProjectModel } from '../api/types'

export interface CanvasFilter { module: string; status: 'all' | 'stated' | 'assumed' }
export type CanvasMode = 'entities' | 'screens'

const ENTITY = { w: 160, h: 44 }
const SCREEN = { w: 220, h: 170 }
const group = (m: string) => `module:${m}`

/** The model as React Flow nodes and edges, laid out by dagre (left to right) with one group box per module. Pure: tests and the canvas share it. */
export function layoutModel(m: ProjectModel, mode: CanvasMode, f: CanvasFilter): { nodes: Node[]; edges: Edge[]; modules: string[] } {
  const ok = (x: { status: string; module?: string | null }) => (f.status === 'all' || x.status === f.status) && (!f.module || x.module === f.module)
  const entities = (m.entities ?? []).filter(ok)
  const have = new Set(entities.map((e) => e.name))
  const modules = [...new Set((m.entities ?? []).map((e) => e.module).concat((m.screens ?? []).map((s) => s.module)).filter((x): x is string => !!x))].sort()

  type Item = { id: string; w: number; h: number; module?: string | null; type: string; data: Record<string, unknown> }
  const items: Item[] = []
  const links: { id: string; from: string; to: string; label?: string }[] = []
  if (mode === 'entities') {
    for (const e of entities) items.push({ id: e.name, ...ENTITY, module: e.module, type: 'default', data: { label: e.name, status: e.status } })
    for (const r of m.relationships ?? []) if (have.has(r.from) && have.has(r.to)) links.push({ id: r.id, from: r.from, to: r.to, label: r.cardinality })
  } else {
    const screens = (m.screens ?? []).filter(ok)
    const bound = new Set(screens.map((s) => s.entity).filter((x) => x && (m.entities ?? []).some((e) => e.name === x)))
    for (const s of screens) items.push({ id: `screen:${s.name}`, ...SCREEN, module: s.module, type: 'screen', data: { label: s.name, status: s.status, name: s.name } })
    for (const e of m.entities ?? []) if (bound.has(e.name)) items.push({ id: e.name, ...ENTITY, module: e.module, type: 'default', data: { label: e.name, status: e.status } })
    for (const s of screens) if (bound.has(s.entity)) links.push({ id: `b:${s.name}`, from: `screen:${s.name}`, to: s.entity })
  }

  const g = new graphlib.Graph({ compound: true })
  g.setGraph({ rankdir: 'LR', nodesep: 24, ranksep: 70, marginx: 16, marginy: 16 })
  g.setDefaultEdgeLabel(() => ({}))
  const mods = [...new Set(items.map((i) => i.module).filter((x): x is string => !!x))]
  for (const x of mods) g.setNode(group(x), {})
  for (const i of items) { g.setNode(i.id, { width: i.w, height: i.h }); if (i.module) g.setParent(i.id, group(i.module)) }
  for (const l of links) g.setEdge(l.from, l.to)
  layout(g)

  const nodes: Node[] = mods.map((x) => {
    const n = g.node(group(x))
    return { id: group(x), type: 'group', position: { x: n.x - n.width / 2, y: n.y - n.height / 2 }, data: { label: x }, style: { width: n.width, height: n.height }, selectable: false, draggable: false, className: 'graph-group' }
  })
  for (const i of items) {
    const n = g.node(i.id)
    let x = n.x - i.w / 2, y = n.y - i.h / 2
    const parent = i.module ? nodes.find((p) => p.id === group(i.module!)) : undefined
    if (parent) { x -= parent.position.x; y -= parent.position.y }
    nodes.push({ id: i.id, type: i.type, position: { x, y }, data: i.data, ...(parent ? { parentId: parent.id } : {}), draggable: false, style: { width: i.w } })
  }
  const edges: Edge[] = links.map((l) => ({ id: l.id, source: l.from, target: l.to, label: l.label }))
  return { nodes, edges, modules }
}

/** Names directly linked to `id` (the hovered node's neighbours stay lit, everything else dims). */
export function neighbours(id: string, edges: Edge[]): Set<string> {
  const s = new Set([id])
  for (const e of edges) { if (e.source === id) s.add(e.target); if (e.target === id) s.add(e.source) }
  return s
}
