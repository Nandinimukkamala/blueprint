import { describe, expect, it } from 'vitest'
import { parseView, patchParams } from './viewState'

describe('view state in the URL', () => {
  it('reads the spec example', () => {
    const v = parseView(new URLSearchParams('item=entity:PurchaseOrder&lens=access&role=Storekeeper&version=3'))
    expect(v).toMatchObject({ item: 'entity:PurchaseOrder', lens: 'access', role: 'Storekeeper', version: 3, tab: '' })
  })
  it('ignores a bad version', () => { expect(parseView(new URLSearchParams('version=abc')).version).toBe(0) })
  it('patches, and empty values remove the key', () => {
    const p = patchParams(new URLSearchParams('tab=Review&role=A'), { role: '', version: 2, item: 'entity:X' })
    expect(Object.fromEntries(p)).toEqual({ tab: 'Review', version: '2', item: 'entity:X' })
    expect(patchParams(p, { version: 0 }).has('version')).toBe(false)
  })
})
