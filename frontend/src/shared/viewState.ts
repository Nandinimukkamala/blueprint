import { useCallback, useMemo } from 'react'
import { useSearchParams } from 'react-router-dom'

/** What the user is looking at. Every field lives in the URL so a copied link, back and forward restore the same view. */
export interface View {
  tab: string // section of the project page (until the workspace replaces tabs)
  item: string // `entity:PurchaseOrder`
  lens: string // data | screen | access | risks | evidence
  role: string
  version: number // 0 = latest finished analysis
  doc: string // open source document: its id, or "first" (the scroll position is not kept in the URL)
}

const KEYS = ['tab', 'item', 'lens', 'role', 'doc'] as const

export function parseView(p: URLSearchParams): View {
  const n = Number(p.get('version'))
  return {
    tab: p.get('tab') ?? '', item: p.get('item') ?? '', lens: p.get('lens') ?? '', role: p.get('role') ?? '', doc: p.get('doc') ?? '',
    version: Number.isInteger(n) && n > 0 ? n : 0,
  }
}

/** Applies a patch to the query string; empty values are removed so links stay short. */
export function patchParams(p: URLSearchParams, patch: Partial<View>): URLSearchParams {
  const next = new URLSearchParams(p)
  for (const k of KEYS) if (patch[k] !== undefined) { if (patch[k]) next.set(k, patch[k]!); else next.delete(k) }
  if (patch.version !== undefined) { if (patch.version > 0) next.set('version', String(patch.version)); else next.delete('version') }
  return next
}

/** The view from the URL, plus a setter. Each change is a history entry (back/forward work); pass replace for noise like typing. */
export function useView(): [View, (patch: Partial<View>, replace?: boolean) => void] {
  const [params, setParams] = useSearchParams()
  const view = useMemo(() => parseView(params), [params])
  const set = useCallback((patch: Partial<View>, replace = false) => setParams((p) => patchParams(p, patch), { replace }), [setParams])
  return [view, set]
}
