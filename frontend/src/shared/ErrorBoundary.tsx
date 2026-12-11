import { Component, type ReactNode } from 'react'

/** Catches a render error in one panel so the rest of the page keeps working. "Try again" re-renders the panel. */
export class ErrorBoundary extends Component<{ children: ReactNode; label: string }, { error: Error | null }> {
  state = { error: null as Error | null }
  static getDerivedStateFromError(error: Error) { return { error } }
  render() {
    if (!this.state.error) return this.props.children
    return (
      <div role="alert" className="error">
        <p><strong>{this.props.label} could not be shown.</strong> {this.state.error.message}</p>
        <button onClick={() => this.setState({ error: null })}>Try again</button>
      </div>
    )
  }
}
