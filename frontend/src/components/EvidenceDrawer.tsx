import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { useEvidence } from '../hooks/queries'
import { ErrorBox, Loading } from './States'
import type { EvidenceDetail } from '../api/types'

const Ctx = createContext<(id: string) => void>(() => {})
export const useOpenEvidence = () => useContext(Ctx)

export function EvidenceProvider({ children }: { children: ReactNode }) {
  const [id, setId] = useState<string | null>(null)
  const opener = useRef<HTMLElement | null>(null)
  const open = useCallback((evId: string) => {
    opener.current = document.activeElement instanceof HTMLElement ? document.activeElement : null
    setId(evId)
  }, [])
  const close = useCallback(() => {
    setId(null)
    opener.current?.focus() // return focus to what opened the drawer
  }, [])
  const value = useMemo(() => open, [open])
  return (
    <Ctx.Provider value={value}>
      {children}
      {id && <EvidenceDrawer id={id} onClose={close} />}
    </Ctx.Provider>
  )
}

/** Splits the chunk text around the quote (offsets are in runes, as the API sends them). */
export function splitAtQuote(d: Pick<EvidenceDetail, 'chunk_text' | 'quote_start' | 'quote_end'>): [string, string, string] | null {
  if (d.quote_start < 0 || d.quote_end <= d.quote_start) return null
  const r = Array.from(d.chunk_text)
  if (d.quote_end > r.length) return null
  return [r.slice(0, d.quote_start).join(''), r.slice(d.quote_start, d.quote_end).join(''), r.slice(d.quote_end).join('')]
}

export function EvidenceView({ d }: { d: EvidenceDetail }) {
  const parts = splitAtQuote(d)
  return (
    <>
      <dl className="meta">
        <dt>Document</dt><dd>{d.document}</dd>
        <dt>Section</dt><dd>{d.heading_path || '—'}</dd>
        {d.page != null && (<><dt>Page</dt><dd>{d.page}</dd></>)}
      </dl>
      <h3>Quote</h3>
      <blockquote>{d.quote}</blockquote>
      <h3>In context</h3>
      <p className="chunk">
        {parts ? (<>{parts[0]}<mark>{parts[1]}</mark>{parts[2]}</>) : d.chunk_text}
      </p>
      {!parts && <p className="muted">The exact quote position was not found in this passage.</p>}
    </>
  )
}

function EvidenceDrawer({ id, onClose }: { id: string; onClose: () => void }) {
  const q = useEvidence(id)
  const ref = useRef<HTMLDivElement>(null)

  useEffect(() => {
    ref.current?.focus()
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') { onClose(); return }
      if (e.key !== 'Tab' || !ref.current) return
      // keep focus inside the drawer
      const f = ref.current.querySelectorAll<HTMLElement>('button, [href], input, [tabindex]:not([tabindex="-1"])')
      if (f.length === 0) { e.preventDefault(); return }
      const first = f[0]!, last = f[f.length - 1]!
      if (e.shiftKey && document.activeElement === first) { e.preventDefault(); last.focus() }
      else if (!e.shiftKey && document.activeElement === last) { e.preventDefault(); first.focus() }
    }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [onClose])

  return (
    <div className="drawer-backdrop" onClick={onClose}>
      <div className="drawer" role="dialog" aria-modal="true" aria-label="Evidence" tabIndex={-1} ref={ref} onClick={(e) => e.stopPropagation()}>
        <div className="row between">
          <h2>Evidence</h2>
          <button onClick={onClose} aria-label="Close evidence">Close</button>
        </div>
        {q.isLoading && <Loading what="Loading evidence" />}
        {q.error && <ErrorBox error={q.error} />}
        {q.data && <EvidenceView d={q.data} />}
      </div>
    </div>
  )
}
