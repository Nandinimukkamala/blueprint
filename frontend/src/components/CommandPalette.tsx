import { useEffect, useRef, useState } from 'react'

export interface Command { label: string; hint: string; run: () => void }

/** Ctrl+K (or Cmd+K): type to filter, arrows to move, Enter to go, Esc to close. */
export function CommandPalette({ commands, onAsk, recent = [] }: { commands: Command[]; onAsk?: (q: string) => void; recent?: string[] }) {
  const [open, setOpen] = useState(false)
  const [q, setQ] = useState('')
  const [i, setI] = useState(0)
  const input = useRef<HTMLInputElement>(null)
  useEffect(() => {
    const on = (e: KeyboardEvent) => { if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') { e.preventDefault(); setOpen((o) => !o); setQ(''); setI(0) } }
    window.addEventListener('keydown', on)
    return () => window.removeEventListener('keydown', on)
  }, [])
  useEffect(() => { if (open) input.current?.focus() }, [open])
  if (!open) return null
  const t = q.trim()
  const found = commands.filter((c) => (c.label + ' ' + c.hint).toLowerCase().includes(t.toLowerCase())).slice(0, 12)
  // typed text can always be asked; with nothing typed, the last questions are offered again
  const asks: Command[] = !onAsk ? [] : t ? [{ label: `Ask: ${t}`, hint: 'question', run: () => onAsk(t) }] : recent.slice(0, 3).map((r) => ({ label: r, hint: 'asked before', run: () => onAsk(r) }))
  const hits = [...found, ...asks]
  const go = (c?: Command) => { if (c) { setOpen(false); c.run() } }
  const onKey = (e: React.KeyboardEvent) => {
    if (e.key === 'Escape') setOpen(false)
    else if (e.key === 'ArrowDown') { e.preventDefault(); setI((x) => Math.min(x + 1, hits.length - 1)) }
    else if (e.key === 'ArrowUp') { e.preventDefault(); setI((x) => Math.max(x - 1, 0)) }
    else if (e.key === 'Enter') go(hits[i])
  }
  return (
    <div className="palette-back" onClick={() => setOpen(false)}>
      <div className="palette" role="dialog" aria-modal="true" aria-label="Command palette" onClick={(e) => e.stopPropagation()} onKeyDown={onKey}>
        <input ref={input} value={q} onChange={(e) => { setQ(e.target.value); setI(0) }} placeholder="Go to a section, entity or screen, or ask a question…" aria-label="Search" role="combobox" aria-expanded="true" aria-controls="palette-list" />
        <ul id="palette-list" role="listbox">
          {hits.length === 0 && <li className="muted">Nothing matches.</li>}
          {hits.map((c, n) => (
            <li key={c.label + c.hint} role="option" aria-selected={n === i}><button tabIndex={-1} onClick={() => go(c)}>{c.label} <span className="muted small">{c.hint}</span></button></li>
          ))}
        </ul>
      </div>
    </div>
  )
}
