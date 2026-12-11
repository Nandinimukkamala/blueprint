import { strToU8, zipSync } from 'fflate'
import type { ProjectModel } from '../api/types'

export interface Endpoint { method: string; path: string; entity: string; summary: string; roles?: string[] | null }

/** A bare OpenAPI 3 document: paths, methods, summaries and path parameters. No schemas (shortcut: add them when a client is generated). */
export function openApiSkeleton(title: string, endpoints: Endpoint[]): object {
  const paths: Record<string, Record<string, unknown>> = {}
  for (const e of endpoints) {
    const params = [...e.path.matchAll(/\{(\w+)\}/g)].map((m) => ({ name: m[1], in: 'path', required: true, schema: { type: 'string' } }))
    const op = { summary: e.summary, tags: [e.entity], ...(params.length ? { parameters: params } : {}), responses: { '200': { description: 'OK' } } }
    ;(paths[e.path] ??= {})[e.method.toLowerCase()] = op
  }
  return { openapi: '3.0.3', info: { title, version: '0.1.0' }, paths }
}

const cell = (s: string) => s.replace(/\|/g, '\\|').replace(/\s*\n\s*/g, ' ')

/** The model as a readable Markdown document. */
export function modelMarkdown(title: string, m: ProjectModel, baseline?: string): string {
  const out = [`# ${title}`, '', ...(baseline ? [`_${baseline}_`, ''] : [])]
  const mark = (s: string) => (s === 'assumed' ? ' _(assumed)_' : '')
  out.push('## Entities', '')
  for (const e of m.entities ?? []) {
    out.push(`### ${e.name}${mark(e.status)}`, '', e.description || '', '', '| Field | Type | Required |', '|---|---|---|')
    for (const f of e.fields ?? []) out.push(`| ${cell(f.name)}${mark(f.status)} | ${cell(f.type)}${f.enum_values?.length ? ` (${cell(f.enum_values.join(', '))})` : ''} | ${f.required ? 'yes' : 'no'} |`)
    out.push('')
  }
  out.push('## Relationships', '')
  for (const r of m.relationships ?? []) out.push(`- ${r.from} → ${r.to} (${r.cardinality})${mark(r.status)}`)
  out.push('', '## Roles', '')
  for (const r of m.roles ?? []) out.push(`- **${r.name}**${mark(r.status)}: ${r.description}`)
  out.push('', '## Screens', '')
  for (const s of m.screens ?? []) out.push(`- **${s.name}** (${s.kind})${mark(s.status)}: ${s.description}`)
  return out.join('\n') + '\n'
}

export function zipFiles(files: Record<string, string>): Uint8Array {
  return zipSync(Object.fromEntries(Object.entries(files).map(([k, v]) => [k, strToU8(v)])))
}

export function download(name: string, data: string | Uint8Array, type: string): void {
  const url = URL.createObjectURL(new Blob([data as BlobPart], { type }))
  const a = document.createElement('a')
  a.href = url; a.download = name; a.click()
  URL.revokeObjectURL(url)
}
