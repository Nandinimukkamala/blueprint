import { describe, expect, it } from 'vitest'
import { viewAs } from './roleView'
import type { FieldRestriction, Permission, Screen } from '../api/types'
import type { UISpec } from './Renderer'

const spec: UISpec = {
  screen: 'PurchaseOrderForm', title: 'PO',
  layout: [
    { type: 'section', fields: [{ label: 'Vendor' }, { label: 'Date' }] },
    { type: 'action_bar', actions: [{ label: 'Save Draft' }, { label: 'Approve' }, { label: 'Submit', role: 'Requester' }] },
  ],
}
const screen = { name: 'PurchaseOrderForm', entity: 'PurchaseOrder' } as Screen
const p = (role: string, subject: string, action: string) => ({ role, subject, action }) as Permission
const perms = [p('Requester', 'PurchaseOrder', 'create'), p('Requester', 'PurchaseOrder', 'edit'), p('Approver', 'PurchaseOrderForm', 'approve'), p('Storekeeper', 'PurchaseOrder', 'view')]
const labels = (v: ReturnType<typeof viewAs>) => (v.spec.layout[1]?.actions as { label: string }[] | undefined)?.map((a) => a.label)

describe('viewAs', () => {
  it('filters nothing when the model has no permissions', () => {
    const v = viewAs(spec, screen, 'Storekeeper', [])
    expect(v.access).toBe('all'); expect(v.spec).toBe(spec)
  })
  it('hides the whole screen for a role with no permission and says what was hidden', () => {
    const v = viewAs(spec, screen, 'Admin', perms)
    expect(v.access).toBe('none'); expect(v.spec.layout).toEqual([]); expect(v.hidden[0]).toContain('2 fields')
  })
  it('keeps only the buttons the role may use (permission and button role)', () => {
    expect(labels(viewAs(spec, screen, 'Requester', perms))).toEqual(['Save Draft', 'Submit'])
    const a = viewAs(spec, screen, 'Approver', perms)
    expect(labels(a)).toEqual(['Approve']); expect(a.hidden).toEqual(['button “Save Draft”', 'button “Submit”'])
  })
  it('makes a view-only role read-only with no buttons', () => {
    const v = viewAs(spec, screen, 'Storekeeper', perms)
    expect(v.access).toBe('view'); expect(labels(v)).toEqual([])
  })
  it('does not change the original spec', () => {
    viewAs(spec, screen, 'Approver', perms)
    expect((spec.layout[1]?.actions as unknown[]).length).toBe(3)
  })
})

describe('field restrictions', () => {
  const po: UISpec = {
    screen: 'PurchaseOrderForm', title: 'PO',
    layout: [
      { type: 'section', fields: [{ label: 'Vendor', entity_field: 'vendor' }, { label: 'Total', entity_field: 'totalAmount' }, { label: 'Remarks', entity_field: 'remarks' }] },
      { type: 'lines_table', columns: [{ label: 'Item', entity_field: 'item' }, { label: 'Unit price', entity_field: 'unitPrice' }, { label: 'Line total', entity_field: 'PurchaseOrderLine.lineTotal' }], totals: ['Total amount', 'Remarks count'] },
    ],
  }
  const r = (role: string, field: string, restriction: 'hidden' | 'readonly') => ({ role, entity: 'X', field, restriction }) as FieldRestriction
  const rs = [r('Storekeeper', 'totalAmount', 'hidden'), r('Storekeeper', 'unitPrice', 'hidden'), r('Storekeeper', 'lineTotal', 'hidden'), r('Requester', 'remarks', 'readonly')]
  const labelsOf = (v: ReturnType<typeof viewAs>, i: number, key: 'fields' | 'columns') => (v.spec.layout[i]?.[key] as { label: string }[]).map((f) => f.label)

  it('removes hidden fields and columns for the role and lists them', () => {
    const v = viewAs(po, undefined, 'Storekeeper', [], rs)
    expect(labelsOf(v, 0, 'fields')).toEqual(['Vendor', 'Remarks'])
    expect(labelsOf(v, 1, 'columns')).toEqual(['Item'])
    expect(v.spec.layout[1]?.totals).toEqual(['Remarks count']) // the "Total amount" line is a hidden field too
    expect(v.hidden).toEqual(['field “Total”', 'field “Unit price”', 'field “Line total”', 'field “Total amount”'])
  })
  it('locks read-only fields without removing them', () => {
    const f = viewAs(po, undefined, 'Requester', [], rs).spec.layout[0]?.fields as { label: string; readonly?: boolean }[]
    expect(f.map((x) => x.label)).toEqual(['Vendor', 'Total', 'Remarks']); expect(f[2]?.readonly).toBe(true)
  })
  it('leaves other roles and the original spec alone', () => {
    expect(viewAs(po, undefined, 'Approver', [], rs).spec).toBe(po)
    viewAs(po, undefined, 'Storekeeper', [], rs)
    expect((po.layout[1]?.columns as unknown[]).length).toBe(3)
  })
})
