import type { FieldRestriction, Permission, Screen } from '../api/types'
import type { Block, UISpec } from './Renderer'

export type Access = 'all' | 'none' | 'view' | 'edit' // "all" = the model records no permissions, so nothing is filtered
export interface RoleView { spec: UISpec; access: Access; hidden: string[]; note: string }

// Which permission an action button needs, judged from its label. Unknown labels need "edit".
function needed(label: string): string {
  const l = label.toLowerCase()
  if (/approv|reject/.test(l)) return 'approve'
  if (/delete|remove|cancel/.test(l)) return 'delete'
  if (/new|add|create/.test(l)) return 'create'
  return 'edit'
}

const norm = (s: string) => s.toLowerCase().replace(/[^a-z0-9]/g, '')

type Item = Record<string, unknown>

/**
 * Applies field restrictions for one role: hidden fields/columns are removed, read-only ones are locked.
 * shortcut: matches by field name (and label), not by owning entity, so a same-named field of another
 * entity is treated alike; add the entity to the spec's entity_field if that ever matters.
 */
export function restrictFields(spec: UISpec, role: string, rs: FieldRestriction[] | null | undefined): { spec: UISpec; hidden: string[] } {
  const mine = (rs ?? []).filter((r) => r.role === role)
  if (mine.length === 0) return { spec, hidden: [] }
  const rule = new Map(mine.map((r) => [norm(r.field), r.restriction]))
  const hidden: string[] = []
  const filter = (list: unknown): unknown => {
    if (!Array.isArray(list)) return list
    return (list as Item[]).flatMap((f) => {
      const name = typeof f.entity_field === 'string' && f.entity_field ? f.entity_field.split('.').pop() ?? '' : String(f.label ?? '')
      const how = rule.get(norm(name)) ?? rule.get(norm(String(f.label ?? '')))
      if (how === 'hidden') { hidden.push(String(f.label ?? name)); return [] }
      return how === 'readonly' ? [{ ...f, readonly: true }] : [f]
    })
  }
  // a "totals" list holds plain labels ("Total amount"), matched against the field name the same way
  const totals = (list: unknown): unknown => (Array.isArray(list) ? (list as string[]).filter((t) => (rule.get(norm(t)) === 'hidden' ? (hidden.push(t), false) : true)) : list)
  const layout = spec.layout.map((b): Block => {
    const out: Block = { ...b }
    for (const k of ['fields', 'columns', 'filters']) if (Array.isArray(b[k])) out[k] = filter(b[k])
    if (Array.isArray(b.totals)) out.totals = totals(b.totals)
    return out
  })
  return { spec: { ...spec, layout }, hidden }
}

/** Applies the model's real permissions and field restrictions for one role to a UI spec. Pure: no spec is changed, a filtered copy is returned. */
export function viewAs(spec: UISpec, screen: Screen | undefined, role: string, perms: Permission[] | null | undefined, restrictions?: FieldRestriction[] | null): RoleView {
  const r = restrictFields(spec, role, restrictions)
  const v = applyPermissions(r.spec, screen, role, perms)
  return { ...v, hidden: [...r.hidden.map((h) => `field “${h}”`), ...v.hidden], note: r.hidden.length && v.access === 'all' ? `Field restrictions from the documents apply to ${role}.` : v.note }
}

function applyPermissions(spec: UISpec, screen: Screen | undefined, role: string, perms: Permission[] | null | undefined): RoleView {
  const all = perms ?? []
  if (all.length === 0) return { spec, access: 'all', hidden: [], note: 'The documents define no permissions, so every role sees the whole screen.' }
  const mine = all.filter((p) => p.role === role && (p.subject === screen?.name || (!!screen?.entity && p.subject === screen.entity)))
  const acts = new Set(mine.map((p) => p.action))
  if (acts.size === 0) {
    const fields = (spec.layout ?? []).flatMap((b) => (Array.isArray(b.fields) ? b.fields.length : 0))
    return { spec: { ...spec, layout: [] }, access: 'none', hidden: [`the whole screen (${fields.reduce((a, b) => a + b, 0)} fields)`], note: `${role} has no permission on this screen or its entity.` }
  }
  const canEdit = acts.has('edit') || acts.has('create')
  const hidden: string[] = []
  const layout = spec.layout.map((b): Block => {
    if (b.type !== 'action_bar' || !Array.isArray(b.actions)) return b
    const keep = (b.actions as { label: string; role?: string }[]).filter((a) => {
      const ok = (!a.role || a.role === role) && acts.has(needed(a.label))
      if (!ok) hidden.push(`button “${a.label}”`)
      return ok
    })
    return { ...b, actions: keep }
  })
  const access: Access = canEdit ? 'edit' : 'view'
  return { spec: { ...spec, layout }, access, hidden, note: canEdit ? `${role} may ${[...acts].join(', ')}.` : `${role} may only ${[...acts].join(', ')}: fields are read-only.` }
}
