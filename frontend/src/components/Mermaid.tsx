import { Component, useEffect, useId, useRef, useState, type ReactNode } from 'react'

class Boundary extends Component<{ children: ReactNode }, { err: string | null }> {
  state = { err: null as string | null }
  static getDerivedStateFromError(e: unknown) { return { err: e instanceof Error ? e.message : String(e) } }
  render() { return this.state.err ? <p role="alert" className="error">Diagram failed to render: {this.state.err}</p> : this.props.children }
}

/** Renders one Mermaid diagram (strict security level) with zoom and SVG export. Errors stay inside this diagram. */
export function Mermaid({ source, name }: { source: string; name: string }) {
  return <Boundary key={source}><Diagram source={source} name={name} /></Boundary>
}

function Diagram({ source, name }: { source: string; name: string }) {
  const id = 'mmd' + useId().replace(/[^a-zA-Z0-9]/g, '')
  const host = useRef<HTMLDivElement>(null)
  const [svg, setSvg] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [zoom, setZoom] = useState(1)

  useEffect(() => {
    let live = true
    import('mermaid').then(async ({ default: mermaid }) => {
      mermaid.initialize({ startOnLoad: false, securityLevel: 'strict' })
      const r = await mermaid.render(id, source)
      if (live) setSvg(r.svg)
    }).catch((e: unknown) => { if (live) setError(e instanceof Error ? e.message : String(e)) })
    return () => { live = false }
  }, [source, id])

  // Mermaid's strict mode sanitises the SVG; it is attached as DOM, never through React's HTML injection.
  useEffect(() => {
    const el = host.current
    if (!el) return
    el.replaceChildren()
    if (!svg) return
    const doc = new DOMParser().parseFromString(svg, 'image/svg+xml')
    if (doc.documentElement.nodeName.toLowerCase() === 'svg') el.appendChild(document.importNode(doc.documentElement, true))
  }, [svg])

  const exportSvg = () => {
    if (!svg) return
    const url = URL.createObjectURL(new Blob([svg], { type: 'image/svg+xml' }))
    const a = document.createElement('a')
    a.href = url; a.download = `${name}.svg`; a.click()
    URL.revokeObjectURL(url)
  }

  if (error) return (
    <div>
      <p role="alert" className="error">Diagram could not be drawn: {error}</p>
      <details><summary>Show diagram source</summary><pre>{source}</pre></details>
    </div>
  )
  return (
    <div>
      <div className="row">
        <button onClick={() => setZoom((z) => Math.max(0.25, z - 0.25))} aria-label="Zoom out">−</button>
        <span aria-live="polite">{Math.round(zoom * 100)}%</span>
        <button onClick={() => setZoom((z) => Math.min(4, z + 0.25))} aria-label="Zoom in">+</button>
        <button onClick={() => setZoom(1)}>Reset</button>
        <button onClick={exportSvg} disabled={!svg}>Export SVG</button>
      </div>
      {!svg && <p role="status" className="muted">Drawing diagram…</p>}
      <div className="diagram" role="img" aria-label={`${name} diagram`}>
        <div ref={host} style={{ transform: `scale(${zoom})`, transformOrigin: 'top left' }} />
      </div>
    </div>
  )
}
