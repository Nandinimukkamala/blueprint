import type { Answer, AgentName } from '../api/types'

export const ROLES: Record<AgentName, { label: string; blurb: string; examples: string[] }> = {
  backend: { label: 'Backend', blurb: 'Entities, data model, endpoints', examples: ['How many entities are there?', 'Show me the data model', 'What fields does Vendor have?'] },
  frontend: { label: 'Frontend', blurb: 'Screens and forms', examples: ['Show me the PO form', 'Show me the dashboard', 'Which screens exist?'] },
  architecture: { label: 'Architecture', blurb: 'Modules and how they fit', examples: ['How do the modules fit together?', 'Which entities are in Procurement?'] },
  security: { label: 'Security', blurb: 'Design review: roles, approvals, gaps', examples: ['What are the main security risks in the design?', 'Who can approve a purchase order?'] },
}

const TOOLS: Record<string, string> = {
  list_modules: 'Looking at the modules', list_entities: 'Looking through the entities', get_entity: 'Reading an entity', count_entities: 'Counting entities',
  count_items: 'Counting in the database', list_relationships: 'Checking relationships', list_roles: 'Looking at the roles', list_screens: 'Looking through the screens',
  get_screen: 'Reading a screen', list_permissions: 'Checking permissions', search_docs: 'Searching your documents', get_evidence: 'Reading a quote',
  get_folder_tree: 'Reading the folder layout', get_ui_spec: 'Preparing the screen preview', find_artifact: 'Finding a diagram or table', find_ui_preview: 'Finding a preview',
  load_skill: 'Reading guidance',
}
export const toolLabel = (name: string) => TOOLS[name] ?? 'Working'

/** Up to three suggested next questions, never the one just asked. */
export function followUps(agent: AgentName, asked: string, a: Pick<Answer, 'attachments'>): string[] {
  const kinds = new Set((a.attachments ?? []).map((x) => x.kind))
  const out: string[] = []
  if (kinds.has('ui_spec')) out.push('Which roles can use this screen?')
  if (kinds.has('diagram')) out.push('Which entities have the most relationships?')
  if (kinds.has('stat')) out.push('How many of them are assumed rather than stated?')
  if (kinds.has('table')) out.push('What should we fix first?')
  out.push(...ROLES[agent].examples)
  const seen = asked.trim().toLowerCase()
  return out.filter((q, i) => q.toLowerCase() !== seen && out.indexOf(q) === i).slice(0, 3)
}

export interface Turn { runId: string; agent: AgentName; question: string; asRole?: string }
const histKey = (pid: string) => `blueprint.ask.${pid}`
/** Per-project question history, kept in this browser only. */
export function loadHistory(pid: string): Turn[] {
  try { const v: unknown = JSON.parse(localStorage.getItem(histKey(pid)) ?? '[]'); return Array.isArray(v) ? (v as Turn[]).filter((t) => t && t.runId && t.question) : [] } catch { return [] }
}
export function saveHistory(pid: string, turns: Turn[]) {
  try { localStorage.setItem(histKey(pid), JSON.stringify(turns.slice(-50))) } catch { /* storage blocked: history just won't persist */ }
}
