import type { ReactNode } from 'react'

/** Skeleton lines with a text label for screen readers. */
export function Loading({ what = 'Loading' }: { what?: string }) {
  return (
    <div role="status" className="skeleton" aria-label={`${what}…`}>
      <span /><span /><span />
      <span className="sr-only">{what}…</span>
    </div>
  )
}
export function ErrorBox({ error, onRetry }: { error: unknown; onRetry?: () => void }) {
  const msg = error instanceof Error ? error.message : String(error)
  return (
    <div role="alert" className="panel-error">
      <p className="error"><strong>Something went wrong.</strong> {msg}</p>
      {onRetry && <button onClick={onRetry}>Retry</button>}
    </div>
  )
}
/** Empty state: say what is missing and offer the one action that fixes it. */
export function Empty({ children, action }: { children: ReactNode; action?: ReactNode }) {
  return <div className="muted empty"><p>{children}</p>{action}</div>
}

/** Shows loading, error or empty state, otherwise the children. */
export function Async<T>({ q, what, children }: {
  q: { isLoading: boolean; error: unknown; data: T | undefined; refetch?: () => unknown }
  what?: string
  children: (d: T) => ReactNode
}) {
  if (q.isLoading) return <Loading what={what} />
  if (q.error) return <ErrorBox error={q.error} onRetry={q.refetch ? () => void q.refetch?.() : undefined} />
  if (q.data === undefined) return null
  return <>{children(q.data)}</>
}

export function StatusBadge({ status, reason }: { status: string; reason?: string }) {
  // text as well as colour, so the state never depends on colour alone
  return <span className={`badge ${status}`} title={reason || undefined}>{status}</span>
}
