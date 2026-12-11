import type { ProjectModel } from '../api/types'

export interface Info { key: string; type: string; name: string; status: string; reason: string }

/** Every model item by its id, with the `type:name` key the URL uses (the same names the override API uses). */
export function indexModel(m: ProjectModel): Map<string, Info> {
  const out = new Map<string, Info>()
  const add = (id: string, type: string, name: string, status: string, reason: string | null | undefined) =>
    out.set(id, { key: `${type}:${name}`, type, name, status, reason: reason ?? '' })
  for (const x of m.modules ?? []) add(x.id, 'module', x.name, x.status, '')
  for (const e of m.entities ?? []) {
    add(e.id, 'entity', e.name, e.status, e.assumption_reason)
    for (const f of e.fields ?? []) add(f.id, 'field', `${e.name}.${f.name}`, f.status, f.assumption_reason)
  }
  for (const r of m.relationships ?? []) add(r.id, 'relationship', `${r.from}>${r.to}`, r.status, r.assumption_reason)
  for (const r of m.roles ?? []) add(r.id, 'role', r.name, r.status, '')
  for (const s of m.screens ?? []) add(s.id, 'screen', s.name, s.status, '')
  for (const p of m.permissions ?? []) add(p.id, 'permission', [p.role, p.subject_type, p.subject, p.action].join('|'), 'stated', '')
  for (const r of m.field_restrictions ?? []) add(r.id, 'field_restriction', `${r.role}|${r.entity}.${r.field}`, r.status, r.assumption_reason)
  return out
}

/** "entity:Vendor" -> type and name (names may contain colons, the type never does). */
export function parseKey(key: string): { type: string; name: string } | null {
  const i = key.indexOf(':')
  return i > 0 ? { type: key.slice(0, i), name: key.slice(i + 1) } : null
}
