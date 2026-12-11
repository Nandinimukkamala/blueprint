import type { AnnotationSpan } from '../api/types'

// Offsets from the API are Unicode code points (Go runes), not UTF-16 units, so all slicing goes through Array.from.

export interface Gap { start: number; end: number }
export interface Seg { start: number; end: number; text: string; spans: AnnotationSpan[]; gap: Gap | null }

/** Cuts a chunk into pieces where the set of covering annotations (or the possible-gap flag) is constant. */
export function segments(text: string, spans: AnnotationSpan[], gaps: Gap[]): Seg[] {
  const cps = Array.from(text)
  const placed = spans.filter((s): s is AnnotationSpan & { start: number; end: number } => s.start !== null && s.end !== null && s.end > s.start && s.start < cps.length)
  const cuts = new Set<number>([0, cps.length])
  for (const s of placed) { cuts.add(Math.max(0, s.start)); cuts.add(Math.min(cps.length, s.end)) }
  for (const g of gaps) { cuts.add(Math.max(0, g.start)); cuts.add(Math.min(cps.length, g.end)) }
  const at = [...cuts].sort((a, b) => a - b)
  const out: Seg[] = []
  for (let i = 0; i + 1 < at.length; i++) {
    const [a, b] = [at[i]!, at[i + 1]!]
    out.push({
      start: a, end: b, text: cps.slice(a, b).join(''),
      spans: placed.filter((s) => s.start <= a && s.end >= b),
      gap: gaps.find((g) => g.start <= a && g.end >= b) ?? null,
    })
  }
  return out
}

const ORDER = ['entity', 'field', 'role', 'screen', 'permission', 'field_restriction', 'relationship', 'module']
/** The annotation that decides how a piece looks and what a click selects. */
export function primary(spans: AnnotationSpan[]): AnnotationSpan | undefined {
  return [...spans].sort((a, b) => ORDER.indexOf(a.subject_type) - ORDER.indexOf(b.subject_type))[0]
}

const len = (s: string) => Array.from(s).length

/** Code-point position of a DOM boundary inside one chunk body, or null when it is outside any text piece. */
function position(node: Node, offset: number): number | null {
  const seg = (n: Node | null) => (n?.nodeType === 3 ? n.parentElement : (n as Element | null))?.closest<HTMLElement>('[data-start]') ?? null
  if (node.nodeType === 3) {
    const el = seg(node)
    return el ? Number(el.dataset.start) + len((node.textContent ?? '').slice(0, offset)) : null
  }
  const child = node.childNodes[offset]
  if (child) {
    const el = child.nodeType === 1 && (child as HTMLElement).dataset.start !== undefined ? (child as HTMLElement) : (child as Element).querySelector?.('[data-start]') ?? seg(child)
    return el ? Number((el as HTMLElement).dataset.start) : null
  }
  const all = (node as Element).querySelectorAll<HTMLElement>('[data-start]')
  const last = all[all.length - 1]
  return last ? Number(last.dataset.start) + len(last.textContent ?? '') : null
}

/** The current text selection as a stretch of one chunk, or null when it is empty, outside the pane or spans two chunks. */
export function selectionIn(root: HTMLElement): { chunkId: string; start: number; end: number; text: string } | null {
  const sel = window.getSelection()
  if (!sel || sel.rangeCount === 0 || sel.isCollapsed) return null
  const r = sel.getRangeAt(0)
  const a = (r.startContainer.nodeType === 3 ? r.startContainer.parentElement : (r.startContainer as Element))?.closest<HTMLElement>('[data-chunk]')
  const b = (r.endContainer.nodeType === 3 ? r.endContainer.parentElement : (r.endContainer as Element))?.closest<HTMLElement>('[data-chunk]')
  if (!a || a !== b || !root.contains(a)) return null
  const [s, e] = [position(r.startContainer, r.startOffset), position(r.endContainer, r.endOffset)]
  if (s === null || e === null || e <= s) return null
  return { chunkId: a.dataset.chunk!, start: s, end: e, text: sel.toString().trim() }
}
