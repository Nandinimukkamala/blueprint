import { render } from '@testing-library/react'
import type { AnnotationSpan } from '../api/types'
import { primary, segments, selectionIn } from './docText'

const span = (id: string, type: string, start: number | null, end: number | null, status = 'stated'): AnnotationSpan =>
  ({ evidence_id: id, start, end, subject_type: type, subject_id: id, status, approximate: start === null })

describe('segments', () => {
  it('cuts at span and gap edges and counts code points, not UTF-16 units', () => {
    const text = 'A 😀 vendor must sign. Rest.'
    const segs = segments(text, [span('s1', 'entity', 4, 10), span('s2', 'role', 6, 10)], [{ start: 11, end: 21 }])
    expect(segs.map((s) => s.text).join('')).toBe(text)
    const v = segs.filter((s) => s.spans.length)
    expect(v.map((s) => s.text)).toEqual(['ve', 'ndor'])
    expect(v[1]!.spans.map((s) => s.evidence_id).sort()).toEqual(['s1', 's2'])
    expect(segs.find((s) => s.gap)?.text).toBe('must sign.')
  })
  it('skips spans without an exact place', () => {
    expect(segments('abc', [span('x', 'entity', null, null)], [])).toHaveLength(1)
  })
  it('prefers entities when pieces overlap', () => {
    expect(primary([span('r', 'role', 0, 1), span('e', 'entity', 0, 1)])?.subject_type).toBe('entity')
  })
})

describe('selectionIn', () => {
  it('maps a DOM selection back to code-point offsets in its chunk', () => {
    const text = '😀 Vendor pays'
    const segs = segments(text, [span('e', 'entity', 2, 8)], [])
    const { container } = render(
      <div><div data-chunk="c1">{segs.map((s) => <span key={s.start} data-start={s.start}>{s.text}</span>)}</div></div>,
    )
    const spans = container.querySelectorAll('[data-start]')
    const r = document.createRange()
    r.setStart(spans[1]!.firstChild!, 2) // inside "Vendor"
    r.setEnd(spans[2]!.firstChild!, 3) // " pa"
    const sel = window.getSelection()!
    sel.removeAllRanges(); sel.addRange(r)
    const got = selectionIn(container as HTMLElement)
    expect(got).toMatchObject({ chunkId: 'c1', start: 4, end: 11 })
    expect(Array.from(text).slice(got!.start, got!.end).join('')).toBe('ndor pa')
  })
})
