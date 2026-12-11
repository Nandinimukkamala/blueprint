import { describe, expect, it } from 'vitest'
import { filterChanges } from './VersionsTab'
import type { Change } from '../api/types'

const rows: Change[] = [
  { kind: 'added', name: 'Invoice', evidence: null },
  { kind: 'changed', name: 'email', parent: 'Vendor', details: ['type: "string" → "decimal"'], evidence: null },
  { kind: 'removed', name: 'Vendor – PurchaseOrder', evidence: null },
]

describe('filterChanges', () => {
  it('keeps everything for "all" and tolerates null', () => {
    expect(filterChanges(rows, 'all')).toHaveLength(3)
    expect(filterChanges(null, 'added')).toEqual([])
  })
  it('keeps only the chosen kind', () => {
    expect(filterChanges(rows, 'changed').map((c) => c.name)).toEqual(['email'])
    expect(filterChanges(rows, 'removed').map((c) => c.name)).toEqual(['Vendor – PurchaseOrder'])
  })
})
