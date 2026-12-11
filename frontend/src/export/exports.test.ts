import { unzipSync, strFromU8 } from 'fflate'
import { modelMarkdown, openApiSkeleton, zipFiles } from './exports'
import type { ProjectModel } from '../api/types'

describe('exports', () => {
  it('builds an OpenAPI skeleton with path parameters', () => {
    const d = openApiSkeleton('P', [{ method: 'GET', path: '/vendors/{id}', entity: 'Vendor', summary: 'Get Vendor' }, { method: 'POST', path: '/vendors', entity: 'Vendor', summary: 'Create' }]) as {
      paths: Record<string, Record<string, { parameters?: { name: string }[] }>>
    }
    expect(Object.keys(d.paths)).toEqual(['/vendors/{id}', '/vendors'])
    expect(d.paths['/vendors/{id}']!.get!.parameters![0]!.name).toBe('id')
  })
  it('writes the model as Markdown, marking assumed items', () => {
    const m = { entities: [{ name: 'Invoice', status: 'assumed', description: 'd', fields: [{ name: 'amount', type: 'decimal', required: true, status: 'stated' }] }], relationships: [], roles: [], screens: [] } as unknown as ProjectModel
    const md = modelMarkdown('P', m)
    expect(md).toContain('### Invoice _(assumed)_'); expect(md).toContain('| amount | decimal | yes |')
  })
  it('zips files so they can be read back', () => {
    const z = unzipSync(zipFiles({ 'a.sql': 'select 1;' }))
    expect(strFromU8(z['a.sql']!)).toBe('select 1;')
  })
  it('keeps hostile names inside one Markdown table row', () => {
    const m = { entities: [{ name: 'E', status: 'stated', description: '', fields: [{ name: 'a|b\nc', type: 'enum', enum_values: ['x|y'], required: false, status: 'stated' }] }], relationships: [], roles: [], screens: [] } as unknown as ProjectModel
    const row = modelMarkdown('P', m).split('\n').find((l) => l.startsWith('| a'))!
    expect(row).toBe('| a\\|b c | enum (x\\|y) | no |')
  })
  it('emits OpenAPI that survives a JSON round trip', () => {
    const doc = openApiSkeleton('Q "1"', [{ method: 'GET', path: '/a/{id}/b/{bid}', entity: 'A', summary: 'tab\t"quote"' }])
    expect(JSON.parse(JSON.stringify(doc))).toEqual(doc)
  })
})

import { buildExport } from './build'
describe('buildExport', () => {
  it('builds files and a zip without a Worker', () => {
    const r = buildExport({ name: 'P', slug: 'p', model: { modules: null, entities: null, relationships: null, roles: null, screens: null, permissions: null }, ddl: 'create table t();', endpoints: [], zip: true })
    expect(Object.keys(r.files).sort()).toEqual(['p-model.md', 'p-openapi.json', 'p-schema.sql'])
    expect(r.zip!.length).toBeGreaterThan(0)
  })
})
