import { describe, expect, it } from 'vitest'
import { check } from './client'
import { analysisSchema, modelSchema } from './validate'

describe('boundary validation', () => {
  it('accepts a model with null lists and extra fields', () => {
    const m = { modules: null, entities: [{ id: 'e', name: 'A', status: 'stated', fields: null, extra: 1 }], relationships: [], roles: null, screens: null, permissions: null, new_field: true }
    expect(check(modelSchema, 'model', m)).toBe(m)
  })
  it('rejects a bad shape with a readable error', () => {
    expect(() => check(modelSchema, 'model', { entities: [{ id: 'e' }] })).toThrow(/unexpected model/)
    expect(() => check(analysisSchema, 'analysis', { version: '1' })).toThrow(/unexpected analysis/)
  })
})
