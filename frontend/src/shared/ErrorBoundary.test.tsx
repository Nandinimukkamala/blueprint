import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { vi } from 'vitest'
import { ErrorBoundary } from './ErrorBoundary'

let broken = true
function Bomb() { if (broken) throw new Error('boom'); return <p>fine now</p> }

it('shows an alert with retry, and recovers when the panel renders again', async () => {
  vi.spyOn(console, 'error').mockImplementation(() => {})
  render(<ErrorBoundary label="Explore"><Bomb /></ErrorBoundary>)
  expect(screen.getByRole('alert')).toHaveTextContent('Explore could not be shown. boom')
  broken = false
  await userEvent.click(screen.getByRole('button', { name: 'Try again' }))
  expect(screen.getByText('fine now')).toBeInTheDocument()
})
